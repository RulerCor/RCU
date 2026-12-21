package rcu

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

//go:embed catalog/*.json
var bundled embed.FS

type catalog map[string]Manifest

func cleanRelative(s string) bool {
	if !fs.ValidPath(s) || s == "." || len(s) > 400 || strings.ContainsAny(s, "\\:\x00") {
		return false
	}
	for _, p := range strings.Split(s, "/") {
		if !filepath.IsLocal(p) || strings.HasSuffix(p, ".") || strings.HasSuffix(p, " ") || reserved.MatchString(strings.Split(p, ".")[0]) {
			return false
		}
	}
	return true
}
func (a Asset) validate() error {
	if !fileRE.MatchString(a.File) || !cleanRelative(a.File) || !cleanRelative(a.Entry) || !digestRE.MatchString(a.SHA) || a.Size < 1 || a.Size > 512<<20 {
		return errors.New("invalid package path, length or SHA-256")
	}
	if !strings.HasSuffix(a.File, ".zip") && !strings.HasSuffix(a.File, ".tar.gz") && a.Entry != a.File {
		return errors.New("a raw package must use the file name as its entry")
	}
	return nil
}

var fieldKey = regexp.MustCompile(`^[a-z][A-Za-z0-9]{0,31}$`)
var paramRE = regexp.MustCompile(`\{([a-z][A-Za-z0-9]*)\}`)
var platformRE = regexp.MustCompile(`^((windows|linux|darwin)-(amd64|arm64)|linux-arm)$`)
var oauthRE = regexp.MustCompile(`^[a-zA-Z0-9]{1,128}$`)
var domainRE = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func (m Manifest) validate() error {
	if m.API != Protocol || !productRE.MatchString(m.Product) || !ValidID(strings.ToLower(m.Product)) || !repoRE.MatchString(m.Repo) || !verRE.MatchString(m.Version) || len(m.Roles) < 1 || len(m.Roles) > 32 {
		return errors.New("invalid product, repository, version or roles")
	}
	seen := map[string]bool{}
	for _, r := range m.Roles {
		if !ValidID(r.ID) || seen[r.ID] || r.Title == "" || r.EN == "" || len(r.Packages) == 0 || len(r.Fields) > 32 || len(r.Args) > 64 {
			return fmt.Errorf("invalid or duplicate role %q", r.ID)
		}
		seen[r.ID] = true
		for _, file := range r.Files {
			if !cleanRelative(file) {
				return errors.New("invalid required file")
			}
		}
		keys := map[string]bool{}
		for _, f := range r.Fields {
			if !fieldKey.MatchString(f.Key) || keys[f.Key] || f.Key == "constructor" || f.Key == "prototype" || f.Label == "" || f.EN == "" {
				return errors.New("invalid or duplicate field")
			}
			keys[f.Key] = true
			if err := f.validate(f.Default, false); err != nil {
				return errID(f.Key, err)
			}
		}
		for _, arg := range r.Args {
			if len(arg) > 512 || strings.ContainsRune(arg, 0) {
				return errors.New("invalid argument")
			}
			for _, match := range paramRE.FindAllStringSubmatch(arg, -1) {
				if !keys[match[1]] {
					return fmt.Errorf("unknown argument field %s", match[1])
				}
			}
		}
		for platform, a := range r.Packages {
			if !platformRE.MatchString(platform) || a.Setup != (r.Driver == "rcremote" && platform == "windows-amd64") {
				return errors.New("invalid installation platform")
			}
			if err := a.validate(); err != nil {
				return errID(r.ID, err)
			}
		}
	}
	return nil
}
func (f Field) validate(s string, starting bool) error {
	if len(s) > 253 || strings.ContainsAny(s, "\x00\r\n") {
		return errors.New("invalid field")
	}
	switch f.Kind {
	case "port", "number":
		lo, hi := f.Min, f.Max
		if f.Kind == "port" {
			lo, hi = 1024, 65535
		}
		v, e := strconv.Atoi(s)
		if e != nil || v < lo || v > hi || strconv.Itoa(v) != s {
			return fmt.Errorf("expected a number from %d to %d", lo, hi)
		}
	case "choice":
		if !slices.Contains(f.Options, s) {
			return joinErr("choose one of", f.Options)
		}
	case "oauth", "account", "host":
		if s == "" && !starting {
			return nil
		}
		if s == "" {
			return errors.New("required to start")
		}
		switch f.Kind {
		case "oauth":
			if !oauthRE.MatchString(s) {
				return errors.New("invalid GitHub OAuth client ID")
			}
		case "account":
			v, e := strconv.ParseInt(s, 10, 64)
			if e != nil || v < 1 || strconv.FormatInt(v, 10) != s {
				return errors.New("expected a positive numeric GitHub ID")
			}
		case "host":
			if ip, err := netip.ParseAddr(s); err == nil {
				if !ip.Is4() || ip.IsUnspecified() || ip.IsMulticast() {
					return errors.New("invalid host IPv4")
				}
				return nil
			}
			for _, label := range strings.Split(s, ".") {
				if !domainRE.MatchString(label) {
					return errors.New("expected a hostname or IPv4 address, without a port")
				}
			}
		}
	default:
		return errors.New("unknown field kind")
	}
	return nil
}

