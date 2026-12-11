#!/usr/bin/env bash
# Runs the remote MCP server quality gates (gofmt, vet, race tests, CGO-free
# build, local end-to-end smoke test) in an isolated Go workspace that links krewire/ui/components at the
# revision pinned in mcp/mcp/components.lock.json.
#
#   UI_DIR=/path/to/ui   use an existing krewire/ui checkout instead of cloning
#   UI_REF=main          test against another krewire/ui ref (catalog drift check)
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
LOCK="$ROOT/mcp/mcp/components.lock.json"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

PINNED="$(sed -n 's/.*"ui_revision": "\([0-9a-f]*\)".*/\1/p' "$LOCK")"
REF="${UI_REF:-$PINNED}"
if [ -n "${UI_DIR:-}" ]; then
  UI="$(cd "$UI_DIR" && pwd)"
else
  UI="$WORK/ui"
  git clone -q --filter=blob:none https://github.com/krewire/ui.git "$UI"
  git -C "$UI" checkout -q --detach "$REF"
fi
echo "▶ krewire/ui at $(git -C "$UI" rev-parse HEAD) (pinned ${PINNED})"

GOVER="$(sed -n 's/^go \(.*\)/\1/p' "$ROOT/mcp/go.mod")"
cat > "$WORK/go.work" <<EOF
go ${GOVER}

use (
	${ROOT}/mcp
	${UI}/components
)
EOF
export GOWORK="$WORK/go.work"

cd "$ROOT/mcp"
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  echo "✗ gofmt needed:"; echo "$unformatted"; exit 1
fi
go vet ./...
go test -race -count=1 ./...
CGO_ENABLED=0 go build ./...
CGO_ENABLED=0 go build -o "$WORK/krewire-mcp-server" ./krewire-mcp-server

# End-to-end smoke test against a locally launched server and the real content tree.
python3 "$ROOT/scripts/py/mcp-smoke.py" --binary "$WORK/krewire-mcp-server" --docs "$ROOT/content"
echo "✓ MCP gates passed"
