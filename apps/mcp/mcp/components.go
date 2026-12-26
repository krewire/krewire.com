package mcp

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/krewire/ui/web/components"
)

// ComponentDetail is one .kiw UI component from the authoritative github.com/krewire/ui/web/components catalog.
//
// list_components returns the canonical metadata fields. get_component returns
// the same fields plus implementation guidance (Template, Install, Usage,
// RequiredComponents).
type ComponentDetail struct {
	Name           string            `json:"name"`
	Category       string            `json:"category"`
	Description    string            `json:"description"`
	File           string            `json:"file"`
	Props          []string          `json:"props,omitempty"`
	Defaults       map[string]string `json:"defaults,omitempty"`
	Dependencies   []string          `json:"dependencies,omitempty"`
	Styles         bool              `json:"styles"`
	Script         bool              `json:"script"`
	Preview        string            `json:"preview"`
	MetadataStatus string            `json:"metadata_status"` // "complete" or "source_only"

	// Implementation guidance, populated by get_component only.
	Template           string   `json:"template,omitempty"`
	Install            string   `json:"install,omitempty"`
	Usage              string   `json:"usage,omitempty"`
	RequiredComponents []string `json:"required_components,omitempty"`
}

// CatalogInfo records which github.com/krewire/ui source the catalog was built from and
// whether it matches the pinned lock (components.lock.json).
type CatalogInfo struct {
	Source          string   `json:"source"`
	UIVersion       string   `json:"ui_version"`
	UIRevision      string   `json:"ui_revision"`
	ManifestVersion int      `json:"manifest_version"`
	Components      int      `json:"components"`
	SourceOnly      int      `json:"source_only"`
	ParityVerified  bool     `json:"parity_verified"`
	Drift           []string `json:"drift,omitempty"`
}

// ComponentCatalog is the in-memory catalog generated from github.com/krewire/ui at build time.
type ComponentCatalog struct {
	mu         sync.RWMutex
	info       CatalogInfo
	components map[string]ComponentDetail
}

// NewComponentCatalog builds the catalog from the linked github.com/krewire/ui module.
// Every embedded .kiw file is included; files without authored metadata are
// listed with metadata_status "source_only" rather than silently omitted.
func NewComponentCatalog() *ComponentCatalog {
	c := &ComponentCatalog{components: make(map[string]ComponentDetail)}
	c.load()
	return c
}

func (c *ComponentCatalog) load() {
	pinned, perr := PinnedComponentLock()
	live, lerr := BuildComponentLock(pinned.UIRevision)

	for _, lc := range live.Components {
		if lc.SHA256 == "" {
			continue // metadata without source cannot be used
		}
		d := ComponentDetail{Name: lc.Name, Category: lc.Category, File: lc.File, MetadataStatus: "source_only",
			Description: "No authored metadata in github.com/krewire/ui/web/components; read the template via get_component."}
		if meta, ok := components.Registry[lc.Name]; ok {
			d = ComponentDetail{
				Name:           meta.Name,
				Category:       meta.Category,
				Description:    meta.Description,
				File:           meta.File,
				Props:          meta.Props,
				Defaults:       meta.Defaults,
				Dependencies:   meta.Dependencies,
				Styles:         meta.Styles,
				Script:         meta.Script,
				Preview:        meta.Preview,
				MetadataStatus: "complete",
			}
		}
		c.components[strings.ToLower(d.Name)] = d
	}

	info := CatalogInfo{
		Source:          componentSource,
		UIVersion:       live.UIVersion,
		UIRevision:      pinned.UIRevision,
		ManifestVersion: live.ManifestVersion,
		Components:      len(c.components),
	}
	for _, d := range c.components {
		if d.MetadataStatus != "complete" {
			info.SourceOnly++
		}
	}
	switch {
	case perr != nil:
		info.Drift = []string{perr.Error()}
	case lerr != nil:
		info.Drift = []string{lerr.Error()}
	default:
		info.Drift = DiffComponentLock(pinned, live)
	}
	info.ParityVerified = len(info.Drift) == 0
	c.info = info
}

// Info returns the catalog provenance and parity status.
func (c *ComponentCatalog) Info() CatalogInfo {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.info
}

// Count returns the total number of components in the catalog.
func (c *ComponentCatalog) Count() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.components)
}

// List returns components optionally filtered by category (case-insensitive), sorted by name.
func (c *ComponentCatalog) List(category string) []ComponentDetail {
	c.mu.RLock()
	defer c.mu.RUnlock()

	out := []ComponentDetail{}
	catFilter := strings.TrimSpace(category)
	for _, comp := range c.components {
		if catFilter == "" || strings.EqualFold(comp.Category, catFilter) {
			out = append(out, comp)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get returns one component with its canonical metadata plus implementation
// guidance: template source, install command, usage example, and the full set
// of components the install brings in.
func (c *ComponentCatalog) Get(name string) (*ComponentDetail, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	key := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".kiw")
	comp, ok := c.components[key]
	if !ok {
		return nil, fmt.Errorf("component %q not found in the Krewire UI catalog (%d components; use list_components)", name, len(c.components))
	}
	if body, err := components.Get(comp.Name); err == nil {
		comp.Template = string(body)
	}
	comp.Install = "krew add ui/" + strings.ToLower(comp.Name)
	comp.Usage = comp.Preview
	if comp.Usage == "" {
		comp.Usage = "<" + comp.Name + "></" + comp.Name + ">"
	}
	if deps, err := components.Resolve(comp.Name); err == nil {
		comp.RequiredComponents = deps
	} else {
		comp.RequiredComponents = []string{comp.Name}
	}
	return &comp, nil
}

// Categories returns the unique set of categories in the catalog.
func (c *ComponentCatalog) Categories() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	seen := make(map[string]bool)
	cats := []string{}
	for _, comp := range c.components {
		if !seen[comp.Category] {
			seen[comp.Category] = true
			cats = append(cats, comp.Category)
		}
	}
	sort.Strings(cats)
	return cats
}
