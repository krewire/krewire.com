---
title: Community Ecosystem & Plugin Authoring
description: How to build, verify, and publish community adapters, CLI plugins, UI packages, and starter templates in the Krewire ecosystem.
---

# Community Ecosystem & Plugin Authoring

Krewire separates a small, Pure-Go standard-library core (`krewire`) from an open community ecosystem of adapters, CLI plugins, UI component packages, and starter templates. Anyone can build and distribute features for Krewire without forking the core toolchain.

## 1. Extension Surfaces

### External CLI Plugins (`krew-<name>`)

When you run `krew <name> [args...]`, the `krew` CLI automatically checks `~/.krew/plugins` (`$KREW_PLUGIN_DIR`) and your `PATH` for an executable named `krew-<name>` and forwards arguments, standard I/O, and exit codes.

Scaffold, verify, and install a conformance-ready plugin starter in seconds:

```bash
krew plugin new hello
krew plugin verify ./krew-hello
krew plugin install ./krew-hello
krew hello
```

Manage installed plugins with `krew plugin list` and `krew plugin remove hello`. You can also install remote Go module plugins directly via `krew plugin install github.com/owner/krew-hello@latest`.

### Hub Port & Adapter Modules

Third-party database drivers, cache backends, and frontend bridges implement core interfaces (such as `orm.DB`, `cache.Driver`, or `storage.Provider`) and follow the `github.com/krewire/hub/plugin` contract. Community authors can publish Go modules in their own repositories and register them in the ecosystem index.

### `.kiw` UI Packages & Starter Templates

- **UI Packages**: Package reusable `.kiw` components as standard Go modules and manage them with `krew pkg`.
- **Starter Templates**: Publish Git repositories compatible with `krew new <project> --template <git-url>`.

## 2. Ecosystem Registry & Discovery

The curated community registry index is hosted statically at `https://krewire.github.io/registry/ecosystem.json`.

Search packages from the CLI:

```bash
krew plugin search postgres
krew plugin search --json
```

To list a community package in the registry, open a Pull Request to `krewire/krewire.github.io` adding an entry to `public/registry/ecosystem.json` with your `name`, `kind` (`plugin`, `adapter`, `ui`, or `template`), `module`, `repo`, `description`, `license`, and conformance verification status.

## 3. Conformance & Security Checklist

Community packages aiming for the `verified-community` badge should satisfy:

- **Pure-Go Build**: Compiles cleanly with `CGO_ENABLED=0 go build ./...`.
- **Static Hygiene**: Passes `gofmt -l .`, `go vet ./...`, and `go test ./...`.
- **Zero Hardcoded Secrets**: Reads credentials dynamically from environment variables or `.env`.
- **Downward Layering**: Never imports higher-layer platform internals (`auth`, `cloud`, `dash`).

## 4. Open Governance: RFCs & Working Groups

- **Open RFCs**: Proposed additions to core interfaces (Layer 1–3) are discussed openly via GitHub Discussions before stabilizing.
- **Working Groups**: Contributors self-organize around domain areas including Runtime & Web, Hub & Data Adapters, UI & `.kiw` Design System, CLI & Agent Tooling, and Documentation & i18n.
- **Permanent Open-Core Guarantee**: Core layers (Layer 0 through Layer 3) remain MIT-licensed permanently so community authors can build and ship extensions with long-term certainty.
