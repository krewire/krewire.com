#!/usr/bin/env bash
# Runs the remote MCP server quality gates (gofmt, vet, race tests, CGO-free
# build, local end-to-end smoke test) in an isolated Go workspace linking
# github.com/krewire/ui (css, ts, tui, web) and krewire/go (kiw, core, data,
# mcp, security, ...).
#
#   UI_DIR=/path/to/ui     use an existing krewire/ui checkout instead of cloning
#   UI_REF=origin/main     test against another krewire/ui ref (catalog drift check)
#   GO_DIR=/path/to/go     use an existing krewire/go checkout instead of cloning
#   GO_REF=main            test against another krewire/go ref
#   DOCS_DIR=/path/content use an existing content tree instead of cloning krewire/krewire
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
LOCK="$ROOT/apps/mcp/mcp/components.lock.json"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

PINNED="$(sed -n 's/.*"ui_revision": "\([0-9a-f]*\)".*/\1/p' "$LOCK")"
UI_TARGET="${UI_REF:-$PINNED}"
if [ -n "${UI_DIR:-}" ]; then
  UI_SRC="$(cd "$UI_DIR" && pwd)"
else
  UI_SRC="$WORK/ui"
  git clone -q --filter=blob:none https://github.com/krewire/ui.git "$UI_SRC"
  git -C "$UI_SRC" checkout -q --detach "$UI_TARGET"
fi
echo "▶ krewire/ui at $(git -C "$UI_SRC" rev-parse HEAD) (pinned ${PINNED})"

for mod in css ts tui web; do
  if [ ! -f "$UI_SRC/$mod/go.mod" ]; then
    echo "✗ $UI_SRC/$mod/go.mod is missing (krewire/ui layout changed?)"
    exit 1
  fi
done
if [ ! -d "$UI_SRC/web/components" ]; then
  echo "✗ $UI_SRC/web/components is missing (krewire/ui layout changed?)"
  exit 1
fi

if [ -n "${GO_DIR:-}" ]; then
  GO_SRC="$(cd "$GO_DIR" && pwd)"
else
  GO_SRC="$WORK/go"
  git clone -q --depth 1 --branch "${GO_REF:-main}" https://github.com/krewire/go.git "$GO_SRC"
fi
echo "▶ krewire/go at $(git -C "$GO_SRC" rev-parse HEAD)"

if [ ! -f "$GO_SRC/kiw/go.mod" ]; then
  echo "✗ $GO_SRC/kiw/go.mod is missing (krewire/go layout changed?)"
  exit 1
fi

if [ -n "${DOCS_DIR:-}" ]; then
  DOCS="$(cd "$DOCS_DIR" && pwd)"
else
  git clone -q --depth 1 --filter=blob:none --sparse https://github.com/krewire/krewire.git "$WORK/krewire"
  git -C "$WORK/krewire" sparse-checkout set apps/docs/content
  DOCS="$WORK/krewire/apps/docs/content"
fi
echo "▶ documentation tree at ${DOCS}"

GOVER="$(sed -n 's/^go \(.*\)/\1/p' "$ROOT/apps/mcp/go.mod")"
cat > "$WORK/go.work" <<EOF
go ${GOVER}

use (
	${ROOT}/apps/mcp
	${UI_SRC}/css
	${UI_SRC}/ts
	${UI_SRC}/tui
	${UI_SRC}/web
	${GO_SRC}/app
	${GO_SRC}/async
	${GO_SRC}/cache
	${GO_SRC}/config
	${GO_SRC}/core
	${GO_SRC}/data
	${GO_SRC}/infra
	${GO_SRC}/kiw
	${GO_SRC}/mcp
	${GO_SRC}/messaging
	${GO_SRC}/observability
	${GO_SRC}/runtime
	${GO_SRC}/security
	${GO_SRC}/testing
	${GO_SRC}/util
	${GO_SRC}/web
)
EOF
export GOWORK="$WORK/go.work"
export KREWIRE_CONTENT_DIR="$DOCS"

cd "$ROOT/apps/mcp"
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  echo "✗ gofmt needed:"; echo "$unformatted"; exit 1
fi
go vet ./...
go test -race -count=1 ./...
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go build -o "$WORK/krewire-mcp-server" ./cmd/krewire-mcp-server

# End-to-end smoke test against a locally launched server and the real content tree.
python3 "$ROOT/scripts/py/mcp-smoke.py" --binary "$WORK/krewire-mcp-server" --docs "$DOCS"
echo "✓ MCP gates passed"
