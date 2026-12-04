#!/bin/sh
set -eu

# Local end-to-end test for GoReleaser snapshot + signmanifest + scripts/install.sh (run as a dev-key copy).

KEY_PATH="${FAHIS_DEV_SIGNING_KEY:-$HOME/tmp/fahis-dev-signing.key}"
PORT="${FAHIS_TEST_PORT:-8799}"
SERVER_PID=""
TMP_DIR=""

cleanup() {
    if [ -n "$SERVER_PID" ]; then
        kill "$SERVER_PID" 2>/dev/null || true
        wait "$SERVER_PID" 2>/dev/null || true
    fi
    if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ]; then
        rm -rf "$TMP_DIR"
    fi
}

trap cleanup EXIT INT TERM

if [ ! -f "$KEY_PATH" ]; then
    printf 'install_test: error: dev signing key not found at %s\n' "$KEY_PATH" >&2
    exit 1
fi

if command -v syft >/dev/null 2>&1; then
    goreleaser release --snapshot --clean --skip=publish
else
    goreleaser release --snapshot --clean --skip=publish,sbom
fi

VERSION="$(python3 -c 'import json; print(json.load(open("dist/metadata.json"))["version"])')"
if [ -z "$VERSION" ]; then
    printf 'install_test: error: could not read version from dist/metadata.json\n' >&2
    exit 1
fi

go run ./release/signmanifest --key "$KEY_PATH" --dist dist --version "$VERSION"

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/fahis-install-test.XXXXXX")"
# The real installer embeds the release key; tests run a copy that trusts the dev key (tests/distribution/test-installers.sh).
sh tests/distribution/test-installers.sh "$KEY_PATH" "$TMP_DIR/installers"
INSTALLER="$TMP_DIR/installers/install.sh"
SERVE_DIR="$TMP_DIR/serve"
RELEASE_DIR="$SERVE_DIR/v${VERSION}"
TAMPER_DIR="$SERVE_DIR/tampered/v${VERSION}"
TAMPER_MANIFEST_DIR="$SERVE_DIR/tampered-manifest/v${VERSION}"
TAMPER_SIG_DIR="$SERVE_DIR/tampered-sig/v${VERSION}"
UNKNOWN_KEY_DIR="$SERVE_DIR/unknown-key/v${VERSION}"
BIG_MANIFEST_DIR="$SERVE_DIR/big-manifest/v${VERSION}"
SIZE_DIR="$SERVE_DIR/size-mismatch/v${VERSION}"
BIG_ARCHIVE_DIR="$SERVE_DIR/big-archive/v${VERSION}"
mkdir -p "$BIG_MANIFEST_DIR" "$SIZE_DIR" "$BIG_ARCHIVE_DIR" "$RELEASE_DIR" "$TAMPER_DIR" "$TAMPER_MANIFEST_DIR" "$TAMPER_SIG_DIR" "$UNKNOWN_KEY_DIR"

