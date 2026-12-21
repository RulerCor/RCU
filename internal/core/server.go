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
func (s *server) dispatch(ctx context.Context, q rcu.Request, owner bool) rcu.Result {
	if q.Plan != nil && q.Plan.Hosts != nil {
		if !s.batch.TryLock() {
			return rcu.Result{Error: "another multi-host plan is in progress"}
		}
		defer s.batch.Unlock()
		names, err := Hosts(s.home)
		if err != nil {
			return rcu.Result{Error: err.Error()}
		}
		return runHosts(ctx, q, names, func(one rcu.Request) rcu.Result {
			return s.dispatch(ctx, one, owner)
		})
	}
	if q.Target != "" {
		names, e := Hosts(s.home)
		if e != nil {
			return rcu.Result{Error: e.Error()}
		}
		result, e := forward(ctx, s.home, q, names)
		if e != nil {
			return rcu.Result{Error: e.Error()}
		}
		if result.Status != nil {
			result.Status.Hosts = names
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
		v.Hosts, _ = Hosts(s.home)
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

func Serve(parent context.Context, home, packages string, offline bool, port int, open bool) error {
	m, e := rcu.New(home, packages, offline)
	if e != nil {
		return e
	}
	defer m.Close()
	ln, e := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if e != nil {
		return e
	}
	defer ln.Close()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	s := &server{home: home, host: ln.Addr().String(), manager: m, cancel: cancel, secret: rcu.RandomHex(32), sessions: map[string]time.Time{}, tickets: map[string]time.Time{}}
	srv := http.Server{Handler: s, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	c := connection{"http://" + s.host, s.secret, os.Getpid()}
	endpoint := filepath.Join(home, "connection.json")
	if e = rcu.SaveJSON(endpoint, c); e != nil {
		return e
	}

	m.Run()
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	fmt.Println("RCU CORE", rcu.Version, c.Address, "· rcu open")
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
