#!/bin/sh
# Renders a 3-line sample matrix in both languages and diffs it against the expected Markdown below.
set -eu
cd "$(dirname "$0")"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT INT TERM
fail() { echo "matrix_render_test: FAIL: $*" >&2; exit 1; }

cat >"$TMP/matrix.jsonl" <<'JSONL'
{"host":"macos","arch":"arm64","channel":"install.sh","result":"pass","version":"1.2.3-snap","reason":"","doctor":"ok"}
{"host":"macos","arch":"arm64","channel":"npm","result":"fail","version":"","reason":"npm install failed","doctor":"bad"}
{"host":"windows","arch":"arm64","channel":"npm","result":"skip","version":"","reason":"node not installed on the VM","doctor":"ok"}
JSONL

cat >"$TMP/want.en.md" <<'MD'
---
topic: distribution-matrix
lang: en
---

# Distribution matrix

Version: 1.2.3-snap

| Host | Arch | install.sh | npm |
|---|---|---|---|
| macos | arm64 | pass | fail [1] |
| windows | arm64 | - | skip [2] |

Notes:

1. macos arm64 npm: npm install failed fahis doctor --json failed the check
2. windows arm64 npm: node not installed on the VM
MD

cat >"$TMP/want.ar.md" <<'MD'
---
topic: distribution-matrix
lang: ar
---

# مصفوفة التوزيع

الإصدار: 1.2.3-snap

| المضيف | المعمارية | install.sh | npm |
|---|---|---|---|
| macos | arm64 | ناجح | فاشل [1] |
| windows | arm64 | - | لم يُشغَّل [2] |

ملاحظات:

1. macos arm64 npm: npm install failed فشل فحص fahis doctor --json
2. windows arm64 npm: node not installed on the VM
MD

for lang in en ar; do
	python3 -I matrix_render.py "$TMP/matrix.jsonl" "$lang" >"$TMP/got.$lang.md" || fail "render $lang"
	diff -u "$TMP/want.$lang.md" "$TMP/got.$lang.md" || fail "$lang output differs"
done
echo "matrix_render_test: ok"
