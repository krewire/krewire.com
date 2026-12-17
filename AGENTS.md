# AGENTS.md — krewire.com Landing & Docs Portal

Agent guide for AI agents working inside the `krewire.com` repository.

`krewire.com` is the official public website and documentation portal for Krewire ([https://krewire.com](https://krewire.com)).
It is 100% dogfooded using the ecosystem itself: `project.kind: site`, `.kiw` DSL,
`pages/`, `components/`, `layouts/`, bilingual `content/{en,id}/docs/` (1:1 parity), and built with `krew build`.

## Deployment Invariant

- Production runs via Docker container `krewire-web` (`127.0.0.1:8090:80`) behind host Nginx (port 80 only) and Cloudflare Edge Proxy. Never install origin SSL/ACME certificates.

## Multi-Module Layout

- `mcp`: Public MCP server implementation and daemon (`github.com/krewire/krewire.com/mcp`).
- `examples/todo-app`: Reference fullstack monolith application.
- Coordinated via `go.work` without root `go.mod`.

## Language

- **Write all stored artifacts in English** — pages, components, docs content, commit messages.
- If the human writes in Indonesian or another language, reply in the human's language in chat, but keep all repository files in English.

## Idiomatic Go Directory Structure Standard

All Go repositories and modules in Krewire must follow idiomatic Go layout conventions:

- **No `src/` Directory**: Never place Go source code under a `src/` directory. Packages belong directly at the module/repository root or in domain-named directories so import paths remain clean and concise.

| Directory | Function & Convention |
|---|---|
| `<domain>/` (at repo/module root) | Public, importable library packages (e.g., `orm/`, `router/`, `sec/`). Keep packages cohesive and independently importable. |
| `cmd/<app>/` | Minimal `main` entrypoints for binaries and CLIs (`main.go`). Delegate domain logic to library or `internal/` packages. |
| `internal/` | Private packages whose visibility is enforced by the Go compiler—cannot be imported by external repositories or modules. |
| `testdata/` | Fixtures and sample data for `go test` (automatically ignored by `go build`). |
| `examples/` | Standalone, runnable example applications demonstrating library usage. |
| `docs/` | Technical documentation, architecture decision records, and guides. |
| `templates/` | Scaffolding blueprints and starter templates. |

In multi-module repositories (such as `krewire/`), each top-level domain directory owns its own `go.mod`, coordinated locally via `go.work` with no root `go.mod`.

## Git Commit & Push Convention

- **Commit per Scope**: Group changes logically and create separate commits per scope/module rather than lumping unrelated changes together.
- **Conventional Commits**: Use `<type>(<scope>): <description>` (e.g., `feat(orm): ...`, `fix(router): ...`, `docs(agents): ...`, `chore(docker): ...`).
- **Auto Commit & Push**: Once a task is complete and verified against quality gates, commit changes per scope and push directly to the remote branch (`git push`).

## Quality Gates

Target local Go modules explicitly (since `go.work` also includes sibling `../` repositories):

```bash
gofmt -l .
go vet ./web/... ./mcp/... ./examples/todo-app/...
go test ./web/... ./mcp/... ./examples/todo-app/...
CGO_ENABLED=0 go build ./web/... ./mcp/... ./examples/todo-app/...
```

Portal: `python3 scripts/py/site_smoke.py` (clean isolated `krew build`, route manifest in
`tests/site/manifest.json`, links/anchors/asset versions, search index; `--update-manifest` after
reviewing intended route changes), `python3 -m unittest discover -s scripts/py -p 'test_*.py'`, and
`node --experimental-websocket scripts/js/browser-smoke.mjs` (headless Chromium; skips without a browser).

Remote MCP server (`mcp/`): run `./scripts/sh/mcp-gates.sh` (isolated workspace with
`krewire/ui` at the revision pinned in `mcp/mcp/components.lock.json`; gofmt, vet,
`go test -race`, CGO-free build, and a local end-to-end smoke test). After changing the
advertised tools/resources/prompts, review and regenerate the golden contract with
`go test ./mcp/ -run TestGoldenContract -update`; after moving the UI pin, run
`go generate ./mcp/...`. Protocol cases live in `mcp/mcp/testdata/contract/conformance.json`.


---

## Krewire MCP (AI-Native Engineering)

All AI coding agents and contributors should use **Krewire MCP** to ground architectural decisions, `.kiw` UI usage, migrations, and documentation lookups in the authoritative ecosystem state:

### Available Tools

- **Remote MCP (`https://krewire.com/mcp`)**:
  - **Architecture & Layering**: `get_ecosystem()`, `get_architecture_rules()`, `recommend_packages(goal)`, `check_layering_rule(from, to)`
  - **Documentation**: `search_docs(query, locale, limit)`, `get_doc(path, locale)`, `list_docs(locale)`
  - **UI Components**: `list_components(category)`, `get_component(name)`
  - **CLI & Scaffolding**: `get_cli_commands()`, `generate_migration(table_name, migration_name)`, `scaffold_project_config(template, name)`
- **Local Workspace MCP (`krew mcp` / `krew mcp --stdio`)**:
  - **Project & Runtime**: `kiw_inspect_project`, `kiw_list_routes`, `kiw_get_metrics`, `kiw_context`
  - **Scaffolding & Verification**: `kiw_make_scaffold`, `kiw_run_tests`, `kiw_verify`
  - **Ecosystem & Docs Governance**: `kiw_ecosystem_topology`, `kiw_check_import`, `kiw_check_docs`, `kiw_ws_sync_check`

### Setup & Installation

#### Option A: Remote MCP Server (Recommended)
Connect any MCP-compatible client (Antigravity, Cursor `.cursor/mcp.json`, Claude Desktop `claude_desktop_config.json`) to the single unified endpoint `https://krewire.com/mcp` (JSON-RPC over POST, SSE over GET):

```json
{
  "mcpServers": {
    "krewire": {
      "url": "https://krewire.com/mcp"
    }
  }
}
```

#### Option B: Local Workspace MCP (`krew mcp --stdio`)
Install `krew` (`curl -fsSL https://krewire.com/scripts/install.sh | sh` or `go install github.com/krewire/krew/cli@latest`) and configure:

```json
{
  "mcpServers": {
    "krewire-local": {
      "command": "krew",
      "args": ["mcp", "--stdio"]
    }
  }
}
```

Full reference: `https://krewire.com/docs/getting-started/mcp-server`
