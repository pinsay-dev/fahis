#!/bin/sh
# Release readiness gates (SPEC 19.5). Prints "PASS <gate>" or "FAIL <gate>" for each gate (details go to stderr)
# and exits 1 when any gate fails.
#
# Usage: sh scripts/release-readiness.sh [--dist <dir>] [--skip-tests]
#   --dist <dir>   also check the packed npm versions and the signed manifest of a GoReleaser dist directory
#   --skip-tests   do not run the two `go test` gates (prints SKIP; for the script's own test, never for a release)
set -u
cd "$(dirname "$0")/.." || { echo "release-readiness: cannot cd to the repo root" >&2; exit 2; }

DIST=""
SKIP_TESTS=0
while [ "$#" -gt 0 ]; do
	case "$1" in
	--dist)
		[ "$#" -ge 2 ] || { echo "release-readiness: --dist needs a directory" >&2; exit 2; }
		DIST=$2
		shift 2
		;;
	--skip-tests)
		SKIP_TESTS=1
		shift
		;;
	*)
		echo "usage: release-readiness.sh [--dist <dir>] [--skip-tests]" >&2
		exit 2
		;;
	esac
done

FAILED=0
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
skip() { echo "SKIP $1 ($2)"; }
note() { echo "  $*" >&2; }

# gate_cmd <name> <command...>: PASS when the command exits 0; its output goes to stderr on failure.
gate_cmd() {
	name=$1
	shift
	out=$("$@" 2>&1)
	if [ $? -eq 0 ]; then
		pass "$name"
	else
		fail "$name"
		printf '%s\n' "$out" | tail -n 20 | sed 's/^/  /' >&2
	fi
}

json_version() { sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1; }

# Preflight: a git work tree with full history (the history gates need it).
repo_ok=1
if [ "$(git rev-parse --is-inside-work-tree 2>/dev/null)" != "true" ]; then
	repo_ok=0
	note "not inside a git work tree"
elif [ "$(git rev-parse --is-shallow-repository 2>/dev/null)" != "false" ]; then
	repo_ok=0
	note "shallow checkout: history gates need full history (git fetch --unshallow)"
fi
if [ "$repo_ok" -eq 1 ]; then pass repo; else fail repo; fi

# Gate: required tests.
if [ "$SKIP_TESTS" -eq 1 ]; then
	skip go-test "--skip-tests"
	skip docs-test "--skip-tests"
else
	gate_cmd go-test go test ./...
	gate_cmd docs-test go test ./tests/docs/... -count=1
fi

# Gate: no unresolved hash in the dependency lock: the file parses as JSON and every "sha256" value (at least one)
# is 64 lowercase hex characters.
locks_ok() {
	command -v python3 >/dev/null 2>&1 || { echo "python3 not found"; return 1; }
	[ -f drivers.lock.json ] && [ -r drivers.lock.json ] || { echo "drivers.lock.json is not a readable file"; return 1; }
	python3 -I -c '
import json, re, sys
try:
    data = json.load(open(sys.argv[1]))
except Exception as e:
    print("drivers.lock.json does not parse as JSON: %s" % e)
    sys.exit(1)
found = []
def walk(node, path):
    if isinstance(node, dict):
        for k, v in node.items():
            p = path + "." + k
            if k == "sha256":
                found.append((p, v))
            else:
                walk(v, p)
    elif isinstance(node, list):
        for i, v in enumerate(node):
            walk(v, "%s[%d]" % (path, i))
walk(data, "$")
if not found:
    print("drivers.lock.json has no sha256 value")
    sys.exit(1)
bad = [p for p, v in found if not (isinstance(v, str) and re.fullmatch(r"[0-9a-f]{64}", v))]
if bad:
    print("sha256 not 64 lowercase hex at: " + ", ".join(bad))
    sys.exit(1)
' drivers.lock.json
}
gate_cmd locks-hashes locks_ok

# Gate: legal and community files.
missing=""
for f in LICENSE NOTICE THIRD_PARTY_NOTICES.md SECURITY.md CONTRIBUTING.md CONTRIBUTING.en.md CODE_OF_CONDUCT.md; do
	[ -f "$f" ] || missing="$missing $f"
done
if [ -n "$missing" ]; then
	fail legal-files
	note "missing:$missing"
else
	pass legal-files
fi

