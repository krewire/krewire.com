package mcp

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed ecosystem.json
var ecosystemData []byte

// EcosystemManifest represents the authoritative source of truth for the Krewire SDLC ecosystem.
type EcosystemManifest struct {
	ManifestVersion        string             `json:"manifest_version"`
	LastVerified           string             `json:"last_verified"`
	SourceRevision         string             `json:"source_revision"`
	ArchitectureLayerCount int                `json:"architecture_layer_count"`
	Repositories           []RepoInfo         `json:"repositories"`
	ArchitectureRules      []ArchitectureRule `json:"architecture_rules"`
}

// RepoInfo documents a repository in the Krewire digital SDLC ecosystem.
type RepoInfo struct {
	Name         string   `json:"name"`
	Layer        int      `json:"layer"` // 0 to 5
	Role         string   `json:"role"`
	Description  string   `json:"description"`
	CanonicalURL string   `json:"canonical_url"`
	Visibility   string   `json:"visibility"` // "public" or "private"
	Status       string   `json:"status"`     // "active", "experimental", "archived", "retired"
	Modules      []string `json:"modules,omitempty"`
	Invariants   []string `json:"invariants,omitempty"`
}

// ArchitectureRule represents a core engineering invariant.
type ArchitectureRule struct {
	ID          string `json:"id"`
	Pillar      string `json:"pillar"` // "S1: Secure", "S2: Sustainable", "S3: Scalable"
	Title       string `json:"title"`
	Description string `json:"description"`
	Enforcement string `json:"enforcement"`
}

var manifest = loadManifest()

func loadManifest() EcosystemManifest {
	var m EcosystemManifest
	if err := json.Unmarshal(ecosystemData, &m); err != nil {
		panic(fmt.Sprintf("corrupt ecosystem.json: %v", err))
	}
	return m
}

// GetEcosystemManifest returns the full versioned ecosystem manifest with provenance metadata.
func GetEcosystemManifest() EcosystemManifest {
	return manifest
}

// GetEcosystem returns the authoritative breakdown of the 12 Krewire repositories.
func GetEcosystem() []RepoInfo {
	return manifest.Repositories
}

// GetArchitectureRules returns the immutable 6-Layer Pyramid rules and Three Pillars (3S) filters.
func GetArchitectureRules() []ArchitectureRule {
	return manifest.ArchitectureRules
}

// LayeringEvaluation represents the result of validating a proposed import or peer connection.
type LayeringEvaluation struct {
	Allowed     bool   `json:"allowed"`
	FromRepo    string `json:"from_repo"`
	FromLayer   int    `json:"from_layer"`
	ToRepo      string `json:"to_repo"`
	ToLayer     int    `json:"to_layer"`
	Explanation string `json:"explanation"`
	Rule        string `json:"rule"`
}

var repoLayerMap = map[string]int{
	"stdlib":            0,
	"pkg/model":         1,
	"model":             1,
	"pkg/lifecycle":     1,
	"lifecycle":         1,
	"pkg/errs":          1,
	"errs":              1,
	"pkg/version":       1,
	"version":           1,
	"krewire":           2,
	"hub":               2,
	"tui":               2,
	"ui":                2,
	"pkg/web":           2,
	"pkg/orm":           2,
	"pkg/cache":         2,
	"pkg/sec":           2,
	"agent":             3,
	"krew":              3,
	"cloud":             4,
	"auth":              4,
	"dash":              5,
	"internal":          5,
	"krewire.com":       5,
	"krewire.github.io": 5,
}

// CheckLayering validates whether an import from one repo/package to another satisfies the 6-Layer Pyramid.
func CheckLayering(from, to string) LayeringEvaluation {
	fromLayer, hasFrom := repoLayerMap[from]
	if !hasFrom {
		fromLayer = 2 // default to domain library
	}
	toLayer, hasTo := repoLayerMap[to]
	if !hasTo {
		toLayer = 2
	}

	if from == to {
		return LayeringEvaluation{
			Allowed:     true,
			FromRepo:    from,
			FromLayer:   fromLayer,
			ToRepo:      to,
			ToLayer:     toLayer,
			Explanation: "Same module/repository internal import is permitted.",
			Rule:        "INTERNAL-PACKAGE-IMPORT",
		}
	}

	if fromLayer < toLayer {
		return LayeringEvaluation{
			Allowed:     false,
			FromRepo:    from,
			FromLayer:   fromLayer,
			ToRepo:      to,
			ToLayer:     toLayer,
			Explanation: fmt.Sprintf("Upward dependency violation: Layer %d (%s) cannot import higher Layer %d (%s).", fromLayer, from, toLayer, to),
			Rule:        "RULE-PYRAMID-DOWNWARD",
		}
	}

	if fromLayer == toLayer && (fromLayer == 4 || fromLayer == 5) {
		return LayeringEvaluation{
			Allowed:     false,
			FromRepo:    from,
			FromLayer:   fromLayer,
			ToRepo:      to,
			ToLayer:     toLayer,
			Explanation: fmt.Sprintf("Zero peer coupling violation: Sibling platforms at Layer %d (%s and %s) must not import each other. Use API Gateways or token federation.", fromLayer, from, to),
			Rule:        "RULE-ZERO-PEER-COUPLING",
		}
	}

	return LayeringEvaluation{
		Allowed:     true,
		FromRepo:    from,
		FromLayer:   fromLayer,
		ToRepo:      to,
		ToLayer:     toLayer,
		Explanation: fmt.Sprintf("Valid downward dependency: Layer %d imports Layer %d.", fromLayer, toLayer),
		Rule:        "RULE-PYRAMID-DOWNWARD",
	}
}

