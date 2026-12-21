package rcu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type endpoint struct{ network, addr string }
type launch struct {
	args, check               []string
	health, contains, console string
	ports                     []endpoint
}

func (i Installation) required() []string {
	if i.Settings["mode"] == "native" {
		switch i.Module {
		case "rcproxy":
			return []string{"data/hub.json", "data/admin.key", "data/organization.db"}
		case "rcremote-hub":
			return []string{"hub.json"}
		}
	}
	return i.Release.Files
}

func (i Installation) command() launch {
	s := i.Settings
	port := s["port"]
	addr := "127.0.0.1:" + port
	base := "http://" + addr
	var c launch
	switch i.Release.Driver {
	case "rcfrp":
		c.args = []string{"-background"}
		c.health = "http://127.0.0.1:17890/status"
		c.contains = `"product":"RCFRP"`
		c.ports = []endpoint{{"tcp", "127.0.0.1:17890"}}
	case "rcfrp-org":
		c.check = []string{"organization", "verify", "-c", "node.json"}
		c.args = []string{"organization", "serve", "-c", "node.json"}
	case "rcfrp-relay":
		c.check = []string{"verify", "-c", "frps.toml"}
		c.args = []string{"-c", "frps.toml"}
	case "rcproxy":
		dir := "data"
		if s["mode"] == "local" {
			dir = "local"
			c.health = base + "/healthz"
			c.contains = `"status":"ok"`
			c.console = base + "/"
			c.ports = []endpoint{{"tcp", addr}, {"tcp", "127.0.0.1:" + s["nodePort"]}}
		}
		c.check = []string{"check", "--dir", dir}
		c.args = []string{"serve", "--dir", dir}
	case "rcproxy-node":
		c.check = []string{"check", "--config", "node.json"}
		c.args = []string{"node", "--config", "node.json", "--dir", "identity"}
	case "rcremote-hub":
		cfg := "hub.json"
		if s["mode"] == "local" {
			cfg = "rcremote-local.json"
			c.console = base + "/api/v1/admin/console"
			c.health = base + "/api/v1/health"
			c.contains = "ok"
			c.ports = []endpoint{{"tcp", addr}}
		}
		c.args = []string{"--config", cfg}
		c.check = []string{"--config", cfg, "--check"}
	case "rcremote-relay":
		c.args = []string{"--port", port, "--max-rooms", s["rooms"], "--public-address", s["host"] + ":" + port, "--key-file", "relay.key", "--quiet-invite"}
		if s["managed"] == "managed" {
			c.args = append(c.args, "--managed")
		}
		c.ports = []endpoint{{"udp", "0.0.0.0:" + port}}
	case "rcremote":
		if !i.Release.Asset.Setup {
			c.check = []string{"--version"}
		}
	case "process":
		for _, arg := range i.Release.Args {
			c.args = append(c.args, paramRE.ReplaceAllStringFunc(arg, func(match string) string { return s[match[1:len(match)-1]] }))
		}
	}
	return c
}
func checkPorts(c launch) error {
	for _, p := range c.ports {
		var socket io.Closer
		var err error
		if p.network == "udp" {
			socket, err = net.ListenPacket("udp4", p.addr)
		} else {
			socket, err = net.Listen("tcp4", p.addr)
		}
		if err != nil {
			return fmt.Errorf("port unavailable: %s %s", p.network, p.addr)
		}
		socket.Close()
	}
	return nil
}

var probeClient = &http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{DisableKeepAlives: true}}

func (l launch) probe(ctx context.Context) bool {
	if l.health == "" {
		return true
	}
	q, err := http.NewRequestWithContext(ctx, "GET", l.health, nil)
	if err != nil {
		return false
	}
	resp, err := probeClient.Do(q)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return false
	}
	if l.contains == "ok" {
		return strings.TrimSpace(string(raw)) == "ok"
	}
	var reply struct{ Status, Product string }
	if json.Unmarshal(raw, &reply) != nil {
		return false
	}
	if l.contains == `"product":"RCFRP"` {
		return reply.Product == "RCFRP"
	}
	return reply.Status == "ok"
}

