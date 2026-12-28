# Contributing to krewire.com

Guidelines for contributing to **krewire.com** (`github.com/krewire/krewire.com`, [https://krewire.com](https://krewire.com)).

> All code, comments, docstrings, commit messages, and documentation are strictly in **English**.

## Invariants

1. **Bilingual Parity**: Technical documentation updates are maintained in both English and Indonesian at [https://docs.krewire.com](https://docs.krewire.com) ([source repository](https://github.com/krewire/krewire/tree/main/apps/docs)).
2. **Go-First & Zero CGO**: All Go code (`web`, `mcp`) must compile with `CGO_ENABLED=0`.
3. **No Root go.mod**: Modules reside under `web/` and `mcp/`.

## Quality Gates

Target local Go modules explicitly (since `go.work` also links sibling `../` repositories):

```bash
gofmt -l .
go vet ./web/... ./mcp/...
go test ./web/... ./mcp/...
CGO_ENABLED=0 go build ./web/... ./mcp/...
```
