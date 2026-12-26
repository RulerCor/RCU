package core

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/RulerCor/RCU/internal/rcu"
)

const (
	nodePath      = "/rcu/node/v1/"
	nodeOnlineFor = 15 * time.Second
	nodeMaxResult = 2 << 20
)

type NodeConfig struct {
	Name  string `json:"name"`
	Core  string `json:"core"`
	Token string `json:"token"`
	CA    string `json:"ca,omitempty"`
}

func validNode(name string) bool { return rcu.ValidID(name) && name != "local" }

func nodeURL(address string) (string, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.RawPath != "" {
		return "", errors.New("use an HTTPS origin with no path, such as https://rcu.example.com:17881")
	}
	return "https://" + u.Host, nil
}

func nodeCredential(home, name string) string {
	return filepath.Join(home, "nodes", name)
}

func tokenDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func Enroll(home, name, address, ca string) (NodeConfig, error) {
	cfg := NodeConfig{Name: name, Token: rcu.RandomHex(32), CA: ca}
	if _, err := cfg.trust(); err != nil {
		return cfg, err
	}
	if !validNode(name) {
		return cfg, errors.New("invalid node name")
	}
	var err error
	if cfg.Core, err = nodeURL(address); err != nil {
		return cfg, err
	}
	if err = rcu.InitHome(home); err != nil {
		return cfg, err
	}
	aliases, err := Hosts(home)
	if err != nil {
		return cfg, err
	}
	if slices.Contains(aliases, name) {
		return cfg, errors.New("name is already used by an SSH host")
	}
	path := nodeCredential(home, name)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return cfg, errors.New("node already enrolled, remove it before issuing new credentials")
	}
	if err != nil {
		return cfg, err
	}
	_, err = f.WriteString(tokenDigest(cfg.Token))
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(path)
	}
	return cfg, err
}

func Unenroll(home, name string) error {
	if !validNode(name) {
		return errors.New("invalid node name")
	}
	return os.Remove(nodeCredential(home, name))
}

