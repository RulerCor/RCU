package core

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/RulerCor/RCU/internal/rcu"
)

func batchRequest() rcu.Request {
	p := &rcu.Plan{API: rcu.Protocol}
	for _, host := range []string{"local", "east", "west"} {
		p.Hosts = append(p.Hosts, rcu.HostPlan{Host: host, Modules: []rcu.Spec{{Module: "rcproxy", ID: "example"}}})
	}
	return rcu.Request{Action: "apply", Plan: p}
}

func TestHostDeployment(t *testing.T) {
	aliases := []string{"east", "west"}
	calls := []string{}
	failAt := ""
	callback := func(q rcu.Request) rcu.Result {
		name := q.Action + " " + q.Target
		calls = append(calls, name)
		if name == failAt {
			return rcu.Result{Error: "failure"}
		}
		if q.Plan.Hosts != nil || len(q.Plan.Modules) != 1 {
			t.Fatal("nested request")
		}
		if q.Action == "plan" {
			rev := uint64(19)
			p := &rcu.Plan{API: rcu.Protocol, Modules: slices.Clone(q.Plan.Modules)}
			p.Modules[0].Version = "v1.2.3"
			return rcu.Result{Revision: &rev, Platform: "linux-amd64", Preview: p, Changes: []rcu.Change{{ID: "example", Action: "install"}}}
		}
		if q.Revision == nil || *q.Revision != 19 || q.Plan.Modules[0].Version != "v1.2.3" {
			t.Fatal("lost revision or version pin")
		}
		return rcu.Result{}
	}
	q := batchRequest()
	if forwardable(q) {
		t.Fatal("nested SSH must be denied")
	}
	failAt = "plan west"
	v := runHosts(t.Context(), q, aliases, callback)
	if !strings.Contains(v.Error, "no hosts changed") || len(calls) != 3 {
		t.Fatal(v.Error, calls)
	}
	calls = nil
	failAt = "apply east"
	v = runHosts(t.Context(), q, aliases, callback)
	if !strings.Contains(v.Error, "already applied: local") || v.Hosts[2].Stage != "skipped" || len(calls) != 5 {
		t.Fatal(v.Error, calls)
	}
	calls = nil
	failAt = ""
	q.Action = "plan"
	v = runHosts(t.Context(), q, aliases, callback)
	if v.Error != "" || len(v.Preview.Hosts) != 3 || len(calls) != 3 {
		t.Fatal(v.Error, calls)
	}
	calls = nil
	q.Action = "apply"
	q.Plan = v.Preview
	v = runHosts(t.Context(), q, aliases, callback)
	if v.Error != "" || v.Hosts[2].Stage != "applied" || !slices.Equal(calls, []string{"plan ", "plan east", "plan west", "apply ", "apply east", "apply west"}) {
		t.Fatal(v.Error, calls)
	}
}

func TestHostPlanGuards(t *testing.T) {
	aliases := []string{"east", "west"}
	fail := func(rcu.Request) rcu.Result { t.Fatal("unexpected call"); return rcu.Result{} }
	for _, edit := range []func(*rcu.Request){
		func(q *rcu.Request) { q.Target = "east" },
		func(q *rcu.Request) { q.Plan.Hosts[0].Host = "west" },
		func(q *rcu.Request) { q.Plan.Hosts[1].Host = "unknown" },
		func(q *rcu.Request) { q.Plan.Hosts[1].Host = "-o" },
		func(q *rcu.Request) { q.Action = "remove" },
		func(q *rcu.Request) { q.Plan.Hosts[2].Modules = nil },
		func(q *rcu.Request) { q.Plan.Modules = []rcu.Spec{{Module: "rcproxy"}} },
	} {
		q := batchRequest()
		edit(&q)
		if v := runHosts(t.Context(), q, aliases, fail); v.Error == "" {
			t.Fatal("invalid plan accepted")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if v := runHosts(ctx, batchRequest(), aliases, fail); v.Error == "" {
		t.Fatal("cancelled")
	}
}
