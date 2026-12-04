#!/bin/sh
# Renders the Scoop and Winget manifests of one release from its GoReleaser checksums.txt.
# Usage: sh scripts/render-pkg-manifests.sh <dist dir> <version> <out dir>
set -eu
if [ "$#" -ne 3 ]; then
	echo "usage: sh scripts/render-pkg-manifests.sh <dist dir> <version> <out dir>" >&2
	exit 2
fi
dist=$1
version=$2
out=$3
root=$(cd "$(dirname "$0")/.." && pwd)
fail() { echo "render-pkg-manifests: $*" >&2; exit 1; }

printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$' || fail "bad version: $version"
sums="$dist/checksums.txt"
[ -f "$sums" ] || fail "missing $sums"

# windows_hash <arch>: the lowercase SHA-256 of the Windows zip for <arch>, from exactly one checksums line.
windows_hash() {
	name="fahis_${version}_windows_$1.zip"
	count=$(awk -v n="$name" '$2 == n' "$sums" | wc -l | tr -d ' ')
	[ "$count" -eq 1 ] || fail "$sums must have exactly one line for $name (found $count)"
	h=$(awk -v n="$name" '$2 == n { print $1 }' "$sums")
	printf '%s\n' "$h" | grep -Eq '^[0-9a-f]{64}$' || fail "bad SHA-256 for $name in $sums"
	printf '%s\n' "$h"
}

amd64=$(windows_hash amd64)
arm64=$(windows_hash arm64)
amd64_upper=$(printf '%s\n' "$amd64" | tr a-f A-F)
arm64_upper=$(printf '%s\n' "$arm64" | tr a-f A-F)

# render <template> <dest>: substitutes the five placeholders and refuses to leave any {{ behind.
render() {
	mkdir -p "$(dirname "$2")"
	sed -e "s|{{VERSION}}|$version|g" \
		-e "s|{{SHA256_WINDOWS_AMD64}}|$amd64|g" \
		-e "s|{{SHA256_WINDOWS_ARM64}}|$arm64|g" \
		-e "s|{{SHA256_WINDOWS_AMD64_UPPER}}|$amd64_upper|g" \
		-e "s|{{SHA256_WINDOWS_ARM64_UPPER}}|$arm64_upper|g" \
		"$1" > "$2"
	if grep -q '{{' "$2"; then
		fail "$2 still contains {{"
	fi
	echo "$2"
}

render "$root/release/scoop/fahis.json.tmpl" "$out/scoop/fahis.json"
winget_dir="$out/winget/manifests/p/PinSay/Fahis/$version"
for t in "$root"/release/winget/PinSay.Fahis*.yaml.tmpl; do
	base=$(basename "$t" .tmpl)
	render "$t" "$winget_dir/$base"
done
echo "render-pkg-manifests: ok"
