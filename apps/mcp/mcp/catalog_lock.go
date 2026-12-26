package mcp

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/krewire/ui/web/components"
)

//go:generate go run ./internal/gencatalog -out components.lock.json -ui-dir ../../../../ui

//go:embed components.lock.json
var componentLockData []byte

// ComponentLock pins the UI component catalog (github.com/krewire/ui/web/components)
// this server was reviewed against. It is generated from the authoritative UI
// source by `go generate ./mcp/...` and checked in CI by the catalog parity tests.
type ComponentLock struct {
	Source          string            `json:"source"`
	UIVersion       string            `json:"ui_version"`
	UIRevision      string            `json:"ui_revision"`
	ManifestVersion int               `json:"manifest_version"`
	Count           int               `json:"count"`
	Components      []LockedComponent `json:"components"`
}

// LockedComponent is one pinned component: identity, category, and a digest of its .kiw source.
type LockedComponent struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	File     string `json:"file"`
	SHA256   string `json:"sha256"`
	Metadata bool   `json:"metadata"`
}

const componentSource = "github.com/krewire/ui/web/components"

// sourceOnlyCategory is assigned to .kiw files that have no authored metadata.
// They are listed with metadata_status "source_only" instead of being omitted.
const sourceOnlyCategory = "Uncategorized"

// BuildComponentLock derives the lock from the linked github.com/krewire/ui/web/components module: every
// embedded .kiw file, whether or not it has catalog metadata.
func BuildComponentLock(uiRevision string) (ComponentLock, error) {
	m, err := components.LoadManifest()
	if err != nil {
		return ComponentLock{}, err
	}
	lock := ComponentLock{
		Source:          componentSource,
		UIVersion:       components.Version(),
		UIRevision:      uiRevision,
		ManifestVersion: m.Version,
	}
	files, err := fs.Glob(components.FS, "*.kiw")
	if err != nil {
		return ComponentLock{}, err
	}
	seen := map[string]bool{}
	for _, f := range files {
		body, err := fs.ReadFile(components.FS, f)
		if err != nil {
			return ComponentLock{}, err
		}
		sum := sha256.Sum256(body)
		name := strings.TrimSuffix(f, ".kiw")
		entry := LockedComponent{Name: name, Category: sourceOnlyCategory, File: f, SHA256: hex.EncodeToString(sum[:])}
		if meta, ok := components.Registry[name]; ok {
			entry.Category, entry.Metadata = meta.Category, true
		}
		seen[name] = true
		lock.Components = append(lock.Components, entry)
	}
	// Metadata without a source file is reported by DiffComponentLock as unknown.
	for name, meta := range components.Registry {
		if !seen[name] {
			lock.Components = append(lock.Components, LockedComponent{Name: name, Category: meta.Category, File: meta.File, Metadata: true})
		}
	}
	sort.Slice(lock.Components, func(i, j int) bool { return lock.Components[i].Name < lock.Components[j].Name })
	lock.Count = len(lock.Components)
	return lock, nil
}

// PinnedComponentLock returns the checked-in lock.
func PinnedComponentLock() (ComponentLock, error) {
	var l ComponentLock
	if err := json.Unmarshal(componentLockData, &l); err != nil {
		return l, fmt.Errorf("corrupt components.lock.json: %w", err)
	}
	return l, nil
}

// DiffComponentLock lists every difference between the pinned lock and the
// live source: missing, unknown, duplicate, stale, and metadata-less entries.
func DiffComponentLock(pinned, live ComponentLock) []string {
	var drift []string
	index := func(l ComponentLock, label string) map[string]LockedComponent {
		m := map[string]LockedComponent{}
		for _, c := range l.Components {
			key := strings.ToLower(c.Name)
			if _, dup := m[key]; dup {
				drift = append(drift, fmt.Sprintf("duplicate: %s lists %q more than once", label, c.Name))
			}
			m[key] = c
		}
		return m
	}
	p, l := index(pinned, "lock"), index(live, "source")
	for key, pc := range p {
		lc, ok := l[key]
		switch {
		case !ok:
			drift = append(drift, fmt.Sprintf("missing: %q is pinned but absent from %s", pc.Name, live.Source))
		case lc.SHA256 == "":
			drift = append(drift, fmt.Sprintf("unknown: %q has metadata but no .kiw source", lc.Name))
		case pc.SHA256 != lc.SHA256 || pc.Category != lc.Category || pc.File != lc.File:
			drift = append(drift, fmt.Sprintf("stale: %q changed upstream (category %q->%q)", pc.Name, pc.Category, lc.Category))
		}
	}
	for key, lc := range l {
		if _, ok := p[key]; !ok {
			drift = append(drift, fmt.Sprintf("unknown: %q exists in the source but not in the lock", lc.Name))
		}
		if !lc.Metadata {
			drift = append(drift, fmt.Sprintf("source_only: %q has no authored metadata in github.com/krewire/ui/web/components", lc.Name))
		}
	}
	if pinned.Count != len(pinned.Components) {
		drift = append(drift, fmt.Sprintf("lock count %d does not match %d entries", pinned.Count, len(pinned.Components)))
	}
	if pinned.UIVersion != live.UIVersion || pinned.ManifestVersion != live.ManifestVersion {
		drift = append(drift, fmt.Sprintf("stale: lock pins ui %s/manifest %d, source is ui %s/manifest %d",
			pinned.UIVersion, pinned.ManifestVersion, live.UIVersion, live.ManifestVersion))
	}
	sort.Strings(drift)
	return drift
}
