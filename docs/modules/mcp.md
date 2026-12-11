# `mcp` (`github.com/krewire/krewire.com/mcp`)

## Purpose & Workspace Role

The `mcp` module implements Krewire's public **remote documentation MCP server**, served at `https://krewire.com/mcp/*` (HTTP+SSE and stateless JSON-RPC) and runnable locally over `--stdio`. It negotiates MCP protocol versions `2025-06-18`, `2025-03-26`, and `2024-11-05`. It is distinct from the local developer MCP in `krewire/krew` (`krew mcp`, `kiw_*` tools); the two share no tools.

The public contract (tools, arguments, results, error categories, endpoints, limits) is documented in `content/{en,id}/docs/02-getting-started/08-mcp-server.md`; `guide_test.go` fails when that guide drifts from the advertised surface.

---

## Layout

- `mcp/mcp/` — library:
  - `server.go` — JSON-RPC dispatch, `initialize` negotiation, resources, prompts.
  - `tools.go` — tool registry (single source for `tools/list` and `tools/call`), typed result DTOs.
  - `contract.go` — protocol versions, error categories (`invalid_arguments`, `not_found`, `unavailable`, `resource_limit`, `internal`), reflection-derived `outputSchema`.
  - `docs.go`, `search.go` — documentation index with readiness/provenance (`IndexInfo`) and lexical, field-weighted search with bounded excerpts.
  - `components.go`, `catalog_lock.go`, `components.lock.json` — UI catalog compiled from `github.com/krewire/ui/components` and pinned to an upstream revision (`go generate ./mcp/...`).
  - `ecosystem.go`, `ecosystem.json` — versioned ecosystem manifest, disclosure policy, inventory drift checks, manifest-driven layering rules.
  - `http.go`, `stdio.go` — transports (bounded sessions, queues, bodies; `/mcp/health` liveness, `/mcp/ready` readiness).
  - `testdata/contract/` — protocol conformance fixture (run over direct, stdio, HTTP, and SSE) and golden contract snapshot.
- `mcp/krewire-mcp-server/` — daemon (`run()`), documentation fail-fast policy (`-allow-degraded` to opt out), transport limit flags.

---

## Running Locally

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
