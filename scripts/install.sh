#!/bin/sh
set -eu

# Fahis verified POSIX installer (SPEC §19.2, §19.4).
# Verifies the Ed25519 signature of manifest.json using the embedded public key,
# verifies the archive SHA-256 against the signed manifest, and installs only
# the fahis binary.

# Release key (generated 2026-12-04; the private key is kept off the repository).
EXPECTED_KEY_ID="0349674986ee2885"
PUBLIC_KEY_PEM="-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEANVQQL4o21eHA/VGbTL+WAK/xlqSMz0oeCa32E+qs5H0=
-----END PUBLIC KEY-----"

DEFAULT_BASE_URL="https://github.com/pinsay-dev/fahis/releases/download"
VERSION=""
INSTALL_DIR="${HOME:-}/.local/bin"
TMP_DIR=""

usage() {
    cat <<'EOF'
Usage: install.sh --version <X.Y.Z> [--dir <DIR>]

Options:
  --version <V>   Exact Fahis version to install (required; "latest" is not allowed)
  --dir <DIR>     Target directory for the fahis binary (default: $HOME/.local/bin)
  -h, --help      Show this help message
EOF
}

err() {
    printf 'fahis-install: error: %s\n' "$1" >&2
}

cleanup() {
    if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ]; then
        rm -rf "$TMP_DIR"
    fi
}

trap cleanup EXIT INT TERM

while [ "$#" -gt 0 ]; do
    case "$1" in
        --version)
            if [ "$#" -lt 2 ]; then
                err "--version requires a value"
                exit 1
            fi
            VERSION="$2"
            shift 2
            ;;
        --version=*)
            VERSION="${1#--version=}"
            shift
            ;;
        --dir)
            if [ "$#" -lt 2 ]; then
                err "--dir requires a value"
                exit 1
            fi
            INSTALL_DIR="$2"
            shift 2
            ;;
        --dir=*)
            INSTALL_DIR="${1#--dir=}"
            shift
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        *)
            err "unknown argument: $1"
            usage >&2
            exit 1
            ;;
    esac
done

if [ -z "$VERSION" ]; then
    err "--version is required (exact X.Y.Z; 'latest' is not supported)"
    exit 1
fi

if [ "$VERSION" = "latest" ]; then
    err "'latest' is not allowed; pass an exact version (e.g. --version 0.1.0)"
    exit 1
fi

if ! printf '%s\n' "$VERSION" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'; then
    err "invalid version '$VERSION' (expected exact X.Y.Z without leading 'v')"
    exit 1
fi

if [ -z "$INSTALL_DIR" ]; then
    err "--dir must not be empty"
    exit 1
fi

OS_RAW="$(uname -s)"
case "$OS_RAW" in
    Darwin) OS="darwin" ;;
    Linux)  OS="linux" ;;
    *)
        err "unsupported operating system: $OS_RAW (supported: Darwin, Linux)"
        exit 1
        ;;
esac

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
    arm64|aarch64) ARCH="arm64" ;;
    x86_64|amd64)  ARCH="amd64" ;;
    *)
        err "unsupported architecture: $ARCH_RAW (supported: arm64, amd64)"
        exit 1
        ;;
esac

BASE_URL="${FAHIS_INSTALL_BASE_URL:-$DEFAULT_BASE_URL}"
BASE_URL="${BASE_URL%/}"

ALLOW_HTTP=0
case "$BASE_URL" in
    *[[:space:]]*)
        err "unsupported base URL '$BASE_URL' (HTTPS is required; HTTP is only allowed for loopback 127.0.0.1, [::1], or localhost)"
        exit 1
        ;;
    https://*)
        ALLOW_HTTP=0
        ;;
    http://*)
        if printf '%s\n' "$BASE_URL" | grep -Eq '^http://(127\.0\.0\.1|\[::1\]|localhost)(:[0-9]{1,5})?(/.*)?$'; then
            ALLOW_HTTP=1
        else
            err "unsupported base URL '$BASE_URL' (HTTPS is required; HTTP is only allowed for loopback 127.0.0.1, [::1], or localhost)"
            exit 1
        fi
        ;;
    *)
        err "unsupported base URL '$BASE_URL' (HTTPS is required; HTTP is only allowed for loopback 127.0.0.1, [::1], or localhost)"
        exit 1
        ;;