cp dist/manifest.json dist/manifest.json.sig dist/*.tar.gz dist/*.zip "$RELEASE_DIR/"
cp dist/manifest.json dist/manifest.json.sig dist/*.tar.gz dist/*.zip "$TAMPER_DIR/"
cp dist/manifest.json dist/manifest.json.sig dist/*.tar.gz dist/*.zip "$TAMPER_MANIFEST_DIR/"
cp dist/manifest.json dist/manifest.json.sig dist/*.tar.gz dist/*.zip "$TAMPER_SIG_DIR/"
cp dist/manifest.json dist/manifest.json.sig dist/*.tar.gz dist/*.zip "$UNKNOWN_KEY_DIR/"
cp dist/manifest.json dist/manifest.json.sig dist/*.tar.gz dist/*.zip "$BIG_MANIFEST_DIR/"
cp dist/manifest.json dist/manifest.json.sig dist/*.tar.gz dist/*.zip "$SIZE_DIR/"
cp dist/manifest.json dist/manifest.json.sig dist/*.tar.gz dist/*.zip "$BIG_ARCHIVE_DIR/"

OS_RAW="$(uname -s)"
case "$OS_RAW" in
    Darwin) HOST_OS="darwin" ;;
    Linux)  HOST_OS="linux" ;;
    *)
        printf 'install_test: error: unsupported OS %s\n' "$OS_RAW" >&2
        exit 1
        ;;
esac

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
    arm64|aarch64) HOST_ARCH="arm64" ;;
    x86_64|amd64)  HOST_ARCH="amd64" ;;
    *)
        printf 'install_test: error: unsupported arch %s\n' "$ARCH_RAW" >&2
        exit 1
        ;;
esac

HOST_ARCHIVE="fahis_${VERSION}_${HOST_OS}_${HOST_ARCH}.tar.gz"
# Same-size tamper (last byte flipped) so the SHA-256 check, not the size check, is what rejects it.
python3 - "$TAMPER_DIR/$HOST_ARCHIVE" <<'PY'
import sys
p = sys.argv[1]
b = bytearray(open(p, "rb").read())
b[-1] ^= 0xFF
open(p, "wb").write(bytes(b))
PY

# Oversized manifest (2 MiB, above the 1 MiB cap).
python3 - "$BIG_MANIFEST_DIR/manifest.json" <<'PY'
import sys
with open(sys.argv[1], "ab") as f:
    f.write(b" " * (2 * 1024 * 1024))
PY
# Archive shorter than the signed manifest size, and one longer than it.
python3 - "$SIZE_DIR/$HOST_ARCHIVE" "$BIG_ARCHIVE_DIR/$HOST_ARCHIVE" <<'PY'
import sys
short, big = sys.argv[1], sys.argv[2]
d = open(short, "rb").read()
open(short, "wb").write(d[:-16])
open(big, "ab").write(b"x" * 16)
PY

# Tamper archive AND update manifest.json with the matching new hash/size (without re-signing).
printf 'tampered-manifest' >> "$TAMPER_MANIFEST_DIR/$HOST_ARCHIVE"
python3 - "$TAMPER_MANIFEST_DIR/$HOST_ARCHIVE" "$TAMPER_MANIFEST_DIR/manifest.json" "$HOST_ARCHIVE" <<'PY'
import hashlib, json, os, sys
archive_path, manifest_path, archive_name = sys.argv[1], sys.argv[2], sys.argv[3]
with open(archive_path, "rb") as f:
    data = f.read()
digest = hashlib.sha256(data).hexdigest()
size = len(data)
with open(manifest_path, "r", encoding="utf-8") as f:
    manifest = json.load(f)
for asset in manifest["assets"]:
    if asset["name"] == archive_name:
        asset["sha256"] = digest
        asset["size"] = size
        break
with open(manifest_path, "w", encoding="utf-8") as f:
    json.dump(manifest, f, indent=2)
    f.write("\n")
PY

# Flip a bit in the base64 signature payload of manifest.json.sig.
python3 - "$TAMPER_SIG_DIR/manifest.json.sig" <<'PY'
import base64, sys
sig_path = sys.argv[1]
with open(sig_path, "r", encoding="utf-8") as f:
    parts = f.read().strip().split()
raw = bytearray(base64.b64decode(parts[2]))
raw[0] ^= 0x01
parts[2] = base64.b64encode(bytes(raw)).decode("ascii")
with open(sig_path, "w", encoding="utf-8") as f:
    f.write(" ".join(parts) + "\n")
PY

# Replace signing key ID with an unknown key ID.
python3 - "$UNKNOWN_KEY_DIR/manifest.json.sig" <<'PY'
import sys
sig_path = sys.argv[1]
with open(sig_path, "r", encoding="utf-8") as f:
    parts = f.read().strip().split()
parts[1] = "0000000000000000"
with open(sig_path, "w", encoding="utf-8") as f:
    f.write(" ".join(parts) + "\n")
PY

python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$SERVE_DIR" >/dev/null 2>&1 &
SERVER_PID=$!

READY=0
for _ in 1 2 3 4 5 6 7 8 9 10; do
    if curl -fsS "http://127.0.0.1:${PORT}/v${VERSION}/manifest.json" >/dev/null 2>&1; then
        READY=1
        break
    fi
    sleep 0.2
done

if [ "$READY" -ne 1 ]; then
    printf 'install_test: error: local HTTP server failed to start on 127.0.0.1:%s\n' "$PORT" >&2
    exit 1
fi

# Negative test 1: tampered archive must fail with checksum error.
TAMPER_OUT="$TMP_DIR/tamper.out"
if FAHIS_INSTALL_BASE_URL="http://127.0.0.1:${PORT}/tampered" \
    sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/badbin" >"$TAMPER_OUT" 2>&1; then
    printf 'install_test: error: tampered archive unexpectedly succeeded\n' >&2
    cat "$TAMPER_OUT" >&2
    exit 1
fi

printf 'Tampered archive check (expected failure):\n'
cat "$TAMPER_OUT"
if ! grep -qi 'checksum' "$TAMPER_OUT"; then
    printf 'install_test: error: tampered archive run did not report a checksum error\n' >&2
    exit 1
fi
if [ -e "$TMP_DIR/badbin/fahis" ]; then
    printf 'install_test: error: tampered archive run installed a binary\n' >&2
    exit 1
fi

# Negative test 2: modified manifest.json (with matching replacement archive hash) must fail with signature error before archive check.
TAMPER_MANIFEST_OUT="$TMP_DIR/tamper-manifest.out"
if FAHIS_INSTALL_BASE_URL="http://127.0.0.1:${PORT}/tampered-manifest" \
    sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/badbin-manifest" >"$TAMPER_MANIFEST_OUT" 2>&1; then
    printf 'install_test: error: tampered manifest unexpectedly succeeded\n' >&2
    cat "$TAMPER_MANIFEST_OUT" >&2
    exit 1
fi

printf 'Tampered manifest check (expected failure):\n'
cat "$TAMPER_MANIFEST_OUT"
if ! grep -qi 'signature' "$TAMPER_MANIFEST_OUT" || grep -qi 'checksum' "$TAMPER_MANIFEST_OUT"; then
    printf 'install_test: error: tampered manifest run did not fail with a signature error before archive check\n' >&2
    exit 1
fi
if [ -e "$TMP_DIR/badbin-manifest/fahis" ]; then
    printf 'install_test: error: tampered manifest run installed a binary\n' >&2
    exit 1
fi

# Negative test 3: modified manifest.json.sig must fail with signature error before archive check.
TAMPER_SIG_OUT="$TMP_DIR/tamper-sig.out"
if FAHIS_INSTALL_BASE_URL="http://127.0.0.1:${PORT}/tampered-sig" \
    sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/badbin-sig" >"$TAMPER_SIG_OUT" 2>&1; then
    printf 'install_test: error: tampered signature unexpectedly succeeded\n' >&2
    cat "$TAMPER_SIG_OUT" >&2
    exit 1
fi

printf 'Tampered signature check (expected failure):\n'
cat "$TAMPER_SIG_OUT"
if ! grep -qi 'signature' "$TAMPER_SIG_OUT" || grep -qi 'checksum' "$TAMPER_SIG_OUT"; then
    printf 'install_test: error: tampered signature run did not fail with a signature error before archive check\n' >&2
    exit 1
fi
if [ -e "$TMP_DIR/badbin-sig/fahis" ]; then
    printf 'install_test: error: tampered signature run installed a binary\n' >&2
    exit 1
fi

# Negative test 4: unknown signing key ID must fail before archive check.
UNKNOWN_KEY_OUT="$TMP_DIR/unknown-key.out"
if FAHIS_INSTALL_BASE_URL="http://127.0.0.1:${PORT}/unknown-key" \
    sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/badbin-key" >"$UNKNOWN_KEY_OUT" 2>&1; then
    printf 'install_test: error: unknown key ID unexpectedly succeeded\n' >&2
    cat "$UNKNOWN_KEY_OUT" >&2
    exit 1
fi

printf 'Unknown key ID check (expected failure):\n'
cat "$UNKNOWN_KEY_OUT"
if ! grep -qi 'unknown manifest signing key' "$UNKNOWN_KEY_OUT"; then
    printf 'install_test: error: unknown key ID run did not report an unknown signing key error\n' >&2
    exit 1
fi
if [ -e "$TMP_DIR/badbin-key/fahis" ]; then
    printf 'install_test: error: unknown key ID run installed a binary\n' >&2
    exit 1
fi

# Negative test 4b: bounded downloads. Nothing may be installed in any of these.
expect_bounded_fail() { # name tree needle-regex
    out="$TMP_DIR/$1.out"
    if FAHIS_INSTALL_BASE_URL="http://127.0.0.1:${PORT}/$2" \
        sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/bad-$1" >"$out" 2>&1; then
        printf 'install_test: error: %s unexpectedly succeeded\n' "$1" >&2
        cat "$out" >&2
        exit 1
    fi
    printf '%s check (expected failure):\n' "$1"
    cat "$out"
    if ! grep -Eqi "$3" "$out"; then
        printf 'install_test: error: %s run did not report: %s\n' "$1" "$3" >&2
        exit 1
    fi
    if grep -qi 'checksum' "$out"; then
        printf 'install_test: error: %s run reached the checksum check\n' "$1" >&2
        exit 1
    fi
    if [ -e "$TMP_DIR/bad-$1/fahis" ]; then
        printf 'install_test: error: %s run installed a binary\n' "$1" >&2
        exit 1
    fi
}
expect_bounded_fail oversized-manifest big-manifest 'larger than allowed|exit(ing)? (with )?(code )?63|maximum file size'
expect_bounded_fail short-archive size-mismatch 'size mismatch'
expect_bounded_fail oversized-archive big-archive 'larger than allowed|exit(ing)? (with )?(code )?63|maximum file size'

# Negative test 4c: wget without --https-only (BusyBox-like) and no curl, in HTTPS mode, must refuse.
STUB_DIR="$TMP_DIR/stubbin"
mkdir -p "$STUB_DIR"
for tool in sh awk sed tr wc grep cat printf mktemp uname dirname basename head tail cut rm mkdir cp chmod tar date id env openssl yes cat; do
    if p="$(command -v "$tool" 2>/dev/null)" && [ -x "$p" ]; then
        ln -sf "$p" "$STUB_DIR/$tool"
    fi
done
# Minimal timeout stand-in (macOS has none): drop the duration and run the command.
cat > "$STUB_DIR/timeout" <<'STUB'
#!/bin/sh
shift
exec "$@"
STUB
chmod +x "$STUB_DIR/timeout"
cat > "$STUB_DIR/wget" <<'STUB'
#!/bin/sh
# BusyBox-like wget: no --https-only in its help text.
echo "BusyBox v1.36 multi-call binary. Usage: wget [-qO] URL" >&2
exit 0
STUB
chmod +x "$STUB_DIR/wget"
WGET_OUT="$TMP_DIR/busybox-wget.out"
if PATH="$STUB_DIR" FAHIS_INSTALL_BASE_URL="https://127.0.0.1:${PORT}" \
    /bin/sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/bad-wget" >"$WGET_OUT" 2>&1; then
    printf 'install_test: error: BusyBox-like wget unexpectedly succeeded\n' >&2
    cat "$WGET_OUT" >&2
    exit 1
fi
cat "$WGET_OUT"
if ! grep -q 'cannot enforce HTTPS-only' "$WGET_OUT"; then
    printf 'install_test: error: wget without --https-only did not fail with the HTTPS-only message\n' >&2
    exit 1
fi
if [ -e "$TMP_DIR/bad-wget/fahis" ]; then
    printf 'install_test: error: wget run installed a binary\n' >&2
    exit 1
fi

# Negative test 4d: GNU-like wget-only PATH whose body never ends (HTTP test mode) must stop at the byte cap.
cat > "$STUB_DIR/wget" <<'STUB'
#!/bin/sh
# GNU-like wget: advertises --https-only and --max-redirect, then streams forever.
case "$*" in
    *--help*) echo "GNU Wget: --https-only --max-redirect"; exit 0 ;;
esac
exec yes xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
STUB
chmod +x "$STUB_DIR/wget"
ENDLESS_OUT="$TMP_DIR/endless-wget.out"
if PATH="$STUB_DIR" FAHIS_INSTALL_BASE_URL="http://127.0.0.1:${PORT}" \
    /bin/sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/bad-endless" >"$ENDLESS_OUT" 2>&1; then
    printf 'install_test: error: endless wget body unexpectedly succeeded\n' >&2
    exit 1
fi
cat "$ENDLESS_OUT"
if ! grep -q 'larger than allowed' "$ENDLESS_OUT"; then
    printf 'install_test: error: endless wget body did not fail with larger than allowed\n' >&2
    exit 1
fi
if [ -e "$TMP_DIR/bad-endless/fahis" ]; then
    printf 'install_test: error: endless wget run installed a binary\n' >&2
    exit 1
fi
# Negative test 4e: curl that ignores --max-filesize and streams forever must still stop at the byte cap.
CURL_DIR="$TMP_DIR/curlbin"
mkdir -p "$CURL_DIR"
for tool in "$STUB_DIR"/*; do
    case "$(basename "$tool")" in wget) ;; *) ln -sf "$(readlink "$tool" 2>/dev/null || echo "$tool")" "$CURL_DIR/$(basename "$tool")" ;; esac
done
cat > "$CURL_DIR/curl" <<'STUB'
#!/bin/sh
# Old curl: ignores --max-filesize, chunked body that never ends.
exec yes xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
STUB
chmod +x "$CURL_DIR/curl"
CURLEND_OUT="$TMP_DIR/endless-curl.out"
if PATH="$CURL_DIR" FAHIS_INSTALL_BASE_URL="http://127.0.0.1:${PORT}" \
    /bin/sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/bad-endless-curl" >"$CURLEND_OUT" 2>&1; then
    printf 'install_test: error: endless curl body unexpectedly succeeded\n' >&2
    exit 1
fi
cat "$CURLEND_OUT"
if ! grep -q 'larger than allowed' "$CURLEND_OUT"; then
    printf 'install_test: error: endless curl body did not fail with larger than allowed\n' >&2
    exit 1
fi
if [ -e "$TMP_DIR/bad-endless-curl/fahis" ]; then
    printf 'install_test: error: endless curl run installed a binary\n' >&2
    exit 1
fi

# Negative test 4f: wget-only PATH without timeout must refuse.
NOTO_DIR="$TMP_DIR/notimeoutbin"
mkdir -p "$NOTO_DIR"
for tool in "$STUB_DIR"/*; do
    case "$(basename "$tool")" in timeout) ;; *) ln -sf "$(readlink "$tool" 2>/dev/null || echo "$tool")" "$NOTO_DIR/$(basename "$tool")" ;; esac
done
NOTO_OUT="$TMP_DIR/no-timeout.out"
if PATH="$NOTO_DIR" FAHIS_INSTALL_BASE_URL="http://127.0.0.1:${PORT}" \
    /bin/sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/bad-notimeout" >"$NOTO_OUT" 2>&1; then
    printf 'install_test: error: wget without timeout unexpectedly succeeded\n' >&2
    exit 1
fi
cat "$NOTO_OUT"
if ! grep -q "needs the 'timeout' command" "$NOTO_OUT"; then
    printf 'install_test: error: wget without timeout did not fail with the timeout message\n' >&2
    exit 1
fi
if [ -e "$TMP_DIR/bad-notimeout/fahis" ]; then
    printf 'install_test: error: wget-without-timeout run installed a binary\n' >&2
    exit 1
fi
printf 'Bounded download and wget HTTPS-only checks passed.\n'

# Negative tests for non-loopback and userinfo HTTP base URLs.
for bad_url in \
    "http://127.0.0.1.evil.example" \
    "http://127.0.0.1@evil" \
    "http://127.0.0.1:80@example.invalid" \
    "http://user@127.0.0.1:${PORT}" \
    "http://localhost.evil.example" \
    "http://[::1]@evil" \
    "http://example.com"; do
    BAD_URL_OUT="$TMP_DIR/bad-url.out"
    if FAHIS_INSTALL_BASE_URL="$bad_url" \
        sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/badbin-url" >"$BAD_URL_OUT" 2>&1; then
        printf 'install_test: error: non-loopback HTTP URL %s unexpectedly succeeded\n' "$bad_url" >&2
        cat "$BAD_URL_OUT" >&2
        exit 1
    fi
    if ! grep -qi 'unsupported base URL' "$BAD_URL_OUT"; then
        printf 'install_test: error: non-loopback HTTP URL %s did not fail with unsupported base URL:\n' "$bad_url" >&2
        cat "$BAD_URL_OUT" >&2
        exit 1
    fi
done
printf 'Non-loopback HTTP URL rejection checks passed.\n'

# Negative test 5: missing OpenSSL must fail with manual-verification instructions and install nothing.
MISSING_OPENSSL_ERR="$TMP_DIR/missing-openssl.err"
if FAHIS_INSTALL_OPENSSL="/nonexistent/openssl" \
    FAHIS_INSTALL_BASE_URL="http://127.0.0.1:${PORT}" \
    sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/badbin-openssl" >/dev/null 2>"$MISSING_OPENSSL_ERR"; then
    printf 'install_test: error: missing OpenSSL unexpectedly succeeded\n' >&2
    cat "$MISSING_OPENSSL_ERR" >&2
    exit 1
fi

if ! grep -q 'Signature verification is never skipped.' "$MISSING_OPENSSL_ERR" || \
    ! grep -q 'To install manually' "$MISSING_OPENSSL_ERR"; then
    printf 'install_test: error: missing OpenSSL run did not print manual-verification diagnostic on stderr:\n' >&2
    cat "$MISSING_OPENSSL_ERR" >&2
    exit 1
fi
if [ -e "$TMP_DIR/badbin-openssl/fahis" ]; then
    printf 'install_test: error: missing OpenSSL run installed a binary\n' >&2
    exit 1
fi
printf 'Missing-OpenSSL manual verification check passed.\n'

# Positive test: verified install into a temporary directory.
FAHIS_INSTALL_BASE_URL="http://127.0.0.1:${PORT}" \
    sh "$INSTALLER" --version "$VERSION" --dir "$TMP_DIR/bin"

"$TMP_DIR/bin/fahis" version
