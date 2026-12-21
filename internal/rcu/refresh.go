package rcu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

type gitRelease struct {
	Tag        string `json:"tag_name"`
	Prerelease bool   `json:"prerelease"`
	Draft      bool   `json:"draft"`
	Assets     []struct {
		Name   string `json:"name"`
		Size   int64  `json:"size"`
		Digest string `json:"digest"`
	} `json:"assets"`
}

func latest(ctx context.Context, repo string) (gitRelease, error) {
	var release gitRelease
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return release, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "RCU/"+Version)
	resp, err := netClient.Do(req)
	if err != nil {
		return release, safeNetworkError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return release, fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return release, err
	}
	err = json.Unmarshal(data, &release)
	return release, err
}

// Discover new versions of an existing release layout. Network data cannot
// introduce a driver, executable path template, repository or new arguments.
func upgradeCatalog(m Manifest, g gitRelease) (Manifest, error) {
	if !verRE.MatchString(g.Tag) || g.Draft || g.Prerelease {
		return m, errors.New("not a stable release")
	}
	if compareVersion(g.Tag, m.Version) <= 0 {
		return m, nil
	}
	copyJSON, _ := json.Marshal(m)
	var next Manifest
	if e := json.Unmarshal(copyJSON, &next); e != nil {
		return m, e
	}
	next.Version = g.Tag
	for _, role := range next.Roles {
		for platform, a := range role.Packages {
			a.File = strings.ReplaceAll(a.File, m.Version, g.Tag)
			a.Entry = strings.ReplaceAll(a.Entry, m.Version, g.Tag)
			a.SHA = ""
			for _, asset := range g.Assets {
				if asset.Name != a.File {
					continue
				}
				if !strings.HasPrefix(asset.Digest, "sha256:") || a.SHA != "" {
					return m, errors.New("ambiguous release digest")
				}
				a.SHA = strings.TrimPrefix(asset.Digest, "sha256:")
				a.Size = asset.Size
			}
			if a.validate() != nil {
				return m, fmt.Errorf("missing verified package %s, retained %s", a.File, m.Version)
			}
			role.Packages[platform] = a
		}
	}
	return next, next.validate()
}

func (m *Manager) refresh(ctx context.Context) (Result, error) {
	var out Result
	if m.packages.Offline {
		return out, errors.New("offline mode is enabled")
	}
	official, e := Builtins()
	if e != nil {
		return out, e
	}
	updates := maps.Clone(m.catalog)
	var warnings []error
	for _, key := range sortedKeys(official) {
		item := updates[key]
		m.progress.Store(&Progress{ID: key, Stage: "refresh"})
		rel, err := latest(ctx, item.Repo)
		if err != nil {
			warnings = append(warnings, errID(item.Product, err))
			continue
		}
		next, err := upgradeCatalog(item, rel)
		if err != nil {
			warnings = append(warnings, errID(item.Product, err))
			continue
		}
		if next.Version != item.Version {
			if err = SaveJSON(filepath.Join(m.home, "catalog", key+".json"), next); err != nil {
				warnings = append(warnings, errID(item.Product, err))
				continue
			}
			updates[key] = next
			out.Changes = append(out.Changes, Change{key, "catalog", next.Version})
			m.event(item.Product, "catalog", next.Version)
		}
	}
	m.catalog = updates
	if len(warnings) > 0 {
		return out, errors.Join(warnings...)
	}
	return out, nil
}
