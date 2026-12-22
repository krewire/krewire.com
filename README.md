# krewire.com — Official Ecosystem Website & Docs Portal

Official public website and documentation portal for the Krewire digital SDLC ecosystem (published at **https://krewire.com**).

Demonstrates real-world Static Site Generation (SSG), multi-language book compilation, scoped styling, and client-side search, built and served without Node.js/npm (the optional browser smoke test runs on Node).

The repository operates as a **Pure Multi-Module Monorepo** comprising **2 independent Go modules** linked via `go.work`:
- **`web` (`github.com/krewire/krewire.com/web`)**: Production portal runtime and HTTP server (`web/cmd/web`) built on Krewire Framework.
- **`mcp` (`github.com/krewire/krewire.com/mcp`)**: Public Model Context Protocol server exposing Krewire documentation, component catalog, and ecosystem rules.

## Repository Layout

```text
krewire.com/
├── go.work            # Go workspace linking web, mcp, and sibling checkouts
├── pages/             # .kiw page templates
├── components/        # Site-specific .kiw components
├── layouts/           # Shared page layouts
├── content/
│   ├── en/docs/       # English documentation manuscript
│   └── id/docs/       # Indonesian documentation manuscript (1:1 parity)
├── web/               # Portal runtime and HTTP server (web/cmd/web)
└── mcp/               # Public MCP server module (github.com/krewire/krewire.com/mcp)
```

## Features

- **Unified Build Engine:** Built via `krew build`, powered by `.kiw` template engine, documentation manuscript engine, and static site generator.
- **Bilingual Documentation:** 1:1 file, frontmatter, and structural parity (headings, code blocks, tables, links, tags) between English (`content/en/docs/`) and Indonesian (`content/id/docs/`), enforced in CI by `scripts/py/check-i18n-parity.py`; prose is reviewed by humans.
- **Public Claim Register:** measurable or assurance-related statements are tracked with evidence and status in [`docs/claims/register.json`](docs/claims/register.json).
- **MCP Public Server:** Built-in SSE and stdio MCP server for IDEs.

## Prerequisites

- [Go](https://go.dev/) 1.27.3 or higher
- `krew` CLI toolchain

## Quality Gates

Before submitting changes (target local Go modules explicitly since `go.work` also links sibling `../` repositories):
```bash
python3 scripts/py/check-i18n-parity.py
python3 scripts/py/sync-i18n.py --check
python3 -m unittest discover -s scripts/py -p 'test_*.py'
python3 scripts/py/site_smoke.py            # clean krew build + routes, links, locales, sitemap
./scripts/sh/mcp-gates.sh                    # remote MCP server gates
node --experimental-websocket scripts/js/browser-smoke.mjs   # optional, needs Chromium
gofmt -l .
go vet ./web/... ./mcp/...
go test ./web/... ./mcp/...
CGO_ENABLED=0 go build ./web/... ./mcp/...
```

## License

[MIT License](LICENSE) © 2026 Krewire Contributors
