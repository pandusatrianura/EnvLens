#!/bin/sh
set -eu

REPO="pandusatrianura/EnvLens"
VERSION="${ENVLENS_VERSION:-latest}"
INSTALL_DIR="${ENVLENS_INSTALL_DIR:-}"

log() {
    printf '%s\n' "$*"
}

fail() {
    printf 'error: %s\n' "$*" >&2
    exit 1
}

validate_version() {
    case "$1" in
        latest)
            return 0
            ;;
        *)
            if printf '%s\n' "$1" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$'; then
                return 0
            fi
            fail "invalid ENVLENS_VERSION '$1': expected 'latest' or semver tag like 'v0.3.0'"
            ;;
    esac
}

detect_os() {
    os_raw="$(uname -s)"
    case "$os_raw" in
        Linux)
            printf 'linux'
            ;;
        Darwin)
            printf 'darwin'
            ;;
        MINGW*|MSYS*|CYGWIN*)
            fail "Windows detected ($os_raw); use scripts/install.ps1 via PowerShell instead"
            ;;
        *)
            fail "unsupported operating system: $os_raw"
            ;;
    esac
}

detect_arch() {
    arch_raw="$(uname -m)"
    case "$arch_raw" in
        x86_64|amd64)
            printf 'amd64'
            ;;
        aarch64|arm64)
            printf 'arm64'
            ;;
        *)
            fail "unsupported CPU architecture: $arch_raw"
            ;;
    esac
}

resolve_install_dir() {
    if [ -n "$INSTALL_DIR" ]; then
        printf '%s' "$INSTALL_DIR"
        return 0
    fi
    if [ -d "/usr/local/bin" ] && [ -w "/usr/local/bin" ]; then
        printf '/usr/local/bin'
        return 0
    fi
    if [ -z "${HOME:-}" ]; then
        fail "HOME is not set and /usr/local/bin is not writable; set ENVLENS_INSTALL_DIR explicitly"
    fi
    printf '%s/.local/bin' "$HOME"
}

download_file() {
    url="$1"
    dest="$2"
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL --proto '=https' --tlsv1.2 -o "$dest" "$url" || fail "failed to download $url"
        return 0
    fi
    if command -v wget >/dev/null 2>&1; then
        wget -q -O "$dest" "$url" || fail "failed to download $url"
        return 0
    fi
    fail "either curl or wget is required to download EnvLens"
}

compute_sha256() {
    file_path="$1"
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$file_path" | awk '{ print tolower($1) }'
        return 0
    fi
    if command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$file_path" | awk '{ print tolower($1) }'
        return 0
    fi
    fail "SHA-256 verification tool not found (requires sha256sum or shasum); aborting installation"
}

verify_checksum() {
    checksum_file="$1"
    asset_name="$2"
    asset_path="$3"

    expected="$(awk -v target="$asset_name" '{ sub(/^\*/, "", $2); if ($2 == target) { print tolower($1); exit } }' "$checksum_file")"
    if [ -z "$expected" ]; then
        fail "checksum entry for '$asset_name' not found in checksums.txt"
    fi
    if ! printf '%s\n' "$expected" | grep -Eq '^[0-9a-f]{64}$'; then
        fail "invalid SHA-256 format in checksums.txt for '$asset_name'"
    fi

    actual="$(compute_sha256 "$asset_path")"
    if [ "$actual" != "$expected" ]; then
        fail "SHA-256 mismatch for $asset_name (expected $expected, got $actual)"
    fi
}

main() {
    validate_version "$VERSION"
    OS="$(detect_os)"
    ARCH="$(detect_arch)"
    TARGET_DIR="$(resolve_install_dir)"
    ASSET="envlens_${OS}_${ARCH}"

    if [ "$VERSION" = "latest" ]; then
        BASE_URL="https://github.com/${REPO}/releases/latest/download"
    else
        BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
    fi

    TMP_DIR="$(mktemp -d)"
    cleanup() {
        rm -rf "$TMP_DIR"
    }
    trap cleanup EXIT INT TERM

    log "Downloading ${ASSET} (${VERSION})..."
    download_file "${BASE_URL}/${ASSET}" "${TMP_DIR}/${ASSET}"
    download_file "${BASE_URL}/checksums.txt" "${TMP_DIR}/checksums.txt"

    log "Verifying SHA-256 checksum..."
    verify_checksum "${TMP_DIR}/checksums.txt" "$ASSET" "${TMP_DIR}/${ASSET}"

    mkdir -p "$TARGET_DIR"
    STAGE_PATH="${TARGET_DIR}/.envlens.tmp.$$"
    FINAL_PATH="${TARGET_DIR}/envlens"
    cp "${TMP_DIR}/${ASSET}" "$STAGE_PATH"
    chmod 755 "$STAGE_PATH"
    mv -f "$STAGE_PATH" "$FINAL_PATH"

    log "Installed envlens to ${FINAL_PATH}"
    case ":${PATH:-}:" in
        *":${TARGET_DIR}:"*)
            ;;
        *)
            log "Add ${TARGET_DIR} to your PATH:"
            log "  export PATH=\"${TARGET_DIR}:\$PATH\""
            ;;
    esac
    log "Run 'envlens version' to verify the installation."
}

main "$@"
