# Benchmark site · موقع المقارنة

The page at https://pinsay-dev.github.io/fahis/ (Arabic: https://pinsay-dev.github.io/fahis/ar/) is generated from
the files in this folder. GitHub Pages serves the repository's `docs/` folder from `main`; there is no build on
GitHub.

- `rounds/<id>/`: one benchmark round: `round.json` (app, device, tools, `status: measured` or `planned`), the full
  report `REPORT.md` and the raw data in `data/` (the report tables in `data/report/` are the source of every
  number on the page).
- `coverage.json`: the coverage table. Every cell other than Fahis's needs a primary source; Fahis's cells name the
  rows of `docs/en/support-matrix.md` they rest on.
- `copy.en.json`, `copy.ar.json`: every sentence of the page. Numbers are never typed: write a placeholder such as
  `{{clean.en.fahis.pass}}` (the ids are in `internal/benchsite/metrics.go`).
- Style and script: `docs/site/site.css`, `docs/site/site.js`. Template: `internal/benchsite/page.html.tmpl`.

To update the page after changing any of these files:

    go run ./internal/benchsite/gen
    go test ./internal/benchsite/...

Commit the regenerated `docs/index.html` and `docs/ar/index.html` with your change. The tests fail when the pages
are stale, when a number on the page differs from the data, or when Fahis's cells differ from the support matrix.

A new round: add `rounds/<id>/` with the same files (one row per tool in each table) and `status: measured`.

## بالعربية

الصفحة على https://pinsay-dev.github.io/fahis/ar/ تُولَّد من ملفات هذا المجلد، ويعرض GitHub Pages مجلد `docs/` من
الفرع `main` دون أي بناء على GitHub. بعد تعديل البيانات أو النصوص (`copy.ar.json` و`copy.en.json`) أو جدول التغطية
(`coverage.json`) شغّل `go run ./internal/benchsite/gen` ثم `go test ./internal/benchsite/...`، وأضف الصفحتين
المولَّدتين `docs/index.html` و`docs/ar/index.html` إلى التعديل نفسه. لا تُكتب الأرقام في النصوص يدوياً، بل بعنصر نائب
مثل `{{clean.ar.fahis.pass}}`.
