#!/bin/sh
# End-to-end check of scripts/install.ps1 on the Windows ARM64 VM: the Mac serves release trees on loopback and a
# reverse SSH tunnel exposes them on the VM's loopback. Run from the repo root on macOS.
set -eu
cd "$(dirname "$0")/../.."

PS1=scripts/install.ps1
fail_static() { echo "install_ps1_test: FAIL: $*" >&2; exit 1; }
! grep -q 'Invoke-WebRequest' "$PS1" || fail_static "install.ps1 still uses Invoke-WebRequest"
grep -q 'MaxAutomaticRedirections = 5' "$PS1" || fail_static "install.ps1 lacks MaxAutomaticRedirections = 5"
grep -q 'MaxBytes' "$PS1" && grep -q 'download larger than allowed' "$PS1" || fail_static "install.ps1 lacks the MaxBytes abort"
grep -q 'ReadAsync' "$PS1" && grep -q '\.Wait(60000)' "$PS1" && grep -q 'Stopwatch' "$PS1" || fail_static "install.ps1 lacks the per-read stall timeout"
grep -q 'ResponseHeadersRead' "$PS1" || fail_static "install.ps1 lacks ResponseHeadersRead"
[ "$(grep -c '^ *Get-Bounded ' "$PS1")" -eq 3 ] || fail_static "install.ps1 must call Get-Bounded three times"

TMP=$(mktemp -d)
TUNNEL_PID=""
HTTP_PID=""
cleanup() {
	[ -z "$TUNNEL_PID" ] || kill "$TUNNEL_PID" 2>/dev/null || true
	[ -z "$HTTP_PID" ] || kill "$HTTP_PID" 2>/dev/null || true
	if [ -n "${SSHOPT:-}" ]; then
		# shellcheck disable=SC2086
		ssh $SSHOPT "$VM" 'if exist C:\Users\moamen\fahis-test\bin-good rmdir /s /q C:\Users\moamen\fahis-test\bin-good' >/dev/null 2>&1 || true
		for n in tzip tman okey latest http nokeygen; do
			# shellcheck disable=SC2086
			ssh $SSHOPT "$VM" "if exist C:\\Users\\moamen\\fahis-test\\bin-$n rmdir /s /q C:\\Users\\moamen\\fahis-test\\bin-$n" >/dev/null 2>&1 || true
		done
	fi
	rm -rf "$TMP"
}
trap cleanup EXIT INT TERM
fail() { echo "install_ps1_test: FAIL: $*" >&2; exit 1; }

KEY="${FAHIS_DEV_SIGNING_KEY:-$HOME/tmp/fahis-dev-signing.key}"
goreleaser release --snapshot --clean --skip=publish,sbom
V=$(node -p 'require("./dist/metadata.json").version')
[ -n "$V" ] || fail "no version in dist/metadata.json"
go run ./release/signmanifest --key "$KEY" --dist dist --version "$V"

ZIPS="fahis_${V}_windows_amd64.zip fahis_${V}_windows_arm64.zip"
for z in $ZIPS; do [ -f "dist/$z" ] || fail "missing dist/$z"; done

# Serve trees.
S="$TMP/serve"
for t in good tamper-zip tamper-manifest other-key; do mkdir -p "$S/$t/v$V"; done
for z in $ZIPS; do
	zlist=$(python3 -I -m zipfile -l "dist/$z") || fail "cannot list dist/$z"
	for n in fahis.exe README.md LICENSE; do
		printf '%s\n' "$zlist" | grep -q "$n" || fail "dist/$z lacks $n"
	done
	cp "dist/$z" "$S/good/v$V/"
	cp "dist/$z" "$S/tamper-manifest/v$V/"
	cp "dist/$z" "$S/other-key/v$V/"
done
cp dist/manifest.json dist/manifest.json.sshsig "$S/good/v$V/"

# tamper-zip: flip one byte in the middle of each zip, manifest unchanged.
cp dist/manifest.json dist/manifest.json.sshsig "$S/tamper-zip/v$V/"
for z in $ZIPS; do
	cp "dist/$z" "$S/tamper-zip/v$V/$z"
	size=$(wc -c <"dist/$z" | tr -d ' ')
	off=$((size / 2))
	orig=$(dd if="dist/$z" bs=1 skip=$off count=1 2>/dev/null | od -An -tu1 | tr -d ' ')
	new=$(( (orig + 1) % 256 ))
	printf "$(printf '\\%03o' "$new")" | dd of="$S/tamper-zip/v$V/$z" bs=1 seek=$off count=1 conv=notrunc 2>/dev/null
	cmp -s "dist/$z" "$S/tamper-zip/v$V/$z" && fail "tamper-zip not changed"
done

# tamper-manifest: a sha256 changed, signature unchanged.
cp dist/manifest.json.sshsig "$S/tamper-manifest/v$V/"
perl -0pe 's/"sha256": "([0-9a-f])/q("sha256": ").($1 eq "0" ? "1" : "0")/e' dist/manifest.json >"$S/tamper-manifest/v$V/manifest.json"
cmp -s dist/manifest.json "$S/tamper-manifest/v$V/manifest.json" && fail "tamper-manifest not changed"

