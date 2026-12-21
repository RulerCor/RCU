package rcu

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func normalize(s Spec, r Release) (Spec, error) {
	if !ValidID(s.ID) || s.Module != r.ID {
		return s, errors.New("invalid instance ID or module")
	}
	if s.Version != "" && s.Version != r.Version {
		return s, fmt.Errorf("requested %s, available %s", s.Version, r.Version)
	}
	s.Version = r.Version
	if s.Restart == "" {
		s.Restart = "on-failure"
	}
	if s.Restart != "on-failure" && s.Restart != "never" {
		return s, errors.New("restart must be on-failure or never")
	}
	if r.Asset.Setup && s.Enabled {
		return s, errors.New("use setup on the local host to launch the official Windows installer")
	}
	values := map[string]string{}
	for _, f := range r.Fields {
		v, ok := s.Settings[f.Key]
		if !ok {
			v = f.Default
		}
		required := s.Enabled && !(s.Settings["mode"] == "native" && r.Driver == "rcremote-hub")
		if err := f.validate(v, required); err != nil {
			return s, errID(f.Key, err)
		}
		values[f.Key] = v
	}
	for k := range s.Settings {
		if _, ok := values[k]; !ok {
			return s, fmt.Errorf("unknown setting %q", k)
		}
	}
	s.Settings = values
	if s.Module == "rcproxy" && values["mode"] == "local" && values["port"] == values["nodePort"] {
		return s, errors.New("console and node must use distinct ports")
	}
	if len(s.Requires) > maxInstances {
		return s, errors.New("too many dependencies")
	}
	s.Requires = slices.Clone(s.Requires)
	slices.Sort(s.Requires)
	for k, d := range s.Requires {
		if !ValidID(d) || k > 0 && d == s.Requires[k-1] {
			return s, errors.New("invalid or duplicate dependency")
		}
	}
	return s, nil
}

func order(m installations) ([]string, error) {
	if len(m) > maxInstances {
		return nil, fmt.Errorf("at most %d instances", maxInstances)
	}
	ranks := map[string]int{}
	var out []string
	var visit func(string) error
	visit = func(id string) error {
		switch ranks[id] {
		case 1:
			return fmt.Errorf("dependency cycle at %s", id)
		case 2:
			return nil
		}
		ranks[id] = 1
		i := m[id]
		for _, dep := range i.Requires {
			a, ok := m[dep]
			if !ok {
				return fmt.Errorf("%s requires %s, which is missing", id, dep)
			}
			if i.Enabled && !a.Enabled {
				return fmt.Errorf("%s requires %s to be enabled", id, dep)
			}
			if e := visit(dep); e != nil {
				return e
			}
		}
		ranks[id] = 2
		out = append(out, id)
		return nil
	}
	ports := map[string]string{}
	for _, id := range sortedKeys(m) {
		if e := visit(id); e != nil {
			return nil, e
		}
		if !m[id].Enabled {
			continue
		}
		for _, p := range m[id].command().ports {
			_, port, _ := net.SplitHostPort(p.addr)
			k := p.network + ":" + port
			if other := ports[k]; other != "" {
				return nil, fmt.Errorf("port conflict: %s and %s both use %s", other, id, k)
			}
			ports[k] = id
		}
	}
	return out, nil
}