esac

find_openssl() {
    if [ -n "${FAHIS_INSTALL_OPENSSL:-}" ]; then
        set -- "$FAHIS_INSTALL_OPENSSL"
    else
        set -- openssl /opt/homebrew/bin/openssl /opt/homebrew/opt/openssl@3/bin/openssl /usr/local/opt/openssl@3/bin/openssl
    fi
    for candidate in "$@"; do
        if command -v "$candidate" >/dev/null 2>&1; then
            if "$candidate" pkeyutl -help 2>&1 | grep -q -- '-rawin'; then
                printf '%s\n' "$candidate"
                return 0
            fi
        fi
    done
    return 1
}

print_manual_verification() {
    cat >&2 <<EOF
fahis-install: error: OpenSSL >= 1.1.1 with Ed25519 (-rawin) support is required to verify the release signature.
Signature verification is never skipped.

To install manually after installing OpenSSL >= 1.1.1 (e.g. 'brew install openssl@3' on macOS or 'apt-get install openssl' / 'apk add openssl' on Linux):
  1. Download manifest.json, manifest.json.sig, and fahis_${VERSION}_${OS}_${ARCH}.tar.gz from:
     ${BASE_URL}/v${VERSION}/
  2. Save the Fahis release public key (key ID ${EXPECTED_KEY_ID}) to pub.pem:
${PUBLIC_KEY_PEM}
  3. Decode the base64 signature (3rd field of manifest.json.sig) to manifest.sig.bin and verify:
     openssl pkeyutl -verify -pubin -inkey pub.pem -rawin -in manifest.json -sigfile manifest.sig.bin
  4. Verify the archive SHA-256 matches the entry in manifest.json:
     sha256sum fahis_${VERSION}_${OS}_${ARCH}.tar.gz   # or: shasum -a 256 ...
  5. Extract only the fahis binary into ${INSTALL_DIR}:
     tar -xzf fahis_${VERSION}_${OS}_${ARCH}.tar.gz -C "${INSTALL_DIR}" fahis
EOF
}

if ! OPENSSL_BIN="$(find_openssl)"; then
    print_manual_verification
    exit 1
fi

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/fahis-install.XXXXXX")"
PUB_PEM="$TMP_DIR/pub.pem"
printf '%s\n' "$PUBLIC_KEY_PEM" > "$PUB_PEM"

if ! "$OPENSSL_BIN" pkey -pubin -in "$PUB_PEM" -noout >/dev/null 2>&1; then
    print_manual_verification
    exit 1
fi

# Shared tail of a capped download: the tool's exit status was saved in "$out.rc" and the body was cut at max + 1 bytes.
finish_capped() {
    out="$1"
    max="$2"
    url="$3"
    tool_rc="$(cat "$out.rc" 2>/dev/null || true)"
    rm -f "$out.rc"
    if [ "$tool_rc" != "0" ] && [ "$(wc -c < "$out" | tr -d ' ')" -le "$max" ]; then
        err "download failed: $url"
        exit 1
    fi
}

