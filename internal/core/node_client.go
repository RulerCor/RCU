package core

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/RulerCor/RCU/internal/rcu"
)

type NodeOptions struct {
	Listen string
	Cert   string
	Key    string
	Client *NodeConfig
}

func (o NodeOptions) Validate() error {
	if o.Listen == "" && (o.Cert != "" || o.Key != "") ||
		o.Listen != "" && (o.Cert == "" || o.Key == "") {
		return errors.New("set --node-listen, --tls-cert and --tls-key together")
	}
	if o.Listen != "" && o.Client != nil {
		return errors.New("choose the RCU CORE listener or an ordinary node configuration")
	}
	return nil
}

func listenNodes(address, certFile, keyFile string) (net.Listener, error) {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	return tls.Listen("tcp", address, &tls.Config{
		MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert},
	})
}

func (cfg NodeConfig) trust() (*x509.CertPool, error) {
	if cfg.CA == "" {
		return nil, nil
	}
	roots := x509.NewCertPool()
	if len(cfg.CA) > 96<<10 || !roots.AppendCertsFromPEM([]byte(cfg.CA)) {
		return nil, errors.New("invalid node CA certificate bundle")
	}
	return roots, nil
}

func (cfg NodeConfig) client() (*http.Client, error) {
	roots, err := cfg.trust()
	if err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	return &http.Client{
		Transport:     transport,
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, nil
}

type nodeClient struct {
	config  NodeConfig
	http    *http.Client
	execute func(rcu.Request) rcu.Result
}

func (n nodeClient) post(ctx context.Context, action string, data []byte) (*http.Response, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodPost, n.config.Core+nodePath+n.config.Name+"/"+action, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	q.Header.Set("Authorization", "Bearer "+n.config.Token)
	q.Header.Set("Content-Type", "application/json")
	return n.http.Do(q)
}

func (n nodeClient) poll(ctx context.Context) (*nodeTask, error) {
	res, err := n.post(ctx, "poll", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusNoContent:
		return nil, nil
	case http.StatusOK:
		var task nodeTask
		if err := decodeNodeJSON(res.Body, (1<<20)+256, &task); err != nil || len(task.ID) != 32 {
			return nil, errors.New("invalid job from RCU CORE")
		}
		return &task, nil
	default:
		return nil, fmt.Errorf("RCU CORE returned HTTP %d", res.StatusCode)
	}
}

func (n nodeClient) reply(ctx context.Context, task *nodeTask) {
	result := rcu.Result{Error: "remote action not allowed"}
	if task.Request.Target == "" && forwardable(task.Request) {
		result = n.execute(task.Request)
	}
	report := struct {
		ID     string     `json:"id"`
		Result rcu.Result `json:"result"`
	}{task.ID, result}
	data, err := json.Marshal(report)
	if err != nil || len(data) > nodeMaxResult {
		report.Result = rcu.Result{Error: "RCU node reply exceeds the response limit"}
		data, _ = json.Marshal(report)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		if res, err := n.post(ctx, "reply", data); err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1024))
			res.Body.Close()
			if slices.Contains([]int{http.StatusNoContent, http.StatusNotFound, http.StatusBadRequest, http.StatusUnauthorized}, res.StatusCode) {
				return
			}
		}
		if !nodeWait(ctx, 2*time.Second) {
			return
		}
	}
}

func (n nodeClient) run(ctx context.Context) {
	var workers sync.WaitGroup
	defer workers.Wait()
	slots := make(chan struct{}, 4)
	delay := time.Second
	connected := false
	first := true
	for ctx.Err() == nil {
		if len(slots) < cap(slots) {
			task, err := n.poll(ctx)
			if err != nil {
				if ctx.Err() == nil && (first || connected) {
					log.Printf("RCU node %s cannot reach CORE: %v", n.config.Name, err)
				}
				connected = false
				delay = min(2*delay, 8*time.Second)
			} else {
				if !connected {
					log.Printf("RCU node %s connected to CORE", n.config.Name)
				}
				connected = true
				delay = time.Second
			}
			first = false
			if task != nil {
				slots <- struct{}{}
				workers.Go(func() {
					defer func() { <-slots }()
					n.reply(ctx, task)
				})
				continue
			}
		}
		if !nodeWait(ctx, delay) {
			return
		}
	}
}

func nodeWait(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
