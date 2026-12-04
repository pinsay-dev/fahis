#!/bin/sh
# Both release READMEs must upload manifest.json, manifest.json.sig and manifest.json.sshsig in step 5.
set -eu
cd "$(dirname "$0")/../.."
for f in release/README.md release/README.ar.md; do
	cmd=$(grep 'gh release upload' "$f") || { echo "release_readme_test: FAIL: no gh release upload in $f" >&2; exit 1; }
	for n in manifest.json manifest.json.sig manifest.json.sshsig; do
		printf '%s\n' "$cmd" | grep -q "dist/$n " || { echo "release_readme_test: FAIL: $f upload command lacks $n" >&2; exit 1; }
	done
done
echo "release_readme_test: ok"