func Builtins() (catalog, error) {
	c := catalog{}
	entries, err := bundled.ReadDir("catalog")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		b, e := bundled.ReadFile("catalog/" + entry.Name())
		if e != nil {
			return nil, e
		}
		var m Manifest
		if e = decode(b, &m); e != nil {
			return nil, e
		}
		if e = m.validate(); e != nil {
			return nil, errID(entry.Name(), e)
		}
		c[strings.ToLower(m.Product)] = m
	}
	return c, c.unique()
}
func (c catalog) unique() error {
	owners := map[string]string{}
	for _, m := range c {
		for _, r := range m.Roles {
			if n, ok := owners[r.ID]; ok {
				return fmt.Errorf("module %s already belongs to %s", r.ID, n)
			}
			owners[r.ID] = m.Product
		}
	}
	return nil
}
func (c catalog) list() []Release { return c.listFor(Platform) }
func (c catalog) listFor(platform string) []Release {
	list := []Release{}
	for _, key := range sortedKeys(c) {
		m := c[key]
		for _, r := range m.Roles {
			a, ok := r.Packages[platform]
			if !ok {
				continue
			}
			r.Packages = nil
			list = append(list, Release{Product: m.Product, Repo: m.Repo, Version: m.Version, Role: r, Asset: a})
		}
	}
	return list
}
func (c catalog) find(id string) (Release, error) {
	for _, r := range c.list() {
		if r.ID == id {
			return r, nil
		}
	}
	return Release{}, fmt.Errorf("unknown module or unavailable for %s: %s", Platform, id)
}
func compareVersion(a, b string) int { return semver.Compare(a, b) }

