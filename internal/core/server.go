package core

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/RulerCor/RCU/internal/rcu"
	"github.com/RulerCor/RCU/internal/web"
)

type server struct {
	home, host, secret string
	manager            *rcu.Manager
	cancel             context.CancelFunc
	mu                 sync.Mutex
	tickets, sessions  map[string]time.Time
	batch              sync.Mutex
	nodes              *nodeService
	mode               string
}

func (s *server) issue(dest map[string]time.Time, lifetime time.Duration) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return issue(dest, lifetime)
}
func issue(dest map[string]time.Time, lifetime time.Duration) string {
	for k, expires := range dest {
		if time.Now().After(expires) {
			delete(dest, k)
		}
	}
	if len(dest) >= 128 {
		return ""
	}
	token := rcu.RandomHex(24)
	dest[token] = time.Now().Add(lifetime)
	return token
}
func (s *server) exchange(raw []byte) string {
	var in struct {
		Ticket string `json:"ticket"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tickets[in.Ticket]
	delete(s.tickets, in.Ticket)
	if time.Now().After(t) {
		return ""
	}
	return issue(s.sessions, 12*time.Hour)
}
func (s *server) authorized(r *http.Request) (bool, bool) {
	auth, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return false, false
	}
	if subtle.ConstantTimeCompare([]byte(auth), []byte(s.secret)) == 1 {
		return true, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().Before(s.sessions[auth]), false
}
func (s *server) targets() ([]string, []string, error) {
	if s.mode == "node" {
		return nil, nil, nil
	}
	ssh, err := Hosts(s.home)
	if err != nil {
		return nil, nil, err
	}
	nodes, err := nodeNames(s.home)
	if err != nil {
		return nil, nil, err
	}
	all := slices.Clone(ssh)
	for _, name := range nodes {
		if !slices.Contains(all, name) {
			all = append(all, name)
		}
	}
	slices.Sort(all)
	return all, nodes, nil
}

func (s *server) nodeStates(names []string) map[string]bool {
	if s.nodes != nil {
		return s.nodes.online(names)
	}
	states := make(map[string]bool, len(names))
	for _, name := range names {
		states[name] = false
	}
	return states
}

func (s *server) dispatch(ctx context.Context, q rcu.Request, owner bool) rcu.Result {
	if s.mode == "node" {
		switch q.Action {
		case "status", "verify", "export", "plan", "ticket", "down", "folder", "reload":
		default:
			return rcu.Result{Error: "manage node modules from the central RCU CORE"}
		}
	}
	if q.Plan != nil && q.Plan.Hosts != nil {
		if !s.batch.TryLock() {
			return rcu.Result{Error: "another multi-host plan is in progress"}
		}
		defer s.batch.Unlock()
		names, _, err := s.targets()
		if err != nil {
			return rcu.Result{Error: err.Error()}
		}
		return runHosts(ctx, q, names, func(one rcu.Request) rcu.Result {
			return s.dispatch(ctx, one, owner)
		})
	}
	if q.Target != "" {
		names, nodes, err := s.targets()
		if err != nil {
			return rcu.Result{Error: err.Error()}
		}
		var result rcu.Result
		if slices.Contains(nodes, q.Target) {
			if s.nodes == nil {
				return rcu.Result{Error: "RCU node listener is disabled"}
			}
			result = s.nodes.call(ctx, q)
		} else {
			result, err = forward(ctx, s.home, q, names)
			if err != nil {
				return rcu.Result{Error: err.Error()}
			}
		}
		if result.Status != nil {
			result.Status.Hosts = names
			result.Status.Nodes = s.nodeStates(nodes)
			if slices.Contains(nodes, q.Target) {
				result.Status.Mode = "node"
			}
		}
		return result
	}
	switch q.Action {
	case "down":
		if owner {
			s.cancel()
			return rcu.Result{Notice: "stopping"}
		}
	case "ticket":
		if owner {
			return rcu.Result{Notice: s.issue(s.tickets, time.Minute)}
		}
	case "status":
		v := s.manager.Status()
		names, nodes, err := s.targets()
		if err != nil {
			return rcu.Result{Error: err.Error()}
		}
		v.Hosts, v.Nodes, v.Mode = names, s.nodeStates(nodes), s.mode
		return rcu.Result{Status: &v}
	default:
		return s.manager.Execute(q)
	}
	return rcu.Result{Error: "local CLI required"}
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'; connect-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:")
	if r.Host != s.host {
		http.Error(w, "local host only", 403)
		return
	}
	if r.URL.Path != "/api" && r.URL.Path != "/auth" {
		web.Serve(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	origin := r.Header.Get("Origin")
	site := r.Header.Get("Sec-Fetch-Site")
	if origin != "" && origin != "http://"+s.host || site != "" && site != "same-origin" {
		http.Error(w, "cross-origin request denied", 403)
		return
	}
	if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media != "application/json" {
		http.Error(w, "JSON required", 415)
		return
	}
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if e != nil {
		http.Error(w, "invalid body", 413)
		return
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	if r.URL.Path == "/auth" {
		token := s.exchange(raw)
		if token == "" {
			http.Error(w, "ticket expired", 401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"token": token})
		return
	}
	ok, owner := s.authorized(r)
	if !ok {
		http.Error(w, "login required", 401)
		return
	}
	q, e := rcu.DecodeRequest(raw)
	if e != nil {
		http.Error(w, "invalid request", 400)
		return
	}
	_ = json.NewEncoder(w).Encode(s.dispatch(r.Context(), q, owner))
}

func Serve(parent context.Context, home, packages string, offline bool, port int, open bool, opts NodeOptions) error {
	if err := opts.Validate(); err != nil {
		return err
	}
	m, e := rcu.New(home, packages, offline)
	if e != nil {
		return e
	}
	var agentDone chan struct{}
	defer func() {
		m.Close()
		if agentDone != nil {
			<-agentDone
		}
	}()
	ln, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if e != nil {
		return e
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	s := &server{home: home, host: ln.Addr().String(), manager: m, cancel: cancel, secret: rcu.RandomHex(32), sessions: map[string]time.Time{}, tickets: map[string]time.Time{}}
	var nodeListener net.Listener
	var nodeServer *http.Server
	if opts.Listen != "" {
		s.nodes = &nodeService{home: home, contacts: make(map[string]*nodeContact)}
		nodeListener, nodeServer, e = s.nodes.listen(opts.Listen, opts.Cert, opts.Key)
		if e != nil {
			return e
		}
		defer nodeListener.Close()
		defer nodeServer.Close()
		s.mode = "core"
	}
	if opts.Client != nil {
		s.mode = "node"
	}
	srv := http.Server{Handler: s, BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	defer srv.Close()
	c := connection{"http://" + s.host, s.secret, os.Getpid()}
	endpoint := filepath.Join(home, "connection.json")
	if e = rcu.SaveJSON(endpoint, c); e != nil {
		return e
	}

	m.Run()
	done := make(chan error, 2)
	go func() { done <- srv.Serve(ln) }()
	if nodeServer != nil {
		go func() { done <- nodeServer.Serve(nodeListener) }()
	}
	if opts.Client != nil {
		httpClient, err := opts.Client.client()
		if err != nil {
			return err
		}
		defer httpClient.CloseIdleConnections()
		client := nodeClient{config: *opts.Client, http: httpClient, execute: m.Execute}
		agentDone = make(chan struct{})
		go func() {
			defer close(agentDone)
			client.run(ctx)
		}()
	}
	product := "RCU CORE"
	if opts.Client != nil {
		product = "RCU node " + opts.Client.Name
	}
	fmt.Println(product, rcu.Version, c.Address, "· rcu open")
	if open {
		link := c.Address + "/#ticket=" + s.issue(s.tickets, time.Minute)
		if err := rcu.OpenLocal(link); err != nil {
			fmt.Println("Use rcu link to sign in.")
		}
	}
	select {
	case <-ctx.Done():
		timeout, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_ = srv.Shutdown(timeout)
		return nil
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
