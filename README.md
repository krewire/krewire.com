# krewire.com — Official Ecosystem Website & Docs Portal

Official public website and documentation portal for the Krewire digital SDLC ecosystem (published at **https://krewire.com**).

The repository operates as a **monorepo** coordinating **2 independent Go applications** via root [`go.work`](go.work):
- **`apps/web` (`github.com/krewire/krewire.com/apps/web`)**: Production portal runtime, `.kiw` views, i18n bundles, public assets, and HTTP server (`apps/web/cmd/web`) built on `pkg.krewire.com/go/app` (`TargetService` & `TargetCLI`).
- **`apps/mcp` (`github.com/krewire/krewire.com/apps/mcp`)**: Public Model Context Protocol server (`apps/mcp/cmd/krewire-mcp-server`) exposing Krewire documentation, component catalog, and ecosystem rules.

## Repository Layout

```text
krewire.com/
├── go.work                        # Coordinates apps/web, apps/mcp, and sibling ../go/*
├── Dockerfile                     # Builds apps/mcp and apps/web SSG
├── docker-compose.yml             # Service topology & secret injection
├── apps/
│   ├── web/                       # Portal app (go.mod, krewire.yaml, cmd/web, app/{config,providers}, routes, views, lang, public)
│   └── mcp/                       # Public MCP server (go.mod, cmd/krewire-mcp-server, mcp/)
├── deploy/docker/                 # nginx.conf & entrypoint.sh
├── scripts/                       # Verification, i18n sync, MCP gates, replace guard
└── docs/                          # Architecture, deployment, claim register
```

## Prerequisites

- [Go](https://go.dev/) 1.27.3 or higher
- `krew` CLI toolchain

## Quality Gates

```bash
bash scripts/sh/check-go-replaces.sh
python3 scripts/py/sync-i18n.py --check
python3 -m unittest discover -s scripts/py -p 'test_*.py'
./scripts/sh/mcp-gates.sh
gofmt -l apps/
go vet ./apps/web/... ./apps/mcp/...
go test ./apps/web/... ./apps/mcp/...
CGO_ENABLED=0 go build ./apps/web/... ./apps/mcp/...
```

## License

[MIT License](LICENSE) © 2026 Krewire Contributors
