# AGENTS.md — krewire.com

Official website, documentation portal, and public MCP server (`https://krewire.com`).
Global rules, 7-layer pyramid, and Git/quality invariants live in root `../AGENTS.md` and `../CONVENTIONS.md`.

## Layout (`go.work`, no root `go.mod`)

- `web/` (`web/cmd/web`): Portal HTTP server; `.kiw` DSL (`pages/`, `components/`, `layouts/`), bilingual `content/{en,id}/docs/` (1:1 parity), built with `krew build`.
- `mcp/`: Public MCP server (`github.com/krewire/krewire.com/mcp`, endpoint `https://krewire.com/mcp`).

## Deployment Invariant

- Runs in Docker container `krewire-web` (`127.0.0.1:8090:80`) behind host Nginx (port 80) and Cloudflare Edge Proxy. Never install origin SSL/ACME certificates.

## Local Verification

```bash
gofmt -l .
go vet ./web/... ./mcp/...
go test ./web/... ./mcp/...
CGO_ENABLED=0 go build ./web/... ./mcp/...
python3 scripts/py/site_smoke.py
./scripts/sh/mcp-gates.sh
```

- After changing MCP tools/resources/prompts: `go test ./mcp/ -run TestGoldenContract -update`.
- After moving the UI pin in `mcp/mcp/components.lock.json`: `go generate ./mcp/...`.

## Closing Replies

- End every task reply with a concise, actionable **Next Steps** recommendation (1–3 concrete follow-ups relevant to the completed work).