func nodeNames(home string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(home, "nodes"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && validNode(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func ReadNodeConfig(path string) (*NodeConfig, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var cfg NodeConfig
	if err := decodeNodeJSON(f, 128<<10, &cfg); err != nil {
		return nil, errors.New("invalid node configuration")
	}
	address, err := nodeURL(cfg.Core)
	key, keyErr := hex.DecodeString(cfg.Token)
	if err != nil || keyErr != nil || !validNode(cfg.Name) || len(key) != 32 {
		return nil, errors.New("invalid node configuration")
	}
	cfg.Core = address
	if _, err := cfg.trust(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func decodeNodeJSON(r io.Reader, limit int64, dst any) error {
	limited := &io.LimitedReader{R: r, N: limit + 1}
	d := json.NewDecoder(limited)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF || limited.N == 0 {
		return errors.New("expected a single bounded JSON document")
	}
	return nil
}

type nodeTask struct {
	ID      string      `json:"id"`
	Request rcu.Request `json:"request"`
}

type pendingTask struct {
	nodeTask
	delivered chan struct{}
	done      chan rcu.Result
}

type nodeContact struct {
	digest   string
	lastSeen time.Time
	tasks    []*pendingTask
}

type nodeService struct {
	home     string
	mu       sync.Mutex
	contacts map[string]*nodeContact
}

func (s *nodeService) online(names []string) map[string]bool {
	live := make(map[string]bool, len(names))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range names {
		c := s.contacts[name]
		digest, _ := os.ReadFile(nodeCredential(s.home, name))
		live[name] = c != nil && c.digest == string(digest) && time.Since(c.lastSeen) < nodeOnlineFor
	}
	for name, c := range s.contacts {
		if _, known := live[name]; !known && len(c.tasks) == 0 {
			delete(s.contacts, name)
		}
	}
	return live
}

func (s *nodeService) call(ctx context.Context, q rcu.Request) rcu.Result {
	if !forwardable(q) {
		return rcu.Result{Error: "remote action not allowed"}
	}
	name := q.Target
	q.Target = ""
	task := &pendingTask{nodeTask: nodeTask{ID: rcu.RandomHex(16), Request: q}, delivered: make(chan struct{}), done: make(chan rcu.Result, 1)}

	s.mu.Lock()
	c := s.contacts[name]
	digest, _ := os.ReadFile(nodeCredential(s.home, name))
	if c == nil || c.digest != string(digest) || time.Since(c.lastSeen) >= nodeOnlineFor {
		s.mu.Unlock()
		return rcu.Result{Error: "RCU node is offline: " + name}
	}
	if len(c.tasks) >= 8 {
		s.mu.Unlock()
		return rcu.Result{Error: "RCU node is busy: " + name}
	}
	c.tasks = append(c.tasks, task)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		c.tasks = slices.DeleteFunc(c.tasks, func(other *pendingTask) bool { return task == other })
		s.mu.Unlock()
	}()
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	select {
	case result := <-task.done:
		return result
	case <-task.delivered:
	case <-ctx.Done():
	case <-deadline.C:
	}
	s.mu.Lock()
	delivered := task.sent()
	if !delivered {
		c.tasks = slices.DeleteFunc(c.tasks, func(other *pendingTask) bool { return task == other })
	}
	s.mu.Unlock()
	if !delivered {
		return rcu.Result{Error: "RCU node did not receive the request: " + name}
	}
	timeout := 32 * time.Minute
	if q.Action == "status" || q.Action == "export" || q.Action == "cancel" {
		timeout = 12 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case result := <-task.done:
		return result
	case <-ctx.Done():
		return rcu.Result{Error: "RCU node result unknown, check target status: " + name}
	}
}

func (task *pendingTask) sent() bool {
	select {
	case <-task.delivered:
		return true
	default:
		return false
	}
}

func (s *nodeService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	name, action, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, nodePath), "/")
	if !strings.HasPrefix(r.URL.Path, nodePath) || !ok || !validNode(name) || (action != "poll" && action != "reply") {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if len(token) != 64 {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	digest := tokenDigest(token)
	if action == "poll" {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.authorized(name, digest) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		c := s.contacts[name]
		if c == nil || c.digest != digest {
			if c != nil {
				for _, task := range c.tasks {
					task.done <- rcu.Result{Error: "RCU node credentials changed, check target status: " + name}
				}
			}
			c = &nodeContact{digest: digest}
			s.contacts[name] = c
		}
		c.lastSeen = time.Now()
		for _, task := range c.tasks {
			if !task.sent() {
				close(task.delivered)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(task.nodeTask)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	reply := struct {
		ID     string     `json:"id"`
		Result rcu.Result `json:"result"`
	}{}
	if !s.authorized(name, digest) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if media != "application/json" || decodeNodeJSON(r.Body, nodeMaxResult, &reply) != nil || len(reply.ID) != 32 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.contacts[name]
	if c != nil && c.digest == digest && s.authorized(name, digest) {
		for i, task := range c.tasks {
			if task.sent() && task.ID == reply.ID {
				if reply.Result.Status != nil {
					reply.Result.Status.Hosts = nil
					reply.Result.Status.Nodes = nil
				}
				c.tasks = slices.Delete(c.tasks, i, i+1)
				task.done <- reply.Result
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

func (s *nodeService) authorized(name, digest string) bool {
	key, err := os.ReadFile(nodeCredential(s.home, name))
	return err == nil && subtle.ConstantTimeCompare(key, []byte(digest)) == 1
}

func (s *nodeService) listen(address, cert, key string) (net.Listener, *http.Server, error) {
	ln, err := listenNodes(address, cert, key)
	if err != nil {
		return nil, nil, err
	}
	srv := &http.Server{
		Handler: s, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 12 * time.Second,
		WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8 << 10,
	}
	fmt.Println("RCU node endpoint", ln.Addr())
	return ln, srv, nil
}
