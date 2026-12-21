package rcu

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestScaffold(t *testing.T) {
	f := filepath.Join(t.TempDir(), "demo")
	if e := os.WriteFile(f, []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	m, e := Scaffold("Demo", "example/demo", "v1.0.0", "demo", Platform, f, "")
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(m)
	h := filepath.Join(t.TempDir(), "home")
	if _, e = ValidateManifest(h, raw); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(h); !os.IsNotExist(e) {
		t.Fatal("validation created a home")
	}
	if _, e = Scaffold("Demo", "example/demo", "v1.0.0", "demo", Platform, f, "../outside"); e == nil {
		t.Fatal("bad entry")
	}
	if _, e = Scaffold("Demo", "example/demo", "v1.0.0", "demo", "invalid-platform", f, ""); e == nil {
		t.Fatal("bad platform")
	}
}

func TestPlanResolvesPinsAndDependants(t *testing.T) {
	m := newTest(t)
	must(t, m, apply(worker("a", "one"), worker("b", "one", "a"), worker("c", "one", "b")))
	q := apply(worker("a", "two"))
	q.Action = "plan"
	result := must(t, m, q)
	if result.Preview == nil || len(result.Preview.Modules) != 1 || result.Preview.Modules[0].Version != "v1.0.0" || result.Preview.Modules[0].Restart != "on-failure" {
		t.Fatalf("unresolved preview: %+v", result)
	}
	if len(result.Dependants) != 2 || result.Dependants[0] != "b" || result.Dependants[1] != "c" {
		t.Fatal(result.Dependants)
	}
	if m.state.Installed["a"].Settings["value"] != "one" {
		t.Fatal("dry run changed settings")
	}
}
