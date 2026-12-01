# krewire.com — Official Ecosystem Website & Docs Portal

Official public website and documentation portal for the Krewire digital SDLC ecosystem (published at **https://krewire.com**).

Demonstrates real-world Static Site Generation (SSG), multi-language book compilation, scoped styling, and client-side modal search with zero Node.js/npm dependencies.

The repository operates as a **Pure Multi-Module Monorepo** comprising **2 independent Go modules** linked via `go.work`:
- **`mcp` (`github.com/krewire/krewire.com/mcp`)**: Public Model Context Protocol server exposing Krewire documentation, component catalog, and ecosystem rules.
- **`examples/todo-app` (`todo-app`)**: End-to-end reference monolith application demonstrating `.kiw` views, UI components, and SQLite storage via `github.com/krewire/hub/sqlite`.

## Repository Layout

```text
krewire.com/
├── go.work            # Go workspace linking mcp, examples/todo-app, and sibling checkouts
├── krewire.yaml       # Site manifest (i18n en/id, book mounted at /docs)
├── pages/             # .kiw page templates
├── components/        # Site-specific .kiw components
├── layouts/           # Shared page layouts
├── content/
│   ├── en/docs/       # English documentation manuscript
│   └── id/docs/       # Indonesian documentation manuscript (1:1 parity)
├── mcp/               # Public MCP server module (github.com/krewire/krewire.com/mcp)
└── examples/todo-app/ # Reference monolith application
```

## Features

- **Unified Build Engine:** Built via `krew build`, powered by `.kiw` template engine, documentation manuscript engine, and static site generator.
- **Bilingual Documentation:** Full 1:1 parity between English (`content/en/docs/`) and Indonesian (`content/id/docs/`).
- **MCP Public Server:** Built-in SSE and stdio MCP server for IDEs.

## Prerequisites

- [Go](https://go.dev/) 1.27.3 or higher
- `krew` CLI toolchain

## Quality Gates

Before submitting changes:
```bash
gofmt -l .
go vet ./...
go test ./...
CGO_ENABLED=0 go build ./...
```

## License

[MIT License](LICENSE) © 2026 Krewire Contributors
