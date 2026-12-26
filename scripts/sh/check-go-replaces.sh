#!/usr/bin/env bash
# Validates that every pkg.krewire.com/go/* module referenced in apps/*/go.mod
# has a matching local replace directive pointing to an existing directory, and
# that each app compiles standalone with GOWORK=off.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
GO_WORK="${ROOT}/go.work"

missing=0
for mod_file in "${ROOT}"/apps/*/go.mod; do
  app_dir="$(dirname "${mod_file}")"
  app_name="$(basename "${app_dir}")"

  while read -r mod path; do
    target="${app_dir}/${path}"
    if [ ! -d "${target}" ] || [ ! -f "${target}/go.mod" ]; then
      echo "ERROR: [${app_name}] replace target missing for ${mod} -> ${path} (${target})" >&2
      missing=1
    fi
  done < <(awk '
    /^replace[[:space:]]+pkg\.krewire\.com\/go\// { print $2, $4 }
    /^replace[[:space:]]*\(/ { inrep=1; next }
    inrep && /^\)/ { inrep=0; next }
    inrep && /pkg\.krewire\.com\/go\// { print $1, $3 }
  ' "${mod_file}")

  while read -r mod; do
    if ! awk -v m="${mod}" '
      $1 == "replace" && $2 == m { found=1 }
      /^replace[[:space:]]*\(/ { inrep=1; next }
      inrep && /^\)/ { inrep=0; next }
      inrep && $1 == m { found=1 }
      END { exit found ? 0 : 1 }
    ' "${mod_file}"; then
      echo "ERROR: [${app_name}] ${mod} in go.mod is missing a local replace directive" >&2
      missing=1
    fi
    if [ -f "${GO_WORK}" ]; then
      rel="../go/${mod#pkg.krewire.com/go/}"
      if ! grep -qE "^[[:space:]]*${rel}[[:space:]]*$" "${GO_WORK}"; then
        echo "ERROR: [${app_name}] ${mod} is not linked via ${rel} in go.work" >&2
        missing=1
      fi
    fi
  done < <(awk '
    /^require[[:space:]]+pkg\.krewire\.com\/go\// { print $2 }
    /^require[[:space:]]*\(/ { inreq=1; next }
    inreq && /^\)/ { inreq=0; next }
    inreq && /pkg\.krewire\.com\/go\// { print $1 }
  ' "${mod_file}")
done

if [ "${missing}" -ne 0 ]; then
  exit 1
fi

for mod_file in "${ROOT}"/apps/*/go.mod; do
  app_dir="$(dirname "${mod_file}")"
  app_name="$(basename "${app_dir}")"
  (cd "${app_dir}" && GOWORK=off CGO_ENABLED=0 go build ./...)
  echo "✓ [${app_name}] standalone GOWORK=off build passed"
done

echo "✓ All apps/*/go.mod replace guards passed for ${ROOT}"
