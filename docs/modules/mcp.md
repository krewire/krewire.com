# `mcp` (`github.com/krewire/krewire.com/mcp`)

## Purpose & Workspace Role

The `mcp` module implements Krewire's public **remote documentation MCP server**, served at `https://krewire.com/mcp/*` (HTTP+SSE and stateless JSON-RPC) and runnable locally over `--stdio`. It negotiates MCP protocol versions `2025-06-18`, `2025-03-26`, and `2024-11-05`. It is distinct from the local developer MCP in `krewire/krew` (`krew mcp`, `krew_*` tools); the two share no tools.

The public contract (tools, arguments, results, error categories, endpoints, limits) is documented in `content/{en,id}/docs/02-getting-started/08-mcp-server.md`; `guide_test.go` fails when that guide drifts from the advertised surface.

---

## Layout

- `mcp/mcp/` — library:
  - `server.go` — JSON-RPC dispatch, `initialize` negotiation, resources, prompts.
  - `tools.go` — tool registry (single source for `tools/list` and `tools/call`), typed result DTOs.
  - `contract.go` — protocol versions, error categories (`invalid_arguments`, `not_found`, `unavailable`, `resource_limit`, `internal`), reflection-derived `outputSchema`.
  - `docs.go`, `search.go` — documentation index with readiness/provenance (`IndexInfo`) and lexical, field-weighted search with bounded excerpts.
  - `components.go`, `catalog_lock.go`, `components.lock.json` — UI catalog compiled from `pkg.krewire.com/go/ui/components` (`ui/components` of `krewire/go`, formerly `krewire/ui`) and pinned to a `krewire/go` revision (`go generate ./mcp/...`).
  - `ecosystem.go`, `ecosystem.json` — versioned ecosystem manifest, disclosure policy, inventory drift checks, manifest-driven layering rules.
  - `http.go`, `stdio.go` — transports (bounded sessions, queues, bodies; `/mcp/health` liveness, `/mcp/ready` readiness).
  - `security.go` — optional authentication (JWT, PAT, OIDC), SSO handlers (`/mcp/sso/oidc/*`, `/mcp/sso/saml/*`), license tiering, RBAC tool gating, per-tier rate limiting, and audit logging (`SecurityConfig`, `SecurityConfigFromEnv()`).
  - `testdata/contract/` — protocol conformance fixture (run over direct, stdio, HTTP, and SSE) and golden contract snapshot.
- `mcp/krewire-mcp-server/` — daemon (`run()`), documentation fail-fast policy (`-allow-degraded` to opt out), transport limit flags.

---

## Core Concepts & APIs

### MCP Server & JSON-RPC Dispatch (`server.go`)

- **`Server`** & **`NewServer(docs *DocIndexer) *Server`**: Handles JSON-RPC 2.0 `Request`s via `HandleRequest(ctx, req) *Response` (returning `nil` for `notifications/*`).
- **Supported Methods**: `initialize`, `ping`, `resources/list`, `resources/read`, `prompts/list`, `prompts/get`, `tools/list`, `tools/call`.
- **Resources**:
  - `krewire://docs/toc` — Documentation table of contents (`en`).
  - `krewire://ecosystem` — Authoritative repository & layer breakdown (`GetEcosystem`).
  - `krewire://components` — clean, modern `.kiw` component catalog.
  - `krewire://rules` — 6-Layer Pyramid and Three Pillars invariants (`GetArchitectureRules`).
- **Prompts**: `krewire-architect`, `kui-component-builder`, `krewire-migrator`.
- **Tools (11 total)**: `search_docs`, `get_doc`, `list_docs`, `list_components`, `get_component`, `get_ecosystem`, `get_architecture_rules`, `check_layering_rule`, `generate_migration`, `scaffold_project_config`, `get_cli_commands`.

### Documentation Indexer (`docs.go`)

- **`DocIndexer`** & **`NewDocIndexer(contentFS fs.FS) (*DocIndexer, error)`**: Walks markdown files, parses YAML frontmatter (`title`, `description`, `tags`), normalizes paths (`CleanPath` strips numeric prefixes like `02-`), and builds canonical `https://krewire.com/docs/...` and `https://krewire.com/id/docs/...` URLs.
- **`(*DocIndexer).Search(query, locale, limit)`**: Tokenizes queries and scores matches across title (`+15`), tags (`+10`), description (`+8`), path (`+6`), and body occurrences (`+2` per hit, capped), returning `[]SearchResult` with excerpts.
- **`(*DocIndexer).Get(rawPath, locale)`** & **`(*DocIndexer).List(locale)`**: Resolves full paths, clean paths, directory indexes (`00-index`), and full URLs.

### Component Catalog & Ecosystem Helpers (`components.go`, `ecosystem.go`)

- **`ComponentCatalog`** & **`NewComponentCatalog()`**: Seeds metadata, props, variants, and `.kiw` examples for `Button`, `Card`, `Badge`, `Modal`, `Input`, `Navbar`, `Terminal`, `Alert`, and `Tabs`, exposed via `List(category)` and `Get(name)`.
- **`CheckLayering(from, to string) LayeringEvaluation`**: Validates downward-only imports (`Layer N -> Layer < N`) and lateral peer independence at Layers 4 and 5.
- **`GenerateMigrationTemplate`**, **`ScaffoldKrewireYAML`**, **`GetCLICommands`**: Code-generation and CLI reference helpers.

### Transports (`http.go`, `stdio.go`) & Security (`security.go`)

- **`HTTPTransport`** & **`NewHTTPTransport(srv *Server)`**: `Mount(mux, "/mcp")` attaches one unified endpoint at `/mcp` — POST carries JSON-RPC (asynchronous SSE dispatch when `sessionId` is present, synchronous JSON-RPC response otherwise) and GET with `Accept: text/event-stream` opens the SSE stream (15s keepalive pings plus `event: endpoint`). Plain GET returns endpoint metadata and `/mcp/health` reports readiness. The legacy `/mcp/sse` and `/mcp/message` routes stay mounted as backward-compatible aliases.
- **`SecurityConfig`** & **`SecurityConfigFromEnv()`**: Optional governance layer powered by `pkg.krewire.com/go/mcp/auth` and `pkg.krewire.com/go/mcp/server`. Supports Bearer JWT (`MCP_JWT_SECRET`), PAT (`MCP_ALLOW_PAT=1`), OIDC SSO (`MCP_OIDC_*`), SAML 2.0 SSO (`MCP_SAML_*`), strict auth (`MCP_REQUIRE_AUTH=1`), policy enforcement (`MCP_ENFORCE_POLICY=1`), per-tier rate limiting, RBAC tool gating, and audit logging.
- **`StdioTransport`** & **`NewStdioTransport(srv, in, out)`**: Line-delimited JSON-RPC over `stdin`/`stdout` supporting payloads up to 4 MB.

---

## Realistic Usage Examples

### Running Locally in Stdio or HTTP Mode

```bash
cd krewire.com/mcp
go run ./krewire-mcp-server --stdio --docs ../content
go run ./krewire-mcp-server --host 127.0.0.1 --port 8088 --docs ../content
```

## Verification

```bash
./scripts/sh/mcp-gates.sh          # isolated workspace, krewire/ui at the pinned revision, race tests, smoke test
UI_DIR=../ui ./scripts/sh/mcp-gates.sh
python3 scripts/py/mcp-smoke.py --url https://krewire.com/mcp   # deployed endpoint (release smoke)
```
