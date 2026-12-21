package rcu

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWorker(t *testing.T) {
	if !slices.Contains(os.Args, "rcu-fixture") {
		return
	}
	if os.Getenv("RCU_TEST_SECRET") != "" {
		os.Exit(7)
	}
	arg := os.Args[len(os.Args)-1]
	if arg == "fail" {
		os.Exit(4)
	}
	if err := os.WriteFile("observed", []byte(arg), 0600); err != nil {
		os.Exit(6)
	}
	if arg == "crash" {
		time.Sleep(1200 * time.Millisecond)
		os.Exit(3)
	}
	for {
		time.Sleep(time.Second)
	}
}

func fixture(t *testing.T) (string, string, Manifest) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "core with spaces")
	source := t.TempDir()
	if err := InitHome(home); err != nil {
		t.Fatal(err)
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(exe)
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(source, "worker.exe")
	if e = os.WriteFile(file, raw, 0700); e != nil {
		t.Fatal(e)
	}
	digest, e := fileDigest(file)
	if e != nil {
		t.Fatal(e)
	}
	asset := Asset{File: "worker.exe", Entry: "worker.exe", SHA: digest, Size: int64(len(raw))}
	doc := Manifest{API: Protocol, Product: "TestWorker", Version: "v1.0.0", Repo: "example/testworker", Roles: []Role{{
		ID: "worker", Title: "示例", EN: "Test", Driver: "process", Args: []string{"-test.run=^TestWorker$", "--", "rcu-fixture", "{value}"},
		Fields:   []Field{{Key: "value", Label: "设置", EN: "Setting", Kind: "choice", Default: "one", Options: []string{"one", "two", "fail", "crash"}}},
		Packages: map[string]Asset{Platform: asset},
	}}}
	data, _ := json.Marshal(doc)
	if e = Register(home, data); e != nil {
		t.Fatal(e)
	}
	return home, source, doc
}
func newTest(t *testing.T) *Manager {
	home, source, _ := fixture(t)
	m, e := New(home, source, true)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(m.Close)
	return m
}
func must(t *testing.T, m *Manager, q Request) Result {
	t.Helper()
	r := m.Execute(q)
	if r.Error != "" {
		t.Fatalf("%s %s: %s", q.Action, q.ID, r.Error)
	}
	return r
}
func reject(t *testing.T, m *Manager, q Request, s string) {
	t.Helper()
	r := m.Execute(q)
	if r.Error == "" || !strings.Contains(r.Error, s) {
		t.Fatalf("expected %q, got %q", s, r.Error)
	}
}
func change(a, id string) Request { return Request{Action: a, ID: id} }
func apply(specs ...Spec) Request {
	return Request{Action: "apply", Plan: &Plan{API: Protocol, Modules: specs}}
}
func worker(id, value string, deps ...string) Spec {
	return Spec{ID: id, Module: "worker", Enabled: true, Settings: map[string]string{"value": value}, Requires: deps}
}

func TestAtomicLifecycle(t *testing.T) {
	t.Setenv("RCU_TEST_SECRET", "must-not-be-inherited")
	m := newTest(t)
	if other, e := New(m.home, "", true); e == nil {
		other.Close()
		t.Fatal("home lock not enforced")
	}
	a, b := worker("a", "one"), worker("b", "one", "a")
	request := apply(b, a)
	request.Action = "plan"
	if len(must(t, m, request).Changes) != 2 || len(m.live) != 0 || m.state.Revision != 0 {
		t.Fatal("plan changed state")
	}
	request.Action = "apply"
	must(t, m, request)
	pid := m.live["a"].proc.Pid
	if len(must(t, m, request).Changes) != 0 || m.state.Revision != 1 {
		t.Fatal("repeat apply should be idempotent")
	}
	reject(t, m, change("stop", "a"), "requires")
	reject(t, m, change("remove", "a"), "requires")
	reject(t, m, apply(worker("a", "one", "b")), "cycle")
	rev := uint64(0)
	reject(t, m, Request{Action: "stop", ID: "b", Revision: &rev}, "refresh")
	must(t, m, apply(worker("b", "two", "a")))
	if m.live["a"].proc.Pid != pid {
		t.Fatal("unrelated child restarted")
	}
	reject(t, m, apply(worker("a", "two"), worker("b", "fail", "a")), "not committed")
	if m.state.Revision != 2 || !m.live["a"].alive() || !m.live["b"].alive() {
		t.Fatal("failed deployment not rolled back")
	}
	for id, want := range map[string]string{"a": "one", "b": "two"} {
		got, e := os.ReadFile(filepath.Join(dataPath(m.home, id), "observed"))
		if e != nil || string(got) != want {
			t.Fatalf("runtime not restored: %s %q %v", id, got, e)
		}
	}
	must(t, m, change("rollback", ""))
	if m.state.Installed["b"].Settings["value"] != "one" {
		t.Fatal("bad rollback")
	}
	path := m.state.Installed["b"].path(m.home)
	must(t, m, change("remove", "b"))
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("removed program left behind")
	}
	if _, e := os.Stat(filepath.Join(dataPath(m.home, "b"), "observed")); e != nil {
		t.Fatal("data lost")
	}
	reject(t, m, Request{Action: "install", Module: "rcproxy", ID: "b"}, "retains data")
	must(t, m, change("rollback", ""))
	if !m.live["b"].alive() {
		t.Fatal("rollback did not restore removed service")
	}
	if got := m.Execute(change("export", "")); len(got.Plan.Modules) != 2 {
		t.Fatal("missing export")
	}
}

