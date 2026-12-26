// Package core provides the loopback control API and opt-in SSH forwarding.
package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/RulerCor/RCU/internal/rcu"
)

func Hosts(home string) ([]string, error) {
	data, e := os.ReadFile(filepath.Join(home, "hosts.json"))
	if os.IsNotExist(e) {
		return []string{}, nil
	}
	if e != nil {
		return nil, e
	}
	var names []string
	if e = json.Unmarshal(data, &names); e != nil {
		return nil, e
	}
	for _, n := range names {
		if !rcu.ValidID(n) || n == "local" {
			return nil, errors.New("invalid SSH host alias")
		}
	}
	return names, nil
}

func EditHosts(home, op, name string) error {
	if !rcu.ValidID(name) || name == "local" {
		return errors.New("use an OpenSSH alias with lowercase letters, digits and hyphens")
	}
	aliases, err := Hosts(home)
	if err != nil {
		return err
	}
	switch op {
	case "add":
		if _, err := os.Stat(nodeCredential(home, name)); err == nil {
			return errors.New("name is already used by an enrolled RCU node")
		} else if !os.IsNotExist(err) {
			return err
		}
		if !slices.Contains(aliases, name) {
			aliases = append(aliases, name)
		}
	case "remove":
		aliases = slices.DeleteFunc(aliases, func(x string) bool { return x == name })
	default:
		return errors.New("expected hosts add or hosts remove")
	}
	slices.Sort(aliases)
	return rcu.SaveJSON(filepath.Join(home, "hosts.json"), aliases)
}
func forwardable(q rcu.Request) bool {
	if q.Plan != nil && q.Plan.Hosts != nil {
		return false
	}
	switch q.Action {
	case "status", "install", "start", "stop", "restart", "remove", "configure", "verify", "repair", "upgrade", "rollback", "plan", "apply", "export", "refresh", "cancel":
		return true
	}
	return false
}

// Browser input can name only an operator-registered host. stdin carries a
// bounded RCU request. The command line never includes module settings.
func forward(ctx context.Context, home string, q rcu.Request, aliases []string) (rcu.Result, error) {
	if !slices.Contains(aliases, q.Target) || !forwardable(q) {
		return rcu.Result{}, errors.New("host or remote action not allowed")
	}
	host := q.Target
	q.Target = ""
	raw, e := json.Marshal(q)
	if e != nil {
		return rcu.Result{}, e
	}
	timeout := 32 * time.Minute
	if q.Action == "status" || q.Action == "export" {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := []string{"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ClearAllForwardings=yes", "-o", "ConnectTimeout=8", "-o", "ForwardAgent=no"}
	config := filepath.Join(home, "ssh_config")
	if info, e := os.Lstat(config); e == nil {
		if !info.Mode().IsRegular() {
			return rcu.Result{}, errors.New("expected regular ssh_config")
		}
		args = append(args, "-F", config)
	} else if !os.IsNotExist(e) {
		return rcu.Result{}, e
	}
	cmd := exec.CommandContext(ctx, "ssh", append(args, host, "rcu", "bridge")...)
	cmd.Stdin = bytes.NewReader(raw)
	rcu.Hide(cmd)
	out, e := cmd.StdoutPipe()
	if e != nil {
		return rcu.Result{}, e
	}
	if e = cmd.Start(); e != nil {
		return rcu.Result{}, e
	}
	b, e := io.ReadAll(io.LimitReader(out, 2<<20))
	if e != nil || len(b) >= 2<<20 {
		cancel()
	}
	if err := cmd.Wait(); err != nil {
		return rcu.Result{}, fmt.Errorf("SSH request to %s failed, verify the alias, host key, login and remote rcu binary", host)
	}
	var result rcu.Result
	if e = json.Unmarshal(b, &result); e != nil {
		return result, errors.New("invalid response from remote CORE")
	}
	return result, nil
}
func Bridge(home string, in io.Reader, out io.Writer) error {
	raw, e := io.ReadAll(io.LimitReader(in, (1<<20)+1))
	if e != nil {
		return e
	}
	q, e := rcu.DecodeRequest(raw)
	if e != nil {
		return e
	}
	if q.Target != "" || !forwardable(q) {
		return errors.New("action unavailable through SSH")
	}
	result, e := Call(context.Background(), home, q)
	if e != nil {
		return e
	}
	if result.Status != nil {
		result.Status.Hosts = nil
		result.Status.Nodes = nil
	}
	return json.NewEncoder(out).Encode(result)
}
