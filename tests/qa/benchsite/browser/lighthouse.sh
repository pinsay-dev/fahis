#!/bin/sh
# SPEC AC23: Lighthouse (mobile) on each page of the benchmark site: accessibility >= 95, performance >= 90.
# Usage: sh lighthouse.sh [base-url]   (no argument: serves the repo's docs/ on 127.0.0.1:8779)
# Reports go to $QA_EVIDENCE (else a temp dir). Needs `npm ci` here first (Chromium comes from Playwright).
set -eu
here=$(cd "$(dirname "$0")" && pwd)
base=${1:-}
out=${QA_EVIDENCE:-$(mktemp -d)}
mkdir -p "$out"
if [ -z "$base" ]; then
	python3 -m http.server 8779 --bind 127.0.0.1 -d "$here/../../../../docs" >/dev/null 2>&1 &
	srv=$!
	trap 'kill $srv 2>/dev/null || true' EXIT INT TERM
	base=http://127.0.0.1:8779/
	sleep 1
fi
chrome=$(cd "$here" && node -e "console.log(require('playwright-core').chromium.executablePath())")
rc=0
for name in en ar; do
	url=$base
	[ "$name" = ar ] && url=${base}ar/
	report="$out/lighthouse-$name.json"
	if ! CHROME_PATH="$chrome" npx -y lighthouse@13.7.0 "$url" --quiet --form-factor=mobile \
		--only-categories=accessibility,performance --output=json --output-path="$report" \
		--chrome-flags="--headless=new"; then
		echo "benchsite AC23 — lighthouse $name: FAIL (lighthouse did not run)"
		rc=1
		continue
	fi
	node -e '
		const r = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8"));
		const a = Math.round(r.categories.accessibility.score * 100), p = Math.round(r.categories.performance.score * 100);
		const ok = a >= 95 && p >= 90;
		console.log(`benchsite AC23 — lighthouse ${process.argv[2]} (${r.finalDisplayedUrl}): accessibility ${a}, performance ${p}: ${ok ? "PASS" : "FAIL"}`);
		if (!ok) {
			for (const [id, au] of Object.entries(r.audits))
				if (au.score !== null && au.score < 1 && au.scoreDisplayMode !== "informative" && au.scoreDisplayMode !== "manual")
					console.log(`  ${id}: ${au.title} (${au.displayValue || au.score})`);
			process.exit(1);
		}' "$report" "$name" || rc=1
done
exit $rc
