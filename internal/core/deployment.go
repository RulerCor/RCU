package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/RulerCor/RCU/internal/rcu"
)

// runHosts first resolves every target, then applies the pinned plans in file
// order. A remote timeout can leave that host's outcome uncertain. Never undo
// another machine's successful deployment without an explicit operator action.
func runHosts(ctx context.Context, q rcu.Request, aliases []string, call func(rcu.Request) rcu.Result) rcu.Result {
	if q.Target != "" || (q.Action != "plan" && q.Action != "apply") || q.Plan == nil ||
		q.Plan.API != rcu.Protocol || q.Plan.Modules != nil || len(q.Plan.Hosts) < 1 || len(q.Plan.Hosts) > 16 {
		return rcu.Result{Error: "use a local plan or apply request with 1–16 hosts and no top-level modules"}
	}
	seen := map[string]bool{}
	total := 0
	for _, h := range q.Plan.Hosts {
		if !rcu.ValidID(h.Host) || (h.Host != "local" && !slices.Contains(aliases, h.Host)) {
			return rcu.Result{Error: fmt.Sprintf("unregistered host %q", h.Host)}
		}
		if seen[h.Host] || len(h.Modules) == 0 || len(h.Modules) > 64 {
			return rcu.Result{Error: "duplicate host or invalid module count: " + h.Host}
		}
		seen[h.Host] = true
		total += len(h.Modules)
	}
	if total > 128 {
		return rcu.Result{Error: "at most 128 instances per multi-host request"}
	}
	out := rcu.Result{Preview: &rcu.Plan{API: rcu.Protocol}}
	request := func(action string, h rcu.HostPlan) rcu.Result {
		target := h.Host
		if target == "local" {
			target = ""
		}
		if ctx.Err() != nil {
			return rcu.Result{Error: ctx.Err().Error()}
		}
		return call(rcu.Request{Action: action, Target: target, Revision: h.Revision, Plan: &rcu.Plan{API: rcu.Protocol, Modules: h.Modules}})
	}
	for _, h := range q.Plan.Hosts {
		check := request("plan", h)
		if check.Error != "" {
			return rcu.Result{Error: fmt.Sprintf("preflight failed on %s, no hosts changed: %s", h.Host, check.Error)}
		}
		if check.Revision == nil || check.Preview == nil || check.Preview.API != rcu.Protocol || check.Preview.Hosts != nil || len(check.Preview.Modules) != len(h.Modules) {
			return rcu.Result{Error: "incompatible CORE preview on " + h.Host}
		}
		out.Hosts = append(out.Hosts, rcu.HostResult{Host: h.Host, Platform: check.Platform, Stage: "planned", Changes: check.Changes, Dependants: check.Dependants})
		out.Preview.Hosts = append(out.Preview.Hosts, rcu.HostPlan{Host: h.Host, Revision: check.Revision, Modules: check.Preview.Modules})
	}
	// The resolved plan must fit back through the same bounded API on apply.
	b, e := json.Marshal(rcu.Request{Action: "apply", Plan: out.Preview})
	if e != nil || len(b) > 1024*1024-256 {
		return rcu.Result{Error: "resolved plan too large, split it into smaller groups"}
	}
	if q.Action == "plan" {
		return out
	}
	var completed []string
	for idx, h := range out.Preview.Hosts {
		item := &out.Hosts[idx]
		if len(item.Changes) == 0 {
			item.Stage = "unchanged"
			continue
		}
		result := request("apply", h)
		if result.Error != "" {
			item.Stage = "check"
			for n := idx + 1; n < len(out.Hosts); n++ {
				out.Hosts[n].Stage = "skipped"
			}
			out.Error = fmt.Sprintf("deployment stopped on %s, check its status: %s", h.Host, result.Error)
			if len(completed) > 0 {
				out.Error += " (already applied: " + strings.Join(completed, ", ") + ")"
			}
			return out
		}
		item.Stage = "applied"
		completed = append(completed, h.Host)
	}
	return out
}
