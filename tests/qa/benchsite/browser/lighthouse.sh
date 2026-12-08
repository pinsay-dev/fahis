#!/bin/sh
# Lighthouse (mobile) on pages of the benchmark site: accessibility >= LH_A11Y (95), performance >= LH_PERF (90).
# Usage: sh lighthouse.sh [base-url]   (no argument: serves the repo's docs/ on 127.0.0.1:8779)
# LH_PATHS: the pages, relative to the base (default "v1/ ar/v1/": the v1 page, SPEC 2026-12-05 AC23).
# v2 home pages (2026-12-09-fahis-site-v2 AC4): LH_PATHS="./ ar/" LH_PERF=95 LH_LABEL="site-v2 AC4" sh lighthouse.sh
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
paths=${LH_PATHS:-v1/ ar/v1/}
perf=${LH_PERF:-90}
a11y=${LH_A11Y:-95}
label=${LH_LABEL:-benchsite AC23}
rc=0
for p in $paths; do
	url=$base
	[ "$p" = ./ ] || url=$base$p
	name=$(printf '%s' "$p" | tr -c 'a-z0-9\n' '-' | sed 's/^-*//; s/-*$//')
	[ -n "$name" ] || name=en
	report="$out/lighthouse-$(printf '%s' "$label" | tr -c 'a-zA-Z0-9\n' '-')-$name.json"
	if ! CHROME_PATH="$chrome" npx -y lighthouse@13.7.0 "$url" --quiet --form-factor=mobile \
		--only-categories=accessibility,performance --output=json --output-path="$report" \
		--chrome-flags="--headless=new"; then
		echo "$label — lighthouse $name: FAIL (lighthouse did not run)"
		rc=1
		continue
	fi
	node -e '
		const r = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8"));
		const a = Math.round(r.categories.accessibility.score * 100), p = Math.round(r.categories.performance.score * 100);
		const ok = a >= Number(process.argv[3]) && p >= Number(process.argv[4]);
		console.log(`${process.argv[5]} — lighthouse ${process.argv[2]} (${r.finalDisplayedUrl}): accessibility ${a}, performance ${p}: ${ok ? "PASS" : "FAIL"}`);
		if (!ok) {
			for (const [id, au] of Object.entries(r.audits))
				if (au.score !== null && au.score < 1 && au.scoreDisplayMode !== "informative" && au.scoreDisplayMode !== "manual")
					console.log(`  ${id}: ${au.title} (${au.displayValue || au.score})`);
			process.exit(1);
		}' "$report" "$name" "$a11y" "$perf" "$label" || rc=1
done
exit $rc
