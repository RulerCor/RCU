package rcu

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

func (m *Manager) commit(ctx context.Context, next installations, changes []Change, action string) error {
	old := m.state.Installed
	defer func() { m.cleanApps(m.state.Installed) }()
	touched, _ := impact(old, next, changes, action)
	return m.deploy(ctx, old, next, touched, changes, action)
}

func impact(old, next installations, changes []Change, action string) (map[string]bool, []string) {
	touched := map[string]bool{}
	for _, c := range changes {
		cur, exists := old[c.ID]
		item, keep := next[c.ID]
		if !keep {
			touched[c.ID] = true
			continue
		}
		if !exists || !sameRuntime(cur, item) || cur.Enabled != item.Enabled || action == "restart" || action == "repair" || action == "start" {
			touched[c.ID] = true
		}
	}
	ids, _ := order(old)
	var deps []string
	for _, id := range ids {
		if touched[id] || !old[id].Enabled {
			continue
		}
		for _, dep := range old[id].Requires {
			if touched[dep] {
				touched[id] = true
				deps = append(deps, id)
				break
			}
		}
	}
	return touched, deps
}

func (m *Manager) deploy(ctx context.Context, old, next installations, touched map[string]bool, changes []Change, action string) error {
	// Staging and validation run before any process is stopped.
	for _, c := range changes {
		i, ok := next[c.ID]
		if !ok {
			continue
		}
		if i.Tree == "" || i.verify(m.home) != nil || action == "repair" {
			if i.Tree != "" && i.verify(m.home) != nil && old[c.ID].Tree == i.Tree && action != "repair" && i.Enabled {
				return errID(i.ID, errors.New("installed files missing or changed, use repair"))
			}
			if action == "repair" && m.live[i.ID].alive() && i.verify(m.home) != nil {
				return errors.New("stop the changed instance before repair")
			}
			// A stop must still work when an executable was moved after launch.
			if !(action == "stop" && !i.Enabled) {
				var e error
				i, e = m.packages.stage(ctx, i)
				if e != nil {
					return errID(c.ID, e)
				}
				next[c.ID] = i
			}
		}
	}
	// Failed downloads must not reserve user-facing instance names.
	for _, c := range changes {
		if i, ok := next[c.ID]; ok && action != "stop" {
			if err := reserveData(m.home, i); err != nil {
				return errID(i.ID, err)
			}
		}
	}
	oldOrder, _ := order(old)
	newOrder, _ := order(next)
	// Dependencies are stopped in reverse order. Unrelated services keep their PID.
	if err := ctx.Err(); err != nil {
		return err
	}
	before := maps.Clone(m.records)
	stopped := map[string]bool{}
	started := map[string]bool{}
	restore := func(cause error) error {
		m.progress.Store(&Progress{Stage: "rollback"})
		var failures []error
		for _, id := range slices.Backward(newOrder) {
			if started[id] {
				if e := m.stop(next[id]); e != nil {
					failures = append(failures, errID(id, e))
				}
			}
		}
		m.records = before
		for _, id := range oldOrder {
			if !stopped[id] || m.ctx.Err() != nil {
				continue
			}
			if e := m.start(m.ctx, old[id]); e != nil {
				failures = append(failures, errID(id, e))
				m.failure(old[id], record{}, e)
			}
		}
		if len(failures) > 0 {
			return fmt.Errorf("%w (rollback incomplete: %v)", cause, errors.Join(failures...))
		}
		return fmt.Errorf("%w (deployment not committed)", cause)
	}
	for _, id := range slices.Backward(oldOrder) {
		if !touched[id] {
			continue
		}
		m.progress.Store(&Progress{ID: id, Stage: "stop"})
		wasAlive := m.live[id].alive()
		if e := m.stop(old[id]); e != nil {
			return restore(errID(id, e))
		}
		stopped[id] = wasAlive
	}
	for _, id := range newOrder {
		if !touched[id] || !next[id].Enabled {
			continue
		}
		if e := ctx.Err(); e != nil {
			return restore(e)
		}
		if e := m.start(ctx, next[id]); e != nil {
			return restore(errID(id, e))
		}
		started[id] = true
	}
	for id := range started {
		if !m.live[id].alive() {
			return restore(fmt.Errorf("%s exited before commit", id))
		}
	}
	if e := ctx.Err(); e != nil {
		return restore(e)
	}
	state := diskState{API: Protocol, Platform: Platform, Revision: m.state.Revision + 1, Installed: next, Previous: old}
	if len(diff(old, next)) == 0 {
		state.Previous = m.state.Previous
	}
	if e := SaveJSON(filepath.Join(m.home, "state.json"), state); e != nil {
		return restore(e)
	}
	m.state = state
	for _, c := range changes {
		m.event(c.ID, c.Action, c.Version)
	}
	return nil
}

// Remove only managed version directories. Never follow links, and never
// delete a data directory, an application installed by Setup, or a shared cache.
func (m *Manager) cleanApps(keep installations) {
	apps := filepath.Join(m.home, "apps")
	root, e := os.OpenRoot(apps)
	if e != nil {
		return
	}
	defer root.Close()
	entries, _ := os.ReadDir(apps)
	for _, d := range entries {
		if !ValidID(d.Name()) || !d.IsDir() {
			continue
		}
		versions, _ := os.ReadDir(filepath.Join(apps, d.Name()))
		for _, v := range versions {
			if !v.IsDir() || !digestRE.MatchString(v.Name()) || keep[d.Name()].Release.Asset.SHA == v.Name() {
				continue
			}
			if e := root.RemoveAll(filepath.Join(d.Name(), v.Name())); e != nil {
				m.event(d.Name(), "cleanup", e.Error())
			}
		}
		if _, ok := keep[d.Name()]; !ok {
			_ = root.Remove(d.Name())
		}
	}
}