// CLICommandInfo documents a developer CLI command in krew.
type CLICommandInfo struct {
	Command     string `json:"command"`
	Description string `json:"description"`
	Usage       string `json:"usage"`
	Layer       int    `json:"layer"`
}

// GetCLICommands returns the canonical developer CLI command dictionary for krew.
func GetCLICommands() []CLICommandInfo {
	return []CLICommandInfo{
		{Command: "krew chat", Description: "Start an interactive AI coding session in the terminal", Usage: "krew chat", Layer: 3},
		{Command: "krew agent", Description: "Execute an autonomous coding or SDLC task headless to completion", Usage: "krew agent \"<task>\"", Layer: 3},
		{Command: "krew new", Description: "Scaffold a new project in a new directory (app, site, book, cli, worker, service)", Usage: "krew new <name> [--site|--book|--cli]", Layer: 3},
		{Command: "krew dev", Description: "Start live development server with hot-reload and asset pipelines", Usage: "krew dev [--port 8080]", Layer: 3},
		{Command: "krew build", Description: "Build project into single standalone CGO-free binary or static SSG bundle", Usage: "krew build [--minify] [--output .krewire/build]", Layer: 3},
		{Command: "krew run", Description: "Execute a runnable target or run an arbitrary Go file with framework runtime support", Usage: "krew run [task|file.go]", Layer: 3},
		{Command: "krew test", Description: "Run tests across all modules in current workspace with quality gates", Usage: "krew test [-v]", Layer: 3},
		{Command: "krew verify", Description: "Execute reproducible quality gates and produce evidence-backed verification record", Usage: "krew verify [--json]", Layer: 3},
		{Command: "krew add", Description: "Add a plugin, driver, or Pop-Brutalist UI component into project", Usage: "krew add ui/Button", Layer: 3},
		{Command: "krew dash", Description: "Launch local developer dashboard, services, logs, and sandbox", Usage: "krew dash", Layer: 3},
		{Command: "krew make", Description: "Generate a component, page, model, migration, seeder, or service", Usage: "krew make component <Name>", Layer: 3},
		{Command: "krew pkg", Description: "Manage standalone .kiw component packages: init, pack, add, list, export", Usage: "krew pkg pack [dir]", Layer: 3},
		{Command: "krew auth", Description: "Manage developer authentication: login, logout, token status", Usage: "krew auth login --token <token>", Layer: 3},
	}
}

// GenerateMigrationTemplate returns a Laravel-style Go code-first database migration template.
func GenerateMigrationTemplate(tableName, migrationName string) string {
	if migrationName == "" {
		migrationName = "create_" + tableName + "_table"
	}
	return fmt.Sprintf(`package migrations

import (
	"context"
	"github.com/krewire/krewire/orm/migrate"
	"github.com/krewire/krewire/orm/schema"
)

func init() {
	migrate.Register("%s", migrate.Migration{
		Up: func(ctx context.Context, s *schema.Builder) error {
			return s.CreateTable("%s", func(t *schema.Table) {
				t.ID()
				t.String("name", 255).NotNull()
				t.Timestamps()
			})
		},
		Down: func(ctx context.Context, s *schema.Builder) error {
			return s.DropTableIfExists("%s")
		},
	})
}
`, migrationName, tableName, tableName)
}

// ScaffoldKrewireYAML generates a canonical krewire.yaml declarative configuration.
func ScaffoldKrewireYAML(workload, projectName string) string {
	if projectName == "" {
		projectName = "my-krewire-project"
	}
	if workload == "" {
		workload = "app"
	}

	return fmt.Sprintf(`project:
  name: %q
  version: "0.1.0"
  workload: %q

app:
  port: 8080
  host: "127.0.0.1"

database:
  driver: "sqlite"
  dsn: "file:data.db?cache=shared&mode=rwc"

auto_assets:
  bundle: true
  minify: true
`, projectName, workload)
}
