package core

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/RulerCor/RCU/internal/rcu"
)

// NodeOptions are the initial settings used until the first saved role change.
type NodeOptions struct {
	Listen, Cert, Key, Config string
}

type CoreEndpoint struct {
	Listen string `json:"listen"`
	Cert   string `json:"cert"`
	Key    string `json:"key"`
}

// The inactive settings are retained so switching back needs only the role.
type RoleSettings struct {
	Mode string        `json:"mode"`
	Core *CoreEndpoint `json:"core,omitempty"`
	Node *NodeConfig   `json:"node,omitempty"`
}

type RoleView struct {
	Mode    string        `json:"mode"`
	Core    *CoreEndpoint `json:"core,omitempty"`
	Name    string        `json:"name,omitempty"`
	CoreURL string        `json:"coreURL,omitempty"`
	Error   string        `json:"error,omitempty"`
}

func readRole(home string, opts NodeOptions) (RoleSettings, error) {
	var cfg RoleSettings
	f, err := os.Open(filepath.Join(home, "role.json"))
	if err == nil {
		defer f.Close()
		err = decodeNodeJSON(f, 256<<10, &cfg)
		return cfg, err
	}
	if !os.IsNotExist(err) {
		return cfg, err
	}
	cfg.Mode = "core"
	if opts.Listen != "" || opts.Cert != "" || opts.Key != "" {
		cfg.Core = &CoreEndpoint{Listen: opts.Listen, Cert: opts.Cert, Key: opts.Key}
	}
	if opts.Config != "" {
		if cfg.Core != nil {
			return cfg, errors.New("choose the RCU CORE listener or an ordinary node configuration")
		}
		cfg.Mode = "node"
		cfg.Node, err = ReadNodeConfig(opts.Config)
		return cfg, err
	}
	return cfg, nil
}

type nodeIngress struct {
	address  string
	listener net.Listener
	http     *http.Server
	service  *nodeService
	cert     atomic.Pointer[tls.Certificate]
}

func newNodeIngress(home, address string) (*nodeIngress, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	ingress := &nodeIngress{address: address, listener: listener}
	ingress.service = &nodeService{home: home, contacts: make(map[string]*nodeContact)}
	ingress.http = &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, organizationPath) {
				serveOrganization(home, w, r)
				return
			}
			ingress.service.ServeHTTP(w, r)
		}), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 12 * time.Second,
		WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8 << 10,
	}
	return ingress, nil
}

func (i *nodeIngress) serve() {
	config := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			return i.cert.Load(), nil
		},
	}
	fmt.Println("RCU node endpoint", i.listener.Addr())
	if err := i.http.Serve(tls.NewListener(i.listener, config)); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Println("RCU node endpoint:", err)
	}
}

func (i *nodeIngress) close() {
	_ = i.http.Close()
	_ = i.listener.Close()
}

func (s *server) applyRole(next RoleSettings, save bool) error {
	if next.Mode != "core" && next.Mode != "node" {
		return errors.New("choose core or node")
	}
	if next.Core == nil {
		next.Core = s.role.Core
	}
	if next.Node == nil {
		next.Node = s.role.Node
	}
	if next.Node != nil {
		cfg, err := next.Node.validated()
		if err != nil {
			return err
		}
		next.Node = cfg
	}
	var pair *tls.Certificate
	if next.Core != nil {
		o := *next.Core
		if o.Listen != "" || o.Cert != "" || o.Key != "" {
			if o.Listen == "" || o.Cert == "" || o.Key == "" {
				return errors.New("set the HTTPS listen address, certificate and key together")
			}
			for _, path := range []*string{&o.Cert, &o.Key} {
				absolute, err := filepath.Abs(*path)
				if err != nil {
					return err
				}
				*path = absolute
			}
			if next.Mode == "core" {
				cert, err := tls.LoadX509KeyPair(o.Cert, o.Key)
				if err != nil {
					return fmt.Errorf("CORE TLS settings: %w", err)
				}
				pair = &cert
			}
		}
		next.Core = &o
	}
	var client *http.Client
	if next.Mode == "node" {
		if next.Node == nil {
			return errors.New("provide the node enrollment JSON from its CORE")
		}
		var err error
		client, err = next.Node.client()
		if err != nil {
			return err
		}
	}

	var ingress *nodeIngress
	if pair != nil {
		if s.ingress != nil && s.ingress.address == next.Core.Listen {
			ingress = s.ingress
		} else {
			var err error
			ingress, err = newNodeIngress(s.home, next.Core.Listen)
			if err != nil {
				return fmt.Errorf("CORE HTTPS listener: %w", err)
			}
		}
	}
	if save {
		if err := rcu.SaveJSON(filepath.Join(s.home, "role.json"), next); err != nil {
			if ingress != nil && ingress != s.ingress {
				ingress.close()
			}
			return err
		}
	}

	if s.stopAgent != nil {
		s.stopAgent()
		s.stopAgent = nil
	}
	s.nodes, s.mode = nil, next.Mode
	if ingress != nil {
		ingress.cert.Store(pair)
		s.nodes = ingress.service
		if ingress != s.ingress {
			go ingress.serve()
		}
	}
	if s.ingress != nil && s.ingress != ingress {
		s.ingress.close()
	}
	s.role, s.ingress = next, ingress
	if client != nil {
		ctx, stop := context.WithCancel(s.ctx)
		s.stopAgent = stop
		agent := nodeClient{config: *next.Node, http: client, execute: func(q rcu.Request) rcu.Result {
			s.roleMu.RLock()
			defer s.roleMu.RUnlock()
			if ctx.Err() != nil {
				return rcu.Result{Error: "RCU node role changed"}
			}
			return s.manager.Execute(q)
		}}
		s.agents.Go(func() {
			defer client.CloseIdleConnections()
			agent.run(ctx)
		})
	}
	return nil
}

func (s *server) roleView() RoleView {
	v := RoleView{Mode: s.mode, Core: s.role.Core}
	if s.role.Node != nil {
		v.Name, v.CoreURL = s.role.Node.Name, s.role.Node.Core
	}
	return v
}

func (s *server) changeRole(q RoleSettings) RoleView {
	if q.Mode == "" && q.Core == nil && q.Node == nil {
		s.roleMu.RLock()
		defer s.roleMu.RUnlock()
		return s.roleView()
	}
	if !s.roleMu.TryLock() {
		return RoleView{Error: "RCU is handling an operation, retry the role change"}
	}
	defer s.roleMu.Unlock()
	if s.ctx.Err() != nil {
		return RoleView{Error: "RCU is stopping"}
	}
	if err := s.applyRole(q, true); err != nil {
		return RoleView{Error: err.Error()}
	}
	return s.roleView()
}