download() {
    url="$1"
    out="$2"
    max="$3"
    if command -v curl >/dev/null 2>&1; then
        # Stream through head so the cap holds even where curl ignores --max-filesize (chunked bodies, curl < 8.4.0).
        rm -f "$out.rc"
        if [ "$ALLOW_HTTP" -eq 1 ]; then
            { curl -fsS --proto '=http' --max-filesize "$max" --max-time 600 --connect-timeout 30 \
                --speed-limit 1024 --speed-time 60 --max-redirs 5 -o - "$url"; echo $? > "$out.rc"; } \
                | head -c "$((max + 1))" > "$out"
        else
            { curl -fsSL --proto '=https' --proto-redir '=https' --tlsv1.2 --max-filesize "$max" --max-time 600 \
                --connect-timeout 30 --speed-limit 1024 --speed-time 60 --max-redirs 5 -o - "$url"; echo $? > "$out.rc"; } \
                | head -c "$((max + 1))" > "$out"
        fi
        finish_capped "$out" "$max" "$url"
    elif command -v wget >/dev/null 2>&1; then
        if [ "$ALLOW_HTTP" -eq 1 ]; then
            if wget --help 2>&1 | grep -q -- '--max-redirect'; then
                set -- -q --max-redirect=0 --timeout=30 --tries=1
            else
                set -- -q -T 30
            fi
        elif wget --help 2>&1 | grep -q -- '--https-only'; then
            set -- -q --https-only --secure-protocol=TLSv1_2 --timeout=30 --tries=1 --max-redirect=5
        else
            err "wget here cannot enforce HTTPS-only downloads; install curl (e.g. apk add curl) and re-run"
            exit 1
        fi
        # wget has no byte cap and its timeout is per read: stream it through head (cap + 1 bytes) under an overall
        # timeout, which is therefore required.
        if ! command -v timeout >/dev/null 2>&1; then
            err "wget needs the 'timeout' command for a bounded download; install curl or coreutils and re-run"
            exit 1
        fi
        rm -f "$out.rc"
        { timeout 600 wget "$@" -O - "$url"; echo $? > "$out.rc"; } | head -c "$((max + 1))" > "$out"
        finish_capped "$out" "$max" "$url"
    else
        err "neither curl nor wget is installed"
        exit 1
    fi
    if [ "$(wc -c < "$out" | tr -d ' ')" -gt "$max" ]; then
        err "download larger than allowed: $url"
        exit 1
    fi
}

RELEASE_URL="${BASE_URL}/v${VERSION}"
MANIFEST_FILE="$TMP_DIR/manifest.json"
SIG_FILE="$TMP_DIR/manifest.json.sig"
RAW_SIG_FILE="$TMP_DIR/manifest.sig.bin"
ARCHIVE_NAME="fahis_${VERSION}_${OS}_${ARCH}.tar.gz"
ARCHIVE_FILE="$TMP_DIR/$ARCHIVE_NAME"

download "${RELEASE_URL}/manifest.json" "$MANIFEST_FILE" 1048576
download "${RELEASE_URL}/manifest.json.sig" "$SIG_FILE" 65536

SIG_LINES="$(wc -l < "$SIG_FILE" | tr -d ' ')"
if [ "$SIG_LINES" -gt 1 ]; then
    err "malformed manifest signature (expected single line)"
    exit 1
fi

SIG_LINE="$(tr -d '\r\n' < "$SIG_FILE")"
SIG_PREFIX="$(printf '%s\n' "$SIG_LINE" | awk 'NF == 3 { print $1 }')"
SIG_KEY_ID="$(printf '%s\n' "$SIG_LINE" | awk 'NF == 3 { print $2 }')"
SIG_B64="$(printf '%s\n' "$SIG_LINE" | awk 'NF == 3 { print $3 }')"

if [ "$SIG_PREFIX" != "fahis-signature-v1" ] || [ -z "$SIG_KEY_ID" ] || [ -z "$SIG_B64" ]; then
    err "malformed manifest signature format"
    exit 1
fi

if [ "$SIG_KEY_ID" != "$EXPECTED_KEY_ID" ]; then
    err "unknown manifest signing key '$SIG_KEY_ID' (expected '$EXPECTED_KEY_ID')"
    exit 1
fi

if ! printf '%s' "$SIG_B64" | "$OPENSSL_BIN" base64 -d -A > "$RAW_SIG_FILE" 2>/dev/null; then
    err "failed to decode manifest signature"
    exit 1
fi

if ! "$OPENSSL_BIN" pkeyutl -verify -pubin -inkey "$PUB_PEM" -rawin -in "$MANIFEST_FILE" -sigfile "$RAW_SIG_FILE" >/dev/null 2>&1; then
    err "manifest signature verification failed"
    exit 1
fi

