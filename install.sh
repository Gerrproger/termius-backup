#!/bin/bash
set -euo pipefail

REPO="Gerrproger/termius-backup"
INSTALL_DIR="${HOME}/.local/bin"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

# Detect platform
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$ARCH" in
    x86_64)  ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *) echo "Unsupported architecture: $ARCH"; exit 1 ;;
esac

case "$OS" in
    darwin|linux) ;;
    *) echo "Unsupported OS: $OS (use install.ps1 for Windows)"; exit 1 ;;
esac

BINARY="tb-${OS}-${ARCH}"
curl_args=(--silent --show-error --max-redirs 0 --proto '=https')

download_url() {
    local initial_url="$1"
    local output="$2"
    local kind="$3"
    local tag="${4:-}"
    local asset="${5:-}"
    local current_url="$initial_url"
    local headers status location redirects=0

    while true; do
        case "$kind:$current_url" in
            "api:https://api.github.com/repos/${REPO}/releases/latest") ;;
            "asset:https://github.com/${REPO}/releases/download/${tag}/${asset}") ;;
            "asset:https://release-assets.githubusercontent.com/"*) ;;
            "asset:https://objects.githubusercontent.com/"*) ;;
            *) echo "Unsafe update URL or redirect: $current_url" >&2; return 1 ;;
        esac

        headers="$(mktemp "${TMP_DIR}/headers.XXXXXX")"
        status="$(curl "${curl_args[@]}" --dump-header "$headers" --output "$output" \
            --write-out '%{http_code}' "$current_url")"
        location="$(awk 'tolower($1) == "location:" { sub("\r$", "", $2); print $2 }' "$headers" | tail -n 1)"
        case "$status" in
            200) rm -f "$headers"; return 0 ;;
            301|302|303|307|308)
                if [[ -z "$location" ]] || [[ "$location" != https://* ]]; then
                    rm -f "$headers"
                    echo "Unsafe redirect from: $current_url" >&2
                    return 1
                fi
                current_url="$location"
                redirects=$((redirects + 1))
                if (( redirects >= 10 )); then
                    rm -f "$headers"
                    echo "Too many update redirects" >&2
                    return 1
                fi
                ;;
            *)
                rm -f "$headers"
                echo "Download failed with HTTP status ${status}: ${current_url}" >&2
                return 1
                ;;
        esac
        rm -f "$headers"
    done
}

RELEASE_JSON="${TMP_DIR}/release.json"
download_url "https://api.github.com/repos/${REPO}/releases/latest" "$RELEASE_JSON" api
LATEST="$(grep '"tag_name"' "$RELEASE_JSON" \
    | sed -E 's/.*"([^"]+)".*/\1/' \
    | head -n 1)"

if [[ ! "$LATEST" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "Invalid release tag: $LATEST" >&2
    exit 1
fi

echo "Installing tb ${LATEST} for ${OS}/${ARCH}..."

BASE_URL="https://github.com/${REPO}/releases/download/${LATEST}"
download_url "${BASE_URL}/checksums.txt" "${TMP_DIR}/checksums.txt" asset "$LATEST" checksums.txt
download_url "${BASE_URL}/${BINARY}" "${TMP_DIR}/${BINARY}" asset "$LATEST" "$BINARY"

CHECKSUM_LINE=$(awk -v name="$BINARY" '$2 == name || $2 == "*" name { print }' "${TMP_DIR}/checksums.txt")
if [[ $(printf '%s\n' "$CHECKSUM_LINE" | sed '/^$/d' | wc -l | tr -d ' ') -ne 1 ]] ||
   [[ ! "$CHECKSUM_LINE" =~ ^[[:xdigit:]]{64}[[:space:]] ]]; then
    echo "Missing or invalid checksum for ${BINARY}" >&2
    exit 1
fi

EXPECTED=$(printf '%s\n' "$CHECKSUM_LINE" | awk '{ print tolower($1) }')
if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL=$(sha256sum "${TMP_DIR}/${BINARY}" | awk '{ print tolower($1) }')
else
    ACTUAL=$(shasum -a 256 "${TMP_DIR}/${BINARY}" | awk '{ print tolower($1) }')
fi
if [[ "$EXPECTED" != "$ACTUAL" ]]; then
    echo "Checksum mismatch for ${BINARY}" >&2
    exit 1
fi

mkdir -p "$INSTALL_DIR"
install -m 755 "${TMP_DIR}/${BINARY}" "${INSTALL_DIR}/.tb.new"
mv -f "${INSTALL_DIR}/.tb.new" "${INSTALL_DIR}/tb"

# Check if INSTALL_DIR is in PATH
if ! echo "$PATH" | tr ':' '\n' | grep -q "^${INSTALL_DIR}$"; then
    echo ""
    echo "Add this to your shell profile (~/.bashrc, ~/.zshrc, etc.):"
    echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
    echo ""
fi

echo "Installed: ${INSTALL_DIR}/tb"
echo "Run 'tb help' to get started."
