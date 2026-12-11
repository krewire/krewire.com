package mcp

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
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

// CheckLayering validates whether an import from one repo/package to another
// satisfies the layer pyramid. Unknown names are an error, never a guess.
func CheckLayering(from, to string) (LayeringEvaluation, error) {
	fromLayer, hasFrom := repoLayerMap[from]
	if !hasFrom {
		return LayeringEvaluation{}, fmt.Errorf("unknown repository or package %q", from)
	}
	toLayer, hasTo := repoLayerMap[to]
	if !hasTo {
		return LayeringEvaluation{}, fmt.Errorf("unknown repository or package %q", to)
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
		}, nil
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
		}, nil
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
		}, nil
	}

	return LayeringEvaluation{
		Allowed:     true,
		FromRepo:    from,
		FromLayer:   fromLayer,
		ToRepo:      to,
		ToLayer:     toLayer,
		Explanation: fmt.Sprintf("Valid downward dependency: Layer %d imports Layer %d.", fromLayer, toLayer),
		Rule:        "RULE-PYRAMID-DOWNWARD",
	}, nil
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
		{Command: "krew new", Description: "Scaffold a new zero-config project (app, site, book, cli, worker, service, gateway, infra)", Usage: "krew new <name> --site|--app|--book|--cli", Layer: 3},
		{Command: "krew dev", Description: "Start live development server with hot-reload, KrewireCSS/JS, and auto shape detection", Usage: "krew dev", Layer: 3},
		{Command: "krew build", Description: "Build project into a standalone CGO-free binary or static site/book bundle (.krewire/build)", Usage: "krew build [--target site|book|wasm|binary] [--minify]", Layer: 3},
		{Command: "krew serve", Description: "Preview the compiled static build over HTTP", Usage: "krew serve --addr :3000", Layer: 3},
		{Command: "krew run", Description: "Run the application or an arbitrary Go file", Usage: "krew run [task|file.go]", Layer: 3},
		{Command: "krew test", Description: "Run Go tests across all modules in the workspace", Usage: "krew test [-v]", Layer: 3},
		{Command: "krew verify", Description: "Run quality gates (gofmt, go vet, go test, CGO_ENABLED=0 build)", Usage: "krew verify [--json]", Layer: 3},
		{Command: "krew make", Description: "Generate a component, page, model, migration, seeder, or handler", Usage: "krew make component <Name>", Layer: 3},
		{Command: "krew ui", Description: "Browse and manage Krewire UI .kiw components (list, info, add, vendor, diff)", Usage: "krew ui list", Layer: 3},
		{Command: "krew add", Description: "Add a plugin, hub driver, or UI component into your project", Usage: "krew add ui/Button", Layer: 3},
		{Command: "krew migrate", Description: "Run database migrations for orm/migrate", Usage: "krew migrate", Layer: 3},
		{Command: "krew seed", Description: "Run database seeders", Usage: "krew seed", Layer: 3},
		{Command: "krew worker", Description: "Run background job queue and cron workers", Usage: "krew worker --queue memory", Layer: 3},
		{Command: "krew gateway", Description: "Run declarative API gateway reverse proxy", Usage: "krew gateway --port 8080 --routes '/api=user-service'", Layer: 3},
		{Command: "krew deploy", Description: "Plan or apply deployment targets", Usage: "krew deploy [--target infra --plan]", Layer: 3},
		{Command: "krew doctor", Description: "Diagnose Go toolchain, krew binary, and workspace health", Usage: "krew doctor", Layer: 3},
		{Command: "krew self-update", Description: "Update the krew CLI binary to the latest release", Usage: "krew self-update", Layer: 3},
		{Command: "krew mcp", Description: "Start local developer MCP server over stdio or HTTP/SSE", Usage: "krew mcp --stdio", Layer: 3},
		{Command: "krew chat", Description: "Start an interactive AI coding session in the terminal", Usage: "krew chat", Layer: 3},
		{Command: "krew agent", Description: "Execute a coding task headless to completion", Usage: "krew agent \"<task>\"", Layer: 3},
	}
}

// PackageRecommendation guides external developers on which Krewire modules and CLI
// commands to use for their own project goal.
type PackageRecommendation struct {
	Goal         string   `json:"goal"`
	Workload     string   `json:"workload"`
	ScaffoldCmd  string   `json:"scaffold_cmd"`
	DevCmd       string   `json:"dev_cmd"`
	BuildCmd     string   `json:"build_cmd"`
	GoModules    []string `json:"go_modules"`
	DirectoryTip string   `json:"directory_tip"`
	ZeroConfig   string   `json:"zero_config_note"`
}