MANIFEST_VERSION="$(awk '
    /"version"[[:space:]]*:/ {
        line = $0
        sub(/^.*"version"[[:space:]]*:[[:space:]]*"/, "", line)
        sub(/".*$/, "", line)
        print line
        exit
    }
' "$MANIFEST_FILE")"

if [ "$MANIFEST_VERSION" != "$VERSION" ]; then
    err "manifest version '$MANIFEST_VERSION' does not match requested version '$VERSION'"
    exit 1
fi

EXPECTED_SHA="$(awk -v target="$ARCHIVE_NAME" '
    /"name"[[:space:]]*:/ {
        line = $0
        sub(/^.*"name"[[:space:]]*:[[:space:]]*"/, "", line)
        sub(/".*$/, "", line)
        matched = (line == target)
    }
    matched && /"sha256"[[:space:]]*:/ {
        line = $0
        sub(/^.*"sha256"[[:space:]]*:[[:space:]]*"/, "", line)
        sub(/".*$/, "", line)
        print line
        exit
    }
' "$MANIFEST_FILE")"

if ! printf '%s\n' "$EXPECTED_SHA" | grep -Eq '^[0-9a-f]{64}$'; then
    err "asset '$ARCHIVE_NAME' not found or missing valid sha256 in signed manifest"
    exit 1
fi

EXPECTED_SIZE="$(awk -v target="$ARCHIVE_NAME" '
    /"name"[[:space:]]*:/ {
        line = $0
        sub(/^.*"name"[[:space:]]*:[[:space:]]*"/, "", line)
        sub(/".*$/, "", line)
        matched = (line == target)
    }
    matched && /"size"[[:space:]]*:/ {
        line = $0
        sub(/^.*"size"[[:space:]]*:[[:space:]]*/, "", line)
        sub(/[^0-9].*$/, "", line)
        print line
        exit
    }
' "$MANIFEST_FILE")"

if ! printf '%s\n' "$EXPECTED_SIZE" | grep -Eq '^[0-9]+$' || [ "$EXPECTED_SIZE" -le 0 ]; then
    err "asset '$ARCHIVE_NAME' has no valid size in signed manifest"
    exit 1
fi

download "${RELEASE_URL}/${ARCHIVE_NAME}" "$ARCHIVE_FILE" "$EXPECTED_SIZE"

ACTUAL_SIZE="$(wc -c < "$ARCHIVE_FILE" | tr -d ' ')"
if [ "$ACTUAL_SIZE" != "$EXPECTED_SIZE" ]; then
    err "size mismatch for ${ARCHIVE_NAME} (expected ${EXPECTED_SIZE}, got ${ACTUAL_SIZE})"
    exit 1
fi

compute_sha256() {
    file="$1"
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$file" | awk '{ print tolower($1) }'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$file" | awk '{ print tolower($1) }'
    else
        "$OPENSSL_BIN" dgst -sha256 "$file" | awk '{ print tolower($NF) }'
    fi
}

ACTUAL_SHA="$(compute_sha256 "$ARCHIVE_FILE")"
if [ "$ACTUAL_SHA" != "$EXPECTED_SHA" ]; then
    err "SHA-256 checksum mismatch for ${ARCHIVE_NAME} (expected ${EXPECTED_SHA}, got ${ACTUAL_SHA})"
    exit 1
fi

EXTRACT_DIR="$TMP_DIR/extract"
mkdir -p "$EXTRACT_DIR" "$INSTALL_DIR"
tar -xzf "$ARCHIVE_FILE" -C "$EXTRACT_DIR" fahis

if [ ! -f "$EXTRACT_DIR/fahis" ]; then
    err "archive ${ARCHIVE_NAME} did not contain fahis binary"
    exit 1
fi

cp "$EXTRACT_DIR/fahis" "$INSTALL_DIR/fahis"
chmod 0755 "$INSTALL_DIR/fahis"

printf 'Installed fahis %s to %s/fahis\n' "$VERSION" "$INSTALL_DIR"

case ":${PATH:-}:" in
    *":${INSTALL_DIR}:"*) ;;
    *)
        printf 'Note: %s is not in your PATH. Add it with:\n' "$INSTALL_DIR"
        printf "  export PATH=\"%s:\$PATH\"\n" "$INSTALL_DIR"
        ;;
esac
