package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RulerCor/RCU/internal/rcu"
)

func testServer(t *testing.T) *server {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	m, e := rcu.New(home, "", true)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(m.Close)
	return &server{home: home, host: "127.0.0.1:17880", secret: rcu.RandomHex(32), manager: m, sessions: map[string]time.Time{}, tickets: map[string]time.Time{}, cancel: func() {}}
}
func request(t *testing.T, s *server, path, body, key string, patch func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	q := httptest.NewRequest("POST", "http://"+s.host+path, strings.NewReader(body))
	q.Header.Set("Content-Type", "application/json")
	if key != "" {
		q.Header.Set("Authorization", "Bearer "+key)
	}
	if patch != nil {
		patch(q)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, q)
	return w
}
func TestConsoleLogin(t *testing.T) {
	s := testServer(t)
	ticket := s.issue(s.tickets, time.Minute)
	body := `{"ticket":"` + ticket + `"}`
	w := request(t, s, "/auth", body, "", nil)
	var auth map[string]string
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &auth) != nil || len(auth["token"]) != 48 {
		t.Fatal("no browser session")
	}
	if request(t, s, "/auth", body, "", nil).Code != 401 {
		t.Fatal("ticket reused")
	}
	web := auth["token"]
	for _, action := range []string{"ticket", "down"} {
		w = request(t, s, "/api", `{"action":"`+action+`"}`, web, nil)
		if !strings.Contains(w.Body.String(), "local CLI required") {
			t.Fatalf("%s allowed from web", action)
		}
	}
	const status = `{"action":"status"}`
	w = request(t, s, "/api", status, web, func(r *http.Request) { r.Header.Set("Origin", "http://"+s.host) })
	if w.Code != 200 || !strings.Contains(w.Body.String(), "catalog") || strings.Contains(w.Body.String(), s.secret) {
		t.Fatal("invalid browser response")
	}
	s.sessions[web] = time.Now().Add(-time.Minute)
	if request(t, s, "/api", status, web, nil).Code != 401 {
		t.Fatal("session did not expire")
	}
	if request(t, s, "/api", status, "", nil).Code != 401 {
		t.Fatal("missing auth")
	}
	if request(t, s, "/api", `{"action":"status","exec":"ignored"}`, s.secret, nil).Code != 400 {
		t.Fatal("unknown fields allowed")
	}
	for _, mutate := range []func(*http.Request){
		func(r *http.Request) { r.Host = "other.invalid" },
		func(r *http.Request) { r.Method = "GET" },
		func(r *http.Request) { r.Header.Set("Origin", "https://example.org") },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
	} {
		w = request(t, s, "/api", status, s.secret, mutate)
		if w.Code < 400 {
			t.Fatal("invalid browser request accepted")
		}
	}
}
func TestAssets(t *testing.T) {
	s := testServer(t)
	for _, path := range []string{"/", "/mark.svg", "/app.js", "/style.css", "/ui.js", "/assembly.js", "/icons.js", "/Saira.ttf", "/Saira-OFL.txt"} {
		w := request(t, s, path, "", "", func(r *http.Request) { r.Method = "GET" })
		if w.Code != 200 || w.Body.Len() == 0 || w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(path)
		}
	}
	for _, p := range []string{"/connection.json", "/state.json", "/../go.mod", "/catalog/rcfrp.json", "/logs/core.log"} {
		if request(t, s, p, "", "", func(r *http.Request) { r.Method = "GET" }).Code != 404 {
			t.Fatal(p)
		}
	}
}
func TestHostPolicy(t *testing.T) {
	s := testServer(t)
	for _, name := range []string{"local", "-x", "a b", "u@host", "box;echo", "test.example.org", "../a", ""} {
		if EditHosts(s.home, "add", name) == nil {
			t.Fatalf("invalid alias %q", name)
		}
	}
	if e := EditHosts(s.home, "add", "lab"); e != nil {
		t.Fatal(e)
	}
	if e := EditHosts(s.home, "add", "lab"); e != nil {
		t.Fatal(e)
	}
	names, _ := Hosts(s.home)
	if len(names) != 1 || names[0] != "lab" {
		t.Fatal("aliases")
	}
	for _, q := range []rcu.Request{{Target: "none", Action: "status"}, {Target: "lab", Action: "setup"}, {Target: "lab", Action: "desktop"}, {Target: "lab", Action: "ticket"}, {Target: "lab", Action: "down"}, {Target: "lab", Action: "register"}} {
		if r := s.dispatch(context.Background(), q, true); r.Error == "" {
			t.Fatal(q)
		}
	}
	for _, body := range []string{`{"target":"lab","action":"status"}`, `{"action":"ticket"}`, `{"action":"folder"}`} {
		if Bridge(s.home, strings.NewReader(body), io.Discard) == nil {
			t.Fatal("forwarded", body)
		}
	}
}
func TestServeAndBridge(t *testing.T) {
	home := filepath.Join(t.TempDir(), "server")
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, home, "", true, 0, false, NodeOptions{}) }()
	deadline := time.Now().Add(8 * time.Second)
	for {
		if _, e := Link(home); e == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("server unavailable")
		}
		time.Sleep(25 * time.Millisecond)
	}
	var buf bytes.Buffer
	if e := Bridge(home, strings.NewReader(`{"action":"status"}`), &buf); e != nil {
		t.Fatal(e)
	}
	var r rcu.Result
	if e := json.Unmarshal(buf.Bytes(), &r); e != nil || r.Status == nil || r.Status.Version != rcu.Version {
		t.Fatal("bad bridge response")
	}
	if _, e := Call(ctx, home, rcu.Request{Action: "down"}); e != nil {
		t.Fatal(e)
	}
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(home, "connection.json")); !os.IsNotExist(e) {
		t.Fatal("stale session")
	}
}
