#!/usr/bin/env sh
# ─────────────────────────────────────────────────────────────────────────────
# install.sh — Krewire krew installer
#
# Usage:
#   curl -fsSL https://krewire.com/scripts/install.sh | sh
#   KREW_VERSION=v0.2.2 curl -fsSL https://krewire.com/scripts/install.sh | sh
#
# Supported:
#   Linux   — amd64, arm64
#   macOS   — amd64 (Intel), arm64 (Apple Silicon)
#
# Security:
#   - SHA256 checksum verified against release checksum manifest before install
#   - Tag name format-validated (vX.Y.Z[-suffix]) to prevent injection
#   - Uses `install -m 755` for atomic placement + perms
#   - Temp dir cleaned up on exit, interrupt, and termination
# ─────────────────────────────────────────────────────────────────────────────
set -eu

# Release assets are published from the krew repository.
REPO="${KREW_REPO:-krewire/krew}"
API_BASE="${KREW_API_BASE:-https://api.github.com}"
DOWNLOAD_BASE="${KREW_DOWNLOAD_BASE:-https://github.com}"
# Only stable (non-prerelease, non-draft) releases are ever installed.
PINNED_TAG="${KREW_VERSION:-}"
BINARY="krew"
INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"
FALLBACK_DIR="${FALLBACK_DIR:-${HOME}/.local/bin}"

# ── Colors ───────────────────────────────────────────────────────────────────
RED='\033[0;31m'
GRN='\033[0;32m'
YLW='\033[0;33m'
BLD='\033[1m'
RST='\033[0m'

info()    { printf "${BLD}  →${RST}  %s\n" "$*"; }
success() { printf "${GRN}${BLD}  ✓${RST}  %s\n" "$*"; }
warn()    { printf "${YLW}${BLD}  ⚠${RST}  %s\n" "$*"; }
die()     { printf "${RED}${BLD}  ✗${RST}  %s\n" "$*" >&2; exit 1; }

# ── Banner ───────────────────────────────────────────────────────────────────
printf "\n"
printf "${BLD}  Krewire krew Installer${RST}\n"
printf "  Modular Go Libraries for Every Workload\n"
printf "  https://krewire.com\n\n"

# ── Fetch helper (curl or wget) ───────────────────────────────────────────────
FETCH_CMD=""
if command -v curl >/dev/null 2>&1; then
  FETCH_CMD="curl"
elif command -v wget >/dev/null 2>&1; then
  FETCH_CMD="wget"
else
  die "curl or wget is required. Please install one and try again."
fi

fetch_url() {
  # fetch_url <url> <output_file>
  _url="$1"; _out="$2"
  if [ "${FETCH_CMD}" = "curl" ]; then
    curl -fsSL --retry 3 --retry-delay 2 --max-time 120 "${_url}" -o "${_out}"
  else
    wget -qO "${_out}" "${_url}"
  fi
}

fetch_stdout() {
  # fetch_stdout <url>
  _url="$1"
  if [ "${FETCH_CMD}" = "curl" ]; then
    curl -fsSL --retry 3 --retry-delay 2 --max-time 30 "${_url}"
  else
    wget -qO- "${_url}"
  fi
}

check_url() {
  # check_url <url> — true on HTTP 200 or redirect (302) to a release asset
  _url="$1"
  if [ "${FETCH_CMD}" = "curl" ]; then
    _code="$(curl -s -o /dev/null -w "%{http_code}" -I --max-time 15 "${_url}" 2>/dev/null || true)"
    [ "${_code}" = "200" ] || [ "${_code}" = "302" ]
  else
    wget --spider -q "${_url}" 2>/dev/null
  fi
}

valid_tag() {
  # Only accept vX.Y.Z with an optional safe prerelease suffix.
  case "$1" in
    v[0-9]*.[0-9]*.[0-9]*)
      printf '%s\n' "$1" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.-]+)?$'
      ;;
    *) return 1 ;;
  esac
}

# tag_names <json> — extract tag_name values in order from compact or pretty JSON.
tag_names() {
  printf '%s\n' "$1" | tr '{},' '\n\n\n' \
    | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p'
}

# ── Detect OS & Arch ─────────────────────────────────────────────────────────
OS="$(uname -s)"
case "${OS}" in
  Linux*)  OS="linux"  ;;
  Darwin*) OS="darwin" ;;
  *)       die "Unsupported OS: ${OS}. Install manually: https://github.com/${REPO}/releases" ;;
esac

