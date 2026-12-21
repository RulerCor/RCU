package rcu

import (
	"archive/zip"
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func copyNative(t *testing.T, from, to string) {
	t.Helper()
	raw, e := os.ReadFile(from)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(to, raw, 0600); e != nil {
		t.Fatal(e)
	}
}
func stageNative(t *testing.T, m *Manager, id string) {
	t.Helper()
	i := m.state.Installed[id]
	dir := i.data(m.home)
	ctx := context.Background()
	switch id {
	case "rcfrp-org":
		if err := runTool(ctx, m.home, i, "organization", "bundle", "--nodes", "127.0.0.1", "--owner", "42", "--client-id", "EXAMPLE1234567890", "--control", freePort(t), "--pool", "23001-23003"); err != nil {
			t.Fatal(err)
		}
		z, e := zip.OpenReader(filepath.Join(dir, "organization.zip"))
		if e != nil {
			t.Fatal(e)
		}
		defer z.Close()
		f, e := z.Open("server-1/node.json")
		if e != nil {
			t.Fatal(e)
		}
		defer f.Close()
		b, e := io.ReadAll(f)
		if e != nil {
			t.Fatal(e)
		}
		if err := os.WriteFile(filepath.Join(dir, "node.json"), b, 0600); err != nil {
			t.Fatal(err)
		}
	case "rcfrp-relay":
		client := m.state.Installed["rcfrp"]
		if client.ID == "" {
			t.Skip("RCFRP client package also required")
		}
		if err := runTool(ctx, m.home, client, "-init", "127.0.0.1", "-control", freePort(t), "-public", "23012"); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"tls.crt", "tls.key", "frps.toml"} {
			copyNative(t, filepath.Join(client.data(m.home), "server-1", name), filepath.Join(dir, name))
		}
		file := filepath.Join(dir, "frps.toml")
		raw, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		prefix := []byte("bindAddr = \"127.0.0.1\"\nproxyBindAddr = \"127.0.0.1\"\n")
		if err := os.WriteFile(file, append(prefix, raw...), 0600); err != nil {
			t.Fatal(err)
		}
	case "rcproxy-node":
		// Reuse a disposable loopback identity only after its originating Hub has stopped.
		h := m.state.Installed["rcproxy"]
		if h.ID == "" || h.Enabled {
			t.Skip("stopped loopback RCPROXY Hub also required")
		}
		copyNative(t, filepath.Join(h.data(m.home), "local", "local-node.json"), filepath.Join(dir, "node.json"))
	}
}

// Validate all architectures without executing any file from another target.
func TestAllPlatforms(t *testing.T) {
	dir := os.Getenv("RCU_TEST_ALL_PACKAGES")
	if dir == "" {
		t.Skip("set RCU_TEST_ALL_PACKAGES for the full release set")
	}
	c, err := Builtins()
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"windows-amd64", "windows-arm64", "linux-amd64", "linux-arm64", "linux-arm", "darwin-amd64", "darwin-arm64"} {
		t.Run(platform, func(t *testing.T) {
			releases := c.listFor(platform)
			if len(releases) == 0 {
				t.Fatal("no available roles")
			}
			for _, r := range releases {
				t.Run(r.ID, func(t *testing.T) {
					src := filepath.Join(dir, r.Asset.File)
					if e := r.Asset.check(src); e != nil {
						t.Fatal(e)
					}
					if e := unpack(src, t.TempDir(), r.Asset); e != nil {
						t.Fatal(e)
					}
				})
			}
		})
	}
}

func TestIsolatedFleet(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("RCU_TEST_NETNS") != "1" {
		t.Skip("requires a Linux network namespace with only loopback")
	}
	interfaces, e := net.Interfaces()
	if e != nil {
		t.Fatal(e)
	}
	for _, intf := range interfaces {
		if intf.Flags&net.FlagLoopback == 0 {
			t.Fatal("use a private loopback-only test namespace")
		}
	}
	dir := os.Getenv("RCU_TEST_PACKAGES")
	if dir == "" {
		t.Fatal("set RCU_TEST_PACKAGES")
	}
	m, e := New(filepath.Join(t.TempDir(), "home"), dir, true)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	// No account, upstream server, external listener or published tunnel is needed.
	specs := []Spec{}
	for _, r := range m.catalog.list() {
		if _, e := os.Stat(filepath.Join(dir, r.Asset.File)); e != nil {
			continue
		}
		if r.ID == "rcremote" && os.Getenv("DISPLAY") == "" {
			continue
		}
		must(t, m, change("install", r.ID))
		item := m.state.Installed[r.ID].Spec
		switch r.ID {
		case "rcfrp-org", "rcfrp-relay":
			stageNative(t, m, r.ID)
		case "rcproxy-node":
			continue
		case "rcremote-relay":
			item.Settings = map[string]string{"host": "127.0.0.1", "port": "27208", "rooms": "7", "managed": "managed"}
		case "rcremote-hub":
			item.Settings = map[string]string{"clientId": "TESTAPP1234567890", "owner": "42", "port": "27209"}
		}
		item.Enabled = true
		specs = append(specs, item)
	}
	if len(specs) == 0 {
		t.Fatal("no matching releases")
	}
	must(t, m, apply(specs...))
	time.Sleep(1500 * time.Millisecond)
	for _, s := range specs {
		if !m.live[s.ID].alive() {
			t.Fatalf("process %s exited", s.ID)
		}
		t.Logf("%s ready", s.ID)
	}
	if i, ok := m.state.Installed["rcremote-relay"]; ok {
		key := filepath.Join(i.data(m.home), "relay.key")
		before, e := fileDigest(key)
		if e != nil {
			t.Fatal(e)
		}
		must(t, m, Request{Action: "configure", ID: i.ID, Settings: map[string]string{"rooms": "9"}})
		after, e := fileDigest(key)
		if e != nil || before != after {
			t.Fatal("relay identity changed")
		}
	}
	for _, s := range specs {
		must(t, m, change("stop", s.ID))
	}
	if item, ok := m.state.Installed["rcproxy-node"]; ok {
		stageNative(t, m, item.ID)
		must(t, m, change("start", item.ID))
		must(t, m, change("stop", item.ID))
		t.Logf("%s ready", item.ID)
	}
}
