package mcp

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestEcosystemManifest_IsValid(t *testing.T) {
	if errs := ValidateManifest(GetEcosystemManifest(), time.Now()); len(errs) > 0 {
		t.Fatalf("ecosystem.json is invalid:\n  %s", strings.Join(errs, "\n  "))
	}
}

func TestEcosystemManifest_ValidationCatchesBadEntries(t *testing.T) {
	m := GetEcosystemManifest()
	m.Repositories = append([]RepoInfo(nil), m.Repositories...)
	m.Repositories = append(m.Repositories,
		RepoInfo{Name: "ghost", Layer: 9, Role: "x", CanonicalURL: "https://example.com/ghost", Visibility: "secret", Status: "zombie", Disclosure: "all", Modules: []string{"b", "a"}},
		RepoInfo{Name: "vault", Layer: 4, Role: "x", CanonicalURL: "https://github.com/krewire/vault", Visibility: "private", Status: "active", Disclosure: "full"},
		m.Repositories[0],
	)
	m.LastVerified = time.Now().Add(48 * time.Hour).Format(time.RFC3339)
	errs := strings.Join(ValidateManifest(m, time.Now()), "\n")
	for _, want := range []string{"layer 9", "unknown status", "unknown visibility", "unknown disclosure", "canonical_url", "modules must be sorted", "requires explicit approval", "duplicate repository", "in the future"} {
		if !strings.Contains(errs, want) {
			t.Errorf("validation missed %q in:\n%s", want, errs)
		}
	}
}

func TestEcosystem_ToolAndResourceReturnIdenticalData(t *testing.T) {
	srv := NewServer(createTestIndexer())
	res, rpcErr := callToolRPC(t, srv, "get_ecosystem", `{}`)
	if rpcErr != nil || res["isError"] != false {
		t.Fatalf("get_ecosystem: %v %v", rpcErr, res)
	}
	resp := srv.HandleRequest(context.Background(), Request{JSONRPC: "2.0", ID: 1, Method: "resources/read", Params: json.RawMessage(`{"uri":"krewire://ecosystem"}`)})
	text := resp.Result.(map[string]any)["contents"].([]map[string]any)[0]["text"].(string)
	var fromResource any
	if err := json.Unmarshal([]byte(text), &fromResource); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res["structuredContent"], fromResource) {
		t.Fatal("get_ecosystem and krewire://ecosystem disagree")
	}
	sc := res["structuredContent"].(map[string]any)
	for _, k := range []string{"manifest_version", "last_verified", "source_revision", "inventory_source", "disclosure_policy"} {
		if s, _ := sc[k].(string); s == "" {
			t.Errorf("response lacks provenance field %q", k)
		}
	}
}

func TestEcosystem_PublicViewWithholdsPrivateDetails(t *testing.T) {
	full := map[string]RepoInfo{}
	for _, r := range GetEcosystemManifest().Repositories {
		full[r.Name] = r
	}
	for _, r := range PublicEcosystemManifest().Repositories {
		src := full[r.Name]
		if src.Disclosure == "summary" {
			if r.Description != "" || r.Modules != nil || r.Invariants != nil {
				t.Errorf("%s: summary entry leaks withheld fields", r.Name)
			}
			if r.Role == "" || r.Status == "" || r.Visibility == "" || r.CanonicalURL == "" {
				t.Errorf("%s: summary entry lost identity fields", r.Name)
			}
		} else if !reflect.DeepEqual(r, src) {
			t.Errorf("%s: full entry altered", r.Name)
		}
		if r.Visibility == "private" && src.Disclosure != "summary" {
			t.Errorf("%s: private repository is fully disclosed", r.Name)
		}
	}
}

func baseInventory() (EcosystemManifest, Inventory) {
	m := EcosystemManifest{Repositories: []RepoInfo{
		{Name: "krew", Visibility: "public", Status: "active", Modules: []string{"cli", "core"}},
		{Name: "old", Visibility: "public", Status: "retired"},
	}}
	inv := Inventory{Repositories: []InventoryRepo{{Name: "krew", Visibility: "public", Modules: []string{"cli", "core"}}}}
	return m, inv
}