// RecommendPackages returns practical Go modules, CLI commands, and layout guidance
// for a developer's stated project goal.
func RecommendPackages(goal string) PackageRecommendation {
	g := strings.ToLower(goal)
	rec := PackageRecommendation{
		Goal:       goal,
		ZeroConfig: "Zero configuration: krew infers project name, .krewire/build output, hybrid /docs mounts, and content/<locale>/docs i18n automatically from directory conventions.",
	}

	switch {
	case strings.Contains(g, "book") || strings.Contains(g, "doc") || strings.Contains(g, "manual"):
		rec.Workload = "book"
		rec.ScaffoldCmd = "krew new my-docs --book"
		rec.DevCmd = "krew dev"
		rec.BuildCmd = "krew build --target book"
		rec.GoModules = []string{
			"github.com/krewire/krewire/book",
			"github.com/krewire/krewire/markdown",
		}
		rec.DirectoryTip = "Put numbered Markdown chapters in content/ (or content/en/docs and content/id/docs for bilingual docs). Add pages/index.kiw to mount docs at /docs automatically."

	case strings.Contains(g, "site") || strings.Contains(g, "landing") || strings.Contains(g, "blog") || strings.Contains(g, "static"):
		rec.Workload = "site"
		rec.ScaffoldCmd = "krew new my-site --site"
		rec.DevCmd = "krew dev"
		rec.BuildCmd = "krew build --target site"
		rec.GoModules = []string{
			"github.com/krewire/ui/components",
			"github.com/krewire/ui/kiw",
			"github.com/krewire/ui/styles",
			"github.com/krewire/ui/js",
			"github.com/krewire/krewire/web",
		}
		rec.DirectoryTip = "Put routes in pages/*.kiw, shells in layouts/*.kiw, reusable blocks in components/*.kiw, and static files in public/."

	case strings.Contains(g, "cli") || strings.Contains(g, "tui") || strings.Contains(g, "terminal"):
		rec.Workload = "cli"
		rec.ScaffoldCmd = "krew new my-cli --cli"
		rec.DevCmd = "krew run"
		rec.BuildCmd = "CGO_ENABLED=0 go build -ldflags=\"-s -w\" ./..."
		rec.GoModules = []string{
			"github.com/krewire/tui/core",
			"github.com/krewire/tui/term",
			"github.com/krewire/krewire/errs",
		}
		rec.DirectoryTip = "Put CLI entrypoints in cmd/<name>/main.go and command handlers in internal/."

	case strings.Contains(g, "worker") || strings.Contains(g, "queue") || strings.Contains(g, "cron") || strings.Contains(g, "job"):
		rec.Workload = "worker"
		rec.ScaffoldCmd = "krew new my-worker --worker"
		rec.DevCmd = "krew worker --queue memory"
		rec.BuildCmd = "krew build"
		rec.GoModules = []string{
			"github.com/krewire/krewire/lifecycle",
			"github.com/krewire/krewire/resilience",
			"github.com/krewire/krewire/log",
			"github.com/krewire/hub/redis",
		}
		rec.DirectoryTip = "Use lifecycle for graceful SIGINT/SIGTERM draining and resilience for exponential backoff and retries."

	case strings.Contains(g, "gateway") || strings.Contains(g, "proxy"):
		rec.Workload = "gateway"
		rec.ScaffoldCmd = "krew new my-gateway --gateway"
		rec.DevCmd = "krew gateway --port 8080 --routes '/api=http://127.0.0.1:8081'"
		rec.BuildCmd = "krew build"
		rec.GoModules = []string{
			"github.com/krewire/krewire/web",
			"github.com/krewire/krewire/resilience",
			"github.com/krewire/krewire/sec",
		}
		rec.DirectoryTip = "Define reverse-proxy routes via krew gateway --port 8080 --routes '/api=http://127.0.0.1:8081'."

	case strings.Contains(g, "service") || strings.Contains(g, "microservice") || strings.Contains(g, "api"):
		rec.Workload = "service"
		rec.ScaffoldCmd = "krew new my-service --service"
		rec.DevCmd = "krew dev"
		rec.BuildCmd = "CGO_ENABLED=0 go build -ldflags=\"-s -w\" ./..."
		rec.GoModules = []string{
			"github.com/krewire/krewire/web",
			"github.com/krewire/krewire/router",
			"github.com/krewire/krewire/resilience",
			"github.com/krewire/krewire/observe",
			"github.com/krewire/krewire/sec",
		}
		rec.DirectoryTip = "Put HTTP handlers in internal/handler and domain logic in internal/service; wire hub/* drivers as needed."

	default:
		rec.Workload = "app"
		rec.ScaffoldCmd = "krew new my-app --app"
		rec.DevCmd = "krew dev"
		rec.BuildCmd = "krew build"
		rec.GoModules = []string{
			"github.com/krewire/krewire/app",
			"github.com/krewire/krewire/web",
			"github.com/krewire/krewire/orm",
			"github.com/krewire/krewire/sec",
			"github.com/krewire/ui/components",
			"github.com/krewire/hub/sqlite",
		}
		rec.DirectoryTip = "Put Go entrypoints in cmd/ or main.go, .kiw views in pages/ and components/, and domain code in internal/."
	}

	if strings.Contains(g, "postgres") || strings.Contains(g, "pg") {
		rec.GoModules = append(rec.GoModules, "github.com/krewire/hub/postgres")
	}
	if strings.Contains(g, "mysql") {
		rec.GoModules = append(rec.GoModules, "github.com/krewire/hub/mysql")
	}
	if strings.Contains(g, "redis") || strings.Contains(g, "cache") {
		rec.GoModules = append(rec.GoModules, "github.com/krewire/krewire/cache", "github.com/krewire/hub/redis")
	}
	if strings.Contains(g, "tailwind") {
		rec.GoModules = append(rec.GoModules, "github.com/krewire/hub/tailwind")
	}
	return rec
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

// ScaffoldKrewireYAML generates a zero-configuration project starter guide
// (krew new command, directory layout, and starter entrypoint).
func ScaffoldKrewireYAML(workload, projectName string) string {
	if projectName == "" {
		projectName = "my-krewire-project"
	}
	if workload == "" {
		workload = "site"
	}

	return fmt.Sprintf(`# Zero-Configuration Krewire Starter (%s)
# No config file is required. Run:
#   krew new %s --%s
#   cd %s && krew dev
#
# Automatic conventions inferred by krew:
#   - Project name : %s (from go.mod or directory name)
#   - Build output : .krewire/build
#   - Base URL     : /
#   - Hybrid docs  : pages/ + content/ -> /docs automatically
#   - i18n locales : content/<locale>/docs/ discovered automatically
`, workload, projectName, workload, projectName, projectName)
}
