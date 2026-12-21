package rcu

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

type record struct {
	state, problem   string
	restarts, misses int
	retry            time.Time
}

// State transitions are serialized. Readers use an immutable snapshot and
// download progress so a large package cannot block the console or status CLI.
type Manager struct {
	home        string
	lock        *os.File
	op          sync.Mutex
	ctx         context.Context
	cancel      context.CancelFunc
	background  sync.WaitGroup
	packages    Packages
	catalog     catalog
	state       diskState
	live        map[string]*child
	records     map[string]record
	events      []Event
	view        atomic.Pointer[Snapshot]
	progress    atomic.Pointer[Progress]
	interruptMu sync.Mutex
	interrupt   context.CancelFunc
}

func New(home, local string, offline bool) (*Manager, error) {
	if err := InitHome(home); err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(home, "rcu.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if e := lockFile(lock); e != nil {
		lock.Close()
		return nil, errors.New("another RCU CORE owns this home")
	}
	ok := false
	defer func() {
		if !ok {
			lock.Close()
		}
	}()
	cat, err := loadCatalog(home)
	if err != nil {
		return nil, err
	}
	state := diskState{API: Protocol, Platform: Platform, Installed: installations{}}
	raw, err := readSmall(filepath.Join(home, "state.json"))
	if err == nil {
		state = diskState{}
		if e := decode(raw, &state); e != nil {
			return nil, e
		}
		if e := validateState(state); e != nil {
			return nil, e
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if err := compatible(cat, state); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{home: home, lock: lock, catalog: cat, state: state, live: map[string]*child{}, records: map[string]record{}, ctx: ctx, cancel: cancel}
	m.packages = Packages{home, local, offline, func(p Progress) { m.progress.Store(&p) }}
	if b, e := readSmall(filepath.Join(home, "events.json")); e == nil {
		_ = decode(b, &m.events)
	}
	m.event("", "online", "")
	m.publish()
	ok = true
	return m, nil
}
func compatible(cat catalog, state diskState) error {
	for _, items := range []installations{state.Installed, state.Previous} {
		for _, i := range items {
			if r, err := cat.find(i.Module); err == nil && (r.Product != i.Release.Product || r.Repo != i.Release.Repo || r.Driver != i.Release.Driver) {
				return fmt.Errorf("catalog conflicts with pinned module %s", i.Module)
			}
		}
	}
	return nil
}
func (m *Manager) Run() {
	m.op.Lock()
	m.background.Add(1)
	go func() {
		defer m.background.Done()
		m.restore()
		m.progress.Store(nil)
		m.publish()
		m.op.Unlock()
		timer := time.NewTicker(2 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-m.ctx.Done():
				return
			case <-timer.C:
				if m.op.TryLock() {
					m.monitor()
					m.publish()
					m.op.Unlock()
				}
			}
		}
	}()
}

func (m *Manager) Close() {
	m.cancel()
	m.background.Wait()
	m.op.Lock()
	defer m.op.Unlock()
	ids, _ := order(m.state.Installed)
	for _, id := range slices.Backward(ids) {
		_ = m.stop(m.state.Installed[id])
	}
	m.event("", "offline", "")
	_ = os.Remove(filepath.Join(m.home, "connection.json"))
	m.lock.Close()
}
func (m *Manager) event(id, action, msg string) {
	if len(msg) > 500 {
		msg = string([]rune(msg)[:min(300, len([]rune(msg)))])
	}
	m.events = append([]Event{{time.Now().UTC(), id, action, msg}}, m.events...)
	if len(m.events) > 100 {
		m.events = m.events[:100]
	}
	_ = SaveJSON(filepath.Join(m.home, "events.json"), m.events)
}

func (m *Manager) publish() {
	v := &Snapshot{Version: Version, Platform: Platform, Home: m.home, Offline: m.packages.Offline, Revision: m.state.Revision, Catalog: m.catalog.list(), Events: slices.Clone(m.events), Instances: []Instance{}}
	_, v.DesktopVersion = machineDesktop()
	v.ProxyPorts = m.savedProxyPorts()
	// A removed local descriptor must not make its installed instances disappear.
	known := map[string]bool{}
	for _, r := range v.Catalog {
		known[r.ID] = true
	}
	if m.state.Previous != nil {
		v.Rollback = diff(m.state.Installed, m.state.Previous)
	}
	for _, id := range sortedKeys(m.state.Installed) {
		i := m.state.Installed[id]
		if !known[i.Module] {
			pinned := i.Release
			pinned.Unlisted = true
			v.Catalog = append(v.Catalog, pinned)
			known[i.Module] = true
		}
		r := m.records[id]
		entry := Instance{Spec: i.Spec, Data: i.data(m.home), State: r.state, Restarts: r.restarts, Problem: r.problem, Setup: i.Release.Asset.Setup, Files: i.required()}
		if i.Module == "rcproxy" {
			_, e := os.Stat(filepath.Join(entry.Data, "local", "local-node.json"))
			entry.NodePortLocked = e == nil
		}
		if entry.State == "" {
			entry.State = "stopped"
			if i.Enabled {
				entry.State = "starting"
			} else if entry.Setup {
				entry.State = "ready"
			}
		}
		if a, err := m.catalog.find(i.Module); err == nil && compareVersion(a.Version, i.Version) > 0 {
			entry.Available = a.Version
		}
		if p := m.live[id]; p.alive() {
			entry.PID = p.proc.Pid
			since := p.started
			entry.Since = &since
			l := i.command()
			entry.Console = l.console
			entry.Health = "process"
			if l.health != "" {
				entry.Health = "http"
			}
		}
		v.Instances = append(v.Instances, entry)
	}
	m.view.Store(v)
}
func (m *Manager) Status() Snapshot {
	v := *m.view.Load()
	v.Progress = m.progress.Load()
	return v
}
func (m *Manager) Execute(q Request) (out Result) {
	if q.Action == "status" {
		v := m.Status()
		return Result{Status: &v}
	}
	if q.Action == "export" {
		p := Plan{API: Protocol, Modules: []Spec{}}
		for _, i := range m.Status().Instances {
			p.Modules = append(p.Modules, i.Spec)
		}
		return Result{Plan: &p}
	}
	if q.Action == "cancel" {
		m.interruptMu.Lock()
		defer m.interruptMu.Unlock()
		if m.interrupt == nil {
			return Result{Error: "no cancellable operation"}
		}
		m.interrupt()
		return Result{Notice: "cancelling"}
	}
	if !m.op.TryLock() {
		return Result{Error: "CORE busy, check status and retry"}
	}
	defer m.op.Unlock()
	if m.ctx.Err() != nil {
		return Result{Error: "CORE stopping"}
	}
	if q.Revision != nil && *q.Revision != m.state.Revision {
		return Result{Error: "deployment changed, refresh and retry"}
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.interruptMu.Lock()
	m.interrupt = cancel
	m.interruptMu.Unlock()
	m.progress.Store(&Progress{ID: q.ID, Stage: "preflight"})
	defer func() {
		cancel()
		m.interruptMu.Lock()
		m.interrupt = nil
		m.interruptMu.Unlock()
		m.publish()
		m.progress.Store(nil)
	}()
	out, err := m.act(ctx, q)
	if err != nil {
		if q.Action != "refresh" {
			out.Changes = nil
		}
		out.Error = err.Error()
		if q.Action != "plan" {
			m.event(q.ID, "error", out.Error)
		}
	}
	return out
}

func (m *Manager) act(ctx context.Context, q Request) (Result, error) {
	var out Result
	switch q.Action {
	case "desktop":
		if path, _ := machineDesktop(); path != "" {
			return out, OpenLocal(path)
		}
		return out, errors.New("RCRemote machine installation not found")
	case "system-apps":
		if runtime.GOOS == "windows" {
			return out, OpenLocal("ms-settings:appsfeatures")
		}
		return out, errors.New("Windows only")
	case "reload":
		cat, e := loadCatalog(m.home)
		if e != nil {
			return out, e
		}
		if err := compatible(cat, m.state); err != nil {
			return out, err
		}
		m.catalog = cat
		m.event("", "reload", "")
		return out, nil
	case "refresh":
		return m.refresh(ctx)
	case "verify":
		if q.ID != "" {
			if _, ok := m.state.Installed[q.ID]; !ok {
				return out, errors.New("unknown instance")
			}
		}
		for _, id := range sortedKeys(m.state.Installed) {
			if q.ID != "" && id != q.ID {
				continue
			}
			if err := m.state.Installed[id].verify(m.home); err != nil {
				return out, errID(id, err)
			}
			m.event(id, "verified", "")
		}
		return out, nil
	case "setup", "open", "folder":
		i, ok := m.state.Installed[q.ID]
		if !ok {
			return out, errors.New("unknown instance")
		}
		if q.Action == "folder" {
			return out, OpenLocal(i.data(m.home))
		}
		if err := i.verify(m.home); err != nil {
			return out, err
		}
		switch {
		case q.Action == "setup" && i.Release.Asset.Setup && i.Module == "rcremote" && runtime.GOOS == "windows":
			if e := OpenLocal(i.binary(m.home)); e != nil {
				return out, e
			}
		case q.Action == "open" && i.Module == "rcfrp" && runtime.GOOS == "windows" && m.live[i.ID].alive():
			if e := runTool(ctx, m.home, i, "-open"); e != nil {
				return out, e
			}
		default:
			return out, errors.New("action unavailable for this module")
		}
		m.event(i.ID, q.Action, "")
		return out, nil
	}
	next, changes, err := m.desired(q)
	if err != nil {
		return out, err
	}
	out.Changes = changes
	if q.Action == "plan" {
		revision := m.state.Revision
		out.Revision = &revision
		out.Platform = Platform
		out.Preview = &Plan{API: Protocol}
		for _, spec := range q.Plan.Modules {
			id := spec.ID
			if id == "" {
				id = spec.Module
			}
			out.Preview.Modules = append(out.Preview.Modules, next[id].Spec)
		}
		_, out.Dependants = impact(m.state.Installed, next, changes, q.Action)
		return out, nil
	}
	if len(changes) == 0 {
		return out, nil
	}
	return out, m.commit(ctx, next, changes, q.Action)
}
func (m *Manager) start(ctx context.Context, i Installation) error {
	for _, id := range i.Requires {
		if !m.live[id].alive() {
			return fmt.Errorf("dependency %s is not running", id)
		}
	}
	m.progress.Store(&Progress{ID: i.ID, Stage: "start"})
	p, e := startChild(ctx, m.home, i)
	if e != nil {
		return e
	}
	m.live[i.ID] = p
	m.records[i.ID] = record{state: "running"}
	return nil
}
func (m *Manager) stop(i Installation) error {
	if p := m.live[i.ID]; p != nil {
		if err := stopChild(m.home, i, p); err != nil {
			return err
		}
		delete(m.live, i.ID)
	}
	delete(m.records, i.ID)
	return nil
}

func (m *Manager) restore() {
	ids, _ := order(m.state.Installed)
	for _, id := range ids {
		if m.ctx.Err() != nil {
			return
		}
		i := m.state.Installed[id]
		if !i.Enabled {
			continue
		}
		if e := m.start(m.ctx, i); e != nil {
			m.failure(i, record{}, e)
		}
		m.publish()
	}
}

func (m *Manager) failure(i Installation, r record, e error) {
	r.state = "failed"
	r.problem = e.Error()
	r.retry = time.Time{}
	if i.Restart == "on-failure" && r.restarts < 3 {
		r.state = "retrying"
		r.retry = time.Now().Add((2 * time.Second) << r.restarts)
	}
	m.records[i.ID] = r
	m.event(i.ID, r.state, r.problem)
}

func (m *Manager) monitor() {
	defer m.progress.Store(nil)
	ids, _ := order(m.state.Installed)
	for _, id := range ids {
		i := m.state.Installed[id]
		if !i.Enabled || m.ctx.Err() != nil {
			continue
		}
		p, r := m.live[id], m.records[id]
		waiting := ""
		for _, dep := range i.Requires {
			if !m.live[dep].alive() {
				waiting = dep
				break
			}
		}
		if waiting != "" {
			if p != nil {
				if e := m.stop(i); e != nil {
					m.failure(i, r, e)
					continue
				}
			}
			if r.state != "waiting" {
				m.records[id] = record{state: "waiting", problem: "waiting for " + waiting}
				m.event(id, "waiting", waiting)
			}
			continue
		}
		if p != nil && !p.alive() {
			delete(m.live, id)
			if p.err == nil {
				m.records[id] = record{state: "exited"}
				m.event(id, "exited", "")
			} else {
				m.failure(i, r, fmt.Errorf("process exited: %v, check logs/%s.log", p.err, id))
			}
			continue
		}
		if p == nil {
			if r.state != "waiting" && (r.retry.IsZero() || time.Now().Before(r.retry)) {
				continue
			}
			if r.state != "waiting" {
				r.restarts++
			}
			if e := m.start(m.ctx, i); e != nil {
				m.failure(i, r, e)
			} else {
				m.records[id] = record{state: "running", restarts: r.restarts}
				m.event(id, "recovered", "")
			}
			continue
		}
		if !i.command().probe(m.ctx) {
			r.misses++
			if r.misses >= 2 && r.state != "unhealthy" {
				r.state = "unhealthy"
				r.problem = "local health check failed"
				m.event(id, r.state, r.problem)
			}
		} else {
			if r.state == "unhealthy" {
				m.event(id, "recovered", "")
			}
			r.misses = 0
			r.state = "running"
			r.problem = ""
			if time.Since(p.started) > 2*time.Minute {
				r.restarts = 0
			}
		}
		m.records[id] = r
	}
}
