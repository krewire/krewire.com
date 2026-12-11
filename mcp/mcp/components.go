package mcp

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/krewire/ui/components"
)

// ComponentDetail represents a complete clean, modern .kiw UI component definition from the authoritative catalog.
type ComponentDetail struct {
	Name         string            `json:"name"`
	Category     string            `json:"category"`
	Description  string            `json:"description"`
	File         string            `json:"file"`
	Props        []string          `json:"props,omitempty"`
	Defaults     map[string]string `json:"defaults,omitempty"`
	Dependencies []string          `json:"dependencies,omitempty"`
	Styles       bool              `json:"styles"`
	Script       bool              `json:"script"`
	Preview      string            `json:"preview"`
	Template     string            `json:"template,omitempty"`
}

// CatalogInfo records which krewire/ui source the catalog was built from.
type CatalogInfo struct {
	Source          string `json:"source"`
	UIVersion       string `json:"ui_version"`
	ManifestVersion int    `json:"manifest_version"`
	Components      int    `json:"components"`
}

// Info returns the catalog provenance.
func (c *ComponentCatalog) Info() CatalogInfo {
	return CatalogInfo{Source: "github.com/krewire/ui/components", UIVersion: components.Version(), ManifestVersion: c.manifestVer, Components: c.Count()}
}

// ComponentCatalog provides the authoritative 66-component catalog of Krewire UI (.kiw) components.
type ComponentCatalog struct {
	mu          sync.RWMutex
	manifestVer int
	components  map[string]ComponentDetail
}

// NewComponentCatalog initializes the UI component registry from the authoritative Krewire UI source.
func NewComponentCatalog() *ComponentCatalog {
	c := &ComponentCatalog{
		manifestVer: 1,
		components:  make(map[string]ComponentDetail),
	}
	c.load()
	return c
}

func (c *ComponentCatalog) load() {
	for name, meta := range components.Registry {
		c.components[strings.ToLower(name)] = ComponentDetail{
			Name:         meta.Name,
			Category:     meta.Category,
			Description:  meta.Description,
			File:         meta.File,
			Props:        meta.Props,
			Defaults:     meta.Defaults,
			Dependencies: meta.Dependencies,
			Styles:       meta.Styles,
			Script:       meta.Script,
			Preview:      meta.Preview,
		}
	}
}

// Count returns the total number of components in the catalog.
func (c *ComponentCatalog) Count() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.components)
}

// List returns components optionally filtered by category, sorted by name.
func (c *ComponentCatalog) List(category string) []ComponentDetail {
	c.mu.RLock()
	defer c.mu.RUnlock()

	var out []ComponentDetail
	catFilter := strings.ToLower(strings.TrimSpace(category))
	for _, comp := range c.components {
		if catFilter == "" || strings.ToLower(comp.Category) == catFilter {
			out = append(out, comp)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

// Get returns component details by name, including raw .kiw template source if available.
func (c *ComponentCatalog) Get(name string) (*ComponentDetail, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	key := strings.ToLower(strings.TrimSpace(name))
	key = strings.TrimSuffix(key, ".kiw")

	comp, ok := c.components[key]
	if !ok {
		return nil, fmt.Errorf("component %q not found in Krewire UI catalog (66 components available)", name)
	}

	// Fetch raw template markup from embedded UI filesystem
	if body, err := components.Get(comp.Name); err == nil {
		comp.Template = string(body)
	}

	return &comp, nil
}

// Categories returns the unique set of categories in the catalog.
func (c *ComponentCatalog) Categories() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	seen := make(map[string]bool)
	var cats []string
	for _, comp := range c.components {
		if !seen[comp.Category] {
			seen[comp.Category] = true
			cats = append(cats, comp.Category)
		}
	}
	sort.Strings(cats)
	return cats
}