func TestDiffInventory_Scenarios(t *testing.T) {
	cases := map[string]struct {
		mutate func(*EcosystemManifest, *Inventory)
		want   []string
	}{
		"in sync": {func(*EcosystemManifest, *Inventory) {}, nil},
		"added": {func(_ *EcosystemManifest, i *Inventory) {
			i.Repositories = append(i.Repositories, InventoryRepo{Name: "new", Visibility: "public"})
		}, []string{"added: \"new\""}},
		"removed":    {func(_ *EcosystemManifest, i *Inventory) { i.Repositories = nil }, []string{"removed: \"krew\""}},
		"archived":   {func(_ *EcosystemManifest, i *Inventory) { i.Repositories[0].Archived = true }, []string{"archived: \"krew\" is archived upstream"}},
		"renamed":    {func(_ *EcosystemManifest, i *Inventory) { i.Repositories[0].Name = "krew-cli" }, []string{"removed: \"krew\"", "added: \"krew-cli\"", "renamed?"}},
		"visibility": {func(_ *EcosystemManifest, i *Inventory) { i.Repositories[0].Visibility = "private" }, []string{"visibility: \"krew\""}},
		"module added upstream": {func(_ *EcosystemManifest, i *Inventory) {
			i.Repositories[0].Modules = []string{"cli", "core", "version"}
		}, []string{"krew/version has a go.mod upstream"}},
		"module removed upstream": {func(_ *EcosystemManifest, i *Inventory) { i.Repositories[0].Modules = []string{"cli"} }, []string{"krew/core is in the manifest"}},
		"unreadable tree":         {func(_ *EcosystemManifest, i *Inventory) { i.Repositories[0].Modules = nil }, nil},
	}
	for name, tc := range cases {
		m, inv := baseInventory()
		tc.mutate(&m, &inv)
		drift := DiffInventory(m, inv)
		joined := strings.Join(drift, "\n")
		if len(tc.want) == 0 && len(drift) != 0 {
			t.Errorf("%s: unexpected drift %v", name, drift)
		}
		for _, w := range tc.want {
			if !strings.Contains(joined, w) {
				t.Errorf("%s: drift %v lacks %q", name, drift, w)
			}
		}
	}
}

// TestEcosystemInventory compares the manifest with an organization snapshot:
// $KREWIRE_INVENTORY when set (nightly, from scripts/py/ecosystem-inventory.py),
// otherwise the reviewed snapshot in testdata.
func TestEcosystemInventory(t *testing.T) {
	path := os.Getenv("KREWIRE_INVENTORY")
	if path == "" {
		path = "testdata/ecosystem-inventory.json"
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var inv Inventory
	if err := json.Unmarshal(b, &inv); err != nil {
		t.Fatal(err)
	}
	if drift := DiffInventory(GetEcosystemManifest(), inv); len(drift) > 0 {
		t.Fatalf("ecosystem.json drifted from %s (%s):\n  %s\nupdate ecosystem.json and last_verified after review", path, inv.GeneratedAt, strings.Join(drift, "\n  "))
	}
}

func TestCheckLayering_UsesManifest(t *testing.T) {
	cases := []struct {
		from, to string
		allowed  bool
		rule     string
	}{
		{"krew", "krewire", true, "RULE-PYRAMID-DOWNWARD"},
		{"krewire", "krew", false, "RULE-PYRAMID-DOWNWARD"},
		{"model", "krewire", false, "RULE-PYRAMID-DOWNWARD"},
		{"cloud", "auth", false, "RULE-ZERO-PEER-COUPLING"},
		{"dash", "cloud", true, "RULE-PYRAMID-DOWNWARD"},
		{"ui", "ui", true, "INTERNAL-PACKAGE-IMPORT"},
	}
	for _, tc := range cases {
		ev, err := CheckLayering(tc.from, tc.to)
		if err != nil || ev.Allowed != tc.allowed || ev.Rule != tc.rule {
			t.Errorf("%s -> %s = %+v, %v", tc.from, tc.to, ev, err)
		}
	}
	for _, r := range GetEcosystemManifest().Repositories {
		if _, err := CheckLayering(r.Name, "stdlib"); err != nil {
			t.Errorf("manifest repository %s is unknown to CheckLayering", r.Name)
		}
	}
	if _, err := CheckLayering("left-pad", "krewire"); err == nil {
		t.Error("unknown names must be rejected")
	}
}
