#!/bin/sh
# Builds the npm tarballs (wrapper + six platform packages) from GoReleaser archives.
# Usage: sh scripts/npm-pack.sh <dist dir> <version>
set -eu
if [ "$#" -ne 2 ]; then
	echo "usage: sh scripts/npm-pack.sh <dist dir> <version>" >&2
	exit 2
fi
dist=$1
version=$2
cd "$(dirname "$0")/.."
for tool in node npm tar; do
	command -v "$tool" >/dev/null 2>&1 || { echo "npm-pack: $tool not found" >&2; exit 1; }
done
rm -rf "$dist/npm"
node npm/build-packages.mjs --dist "$dist" --version "$version" --out "$dist/npm"
count=0
for tgz in "$dist"/npm/*.tgz; do
	count=$((count + 1))
	list=$(tar -tzvf "$tgz")
	for f in package/LICENSE package/NOTICE; do
		printf '%s\n' "$list" | grep -q " $f\$" || { echo "npm-pack: $tgz lacks $f" >&2; exit 1; }
	done
	case "$tgz" in
	*fahis-win32-*) printf '%s\n' "$list" | grep -q ' package/bin/fahis.exe$' || { echo "npm-pack: $tgz lacks bin/fahis.exe" >&2; exit 1; } ;;
	*fahis-darwin-* | *fahis-linux-*) printf '%s\n' "$list" | grep -q '^-rwxr-xr-x .* package/bin/fahis$' || { echo "npm-pack: $tgz binary is not -rwxr-xr-x" >&2; exit 1; } ;;
	esac
done
[ "$count" -eq 7 ] || { echo "npm-pack: expected 7 tarballs, found $count" >&2; exit 1; }
echo "npm-pack: ok"