func TestIntegrityAndRepair(t *testing.T) {
	m := newTest(t)
	must(t, m, Request{Action: "install", ID: "worker"})
	installed := m.state.Installed["worker"]
	if err := os.WriteFile(installed.binary(m.home), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	reject(t, m, change("verify", "worker"), "changed")
	reject(t, m, change("start", "worker"), "repair")
	must(t, m, change("repair", "worker"))
	must(t, m, change("verify", "worker"))
	reject(t, m, Request{Action: "configure", ID: "worker", Settings: map[string]string{"path": "elsewhere"}}, "unknown")
	if e := os.WriteFile(filepath.Join(m.packages.Local, "worker.exe"), []byte("bad"), 0600); e != nil {
		t.Fatal(e)
	}
	must(t, m, change("repair", "worker")) // independent of the replaced source
	if err := os.Remove(filepath.Join(m.home, "cache", installed.Release.Asset.SHA)); err != nil {
		t.Fatal(err)
	}
	reject(t, m, Request{Action: "install", ID: "another", Module: "worker"}, "wrong size")
	if len(m.state.Installed) != 1 {
		t.Fatal("invalid package changed state")
	}
}
func TestRecoveryAndHotReload(t *testing.T) {
	home, source, d := fixture(t)
	m, err := New(home, source, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if m != nil {
			m.Close()
		}
	}()
	must(t, m, apply(worker("a", "one")))
	d.Version = "v1.1.0"
	raw, _ := json.Marshal(d)
	if e := Register(home, raw); e != nil {
		t.Fatal(e)
	}
	must(t, m, change("reload", ""))
	if m.Status().Instances[0].Available != "v1.1.0" {
		t.Fatal("catalog not reloaded")
	}
	must(t, m, change("upgrade", "a"))
	if m.state.Installed["a"].Version != "v1.1.0" {
		t.Fatal("upgrade not committed")
	}
	m.Close()
	m = nil
	m, err = New(home, source, true)
	if err != nil {
		t.Fatal(err)
	}
	m.Run()
	m.op.Lock()
	active := m.live["a"].alive()
	m.op.Unlock()
	if !active {
		t.Fatal("enabled worker not restored")
	}
	must(t, m, change("rollback", ""))
	if m.state.Installed["a"].Version != "v1.0.0" {
		t.Fatal("version not restored")
	}
}
func TestCrashAndRetry(t *testing.T) {
	m := newTest(t)
	must(t, m, apply(worker("a", "crash")))
	if !waitChild(m.live["a"], 6*time.Second) {
		t.Fatal("child did not exit")
	}
	m.monitor()
	if m.records["a"].state != "retrying" {
		t.Fatal("unexpected exit not recorded")
	}
	r := m.records["a"]
	r.retry = time.Now().Add(-time.Second)
	m.records["a"] = r
	m.monitor()
	if m.records["a"].restarts != 1 || !m.live["a"].alive() {
		t.Fatal("automatic restart failed")
	}
	must(t, m, change("stop", "a"))
	if m.live["a"] != nil {
		t.Fatal("not stopped")
	}
}
func TestDeploymentCancellation(t *testing.T) {
	m := newTest(t)
	finished := make(chan Result, 1)
	go func() { finished <- m.Execute(apply(worker("a", "one"), worker("b", "one"))) }()
	deadline := time.Now().Add(8 * time.Second)
	for {
		if time.Now().After(deadline) {
			t.Fatal("startup never began")
		}
		v := m.Status()
		if v.Progress != nil && v.Progress.Stage == "start" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	reject(t, m, change("remove", "a"), "busy")
	must(t, m, change("cancel", ""))
	result := <-finished
	if result.Error == "" || len(m.state.Installed) != 0 || len(m.live) != 0 {
		t.Fatalf("cancelled deployment leaked: %+v", result)
	}
}
func TestInvalidPlan(t *testing.T) {
	m := newTest(t)
	for _, id := range []string{"../x", "A", "lpt1", "a.exe", "nul", "constructor", strings.Repeat("a", 50)} {
		reject(t, m, change("install", id), "invalid instance")
	}
	reject(t, m, apply(worker("a", "one"), worker("a", "one")), "duplicate")
	reject(t, m, apply(worker("a", "one", "missing")), "missing")
	if _, e := DecodePlan([]byte(`{"apiVersion":"rcu/v1","modules":[],"command":"unexpected"}`)); e == nil {
		t.Fatal("unexpected field accepted")
	}
	if _, e := DecodeRequest([]byte(`{} {}`)); e == nil {
		t.Fatal("extra document accepted")
	}
	reject(t, m, apply(Spec{Module: "rcproxy", Enabled: true, Settings: map[string]string{"port": "9443"}}), "distinct")
	reject(t, m, apply(Spec{ID: "x", Module: "rcproxy", Enabled: true}, Spec{ID: "y", Module: "rcproxy", Enabled: true}), "conflict")
	if runtime.GOOS == "windows" && runtime.GOARCH == "amd64" {
		reject(t, m, apply(Spec{Module: "rcremote", Enabled: true}), "installer")
	}
}

func freePort(t *testing.T) string {
	s, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	return strconv.Itoa(s.Addr().(*net.TCPAddr).Port)
}

// Opt-in integration with operator-supplied, hash-checked release packages.
// All workspaces are disposable and all console endpoints are loopback only.
func TestReleasedPackages(t *testing.T) {
	dir := os.Getenv("RCU_TEST_PACKAGES")
	if dir == "" {
		t.Skip("set RCU_TEST_PACKAGES to a verified offline package directory")
	}
	m, e := New(filepath.Join(t.TempDir(), "home"), dir, true)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	found := 0
	for _, r := range m.catalog.list() {
		if e := r.Asset.check(filepath.Join(dir, r.Asset.File)); os.IsNotExist(e) {
			continue
		} else if e != nil {
			t.Fatal(e)
		}
		found++
		t.Run(r.ID, func(t *testing.T) {
			must(t, m, change("install", r.ID))
			must(t, m, change("verify", r.ID))
			switch r.ID {
			case "rcproxy":
				port, node := freePort(t), freePort(t)
				must(t, m, Request{Action: "configure", ID: r.ID, Settings: map[string]string{"port": port, "nodePort": node}})
				must(t, m, change("start", r.ID))
				pid := m.live[r.ID].proc.Pid
				key := filepath.Join(dataPath(m.home, r.ID), "local", "admin.key")
				before, _ := fileDigest(key)
				bound, err := net.Listen("tcp4", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer bound.Close()
				reject(t, m, Request{Action: "configure", ID: r.ID, Settings: map[string]string{"port": fmt.Sprint(bound.Addr().(*net.TCPAddr).Port)}}, "unavailable")
				if m.live[r.ID].proc.Pid != pid {
					t.Fatal("preflight disturbed the old process")
				}
				must(t, m, Request{Action: "configure", ID: r.ID, Settings: map[string]string{"port": freePort(t)}})
				must(t, m, change("rollback", ""))
				after, _ := fileDigest(key)
				if before == "" || before != after || m.state.Installed[r.ID].Settings["port"] != port {
					t.Fatal("identity or port changed")
				}
			case "rcfrp":
				// An empty agent cannot publish any tunnel. Skip if a real agent owns its port.
				if e := checkPorts(m.state.Installed[r.ID].command()); e != nil {
					t.Skip("client port in use")
				}
				must(t, m, change("start", r.ID))
			case "rcremote-hub":
				must(t, m, Request{Action: "configure", ID: r.ID, Settings: map[string]string{"clientId": "TESTCLIENTID", "owner": "42", "port": freePort(t)}})
				must(t, m, change("start", r.ID))
			default:
				return
			}
			if !m.state.Installed[r.ID].command().probe(context.Background()) {
				t.Fatal("loopback readiness failed")
			}
			must(t, m, change("stop", r.ID))
			if r.ID == "rcproxy" {
				node := m.state.Installed[r.ID].Settings["nodePort"]
				wrong := "7777"
				if node == wrong {
					wrong = "7778"
				}
				reject(t, m, Request{Action: "configure", ID: r.ID, Settings: map[string]string{"nodePort": wrong}}, "set at initialization")
				must(t, m, change("remove", r.ID))
				if m.Status().ProxyPorts[r.ID] != node {
					t.Fatal("saved port missing from UI")
				}
				reject(t, m, Request{Action: "install", ID: r.ID, Settings: map[string]string{"nodePort": wrong}}, "set at initialization")
				must(t, m, change("install", r.ID))
				if m.state.Installed[r.ID].Settings["nodePort"] != node {
					t.Fatal("lost saved port")
				}
			}
		})
	}
	if found == 0 {
		t.Fatal("no matching packages")
	}
}
