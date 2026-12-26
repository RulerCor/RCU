package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/RulerCor/RCU/internal/rcu"
)

func TestNodeWorker(t *testing.T) {
	if os.Args[len(os.Args)-1] != "rcu-node-worker" {
		return
	}
	for {
		time.Sleep(time.Second)
	}
}

func nodeWorkerPackage(t *testing.T) (string, []byte) {
	t.Helper()
	packages := t.TempDir()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	asset := rcu.Asset{File: "worker.exe", Entry: "worker.exe", Size: int64(len(content)), SHA: tokenDigest(string(content))}
	if err := os.WriteFile(filepath.Join(packages, asset.File), content, 0700); err != nil {
		t.Fatal(err)
	}
	manifest, err := json.Marshal(rcu.Manifest{
		API: rcu.Protocol, Product: "TestNode", Version: "v1.0.0", Repo: "example/testnode",
		Roles: []rcu.Role{{
			ID: "worker", Title: "测试模块", EN: "Worker", Driver: "process",
			Args:     []string{"-test.run=^TestNodeWorker$", "--", "rcu-node-worker"},
			Packages: map[string]rcu.Asset{rcu.Platform: asset},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return packages, manifest
}

func TestDeployFromCoreToOrdinaryNodes(t *testing.T) {
	packages, manifest := nodeWorkerPackage(t)
	newManager := func(home string) *rcu.Manager {
		t.Helper()
		if err := rcu.InitHome(home); err != nil {
			t.Fatal(err)
		}
		if err := rcu.Register(home, manifest); err != nil {
			t.Fatal(err)
		}
		m, err := rcu.New(home, packages, true)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		m.Run()
		return m
	}
	root := t.TempDir()
	central := &server{home: filepath.Join(root, "central"), mode: "core"}
	central.manager = newManager(central.home)
	central.nodes = &nodeService{home: central.home, contacts: make(map[string]*nodeContact)}
	ingress := httptest.NewTLSServer(central.nodes)
	t.Cleanup(ingress.Close)
	targets := []string{"east", "west"}
	managers := map[string]*rcu.Manager{"local": central.manager}
	for _, target := range targets {
		m := newManager(filepath.Join(root, target))
		managers[target] = m
		cfg, err := Enroll(central.home, target, ingress.URL, "")
		if err != nil {
			t.Fatal(err)
		}
		client := nodeClient{config: cfg, http: ingress.Client(), execute: m.Execute}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			client.run(ctx)
		}()
		t.Cleanup(func() { cancel(); <-done })
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(25 * time.Millisecond) {
		view := central.dispatch(t.Context(), rcu.Request{Action: "status"}, true).Status
		if view != nil && view.Nodes["east"] && view.Nodes["west"] {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("nodes did not connect")
		}
	}
	q := rcu.Request{Action: "plan", Plan: &rcu.Plan{API: rcu.Protocol}}
	for _, name := range []string{"local", "east", "west"} {
		q.Plan.Hosts = append(q.Plan.Hosts, rcu.HostPlan{Host: name, Modules: []rcu.Spec{
			{Module: "worker", ID: "demo-" + name, Enabled: true},
		}})
	}
	command := func(q rcu.Request) rcu.Result {
		t.Helper()
		v := central.dispatch(t.Context(), q, true)
		if v.Error != "" {
			t.Fatalf("%s %s: %s", q.Action, q.Target, v.Error)
		}
		return v
	}
	preview := command(q).Preview
	if preview == nil || len(preview.Hosts) != 3 {
		t.Fatal("did not preview all three hosts")
	}
	q.Action, q.Plan = "apply", preview
	command(q)
	for name, m := range managers {
		instances := m.Status().Instances
		if len(instances) != 1 || instances[0].ID != "demo-"+name || instances[0].PID <= 0 {
			t.Fatalf("%s did not run its own module: %+v", name, instances)
		}
	}
	view := command(rcu.Request{Action: "status", Target: "east"}).Status
	if view == nil || view.Mode != "node" || view.Instances[0].ID != "demo-east" {
		t.Fatal("central status selected the wrong target")
	}
	command(rcu.Request{Action: "verify", Target: "east"})
	command(rcu.Request{Action: "stop", Target: "east", ID: "demo-east"})
	command(rcu.Request{Action: "remove", Target: "east", ID: "demo-east"})
	if len(managers["east"].Status().Instances) != 0 || managers["west"].Status().Instances[0].PID == 0 {
		t.Fatal("removal did not isolate the selected node")
	}
	if err := Unenroll(central.home, "west"); err != nil {
		t.Fatal(err)
	}
	if v := central.dispatch(t.Context(), rcu.Request{Action: "status", Target: "west"}, true); v.Error == "" {
		t.Fatal("removed node is still controllable")
	}
}

func TestNodeCredentialAndDelivery(t *testing.T) {
	home := filepath.Join(t.TempDir(), "core")
	s := &nodeService{home: home, contacts: make(map[string]*nodeContact)}
	https := httptest.NewTLSServer(s)
	defer https.Close()
	cfg, err := Enroll(home, "edge", https.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Enroll(home, "edge", https.URL, ""); err == nil || EditHosts(home, "add", "edge") == nil {
		t.Fatal("node name silently replaced")
	}
	if _, err := Enroll(home, "bad", "http://example.org", ""); err == nil {
		t.Fatal("accepted non-HTTPS CORE")
	}
	probe := func(token, action string, body []byte) int {
		t.Helper()
		n := nodeClient{config: cfg, http: https.Client()}
		n.config.Token = token
		resp, err := n.post(t.Context(), action, body)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := probe(rcu.RandomHex(32), "poll", nil); code != http.StatusUnauthorized {
		t.Fatal("node accepted the wrong credential", code)
	}
	if code := probe(cfg.Token, "poll", nil); code != http.StatusNoContent {
		t.Fatal("node did not check in", code)
	}
	if r := s.call(t.Context(), rcu.Request{Action: "setup", Target: cfg.Name}); r.Error == "" {
		t.Fatal("remote setup accepted")
	}
	done := make(chan rcu.Result, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { done <- s.call(ctx, rcu.Request{Action: "start", Target: cfg.Name, ID: "demo"}) }()
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if code := probe(cfg.Token, "poll", nil); code == http.StatusOK {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("task unavailable")
		}
	}
	if code := probe(cfg.Token, "poll", nil); code != http.StatusNoContent {
		t.Fatal("previously sent mutation was issued again", code)
	}
	cancel()
	if r := <-done; r.Error != "RCU node result unknown, check target status: edge" {
		t.Fatal(r)
	}
	if err := Unenroll(home, cfg.Name); err != nil {
		t.Fatal(err)
	}
	if code := probe(cfg.Token, "poll", nil); code != http.StatusUnauthorized {
		t.Fatal("revoked credential accepted", code)
	}
}