func prepareWorkspace(ctx context.Context, home string, i Installation) error {
	dir := i.data(home)
	for _, f := range i.required() {
		if err := safeFile(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			return fmt.Errorf("required file missing or not regular: %s", filepath.Join(dir, f))
		}
	}
	s := i.Settings
	switch i.Release.Driver {
	case "rcfrp":
		// The portable agent otherwise defaults to replacing its own executable.
		file := filepath.Join(dir, "rcfrp-update.json")
		raw, err := readSmall(file)
		if os.IsNotExist(err) {
			return atomicFile(file, []byte(`{"Mode":"fixed","Channel":"stable"}`))
		}
		var policy struct{ Mode string }
		if err != nil || json.Unmarshal(raw, &policy) != nil || policy.Mode != "fixed" {
			return errors.New("set RCFRP update mode to fixed in this workspace before starting")
		}
	case "rcproxy":
		if s["mode"] == "local" {
			return prepareProxy(ctx, home, i)
		}
	case "rcremote-hub":
		if s["mode"] != "local" {
			break
		}
		for _, sub := range []string{"keys", "state"} {
			if err := privateDir(filepath.Join(dir, sub)); err != nil {
				return err
			}
		}
		for _, key := range []string{"admin.key", "join.key"} {
			if err := ensureSecret(filepath.Join(dir, "keys", key)); err != nil {
				return err
			}
		}
		user, _ := strconv.ParseInt(s["owner"], 10, 64)
		limit, _ := strconv.Atoi(s["mbps"])
		return SaveJSON(filepath.Join(dir, "rcremote-local.json"), map[string]any{
			"listen": "127.0.0.1:" + s["port"], "github_client_id": s["clientId"], "github_users": []int64{user}, "admin_github_users": []int64{user},
			"database": "state/hub.sqlite3", "admin_key_file": "keys/admin.key", "join_key_file": "keys/join.key",
			"max_session_mbps": limit, "relays": []any{},
		})
	case "rcremote":
		if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return errors.New("RCRemote requires an interactive graphical desktop")
		}
	}
	return nil
}

// Only RCU's loopback instance is edited here. Operator-managed installations
// use a separate directory and are passed verbatim to the product's checker.
func prepareProxy(ctx context.Context, home string, i Installation) error {
	dir := filepath.Join(i.data(home), "local")
	addr := "127.0.0.1:" + i.Settings["port"]
	origin := "http://" + addr
	if _, e := os.Lstat(dir); os.IsNotExist(e) {
		return runTool(ctx, home, i, "init", "--dir", "local", "--listen", addr, "--url", origin, "--node", "127.0.0.1:"+i.Settings["nodePort"])
	}
	if err := privateDir(dir); err != nil {
		return err
	}
	hub := filepath.Join(dir, "hub.json")
	node := filepath.Join(dir, "local-node.json")
	a, e := readSmall(hub)
	if e != nil {
		return e
	}
	b, e := readSmall(node)
	if e != nil {
		return e
	}
	var h, n map[string]json.RawMessage
	var local struct {
		Endpoint struct {
			TCP  int
			Host string
		}
		Bind string
	}
	if json.Unmarshal(a, &h) != nil || h == nil || json.Unmarshal(b, &n) != nil || json.Unmarshal(b, &local) != nil || local.Endpoint.Host != "127.0.0.1" || local.Bind != "127.0.0.1" {
		return errors.New("invalid RCPROXY local configuration, use native mode for custom deployments")
	}
	if strconv.Itoa(local.Endpoint.TCP) != i.Settings["nodePort"] {
		return fmt.Errorf("built-in node uses port %d, choose a new instance for another node port", local.Endpoint.TCP)
	}
	o, _ := json.Marshal(origin)
	l, _ := json.Marshal(addr)
	if string(h["url"]) == string(o) && string(h["listen"]) == string(l) && string(n["hub"]) == string(o) {
		return nil
	}
	h["listen"] = l
	h["url"] = o
	n["hub"] = o
	if e = SaveJSON(node, n); e != nil {
		return e
	}
	if e = SaveJSON(hub, h); e != nil {
		return errors.Join(e, atomicFile(node, b))
	}
	return nil
}