# other-key: dist re-signed by a freshly generated key.
mkdir -p "$TMP/otherdist"
cp dist/checksums.txt "$TMP/otherdist/"
for z in $ZIPS; do cp "dist/$z" "$TMP/otherdist/"; done
for f in dist/fahis_"${V}"_*; do cp "$f" "$TMP/otherdist/" 2>/dev/null || true; done
go run ./release/signmanifest --generate-key "$TMP/other.key" >/dev/null
go run ./release/signmanifest --key "$TMP/other.key" --dist "$TMP/otherdist" --version "$V"
cp "$TMP/otherdist/manifest.json" "$TMP/otherdist/manifest.json.sshsig" "$S/other-key/v$V/"

# HTTP server and reverse tunnel.
PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$S" >"$TMP/http.log" 2>&1 &
HTTP_PID=$!
SSHOPT="-i $HOME/.ssh/winvm_ed25519 -o BatchMode=yes"
VM=moamen@192.168.64.2
# shellcheck disable=SC2086
ssh $SSHOPT -o ExitOnForwardFailure=yes -N -R "$PORT:127.0.0.1:$PORT" "$VM" &
TUNNEL_PID=$!
sleep 4
kill -0 "$TUNNEL_PID" 2>/dev/null || { TUNNEL_PID=""; echo "install_ps1_test: BLOCKED: reverse tunnel could not be opened" >&2; exit 1; }

# shellcheck disable=SC2086
ssh $SSHOPT "$VM" 'if not exist C:\Users\moamen\fahis-test mkdir C:\Users\moamen\fahis-test' >/dev/null
# shellcheck disable=SC2086
scp $SSHOPT scripts/install.ps1 "$VM:C:/Users/moamen/fahis-test/install.ps1" >/dev/null

PS='powershell -NoProfile -ExecutionPolicy Bypass -File C:\Users\moamen\fahis-test\install.ps1'
BIN='C:\Users\moamen\fahis-test'

# runps <env-assignments> <ps args> -> sets OUT and RC.
runps() {
	# shellcheck disable=SC2086
	OUT=$(ssh $SSHOPT "$VM" "$1&& $PS $2" 2>&1) && RC=0 || RC=$?
}
expect_fail() { # name envassign psargs bindir needle [tree-whose-archives-must-not-be-requested]
	runps "$2" "$3"
	[ "$RC" -ne 0 ] || fail "$1: expected non-zero exit; output: $OUT"
	printf '%s' "$OUT" | grep -q -- "$5" || fail "$1: expected message '$5'; output: $OUT"
	# shellcheck disable=SC2086
	if ssh $SSHOPT "$VM" "if exist $BIN\\$4\\fahis.exe (echo present) else (echo absent)" | grep -q present; then
		fail "$1: fahis.exe was installed"
	fi
	if [ -n "${6:-}" ]; then
		grep -q "/$6/.*manifest.json.sshsig" "$TMP/http.log" || fail "$1: the signature was never requested (log not recording?)"
		if grep -q "/$6/.*\.zip" "$TMP/http.log"; then fail "$1: an archive was requested before the signature failure"; fi
	fi
	echo "install_ps1_test: $1: $(printf '%s' "$OUT" | grep -m1 -- "$5" | tr -d '\r')"
}

# Positive run.
runps "set FAHIS_INSTALL_BASE_URL=http://127.0.0.1:$PORT/good" "-Version $V -InstallDir $BIN\\bin-good"
[ "$RC" -eq 0 ] || fail "good install failed ($RC): $OUT"
printf '%s' "$OUT" | grep -q 'Checksum verification is backed by the signed manifest' || fail "no checksum line: $OUT"
# shellcheck disable=SC2086
ver=$(ssh $SSHOPT "$VM" "$BIN\\bin-good\\fahis.exe version" 2>&1) || fail "fahis.exe version failed: $ver"
printf '%s' "$ver" | grep -q "$V" || fail "fahis.exe version does not contain $V: $ver"
# shellcheck disable=SC2086
listing=$(ssh $SSHOPT "$VM" "dir /b $BIN\\bin-good" | tr -d '\r')
[ "$listing" = "fahis.exe" ] || fail "bin-good must contain exactly fahis.exe, got: $listing"
echo "install_ps1_test: version line: $(printf '%s' "$ver" | head -1 | tr -d '\r')"

# Negative runs.
expect_fail tamper-zip "set FAHIS_INSTALL_BASE_URL=http://127.0.0.1:$PORT/tamper-zip" "-Version $V -InstallDir $BIN\\bin-tzip" bin-tzip 'checksum mismatch'
expect_fail tamper-manifest "set FAHIS_INSTALL_BASE_URL=http://127.0.0.1:$PORT/tamper-manifest" "-Version $V -InstallDir $BIN\\bin-tman" bin-tman 'signature verification failed' tamper-manifest
expect_fail other-key "set FAHIS_INSTALL_BASE_URL=http://127.0.0.1:$PORT/other-key" "-Version $V -InstallDir $BIN\\bin-okey" bin-okey 'signature verification failed' other-key
expect_fail version-latest "set FAHIS_INSTALL_BASE_URL=http://127.0.0.1:$PORT/good" "-Version latest -InstallDir $BIN\\bin-latest" bin-latest "'latest' is not allowed"
expect_fail http-base "set FAHIS_INSTALL_BASE_URL=http://example.com" "-Version $V -InstallDir $BIN\\bin-http" bin-http 'HTTPS is required'
expect_fail no-ssh-keygen "set FAHIS_INSTALL_BASE_URL=http://127.0.0.1:$PORT/good&& set FAHIS_INSTALL_SSH_KEYGEN=C:\\nope\\ssh-keygen.exe" "-Version $V -InstallDir $BIN\\bin-nokeygen" bin-nokeygen 'never skipped'

echo "install_ps1_test: ok"
