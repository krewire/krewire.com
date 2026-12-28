#!/usr/bin/env bash
# Provisions the canonical Krew CLI (github.com/krewire/krew) in a clean
# workspace and builds it from ./cmd/krew.
#
# Krew is built with GOWORK=off against the sibling checkouts named by the
# `replace ... => ../<repo>/...` directives in its own go.mod, so the sibling
# set is read from that file instead of being hard-coded here. The workspace
# therefore holds exactly the repositories the Krew build needs (today
# krewire/go and krewire/ui) and nothing else.
#
#   KREW_WORKSPACE=/path   workspace for the checkouts (default: a new temp dir);
#                          existing checkouts in it are reused, not re-cloned
#   KREW_REF=main          branch or tag of krewire/krew to build
#   SIBLING_REF=main       branch or tag used for each sibling repository
#   KREW_BIN_DIR=/path     where krew (and the kiw alias) is written
#                          (default: $KREW_WORKSPACE/bin)
#
# When GITHUB_PATH is set (any GitHub-compatible runner), KREW_BIN_DIR is
# appended to it so later steps find `krew` on PATH.
set -euo pipefail

WS="${KREW_WORKSPACE:-$(mktemp -d)}"
mkdir -p "$WS"
WS="$(cd "$WS" && pwd)"
BIN="${KREW_BIN_DIR:-$WS/bin}"
mkdir -p "$BIN"

clone() {
  local repo="$1" ref="$2"
  if [ -d "$WS/$repo/.git" ]; then
    echo "▶ reusing $WS/$repo ($(git -C "$WS/$repo" rev-parse --short HEAD))"
    return
  fi
  git clone -q --depth 1 --branch "$ref" "https://github.com/krewire/${repo}.git" "$WS/$repo"
  echo "▶ krewire/$repo@$ref at $(git -C "$WS/$repo" rev-parse --short HEAD)"
}

clone krew "${KREW_REF:-main}"

# Every relative replace target in krew/go.mod, e.g. ../go/app or ../ui/web.
targets="$(awk '/=>/ { for (i = 1; i <= NF; i++) if ($i == "=>") print $(i + 1) }' "$WS/krew/go.mod" | grep '^\.\./' || true)"
if [ -z "$targets" ]; then
  echo "✗ no ../<repo> replace directives in krew/go.mod; nothing to provision" >&2
  exit 1
fi

for repo in $(printf '%s\n' "$targets" | cut -d/ -f2 | sort -u); do
  clone "$repo" "${SIBLING_REF:-main}"
done

missing=0
for t in $targets; do
  if [ ! -f "$WS/krew/$t/go.mod" ]; then
    echo "✗ krew/go.mod replaces a module with $t, but $WS/krew/$t/go.mod does not exist" >&2
    missing=1
  fi
done
[ "$missing" -eq 0 ] || exit 1

(cd "$WS/krew" && GOWORK=off CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "$BIN/krew" ./cmd/krew)
ln -sf krew "$BIN/kiw"

if [ -n "${GITHUB_PATH:-}" ]; then
  echo "$BIN" >> "$GITHUB_PATH"
fi
echo "✓ krew built at $BIN/krew (kiw alias alongside)"
