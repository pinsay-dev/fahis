#!/bin/sh
# Checks the Scoop and Winget manifests rendered from a snapshot release, and validates the Winget manifests with
# winget on the Windows ARM64 VM. Run from the repo root on macOS.
set -eu
cd "$(dirname "$0")/../.."

TMP=$(mktemp -d)
VM=moamen@192.168.64.2
SSHKEY="$HOME/.ssh/winvm_ed25519"
V=""
REMOTE_DIR=""
cleanup() {
	if [ -n "$REMOTE_DIR" ]; then
		ssh -i "$SSHKEY" -o BatchMode=yes "$VM" "rmdir /s /q C:\\Users\\moamen\\fahis-test\\winget\\$V" >/dev/null 2>&1 || true
	fi
	rm -rf "$TMP"
}
trap cleanup EXIT INT TERM
fail() { echo "pkg_manifests_test: FAIL: $*" >&2; exit 1; }

if [ ! -f dist/metadata.json ]; then
	goreleaser release --snapshot --clean --skip=publish,sbom
fi
V=$(node -p 'require("./dist/metadata.json").version')
[ -n "$V" ] || fail "no version in dist/metadata.json"

sh tests/distribution/release_readme_test.sh

sh scripts/render-pkg-manifests.sh dist "$V" "$TMP/out"

# 3. Scoop manifest: valid JSON, hashes equal checksums.txt, URLs point at this release.
python3 -I -m json.tool "$TMP/out/scoop/fahis.json" >/dev/null || fail "scoop manifest is not valid JSON"
python3 -I - "$TMP/out/scoop/fahis.json" dist/checksums.txt "$V" <<'EOF' || fail "scoop manifest does not match checksums.txt"
import json, sys

manifest_path, sums_path, version = sys.argv[1], sys.argv[2], sys.argv[3]
sums = {}
with open(sums_path) as f:
    for line in f:
        parts = line.split()
        if len(parts) == 2:
            sums[parts[1]] = parts[0]
arch = json.load(open(manifest_path))["architecture"]
for key, suffix in (("64bit", "amd64"), ("arm64", "arm64")):
    name = "fahis_%s_windows_%s.zip" % (version, suffix)
    assert arch[key]["hash"] == sums[name], (key, arch[key]["hash"], sums[name])
    url = arch[key]["url"]
    assert ("v%s/fahis_%s_windows_" % (version, version)) in url, url
    assert url.endswith("_windows_%s.zip" % suffix), url
print("scoop: ok")
EOF

# 4. Winget manifests: version in every file, no placeholders left, installer hashes equal the uppercase checksums.
WDIR="$TMP/out/winget/manifests/p/PinSay/Fahis/$V"
[ "$(ls "$WDIR" | wc -l | tr -d ' ')" -eq 4 ] || fail "expected 4 winget manifest files in $WDIR"
AMD=$(awk -v n="fahis_${V}_windows_amd64.zip" '$2 == n { print $1 }' dist/checksums.txt | tr a-f A-F)
ARM=$(awk -v n="fahis_${V}_windows_arm64.zip" '$2 == n { print $1 }' dist/checksums.txt | tr a-f A-F)
python3 -I - "$WDIR" "$V" "$AMD" "$ARM" <<'EOF' || fail "winget manifests are wrong"
import glob, os, sys

wdir, version, amd, arm = sys.argv[1:5]
for path in sorted(glob.glob(os.path.join(wdir, "*.yaml"))):
    text = open(path, encoding="utf-8").read()
    assert "PackageVersion: %s" % version in text, path
    assert "{{" not in text, path
    if path.endswith("PinSay.Fahis.installer.yaml"):
        assert "InstallerSha256: %s" % amd in text, path
        assert "InstallerSha256: %s" % arm in text, path
print("winget files: ok")
EOF

# 5. Windows VM: winget validate on the rendered manifest directory.
REMOTE_DIR="C:/Users/moamen/fahis-test/winget/$V"
scp -r -i "$SSHKEY" -o BatchMode=yes "$WDIR" "$VM:C:/Users/moamen/fahis-test/winget/" || fail "scp to the VM failed"
out=$(ssh -i "$SSHKEY" -o BatchMode=yes "$VM" "winget validate --manifest C:\\Users\\moamen\\fahis-test\\winget\\$V" 2>&1) || true
echo "$out"
printf '%s\n' "$out" | grep -q "Manifest validation succeeded" || fail "winget validate did not succeed"
if printf '%s\n' "$out" | grep -q "with warnings"; then fail "winget validate reported warnings"; fi

# 6. Negative: a checksums file without the arm64 line must make the renderer exit non-zero.
mkdir -p "$TMP/bad"
grep "windows_amd64.zip" dist/checksums.txt > "$TMP/bad/checksums.txt"
if sh scripts/render-pkg-manifests.sh "$TMP/bad" "$V" "$TMP/bad-out" >/dev/null 2>&1; then
	fail "renderer accepted a checksums file without the arm64 line"
fi

echo "pkg_manifests_test: ok"