# Gate: npm versions equal. Without --dist: the source wrapper's version and every optionalDependency (the source
# files carry a placeholder, which build-packages.mjs stamps at pack time). With --dist: every packed package
# carries the version of the signed manifest, and the packed wrapper's optionalDependencies do too.
npm_dep_versions() { grep -o '"@pinsay/fahis-[a-z0-9-]*"[[:space:]]*:[[:space:]]*"[^"]*"' | sed 's/.*:[[:space:]]*"\([^"]*\)"/\1/'; }
npm_versions() {
	bad=0
	if [ -z "$DIST" ]; then
		ref=$(json_version <npm/wrapper/package.json)
		[ -n "$ref" ] || { echo "no version in npm/wrapper/package.json"; return 1; }
		for v in $(npm_dep_versions <npm/wrapper/package.json); do
			[ "$v" = "$ref" ] || { echo "optionalDependency version $v differs from wrapper $ref"; bad=1; }
		done
		return $bad
	fi
	ref=$(json_version <"$DIST/manifest.json" 2>/dev/null)
	[ -n "$ref" ] || { echo "no version in $DIST/manifest.json"; return 1; }
	n=0
	for tgz in "$DIST"/npm/*.tgz; do
		[ -f "$tgz" ] || continue
		n=$((n + 1))
		pkg=$(tar -xzOf "$tgz" package/package.json) || { echo "cannot read $tgz"; bad=1; continue; }
		v=$(printf '%s\n' "$pkg" | json_version)
		[ "$v" = "$ref" ] || { echo "$tgz version '$v' differs from the manifest version $ref"; bad=1; }
		for d in $(printf '%s\n' "$pkg" | npm_dep_versions); do
			[ "$d" = "$ref" ] || { echo "$tgz optionalDependency $d differs from the manifest version $ref"; bad=1; }
		done
	done
	[ "$n" -eq 7 ] || { echo "expected 7 npm tarballs in $DIST/npm, found $n"; bad=1; }
	return $bad
}
gate_cmd npm-versions npm_versions

# Gate: the signed manifest verifies. The installer is the verifier: it checks the signature against its embedded
# release key and every archive hash against the signed manifest (as scripts/install_test.sh does).
manifest_verifies() {
	command -v python3 >/dev/null 2>&1 || { echo "python3 not found"; return 1; }
	[ -f "$DIST/manifest.json" ] && [ -f "$DIST/manifest.json.sig" ] || { echo "no manifest.json / manifest.json.sig in $DIST"; return 1; }
	version=$(json_version <"$DIST/manifest.json")
	[ -n "$version" ] || { echo "no version in $DIST/manifest.json"; return 1; }
	case "$(uname -s)" in Darwin) os=darwin ;; Linux) os=linux ;; *) echo "unsupported host OS"; return 1 ;; esac
	case "$(uname -m)" in arm64 | aarch64) arch=arm64 ;; x86_64 | amd64) arch=amd64 ;; *) echo "unsupported host arch"; return 1 ;; esac
	archive="fahis_${version}_${os}_${arch}.tar.gz"
	[ -f "$DIST/$archive" ] || { echo "no $archive in $DIST"; return 1; }
	tmp=$(mktemp -d "${TMPDIR:-/tmp}/fahis-readiness.XXXXXX") || return 1
	mkdir -p "$tmp/serve/v$version" "$tmp/home"
	cp "$DIST/manifest.json" "$DIST/manifest.json.sig" "$DIST/$archive" "$tmp/serve/v$version/"
	port=$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
	python3 -m http.server "$port" --bind 127.0.0.1 --directory "$tmp/serve" >/dev/null 2>&1 &
	server=$!
	up=0
	i=0
	while [ "$i" -lt 50 ]; do
		if curl -fsS "http://127.0.0.1:$port/v$version/manifest.json" >/dev/null 2>&1; then up=1; break; fi
		i=$((i + 1))
		sleep 0.1
	done
	rc=1
	if [ "$up" -eq 1 ]; then
		HOME="$tmp/home" FAHIS_INSTALL_BASE_URL="http://127.0.0.1:$port" sh scripts/install.sh --version "$version" --dir "$tmp/bin" && rc=0
	else
		echo "local server did not start"
	fi
	kill "$server" 2>/dev/null
	wait "$server" 2>/dev/null
	rm -rf "$tmp"
	return $rc
}
if [ -n "$DIST" ]; then
	gate_cmd manifest-signature manifest_verifies
else
	skip manifest-signature "no --dist"
fi

# Gate: no binary media tracked by git. One path is allowed: the signed keyboard, which the ime-apk gate checks.
media_clean() {
	files=$(git ls-files '*.apk' '*.mp4' '*.ipa' ':(exclude)internal/imeapk/apk/fahis-ime.apk') || { echo "git ls-files failed"; return 1; }
	[ -z "$files" ] || { echo "tracked: $files"; return 1; }
}
gate_cmd no-binary-media media_clean

# Gate: the signed Android keyboard is in the release (SPEC 13.3). Without it a normal install cannot type a secret on
# Android. The APK is committed, signed with the certificate in CERT.sha256 (never the debug key), built from the
# current source, and, with --dist, inside the binary of each of the six npm platform packages and six GitHub archives
# (install.sh and install.ps1 install the archives).
ime_dir=internal/imeapk/apk
ime_ok() {
	for f in fahis-ime.apk SOURCE.sha256 CERT.sha256; do
		[ -f "$ime_dir/$f" ] || { echo "$ime_dir/$f is missing: run android/unicode-ime/sign-release.sh"; return 1; }
		git ls-files --error-unmatch "$ime_dir/$f" >/dev/null 2>&1 || { echo "$ime_dir/$f is not committed"; return 1; }
	done
	git diff --quiet HEAD -- "$ime_dir" || { echo "$ime_dir has uncommitted changes"; return 1; }
	sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}
	if [ -z "$sdk" ]; then
		if [ -d "$HOME/Library/Android/sdk" ]; then sdk=$HOME/Library/Android/sdk; else sdk=$HOME/Android/Sdk; fi
	fi
	signer=$sdk/build-tools/36.0.0/apksigner
	[ -x "$signer" ] || { echo "no $signer (install build-tools 36.0.0, or set ANDROID_HOME)"; return 1; }
	certs=$("$signer" verify --print-certs "$ime_dir/fahis-ime.apk" 2>&1) || { echo "apksigner refuses the APK: $certs"; return 1; }
	printf '%s\n' "$certs" | grep -Eq 'certificate DN: CN=Fahis Unicode IME(,|$)' || { echo "not signed with the release key (CN=Fahis Unicode IME), a debug key?"; return 1; }
	cert=$(printf '%s\n' "$certs" | sed -n 's/.*certificate SHA-256 digest: *\([0-9a-f]\{64\}\).*/\1/p' | sort -u)
	[ -n "$cert" ] && [ "$cert" = "$(cat "$ime_dir/CERT.sha256")" ] || { echo "signed with another certificate than CERT.sha256: ${cert:-none}"; return 1; }
	src=$(go run ./android/unicode-ime/sourcehash) || { echo "sourcehash failed: $src"; return 1; }
	[ "$src" = "$(cat "$ime_dir/SOURCE.sha256")" ] || { echo "android/unicode-ime changed after the APK was signed: run sign-release.sh"; return 1; }
	[ -n "$DIST" ] || return 0
	command -v python3 >/dev/null 2>&1 || { echo "python3 not found"; return 1; }
	python3 -I -c '
import glob, sys, tarfile, zipfile
apk = open(sys.argv[1], "rb").read()
bad = []
want = []
for o in ("darwin", "linux", "windows"):
    exe, ext = ("fahis.exe", "zip") if o == "windows" else ("fahis", "tar.gz")
    npm_os = "win32" if o == "windows" else o
    for arch, npm_arch in (("arm64", "arm64"), ("amd64", "x64")):
        want.append(("npm/pinsay-fahis-%s-%s-*.tgz" % (npm_os, npm_arch), "package/bin/" + exe))
        want.append(("fahis_*_%s_%s.%s" % (o, arch, ext), exe))
for pattern, name in want:
    found = glob.glob(glob.escape(sys.argv[2]) + "/" + pattern)
    if len(found) != 1:
        bad.append("%s: %d files, want 1" % (pattern, len(found)))
        continue
    try:
        if found[0].endswith(".zip"):
            with zipfile.ZipFile(found[0]) as z:
                binary = z.read(name)
        else:
            with tarfile.open(found[0]) as t:
                binary = t.extractfile(name).read()
    except Exception as e:
        bad.append("%s: cannot read %s: %s" % (pattern, name, e))
        continue
    if apk not in binary:
        bad.append("%s: the binary does not contain the keyboard" % pattern)
if bad:
    print("\n".join(bad))
    sys.exit(1)
' "$ime_dir/fahis-ime.apk" "$DIST"
}
gate_cmd ime-apk ime_ok

# Gate: no module from the deny list (release/deny-vendors.txt).
deny_clean() {
	[ -f release/deny-vendors.txt ] || { echo "release/deny-vendors.txt is missing"; return 1; }
	mods=$(go list -m all) || { echo "go list -m all failed"; return 1; }
	hits=$(printf '%s\n' "$mods" | awk '{print $1}' | awk -v denyfile=release/deny-vendors.txt '
		BEGIN {
			while ((getline line < denyfile) > 0) {
				sub(/^[ \t]+/, "", line); sub(/[ \t]+$/, "", line)
				if (line == "" || substr(line, 1, 1) == "#") continue
				deny[++n] = line
			}
		}
		{ for (i = 1; i <= n; i++) if (index($0, deny[i]) == 1) { print $0 " (denied prefix " deny[i] ")"; break } }')
	[ -z "$hits" ] || { echo "$hits"; return 1; }
}
gate_cmd deny-vendors deny_clean

if [ "$FAILED" -ne 0 ]; then
	echo "release-readiness: FAILED"
	exit 1
fi
echo "release-readiness: ok"
