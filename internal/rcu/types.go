// Package rcu manages versioned, out-of-process modules. Only locally trusted
// descriptors select executables. Deployment plans contain data, never commands.
package rcu

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

const Version = "0.2.3"
const Protocol = "rcu/v1"
const maxInstances = 64
const maxBody = 1024 * 1024

var Platform = runtime.GOOS + "-" + runtime.GOARCH
var idRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)
var productRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,39}$`)
var repoRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[a-zA-Z0-9][a-zA-Z0-9._-]*$`)
var verRE = regexp.MustCompile(`^v(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})$`)
var fileRE = regexp.MustCompile(`^[a-zA-Z0-9][-a-zA-Z0-9_.]{0,180}$`)
var digestRE = regexp.MustCompile(`^[a-f0-9]{64}$`)
var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])$`)

func ValidID(s string) bool {
	return idRE.MatchString(s) && !reserved.MatchString(s) && s != "constructor" && s != "prototype"
}
func decode(raw []byte, dst any) error {
	if len(raw) > maxBody {
		return errors.New("document too large")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("expected a single JSON document")
	}
	return nil
}

type Manifest struct {
	API     string `json:"apiVersion"`
	Product string `json:"product"`
	Repo    string `json:"repository"`
	Version string `json:"version"`
	Roles   []Role `json:"roles"`
}
type Role struct {
	ID            string           `json:"id"`
	Title         string           `json:"title"`
	EN            string           `json:"titleEn"`
	Description   string           `json:"description"`
	DescriptionEN string           `json:"descriptionEn"`
	Driver        string           `json:"driver"`
	Files         []string         `json:"files,omitempty"`
	Fields        []Field          `json:"fields,omitempty"`
	Args          []string         `json:"args,omitempty"`
	Packages      map[string]Asset `json:"packages"`
}
type Field struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	EN      string   `json:"labelEn"`
	Kind    string   `json:"kind"`
	Default string   `json:"default,omitempty"`
	Min     int      `json:"min,omitempty"`
	Max     int      `json:"max,omitempty"`
	Options []string `json:"options,omitempty"`
}
type Asset struct {
	File  string `json:"file"`
	Size  int64  `json:"size"`
	SHA   string `json:"sha256"`
	Entry string `json:"entry"`
	Setup bool   `json:"setup,omitempty"`
}
type Release struct {
	Product string `json:"product"`
	Repo    string `json:"repository"`
	Version string `json:"version"`
	Role
	Asset    Asset `json:"asset"`
	Unlisted bool  `json:"unlisted,omitempty"`
}

type Spec struct {
	ID       string            `json:"id"`
	Module   string            `json:"module"`
	Version  string            `json:"version,omitempty"`
	Enabled  bool              `json:"enabled"`
	Restart  string            `json:"restart,omitempty"`
	Requires []string          `json:"requires,omitempty"`
	Settings map[string]string `json:"settings,omitempty"`
}
type Plan struct {
	API     string     `json:"apiVersion"`
	Modules []Spec     `json:"modules,omitempty"`
	Hosts   []HostPlan `json:"hosts,omitempty"`
}
type HostPlan struct {
	Host     string  `json:"host"`
	Modules  []Spec  `json:"modules"`
	Revision *uint64 `json:"revision,omitempty"`
}
type HostResult struct {
	Host       string   `json:"host"`
	Platform   string   `json:"platform"`
	Stage      string   `json:"stage"`
	Changes    []Change `json:"changes,omitempty"`
	Dependants []string `json:"dependants,omitempty"`
}

func DecodePlan(b []byte) (Plan, error) {
	var p Plan
	if err := decode(b, &p); err != nil {
		return p, err
	}
	if p.API != Protocol {
		return p, errors.New("expected apiVersion rcu/v1")
	}
	return p, nil
}

type Installation struct {
	Spec
	Release Release `json:"release"`
	Tree    string  `json:"tree"`
}
type installations map[string]Installation

func (i Installation) path(home string) string {
	return filepath.Join(home, "apps", i.ID, i.Release.Asset.SHA)
}
func (i Installation) binary(home string) string {
	return filepath.Join(i.path(home), filepath.FromSlash(i.Release.Asset.Entry))
}
func dataPath(home, id string) string          { return filepath.Join(home, "data", id) }
func (i Installation) data(home string) string { return dataPath(home, i.ID) }

type diskState struct {
	API       string        `json:"apiVersion"`
	Platform  string        `json:"platform"`
	Revision  uint64        `json:"revision"`
	Installed installations `json:"installed"`
	Previous  installations `json:"previous"`
}
type Request struct {
	Action   string            `json:"action"`
	Target   string            `json:"target,omitempty"`
	ID       string            `json:"id,omitempty"`
	Module   string            `json:"module,omitempty"`
	Settings map[string]string `json:"settings,omitempty"`
	Requires *[]string         `json:"requires,omitempty"`
	Restart  string            `json:"restart,omitempty"`
	Plan     *Plan             `json:"plan,omitempty"`
	Revision *uint64           `json:"revision,omitempty"`
}

func DecodeRequest(raw []byte) (Request, error) { var q Request; err := decode(raw, &q); return q, err }

type Event struct {
	Time    time.Time `json:"time"`
	ID      string    `json:"id"`
	Action  string    `json:"action"`
	Message string    `json:"message"`
}
type Instance struct {
	NodePortLocked bool `json:"nodePortLocked,omitempty"`
	Spec
	State     string     `json:"state"`
	PID       int        `json:"pid,omitempty"`
	Since     *time.Time `json:"since,omitempty"`
	Problem   string     `json:"problem,omitempty"`
	Health    string     `json:"health,omitempty"`
	Console   string     `json:"console,omitempty"`
	Restarts  int        `json:"restarts"`
	Data      string     `json:"data"`
	Available string     `json:"available,omitempty"`
	Setup     bool       `json:"setup,omitempty"`
	Files     []string   `json:"files,omitempty"`
}
type Change struct {
	ID      string `json:"id"`
	Action  string `json:"action"`
	Version string `json:"version"`
}
type Progress struct {
	ID    string `json:"id"`
	Stage string `json:"stage"`
	Done  int64  `json:"done,omitempty"`
	Total int64  `json:"total,omitempty"`
}
type Snapshot struct {
	Version        string            `json:"version"`
	Platform       string            `json:"platform"`
	Revision       uint64            `json:"revision"`
	Home           string            `json:"home"`
	Offline        bool              `json:"offline"`
	Catalog        []Release         `json:"catalog"`
	Instances      []Instance        `json:"instances"`
	Events         []Event           `json:"events"`
	Progress       *Progress         `json:"progress,omitempty"`
	Rollback       []Change          `json:"rollback,omitempty"`
	Hosts          []string          `json:"hosts,omitempty"`
	Nodes          map[string]bool   `json:"nodes,omitempty"`
	Mode           string            `json:"mode,omitempty"`
	DesktopVersion string            `json:"desktopVersion,omitempty"`
	ProxyPorts     map[string]string `json:"proxyPorts,omitempty"`
}
type Result struct {
	Platform   string       `json:"platform,omitempty"`
	Revision   *uint64      `json:"revision,omitempty"`
	Hosts      []HostResult `json:"hosts,omitempty"`
	Error      string       `json:"error,omitempty"`
	Notice     string       `json:"notice,omitempty"`
	Status     *Snapshot    `json:"status,omitempty"`
	Changes    []Change     `json:"changes,omitempty"`
	Plan       *Plan        `json:"plan,omitempty"`
	Preview    *Plan        `json:"preview,omitempty"`
	Dependants []string     `json:"dependants,omitempty"`
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
func errID(id string, err error) error          { return fmt.Errorf("%s: %w", id, err) }
func joinErr(msg string, ids []string) error {
	return fmt.Errorf("%s: %s", msg, strings.Join(ids, ", "))
}
