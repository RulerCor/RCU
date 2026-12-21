package rcu

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnsafeArchives(t *testing.T) {
	for _, name := range []string{"../outside", "sub/../../outside", "/outside", "C:/outside", "a\\b", "sub/nul.txt", "con", "name.", "a//b", "sub/./b", "link", "duplicate"} {
		t.Run(name, func(t *testing.T) {
			f, e := os.CreateTemp(t.TempDir(), "test-*.zip")
			if e != nil {
				t.Fatal(e)
			}
			z := zip.NewWriter(f)
			add := func(n string, mode os.FileMode) {
				h := &zip.FileHeader{Name: n}
				h.SetMode(mode)
				w, e := z.CreateHeader(h)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = io.WriteString(w, "test"); e != nil {
					t.Fatal(e)
				}
			}
			add("main", 0600)
			switch name {
			case "link":
				add(name, os.ModeSymlink|0777)
			case "duplicate":
				add("MAIN", 0600)
			default:
				add(name, 0600)
			}
			if e = z.Close(); e != nil {
				t.Fatal(e)
			}
			f.Close()
			dir := t.TempDir()
			if err := unpack(f.Name(), dir, Asset{File: "app.zip", Entry: "main"}); err == nil {
				t.Fatal("accepted invalid zip")
			}
		})
	}
	for _, flag := range []byte{tar.TypeSymlink, tar.TypeLink, tar.TypeFifo, tar.TypeReg} {
		f, e := os.CreateTemp(t.TempDir(), "test-*.tar.gz")
		if e != nil {
			t.Fatal(e)
		}
		g := gzip.NewWriter(f)
		w := tar.NewWriter(g)
		h := &tar.Header{Typeflag: flag, Name: "main", Mode: 0700}
		if flag == tar.TypeReg {
			h.Size = 1 << 31
		}
		if e = w.WriteHeader(h); e != nil {
			t.Fatal(e)
		}
		w.Close()
		g.Close()
		f.Close()
		if e := unpack(f.Name(), t.TempDir(), Asset{File: "app.tar.gz", Entry: "main"}); e == nil {
			t.Fatal("invalid tar entry accepted")
		}
	}
}
func TestPartialDownloads(t *testing.T) {
	for _, mode := range []string{"resume", "restart", "short", "oversized", "wrong-range", "wrong-status"} {
		t.Run(mode, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Range") != "bytes=3-" {
					t.Error("expected partial request")
				}
				switch mode {
				case "resume":
					w.Header().Set("Content-Range", "bytes 3-5/6")
					w.WriteHeader(206)
					io.WriteString(w, "def")
				case "restart":
					io.WriteString(w, "abcdef")
				case "short":
					io.WriteString(w, "abc")
				case "oversized":
					io.WriteString(w, "abcdefg")
				case "wrong-range":
					w.Header().Set("Content-Range", "bytes 0-2/6")
					w.WriteHeader(206)
					io.WriteString(w, "xxx")
				case "wrong-status":
					w.WriteHeader(503)
				}
			}))
			defer s.Close()
			file := filepath.Join(t.TempDir(), "partial")
			if err := os.WriteFile(file, []byte("abc"), 0600); err != nil {
				t.Fatal(err)
			}
			e := (Packages{}).download(t.Context(), Release{Asset: Asset{Size: 6}}, s.URL, file)
			if mode == "resume" || mode == "restart" {
				b, err := os.ReadFile(file)
				if e != nil || err != nil || string(b) != "abcdef" {
					t.Fatalf("expected complete download, got %q: %v / %v", b, err, e)
				}
			} else if e == nil {
				t.Fatal("bad response accepted")
			}
		})
	}
	for _, addr := range []string{"https://example.org", "http://github.com", "https://github.com:8080", "https://github.com@example.org", "https://evil.github.com"} {
		u, _ := url.Parse(addr)
		if githubRedirect(&http.Request{URL: u}, nil) == nil {
			t.Fatal("unsafe redirect", addr)
		}
	}
}
func TestBundle(t *testing.T) {
	home, source, doc := fixture(t)
	p := Packages{Home: home, Local: source, Offline: true}
	root := t.TempDir()
	out := filepath.Join(root, "bundle")
	if _, e := p.Bundle(t.Context(), out, Platform, []string{"unknown"}); e == nil {
		t.Fatal("unknown role")
	}
	if _, e := p.Bundle(t.Context(), out, Platform, []string{"worker", "worker"}); e == nil {
		t.Fatal("duplicate role")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := p.Bundle(ctx, out, Platform, []string{"worker"}); e == nil {
		t.Fatal("expected cancellation")
	}
	if items, _ := os.ReadDir(root); len(items) > 0 {
		t.Fatal("failed bundle left partial files")
	}
	plan, e := p.Bundle(t.Context(), out, Platform, []string{"worker"})
	if e != nil || len(plan.Modules) != 1 || plan.Modules[0].Enabled || plan.Modules[0].Version != doc.Version {
		t.Fatal("invalid plan", e, plan)
	}
	if _, e := p.Bundle(t.Context(), out, Platform, []string{"worker"}); e == nil {
		t.Fatal("existing directory overwritten")
	}
	b, e := os.ReadFile(filepath.Join(out, "SHA256SUMS"))
	if e != nil {
		t.Fatal(e)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 3 {
		t.Fatal("unexpected files", lines)
	}
	for _, line := range lines {
		digest, rel, ok := strings.Cut(line, "  ")
		actual, err := fileDigest(filepath.Join(out, rel))
		if err != nil || !ok || actual != digest {
			t.Fatal("bad checksum", rel)
		}
	}
	dst := filepath.Join(t.TempDir(), "empty")
	if e := InitHome(dst); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(filepath.Join(out, "catalog", "testworker.json"))
	if e != nil {
		t.Fatal(e)
	}
	if e = Register(dst, raw); e != nil {
		t.Fatal(e)
	}
	m, e := New(dst, filepath.Join(out, "packages"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	must(t, m, Request{Action: "apply", Plan: &plan})
	must(t, m, change("verify", "worker"))
	m.packages.Local = ""
	must(t, m, change("remove", "worker"))
	must(t, m, change("rollback", ""))
	must(t, m, change("verify", "worker"))
}

func TestCatalogIdentity(t *testing.T) {
	home, src, d := fixture(t)
	raw, _ := json.Marshal(d)
	if err := Register(home, raw); err != nil {
		t.Fatal(err)
	}
	d.Roles[0].Args = []string{"changed"}
	changed, _ := json.Marshal(d)
	if err := Register(home, changed); err == nil {
		t.Fatal("same version changed")
	}
	official, e := Descriptor(home, "rcproxy")
	if e != nil {
		t.Fatal(e)
	}
	official.Version = "v2.0.0"
	official.Roles[0].Driver = "process"
	changed, _ = json.Marshal(official)
	if err := Register(home, changed); err == nil {
		t.Fatal("native driver changed")
	}
	if err := Unregister(home, "RCFRP"); err == nil {
		t.Fatal("removed built-in product")
	}
	m, e := New(home, src, true)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	must(t, m, change("install", "worker"))
	if e = Unregister(home, d.Product); e != nil {
		t.Fatal(e)
	}
	must(t, m, change("reload", ""))
	if _, err := m.catalog.find("worker"); err == nil {
		t.Fatal("still listed")
	}
	seen := false
	for _, r := range m.Status().Catalog {
		if r.ID == "worker" && r.Unlisted {
			seen = true
		}
	}
	if !seen {
		t.Fatal("installed instance vanished")
	}
	reject(t, m, Request{Action: "install", Module: "worker", ID: "another"}, "unknown module")
	must(t, m, change("verify", "worker"))
	d.Repo = "example/changed"
	changed, _ = json.Marshal(d)
	if err := Register(home, changed); err == nil {
		t.Fatal("reused pinned module identity")
	}
	if e = Register(home, raw); e != nil {
		t.Fatal(e)
	}
	must(t, m, change("reload", ""))
	if _, err := m.catalog.find("worker"); err != nil {
		t.Fatal("hot reload failed")
	}
}
func TestDiscoverRelease(t *testing.T) {
	_, _, d := fixture(t)
	a := d.Roles[0].Packages[Platform]
	a.File = "worker-v1.0.0.zip"
	a.Entry = "worker-v1.0.0/main"
	d.Roles[0].Packages[Platform] = a
	var g gitRelease
	if err := json.Unmarshal([]byte(`{"tag_name":"v1.10.0","assets":[{"name":"worker-v1.10.0.zip","size":200,"digest":"sha256:`+strings.Repeat("f", 64)+`"}]}`), &g); err != nil {
		t.Fatal(err)
	}
	n, e := upgradeCatalog(d, g)
	if e != nil || n.Version != "v1.10.0" || n.Roles[0].Packages[Platform].Entry != "worker-v1.10.0/main" || d.Roles[0].Packages[Platform].File != a.File {
		t.Fatal("invalid discovery", e)
	}
	g.Prerelease = true
	if _, e = upgradeCatalog(d, g); e == nil {
		t.Fatal("prerelease")
	}
	g.Prerelease = false
	g.Assets[0].Digest = ""
	if _, e = upgradeCatalog(d, g); e == nil {
		t.Fatal("missing digest")
	}
	g.Tag = "v1.0.0"
	if old, e := upgradeCatalog(n, g); e != nil || old.Version != n.Version {
		t.Fatal("downgrade")
	}
}
