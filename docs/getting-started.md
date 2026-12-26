# Getting Started with Krewire.com

This guide walks you through setting up, running, and contributing to **`krewire.com`** locally.

---

## Prerequisites

1. **`krew` CLI**: The unified developer toolchain and CLI driver.
   - Install using the official installer:
     ```bash
     curl -fsSL https://krewire.com/scripts/install.sh | sh
     ```

   - Or build locally from the `krew` and `go` repositories (via `go.work`):
     ```bash
     git clone https://github.com/krewire/go.git
     git clone https://github.com/krewire/krew.git
     cd krew
     CGO_ENABLED=0 go build -o ../bin/krew ./cmd/krew
     ```

   - Verify installation:
     ```bash
     krew version
     ```
2. **Python 3**: Required to execute verification and utility scripts in `scripts/`.
3. **Docker** *(optional)*: For testing the production Nginx container build.
4. **No Go Toolchain Required Locally**: As a pure `site` workload, `krewire.com` does not need a local `go.mod`.

---

## Local Development Workflow

### 1. Build Static Output

Generate the complete static website into `.krewire/build/`:

```bash
krew build
```

The build pipeline performs:

- Route generation from `views/pages/*.kiw` using layouts in `views/layouts/`.
- Scoped CSS compilation for all `.kiw` component styles.
- Automatic asset copying and bundling from `public/` into `.krewire/build/local/assets/`.

### 2. Live Preview Server

Start the local development preview server:

```bash
krew serve
```

By default, the server listens at `http://localhost:8080`. You can configure the port via directory conventions or CLI flags under `dev.port`.

---

## Authoring Pages and Components

### `.kiw` Template Syntax

Pages and layouts use Krewire's `.kiw` single-file component format:

- **YAML Frontmatter**: Metadata declared at the top between `---` delimiters.
- **Scoped Styling**: `<style>` tags are automatically scoped with unique `data-kui-*` attributes.
- **Components**: Reusable components in `views/components/` can be invoked using custom tags (e.g. `<Navbar />`, `<Footer />`, `<TabbedCode />`).
- **Markdown Blocks**: Embed markdown directly inside template files using `<markdown>...</markdown>`.

Example page template (`pages/example.kiw`):

```html
---
title: "Custom Feature"
layout: "Landing"
---
<section class="feature-hero">
  <h1>{{ .Title }}</h1>
  <markdown>
    Explore our modular architecture with **zero overhead**.
  </markdown>
</section>

<style>
.feature-hero h1 {
  color: var(--primary);
}
</style>
```

---

## Editing Documentation Content

The official documentation is hosted at [https://docs.krewire.com](https://docs.krewire.com) and maintained in the [krewire docs repository](https://github.com/krewire/krewire/tree/main/apps/docs) with 1:1 bilingual parity between English and Indonesian.

---

## UI Component Previews

Krewire UI components have live interactive previews in `ui/playground` and inside documentation pages:

- Previews are statically generated using `scripts/py/gen-ui-previews.py`.
- If you update core UI components in `components/` or add new preview variants, re-run:
  ```bash
  python3 scripts/py/gen-ui-previews.py
  ```

---

## Previewing Production Container

To build and run the production Docker image locally:

```bash
# Build the production container
docker build -t krewire-site .

# Run the container locally
docker run -d -p 8080:80 --name krewire-site-test krewire-site
```

Visit `http://localhost:8080` to verify Nginx routing, clean URLs, security headers, and asset caching behavior.