ARCH="$(uname -m)"
case "${ARCH}" in
  x86_64|amd64)  ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)             die "Unsupported architecture: ${ARCH}. Install manually: https://github.com/${REPO}/releases" ;;
esac

info "Platform detected: ${OS}/${ARCH}"

# ── Resolve latest stable release providing this platform's binary ───────────
# GitHub's /releases/latest endpoint returns the newest non-prerelease release.
SELECTED_TAG=""
ASSET_NAME=""
CHECKSUM_NAME=""
IS_TARBALL=false

probe_tag() {
  _tag="$1"
  _base="${DOWNLOAD_BASE}/${REPO}/releases/download/${_tag}"
  _raw="krew-${OS}-${ARCH}"
  _tgz="krew_${OS}_${ARCH}.tar.gz"

  for _sum in SHA256SUMS checksums.txt; do
    if check_url "${_base}/${_raw}" && check_url "${_base}/${_sum}"; then
      SELECTED_TAG="${_tag}"
      ASSET_NAME="${_raw}"
      CHECKSUM_NAME="${_sum}"
      IS_TARBALL=false
      return 0
    fi
  done
  if check_url "${_base}/${_tgz}" && check_url "${_base}/krew_checksums.txt"; then
    SELECTED_TAG="${_tag}"
    ASSET_NAME="${_tgz}"
    CHECKSUM_NAME="krew_checksums.txt"
    IS_TARBALL=true
    return 0
  fi
  return 1
}

TAGS=""
if [ -n "${PINNED_TAG}" ]; then
  valid_tag "${PINNED_TAG}" \
    || die "Invalid KREW_VERSION '${PINNED_TAG}' (expected vX.Y.Z[-suffix])."
  _rel="$(fetch_stdout "${API_BASE}/repos/${REPO}/releases/tags/${PINNED_TAG}")" \
    || die "Could not query GitHub release '${PINNED_TAG}' for ${REPO}."
  if printf '%s\n' "${_rel}" | tr '{},' '\n\n\n' \
    | grep -Eq '"(prerelease|draft)"[[:space:]]*:[[:space:]]*true'; then
    die "Release '${PINNED_TAG}' is not stable. Only stable releases are supported."
  fi
  TAGS="${PINNED_TAG}"
else
  _api_resp="$(fetch_stdout "${API_BASE}/repos/${REPO}/releases/latest")" \
    || die "Could not query GitHub releases API for ${REPO}."
  TAGS="$(tag_names "${_api_resp}" | head -1 || true)"
fi

[ -n "${TAGS}" ] || die "No stable release found for ${REPO}."

while IFS= read -r _candidate; do
  valid_tag "${_candidate}" || continue
  if probe_tag "${_candidate}"; then
    break
  fi
done <<EOF
${TAGS}
EOF

[ -n "${SELECTED_TAG}" ] \
  || die "No stable release of ${REPO} provides 'krew-${OS}-${ARCH}'. See https://github.com/${REPO}/releases"

info "Release: ${SELECTED_TAG} (stable)"

# ── Isolated temp dir with guaranteed cleanup ─────────────────────────────────
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT INT TERM

DOWNLOAD_URL="${DOWNLOAD_BASE}/${REPO}/releases/download/${SELECTED_TAG}/${ASSET_NAME}"
CHECKSUM_URL="${DOWNLOAD_BASE}/${REPO}/releases/download/${SELECTED_TAG}/${CHECKSUM_NAME}"

info "Downloading ${ASSET_NAME}..."
fetch_url "${DOWNLOAD_URL}" "${TMP_DIR}/${ASSET_NAME}"

# ── SHA256 checksum verification ──────────────────────────────────────────────
info "Verifying SHA256 checksum..."
if ! fetch_url "${CHECKSUM_URL}" "${TMP_DIR}/${CHECKSUM_NAME}" 2>/dev/null; then
  die "Could not download ${CHECKSUM_NAME} for ${SELECTED_TAG}. Aborting — unverified binary."
fi

EXPECTED="$(grep "  ${ASSET_NAME}$" "${TMP_DIR}/${CHECKSUM_NAME}" | awk '{print $1}' || true)"
case "${EXPECTED}" in
  *[!0-9a-fA-F]*)
    die "Invalid checksum for '${ASSET_NAME}' in ${CHECKSUM_NAME}. Aborting."
    ;;
  '')
    die "No checksum entry for '${ASSET_NAME}' in ${CHECKSUM_NAME}. Aborting — download may be tampered."
    ;;
