package rcu

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Scaffold inspects a release file without executing its contents. Operators
// can add titles, settings, more roles and platforms before registration.
func Scaffold(product, repo, version, id, platform, file, entry string) (Manifest, error) {
	var out Manifest
	st, e := os.Lstat(file)
	if e != nil {
		return out, e
	}
	if !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > 512<<20 {
		return out, errors.New("expected a non-empty regular package up to 512 MiB")
	}
	name := filepath.Base(file)
	if entry == "" {
		if strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".tar.gz") {
			return out, errors.New("specify the executable path inside the archive")
		}
		entry = name
	}
	sha, e := fileDigest(file)
	if e != nil {
		return out, e
	}
	a := Asset{File: name, Entry: entry, Size: st.Size(), SHA: sha}
	out = Manifest{API: Protocol, Product: product, Repo: repo, Version: version, Roles: []Role{
		{ID: id, Title: product, EN: product, Description: id, DescriptionEN: id, Driver: "process", Packages: map[string]Asset{platform: a}},
	}}
	if err := out.validate(); err != nil {
		return out, err
	}
	dir, e := os.MkdirTemp("", "rcu-inspect-*")
	if e != nil {
		return out, e
	}
	defer os.RemoveAll(dir)
	if e = unpack(file, dir, a); e != nil {
		return out, e
	}
	return out, a.check(file)
}
