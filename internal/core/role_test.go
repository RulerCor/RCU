package core

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RulerCor/RCU/internal/rcu"
)

func TestServerRoleSwitch(t *testing.T) {
	home := filepath.Join(t.TempDir(), "server")
	packages, manifest := nodeWorkerPackage(t)
	if err := rcu.InitHome(home); err != nil {
		t.Fatal(err)
	}
	if err := rcu.Register(home, manifest); err != nil {
		t.Fatal(err)
	}

	upstream := &nodeService{home: filepath.Join(t.TempDir(), "upstream"), contacts: make(map[string]*nodeContact)}
	https := httptest.NewTLSServer(upstream)
	defer https.Close()
	pair := https.TLS.Certificates[0]
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]})
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	endpoint := CoreEndpoint{Cert: filepath.Join(dir, "cert.pem"), Key: filepath.Join(dir, "key.pem")}
	if err := os.WriteFile(endpoint.Cert, cert, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(endpoint.Key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Enroll(upstream.home, "edge", https.URL, string(cert))
	if err != nil {
		t.Fatal(err)
	}
	wait := func(check func() bool, failure string) {
		t.Helper()
		for deadline := time.Now().Add(8 * time.Second); !check(); time.Sleep(25 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(failure)
			}
		}
	}
	ctx := t.Context()
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, home, packages, true, 0, false, NodeOptions{}) }()
	t.Cleanup(func() {
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	wait(func() bool {
		_, err := Link(home)
		return err == nil
	}, "local console unavailable")
	connectionBefore, err := readConnection(home)
	if err != nil {
		t.Fatal(err)
	}

	call := func(q rcu.Request) rcu.Result {
		t.Helper()
		v, err := Call(ctx, home, q)
		if err != nil || v.Error != "" {
			t.Fatalf("%s: %v %s", q.Action, err, v.Error)
		}
		return v
	}
	call(rcu.Request{Action: "install", Module: "worker", ID: "demo"})
	call(rcu.Request{Action: "start", ID: "demo"})
	initial := call(rcu.Request{Action: "status"}).Status.Instances[0]
	if initial.PID <= 0 {
		t.Fatal("worker did not start")
	}
	switchRole := func(q RoleSettings) RoleView {
		t.Helper()
		v, err := Role(ctx, home, q)
		if err != nil || v.Mode != q.Mode {
			t.Fatalf("role %s: %v %+v", q.Mode, err, v)
		}
		view := call(rcu.Request{Action: "status"}).Status
		conn, err := readConnection(home)
		if view.Mode != q.Mode || view.Instances[0].PID != initial.PID || err != nil || conn != connectionBefore {
			t.Fatal("role change interrupted the worker or local console")
		}
		return v
	}
	v := switchRole(RoleSettings{Mode: "node", Node: &cfg})
	raw, err := json.Marshal(v)
	if err != nil || strings.Contains(string(raw), cfg.Token) {
		t.Fatal("enrollment secret leaked to the API")
	}
	wait(func() bool { return upstream.online([]string{"edge"})["edge"] }, "node did not join the configured CORE")
	rejected, err := Call(ctx, home, rcu.Request{Action: "stop", ID: "demo"})
	if err != nil || rejected.Error == "" {
		t.Fatal("local stop bypassed node policy")
	}

	endpoint.Listen = strings.TrimPrefix(https.URL, "https://")
	if _, err := Role(ctx, home, RoleSettings{Mode: "core", Core: &endpoint}); err == nil {
		t.Fatal("role change accepted an occupied listener")
	}
	if current := call(rcu.Request{Action: "status"}).Status; current.Mode != "node" || current.Instances[0].PID != initial.PID {
		t.Fatal("failed transition changed the active role")
	}
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint.Listen = free.Addr().String()
	free.Close()
	switchRole(RoleSettings{Mode: "core", Core: &endpoint})
	downstream, err := Enroll(home, "child", "https://"+endpoint.Listen, string(cert))
	if err != nil {
		t.Fatal(err)
	}
	client, err := downstream.client()
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	child := nodeClient{config: downstream, http: client}
	if _, err := child.poll(ctx); err != nil {
		t.Fatal("promoted CORE did not accept enrolled nodes:", err)
	}
	wait(func() bool {
		return call(rcu.Request{Action: "status"}).Status.Nodes["child"]
	}, "promoted CORE did not report the child node online")

	switchRole(RoleSettings{Mode: "node"})
	if response, err := child.post(ctx, "poll", nil); err == nil {
		response.Body.Close()
		if response.StatusCode == http.StatusNoContent {
			t.Fatal("demoted CORE kept accepting nodes")
		}
	}
	switchRole(RoleSettings{Mode: "core"})
	saved, err := readRole(home, NodeOptions{Config: "obsolete-credential.json"})
	if err != nil || saved.Mode != "core" || *saved.Core != endpoint || *saved.Node != cfg {
		t.Fatalf("saved roles failed to replace the initial startup settings: %v", err)
	}
}