esac
[ "${#EXPECTED}" -eq 64 ] \
  || die "Invalid checksum length for '${ASSET_NAME}' in ${CHECKSUM_NAME}. Aborting."

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TMP_DIR}/${ASSET_NAME}" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ASSET_NAME}" | awk '{print $1}')"
else
  die "sha256sum or shasum is required to verify the release checksum. Aborting."
fi

if [ "${ACTUAL}" != "${EXPECTED}" ]; then
  die "Checksum MISMATCH!\n  Expected: ${EXPECTED}\n  Got:      ${ACTUAL}\n  The download may be corrupted or tampered with. Aborting."
fi
success "Checksum verified ($(printf '%s' "${EXPECTED}" | cut -c1-16)...)"

# ── Extract (if archive) and install ──────────────────────────────────────────
if [ "${IS_TARBALL}" = "true" ]; then
  info "Extracting..."
  tar -xzf "${TMP_DIR}/${ASSET_NAME}" -C "${TMP_DIR}"
  BINARY_PATH="${TMP_DIR}/${BINARY}"
  if [ ! -f "${BINARY_PATH}" ]; then
    BINARY_PATH="$(find "${TMP_DIR}" -maxdepth 2 -type f -name "${BINARY}" | head -1 || true)"
  fi
  [ -n "${BINARY_PATH}" ] && [ -f "${BINARY_PATH}" ] \
    || die "Binary '${BINARY}' not found in release archive."
else
  BINARY_PATH="${TMP_DIR}/${ASSET_NAME}"
fi

if [ ! -d "${INSTALL_DIR}" ] && [ -w "$(dirname "${INSTALL_DIR}")" ]; then
  mkdir -p "${INSTALL_DIR}" 2>/dev/null || true
fi

if [ -w "${INSTALL_DIR}" ]; then
  install -m 755 "${BINARY_PATH}" "${INSTALL_DIR}/${BINARY}"
  INSTALLED_AT="${INSTALL_DIR}/${BINARY}"
elif command -v sudo >/dev/null 2>&1; then
  info "Installing to ${INSTALL_DIR} (sudo required)..."
  sudo install -m 755 "${BINARY_PATH}" "${INSTALL_DIR}/${BINARY}" \
    || die "Failed to install to ${INSTALL_DIR}."
  INSTALLED_AT="${INSTALL_DIR}/${BINARY}"
else
  mkdir -p "${FALLBACK_DIR}"
  install -m 755 "${BINARY_PATH}" "${FALLBACK_DIR}/${BINARY}"
  INSTALLED_AT="${FALLBACK_DIR}/${BINARY}"
fi

# ── Verify installed binary (use explicit path, not PATH lookup) ───────────────
printf "\n"
if [ -n "${INSTALLED_AT}" ] && [ -f "${INSTALLED_AT}" ] && [ -x "${INSTALLED_AT}" ]; then
  VER_TXT="$("${INSTALLED_AT}" version 2>/dev/null | head -1 || echo "(version unavailable)")"
  success "krew installed successfully!"
  info "Release:  ${SELECTED_TAG}"
  info "Binary:   ${INSTALLED_AT}"
  info "Version:  ${VER_TXT}"

  # Create kiw alias symlink in the same bin directory if possible
  _bin_dir="$(dirname "${INSTALLED_AT}")"
  if [ -w "${_bin_dir}" ] && [ ! -e "${_bin_dir}/kiw" ]; then
    ln -sf "${INSTALLED_AT}" "${_bin_dir}/kiw" 2>/dev/null || true
  fi

  # Warn if the install dir isn't in PATH
  case ":${PATH}:" in
    *":${_bin_dir}:"*) ;;
    *)
      warn "'${_bin_dir}' is not in your PATH."
      printf "\n    Add to ~/.bashrc, ~/.zshrc, or ~/.profile:\n"
      printf "    export PATH=\"\$PATH:%s\"\n\n" "${_bin_dir}"
      ;;
  esac
else
  die "Installation verification failed — binary not found or not executable at '${INSTALLED_AT}'."
fi

# ── Next steps ───────────────────────────────────────────────────────────────
printf "\n"
printf "${BLD}  Get started in 30 seconds:${RST}\n\n"
printf "    krew new my-app          # scaffold a new Krewire project\n"
printf "    cd my-app\n"
printf "    krew dev                 # start hot-reload dev server\n"
printf "    krew build               # build static output to .krewire/build\n"
printf "\n"
printf "  Documentation → https://krewire.com/docs/getting-started\n\n"