func sameRuntime(a, b Installation) bool {
	return a.Module == b.Module && a.Version == b.Version && a.Release.Asset.SHA == b.Release.Asset.SHA && maps.Equal(a.Settings, b.Settings) && slices.Equal(a.Requires, b.Requires)
}
func diff(old, next installations) []Change {
	var out []Change
	ids := maps.Clone(old)
	maps.Copy(ids, next)
	for _, id := range sortedKeys(ids) {
		a, x := old[id]
		b, y := next[id]
		version := b.Version
		var action string
		switch {
		case !y:
			action = "remove"
			version = a.Version
		case !x:
			action = "install"
			if b.Enabled {
				action = "deploy"
			}
		case a.Version != b.Version || a.Release.Asset.SHA != b.Release.Asset.SHA:
			action = "upgrade"
		case !sameRuntime(a, b) || a.Restart != b.Restart:
			action = "configure"
		case !a.Enabled && b.Enabled:
			action = "start"
		case a.Enabled && !b.Enabled:
			action = "stop"
		default:
			continue
		}
		out = append(out, Change{id, action, version})
	}
	return out
}
func (m *Manager) desired(q Request) (installations, []Change, error) {
	old := m.state.Installed
	next := maps.Clone(old)
	var specs []Spec
	force := ""
	switch q.Action {
	case "apply", "plan":
		if q.Plan == nil || q.Plan.API != Protocol || q.Plan.Hosts != nil || len(q.Plan.Modules) == 0 || len(q.Plan.Modules) > maxInstances {
			return nil, nil, errors.New("expected a non-empty rcu/v1 deployment plan")
		}
		specs = q.Plan.Modules
	case "rollback":
		if m.state.Previous == nil {
			return nil, nil, errors.New("no previous deployment")
		}
		next = maps.Clone(m.state.Previous)
	default:
		if !ValidID(q.ID) {
			return nil, nil, errors.New("invalid instance ID, use 1–40 lowercase letters, digits or hyphens, starting with a letter")
		}
		cur, exists := old[q.ID]
		if q.Action == "install" {
			if exists {
				return nil, nil, fmt.Errorf("%s is already installed", q.ID)
			}
			if q.Module == "" {
				q.Module = q.ID
			}
			cur.Spec = Spec{ID: q.ID, Module: q.Module}
		} else if !exists {
			return nil, nil, fmt.Errorf("%s is not installed", q.ID)
		}
		s := cur.Spec
		switch q.Action {
		case "remove":
			delete(next, q.ID)
		case "install", "configure":
			s.Settings = maps.Clone(s.Settings)
			if s.Settings == nil {
				s.Settings = map[string]string{}
			}
			maps.Copy(s.Settings, q.Settings)
			if q.Requires != nil {
				s.Requires = *q.Requires
			}
			if q.Restart != "" {
				s.Restart = q.Restart
			}
		case "stop":
			s.Enabled = false
		case "start":
			s.Enabled = true
			if cur.Enabled && !m.live[q.ID].alive() {
				force = q.ID
			}
		case "restart":
			s.Enabled = true
			force = q.ID
		case "repair":
			force = q.ID
		case "upgrade":
			s.Version = ""
		default:
			return nil, nil, errors.New("unknown action")
		}
		if q.Action != "remove" {
			specs = []Spec{s}
		}
	}
	seen := map[string]bool{}
	for _, s := range specs {
		if s.ID == "" {
			s.ID = s.Module
		}
		if seen[s.ID] {
			return nil, nil, fmt.Errorf("duplicate instance %s", s.ID)
		}
		seen[s.ID] = true
		cur, exists := old[s.ID]
		if exists && s.Module != cur.Module {
			return nil, nil, fmt.Errorf("%s already belongs to %s", s.ID, cur.Module)
		}
		var r Release
		if exists && s.Version == cur.Version {
			r = cur.Release
		} else {
			var err error
			r, err = m.catalog.find(s.Module)
			if err != nil {
				return nil, nil, err
			}
			if exists && compareVersion(r.Version, cur.Version) < 0 {
				return nil, nil, errors.New("refusing downgrade, use rollback")
			}
		}
		if !exists && s.Module == "rcproxy" && s.Settings["mode"] != "native" {
			if _, explicit := s.Settings["nodePort"]; !explicit {
				if port, _ := retainedNodePort(m.home, s.ID); port != "" {
					settings := map[string]string{"nodePort": port}
					maps.Copy(settings, s.Settings)
					s.Settings = settings
				}
			}
		}
		normalized, err := normalize(s, r)
		if err != nil {
			return nil, nil, errID(s.ID, err)
		}
		item := Installation{Spec: normalized, Release: r}
		if exists && cur.Release.Asset.SHA == r.Asset.SHA {
			item.Tree = cur.Tree
		}
		next[s.ID] = item
	}
	if _, err := order(next); err != nil {
		return nil, nil, err
	}
	changes := diff(old, next)
	owned := map[endpoint]bool{}
	for id, i := range old {
		if m.live[id].alive() {
			for _, port := range i.command().ports {
				owned[port] = true
			}
		}
	}
	if force != "" && !slices.ContainsFunc(changes, func(c Change) bool { return c.ID == force }) {
		changes = append(changes, Change{force, q.Action, next[force].Version})
	}
	for _, c := range changes {
		i, ok := next[c.ID]
		if !ok {
			continue
		}
		if q.Action == "stop" {
			continue
		}
		dir := i.data(m.home)
		marker, e := readSmall(filepath.Join(dir, ".rcu-module"))
		if e == nil && strings.TrimSpace(string(marker)) != i.Module {
			return nil, nil, fmt.Errorf("%s retains data for another module, choose a new instance ID", c.ID)
		}
		if e != nil && !os.IsNotExist(e) {
			return nil, nil, e
		}
		if i.Module == "rcproxy" && i.Settings["mode"] == "local" {
			port, err := retainedNodePort(m.home, i.ID)
			if err != nil {
				return nil, nil, errID(i.ID, err)
			}
			if port != "" && port != i.Settings["nodePort"] {
				return nil, nil, fmt.Errorf("%s: the built-in node port is set at initialization (%s), use that port or a new instance", i.ID, port)
			}
		}
		if i.Enabled {
			for _, port := range i.command().ports {
				if !owned[port] {
					if err := checkPorts(launch{ports: []endpoint{port}}); err != nil {
						return nil, nil, errID(i.ID, err)
					}
				}
			}
			for _, f := range i.required() {
				if err := safeFile(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
					return nil, nil, fmt.Errorf("%s: install disabled first and provide %s", i.ID, filepath.Join(dir, f))
				}
			}
		}
	}
	return next, changes, nil
}

