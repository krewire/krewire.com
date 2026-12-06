---
title: "Model Context Protocol (MCP) Server"
description: "Connect AI coding agents directly to Krewire's documentation, architecture invariants, and component specifications via MCP."
tags:
  - mcp
  - ai
  - agents
  - ide
---

# Model Context Protocol (MCP) Server

Krewire provides native, first-class support for Anthropic's **Model Context Protocol (MCP)** across two distinct, complementary environments:

1. **Local Developer MCP Server (`krew mcp`)**: Built directly into the `krew` unified CLI driver. It inspects your active workspace, runs quality gates, produces evidence records (`TaskVerificationRecord`), benchmarks performance, and scaffolds modules locally over `stdio` or local HTTP/SSE.
2. **Official Remote MCP Server (`https://krewire.com/mcp`)**: Hosted globally on Krewire's official portal. It equips AI assistants (Cursor, Claude Desktop, Antigravity, Windsurf) with token-bounded lexical retrieval over official documentation, the complete 66-component clean, modern `.kiw` catalog, and the authoritative 12-repository 6-Layer Pyramid manifest.

---

> **Single endpoint**: `https://krewire.com/mcp` is the only URL you need. It accepts JSON-RPC over `POST` and opens an SSE stream on `GET` with `Accept: text/event-stream`. The former `https://krewire.com/mcp/sse` and `/mcp/message` routes remain available as backward-compatible aliases.

## 1. Quick Connection Setup

### A. Cursor Configuration (`.cursor/mcp.json`)

To connect Cursor to the live Krewire remote documentation server, add the following to `.cursor/mcp.json` in your project root:

```json
{
  "mcpServers": {
    "krewire": {
      "url": "https://krewire.com/mcp"
    }
  }
}
```

Or for offline local workspace inspection using `krew`:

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

### B. Claude Desktop Configuration (`claude_desktop_config.json`)

Add Krewire to your Claude Desktop configuration file:

- **macOS**: `~/Library/Application Support/Claude/claude_desktop_config.json`
- **Linux**: `~/.config/Claude/claude_desktop_config.json`
- **Windows**: `%APPDATA%\Claude\claude_desktop_config.json`

```json
{
  "mcpServers": {
    "krewire": {
      "url": "https://krewire.com/mcp"
    }
  }
}
```

---

## 2. Available Remote MCP Tools

When your AI assistant connects to `https://krewire.com/mcp`, it gains access to the following 10 high-precision tools. All tools return concise human-readable text in `content` and strongly typed objects in `structuredContent`:

- `search_docs(query, locale, limit)`: Scored lexical full-text search across documentation guides with TF-IDF field weighting. Returns token-bounded excerpts (max 200 runes) without full markdown bodies to conserve LLM context.
- `get_doc(path, locale)`: Fetches the complete markdown text and metadata of any official documentation chapter.
- `list_docs(locale)`: Returns the hierarchical table of contents and chapter metadata without markdown bodies.
- `list_components(category)`: Lists all 66 clean, modern `.kiw` UI components with categories, descriptions, and variants.
- `get_component(name)`: Returns property specifications, defaults, dependencies, previews, and raw `.kiw` template markup.
- `get_ecosystem()`: Returns the authoritative 12-repository breakdown, layer classification (Layer 0–5), package layout, and versioned manifest metadata.
- `get_architecture_rules()`: Supplies the immutable 6-Layer Pyramid rules, Three Pillars (S1-S3), SafePath guards, and pure-Go invariants.
- `check_layering_rule(from, to)`: Evaluates whether a proposed import or peer connection satisfies the 6-Layer Pyramid Architecture rules.
- `generate_migration(table_name, migration_name)`: Scaffolds a Go code-first Laravel-style database migration template for `orm/migrate`.
- `scaffold_project_config(template, name)`: Generates a canonical zero-configuration conventions declarative configuration for any supported workload.
- `get_cli_commands()`: Returns the canonical developer CLI command dictionary and usage options for `krew`.

---

## 3. Available MCP Resources & Prompts

### Resources
- `krewire://docs/toc`: Complete table of contents of the documentation manuscript.
- `krewire://ecosystem`: Authoritative 12-repository manifest, ownership scopes, and provenance.
- `krewire://components`: Comprehensive clean, modern `.kiw` 66-component specifications and markup.
- `krewire://architecture-rules` (alias `krewire://rules`): Strict architectural filters, SafePath guards, and pure-Go invariants.

### Prompts
- `krewire-architect`: Guides agents on architecting applications within Krewire's 6-Layer Pyramid.
- `kiw-component-builder`: Directs agents on writing accessible, modern `.kiw` components.
- `krewire-migrator`: Explains how to construct Laravel-style Go database migrations with `schema.Table`.
