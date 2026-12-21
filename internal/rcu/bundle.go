package rcu

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Bundle prepares a portable set of verified release files and a stopped,
// version-pinned plan. Never export a running installation, data or credentials.
func (p Packages) Bundle(ctx context.Context, target, platform string, ids []string) (Plan, error) {
	plan := Plan{API: Protocol}
	c, e := readCatalog(p.Home)
	if e != nil {
		return plan, e
	}
	list := c.listFor(platform)
	if len(list) == 0 {
		return plan, fmt.Errorf("no modules for %q", platform)
	}
	selectAll := len(ids) == 0
	want := map[string]bool{}
	for _, id := range ids {
		if want[id] {
			return plan, fmt.Errorf("duplicate module %s", id)
		}
		want[id] = true
	}
	products := map[string]Manifest{}
	selected := []Release{}
	files := map[string]string{}
	for _, r := range list {
		if !selectAll && !want[r.ID] {
			continue
		}
		delete(want, r.ID)
		key := strings.ToLower(r.Product)
		products[key] = c[key]
		plan.Modules = append(plan.Modules, Spec{ID: r.ID, Module: r.ID, Version: r.Version})
		name := strings.ToLower(r.Asset.File)
		if old, exists := files[name]; exists {
			if old != r.Asset.SHA {
				return plan, fmt.Errorf("package name collision: %s", r.Asset.File)
			}
			continue
		}
		files[name] = r.Asset.SHA
		selected = append(selected, r)
	}
	if len(want) != 0 {
		return plan, joinErr("unknown or unavailable for "+platform, sortedKeys(want))
	}
	if len(plan.Modules) > maxInstances {
		return plan, errors.New("too many modules, select a subset")
	}
	out, e := filepath.Abs(target)
	if e != nil {
		return plan, e
	}
	if _, e := os.Lstat(out); e == nil {
		return plan, errors.New("choose a new bundle directory")
	} else if !os.IsNotExist(e) {
		return plan, e
	}
	parent := filepath.Dir(out)
	if e = os.MkdirAll(parent, 0700); e != nil {
		return plan, e
	}
	stage, e := os.MkdirTemp(parent, ".rcu-bundle-*")
	if e != nil {
		return plan, e
	}
	defer os.RemoveAll(stage)
	for _, sub := range []string{"packages", "catalog", "cache"} {
		if e := privateDir(filepath.Join(stage, sub)); e != nil {
			return plan, e
		}
	}
	// Use an independent scratch cache, so the running CORE and bundle builder
	// cannot write the same partial download.
	temp := Packages{Home: stage, Local: p.Local, Offline: p.Offline, Progress: p.Progress}
	if temp.Local == "" {
		temp.Local = filepath.Join(p.Home, "packages")
	}
	for _, r := range selected {
		if err := ctx.Err(); err != nil {
			return plan, err
		}
		a := r.Asset
		src := filepath.Join(p.Home, "cache", a.SHA)
		if err := a.check(src); err != nil {
			src, e = temp.fetch(ctx, r)
			if e != nil {
				return plan, errID(r.ID, e)
			}
		}
		if e := copyPackage(ctx, a, src, filepath.Join(stage, "packages", a.File)); e != nil {
			return plan, e
		}
	}
	if e = os.RemoveAll(filepath.Join(stage, "cache")); e != nil {
		return plan, e
	}
	for _, name := range sortedKeys(products) {
		if e := SaveJSON(filepath.Join(stage, "catalog", name+".json"), products[name]); e != nil {
			return plan, e
		}
	}
	if e = SaveJSON(filepath.Join(stage, "plan.json"), plan); e != nil {
		return plan, e
	}
	var sums strings.Builder
	e = filepath.WalkDir(stage, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		digest, err := fileDigest(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(stage, path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%s  %s\n", digest, filepath.ToSlash(rel))
		return nil
	})
	if e != nil {
		return plan, e
	}
	if e = atomicFile(filepath.Join(stage, "SHA256SUMS"), []byte(sums.String())); e != nil {
		return plan, e
	}
	if err := ctx.Err(); err != nil {
		return plan, err
	}
	return plan, os.Rename(stage, out)
}
