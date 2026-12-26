package mcp

import (
	"io/fs"
	"reflect"
	"strings"
	"testing"

	"github.com/krewire/ui/web/components"
)

const regenerateHint = "regenerate with `go generate ./mcp/...` against the intended krewire/go revision and review the diff"

func TestCatalogParity_PinnedLockMatchesUISource(t *testing.T) {
	pinned, err := PinnedComponentLock()
	if err != nil {
		t.Fatal(err)
	}
	live, err := BuildComponentLock(pinned.UIRevision)
	if err != nil {
		t.Fatal(err)
	}
	if drift := DiffComponentLock(pinned, live); len(drift) > 0 {
		t.Fatalf("component catalog drift against krewire/go %s:\n  %s\n%s", pinned.UIRevision, strings.Join(drift, "\n  "), regenerateHint)
	}
	if len(pinned.UIRevision) != 40 {
		t.Errorf("lock must pin a full git revision, got %q", pinned.UIRevision)
	}
}

func TestCatalogParity_EverySourceFileIsRepresented(t *testing.T) {
	files, _ := fs.Glob(components.FS, "*.kiw")
	if len(files) != 108 {
		t.Errorf("krewire/ui web/components ships %d .kiw files; the catalog contract documents 108 — update this test and the docs together", len(files))
	}
	cat := NewComponentCatalog()
	if cat.Count() != len(files) {
		t.Fatalf("catalog has %d components, source has %d files", cat.Count(), len(files))
	}
	for _, f := range files {
		if _, err := cat.Get(strings.TrimSuffix(f, ".kiw")); err != nil {
			t.Errorf("%s is not represented: %v", f, err)
		}
	}
	info := cat.Info()
	if !info.ParityVerified || info.SourceOnly != 0 {
		t.Errorf("catalog info = %+v", info)
	}
}

func TestCatalogParity_DriftDetection(t *testing.T) {
	base := ComponentLock{Source: componentSource, UIVersion: "1", ManifestVersion: 1, Count: 2, Components: []LockedComponent{
		{Name: "Button", Category: "Atoms", File: "Button.kiw", SHA256: "a", Metadata: true},
		{Name: "Card", Category: "Layout", File: "Card.kiw", SHA256: "b", Metadata: true},
	}}
	clone := func(mut func(*ComponentLock)) ComponentLock {
		c := base
		c.Components = append([]LockedComponent(nil), base.Components...)
		mut(&c)
		return c
	}
	cases := map[string]struct {
		pinned, live ComponentLock
		want         string
	}{
		"missing": {base, clone(func(l *ComponentLock) { l.Components = l.Components[:1] }), "missing:"},
		"unknown": {base, clone(func(l *ComponentLock) {
			l.Components = append(l.Components, LockedComponent{Name: "Chip", SHA256: "c", Metadata: true})
		}), "unknown:"},
		"no source":   {base, clone(func(l *ComponentLock) { l.Components[1].SHA256 = "" }), "unknown:"},
		"duplicate":   {clone(func(l *ComponentLock) { l.Components = append(l.Components, l.Components[0]); l.Count = 3 }), base, "duplicate:"},
		"stale body":  {base, clone(func(l *ComponentLock) { l.Components[0].SHA256 = "changed" }), "stale:"},
		"stale cat":   {base, clone(func(l *ComponentLock) { l.Components[0].Category = "Forms" }), "stale:"},
		"stale ver":   {base, clone(func(l *ComponentLock) { l.UIVersion = "2" }), "stale:"},
		"source only": {base, clone(func(l *ComponentLock) { l.Components[1].Metadata = false }), "source_only:"},
	}
	for name, tc := range cases {
		drift := DiffComponentLock(tc.pinned, tc.live)
		if len(drift) == 0 || !strings.Contains(strings.Join(drift, "\n"), tc.want) {
			t.Errorf("%s: drift = %v, want a %q finding", name, drift, tc.want)
		}
	}
	if d := DiffComponentLock(base, base); len(d) != 0 {
		t.Errorf("identical locks reported drift: %v", d)
	}
}

func TestCatalog_GetMatchesListPlusGuidance(t *testing.T) {
	cat := NewComponentCatalog()
	all := cat.List("")
	for _, entry := range all {
		got, err := cat.Get(strings.ToLower(entry.Name))
		if err != nil {
			t.Fatalf("Get(%s): %v", entry.Name, err)
		}
		if got.Template == "" || got.Install != "krew add ui/"+strings.ToLower(entry.Name) || got.Usage == "" || len(got.RequiredComponents) == 0 {
			t.Errorf("%s: incomplete guidance %+v", entry.Name, got)
		}
		stripped := *got
		stripped.Template, stripped.Install, stripped.Usage, stripped.RequiredComponents = "", "", "", nil
		if !reflect.DeepEqual(stripped, entry) {
			t.Errorf("%s: get_component metadata differs from list entry", entry.Name)
		}
		if entry.Template != "" {
			t.Errorf("%s: list entries must not carry templates", entry.Name)
		}
	}
}

func TestCatalog_CategoryFilterKeepsGlobalCatalog(t *testing.T) {
	cat := NewComponentCatalog()
	total := len(cat.List(""))
	sum := 0
	for _, c := range cat.Categories() {
		sum += len(cat.List(strings.ToUpper(c)))
	}
	if sum != total || len(cat.List("")) != total {
		t.Fatalf("category partitions sum to %d, global catalog %d", sum, total)
	}
}

func TestCatalog_DescriptionClaimsCompletenessOnlyWhenVerified(t *testing.T) {
	srv := NewServer(createTestIndexer())
	if !strings.HasPrefix(componentsSummary(srv), "Lists all 108 ") {
		t.Fatalf("verified catalog summary = %q", componentsSummary(srv))
	}
	srv.components.info.ParityVerified = false
	srv.components.info.Drift = []string{"stale: x"}
	if s := componentsSummary(srv); strings.Contains(s, "all") || !strings.Contains(s, "NOT verified") {
		t.Fatalf("unverified catalog summary = %q", s)
	}
}