func retainedNodePort(home, id string) (string, error) {
	if !ValidID(id) {
		return "", errors.New("invalid instance ID")
	}
	dir := dataPath(home, id)
	info, e := os.Lstat(dir)
	if os.IsNotExist(e) {
		return "", nil
	}
	if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("expected a real data directory")
	}
	marker, e := readSmall(filepath.Join(dir, ".rcu-module"))
	if os.IsNotExist(e) || e == nil && strings.TrimSpace(string(marker)) != "rcproxy" {
		return "", nil
	}
	if e != nil {
		return "", e
	}
	b, e := readSmall(filepath.Join(dir, "local", "local-node.json"))
	if os.IsNotExist(e) {
		return "", nil
	}
	if e != nil {
		return "", e
	}
	var node struct{ Endpoint struct{ TCP int } }
	if json.Unmarshal(b, &node) != nil || node.Endpoint.TCP < 1024 || node.Endpoint.TCP > 65535 {
		return "", errors.New("invalid local-node.json in saved RCPROXY data")
	}
	return fmt.Sprint(node.Endpoint.TCP), nil
}

func (m *Manager) savedProxyPorts() map[string]string {
	if prev := m.view.Load(); prev != nil && prev.Revision == m.state.Revision {
		return prev.ProxyPorts
	}
	ports := map[string]string{}
	entries, _ := os.ReadDir(filepath.Join(m.home, "data"))
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || m.state.Installed[id].ID != "" {
			continue
		}
		if port, e := retainedNodePort(m.home, id); e == nil && port != "" {
			ports[id] = port
		}
	}
	return ports
}

func validateState(state diskState) error {
	if state.API != Protocol || state.Platform != Platform || state.Installed == nil {
		return errors.New("unsupported or invalid RCU state")
	}
	for _, set := range []installations{state.Installed, state.Previous} {
		for id, i := range set {
			if i.ID != id || !digestRE.MatchString(i.Tree) || i.Release.Asset.validate() != nil || !verRE.MatchString(i.Release.Version) || !repoRE.MatchString(i.Release.Repo) {
				return fmt.Errorf("invalid state for %s", id)
			}
			s, e := normalize(i.Spec, i.Release)
			if e != nil || !maps.Equal(s.Settings, i.Settings) || s.Version != i.Version {
				return fmt.Errorf("invalid state settings for %s", id)
			}
		}
		if _, e := order(set); e != nil {
			return e
		}
	}
	return nil
}