func mergeCatalog(c catalog, m Manifest) error {
	if err := m.validate(); err != nil {
		return err
	}
	key := strings.ToLower(m.Product)
	prev, known := c[key]
	if known {
		if m.Repo != prev.Repo || m.Product != prev.Product {
			return errors.New("product identity mismatch")
		}
		switch compareVersion(m.Version, prev.Version) {
		case -1:
			return errors.New("refusing catalog downgrade")
		case 0:
			if !reflect.DeepEqual(m, prev) {
				return errors.New("conflicting descriptor for the same version")
			}
			return nil
		}
		for _, original := range prev.Roles {
			ix := slices.IndexFunc(m.Roles, func(r Role) bool { return r.ID == original.ID })
			if ix < 0 || m.Roles[ix].Driver != original.Driver {
				return fmt.Errorf("missing role or changed driver for %s", original.ID)
			}
			// Native drivers have a fixed command and settings contract in RCU.
			// A release may update package metadata, never change that contract.
			if original.Driver != "process" {
				next := m.Roles[ix]
				original.Packages, next.Packages = nil, nil
				if !reflect.DeepEqual(original, next) {
					return fmt.Errorf("incompatible native role %s, update RCU first", original.ID)
				}
			}
		}
	}
	for _, r := range m.Roles {
		if r.Driver == "process" {
			if known && slices.ContainsFunc(prev.Roles, func(p Role) bool { return p.Driver != "process" }) {
				return errors.New("register custom roles as a separate product")
			}
			continue
		}
		if !known || !slices.ContainsFunc(prev.Roles, func(p Role) bool { return p.ID == r.ID && p.Driver == r.Driver }) {
			return errors.New("new modules must use the process driver")
		}
	}
	c[key] = m
	return c.unique()
}

func loadCatalog(home string) (catalog, error) {
	c, err := Builtins()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(home, "catalog"))
	if err != nil {
		return nil, err
	}
	for _, f := range entries {
		if !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		var m Manifest
		raw, e := readSmall(filepath.Join(home, "catalog", f.Name()))
		if e == nil {
			e = decode(raw, &m)
		}
		if e == nil && strings.ToLower(m.Product)+".json" != f.Name() {
			e = errors.New("unexpected catalog file name")
		}
		if e == nil {
			base, ok := c[strings.ToLower(m.Product)]
			if ok && m.Repo == base.Repo && compareVersion(m.Version, base.Version) < 0 {
				continue
			}
			e = mergeCatalog(c, m)
		}
		if e != nil {
			return nil, errID(f.Name(), e)
		}
	}
	return c, nil
}

// Register is a local trust operation. It is deliberately absent from the HTTP API.
func Register(home string, raw []byte) error {
	m, err := ValidateManifest(home, raw)
	if err != nil {
		return err
	}
	return SaveJSON(filepath.Join(home, "catalog", strings.ToLower(m.Product)+".json"), m)
}

func ValidateManifest(home string, raw []byte) (Manifest, error) {
	var m Manifest
	if err := decode(raw, &m); err != nil {
		return m, err
	}
	c, err := readCatalog(home)
	if err != nil {
		return m, err
	}
	if err := mergeCatalog(c, m); err != nil {
		return m, err
	}
	var state diskState
	if b, e := readSmall(filepath.Join(home, "state.json")); e == nil {
		if err := decode(b, &state); err != nil {
			return m, err
		}
		if err := validateState(state); err != nil {
			return m, err
		}
		return m, compatible(c, state)
	} else if !os.IsNotExist(e) {
		return m, e
	}
	return m, nil
}

func Descriptor(home, product string) (Manifest, error) {
	c, e := readCatalog(home)
	if e != nil {
		return Manifest{}, e
	}
	m, ok := c[strings.ToLower(product)]
	if !ok {
		return Manifest{}, fmt.Errorf("unknown product %q", product)
	}
	return m, nil
}

func readCatalog(home string) (catalog, error) {
	c, e := loadCatalog(home)
	if os.IsNotExist(e) {
		return Builtins()
	}
	return c, e
}

// Unregister removes a locally added descriptor only. Installed instances keep
// their pinned release records until explicitly removed by the operator.
func Unregister(home, product string) error {
	m, e := Descriptor(home, product)
	if e != nil {
		return e
	}
	b, e := Builtins()
	if e != nil {
		return e
	}
	key := strings.ToLower(m.Product)
	if _, ok := b[key]; ok {
		return errors.New("built-in products remain in the catalog")
	}
	return os.Remove(filepath.Join(home, "catalog", key+".json"))
}

func Available(home string) ([]Release, error) {
	c, e := readCatalog(home)
	if e != nil {
		return nil, e
	}
	return c.list(), nil
}
