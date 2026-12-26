#!/usr/bin/env bash
# Runs the remote MCP server quality gates (gofmt, vet, race tests, CGO-free
# build, local end-to-end smoke test) in an isolated Go workspace that links the
# UI module of krewire/go (module pkg.krewire.com/go/ui, directory ui/) at the
# revision pinned in mcp/mcp/components.lock.json.
#
# krewire/go absorbed the former krewire/ui repository: the component catalog
# lives in ui/components of krewire/go and is a package of the single ui/ module.
# The documentation tree served by the MCP server lives in content/ of
# krewire/krewire (docs.krewire.com).
#
#   GO_DIR=/path/to/go     use an existing krewire/go checkout instead of cloning
#   GO_REF=origin/main     test against another krewire/go ref (catalog drift check)
#   DOCS_DIR=/path/content use an existing content tree instead of cloning krewire/krewire
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
LOCK="$ROOT/apps/mcp/mcp/components.lock.json"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

PINNED="$(sed -n 's/.*"ui_revision": "\([0-9a-f]*\)".*/\1/p' "$LOCK")"
REF="${GO_REF:-$PINNED}"
if [ -n "${GO_DIR:-}" ]; then
  GO_SRC="$(cd "$GO_DIR" && pwd)"
else
  GO_SRC="$WORK/go"
  git clone -q --filter=blob:none https://github.com/krewire/go.git "$GO_SRC"
  git -C "$GO_SRC" checkout -q --detach "$REF"
fi
echo "▶ krewire/go at $(git -C "$GO_SRC" rev-parse HEAD) (pinned ${PINNED})"

# Every module the workspace links must exist with a go.mod declaring the
# module path the MCP server imports; fail loudly instead of letting go.work
# report a missing directory.
UI_MOD="$GO_SRC/ui"
if [ "$(sed -n 's/^module //p' "$UI_MOD/go.mod" 2>/dev/null)" != "pkg.krewire.com/go/ui" ]; then
  echo "✗ $UI_MOD/go.mod does not declare module pkg.krewire.com/go/ui (krewire/go layout changed?)"
  exit 1
fi
if [ ! -d "$UI_MOD/components" ]; then
  echo "✗ $UI_MOD/components is missing (krewire/go layout changed?)"
  exit 1
fi

if [ -n "${DOCS_DIR:-}" ]; then
  DOCS="$(cd "$DOCS_DIR" && pwd)"
else
  git clone -q --depth 1 --filter=blob:none --sparse https://github.com/krewire/krewire.git "$WORK/krewire"
  git -C "$WORK/krewire" sparse-checkout set content
  DOCS="$WORK/krewire/content"
fi
echo "▶ documentation tree at ${DOCS}"

GOVER="$(sed -n 's/^go \(.*\)/\1/p' "$ROOT/apps/mcp/go.mod")"
cat > "$WORK/go.work" <<EOF
go ${GOVER}

use (
	${ROOT}/apps/mcp
	${UI_MOD}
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
