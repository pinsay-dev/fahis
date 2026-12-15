package benchsite_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// sectionOrder is PLAN.md § Page structure: fixed ids, in this order ("strengths", where Fahis is ahead, since the
// 2026-12-08 coverage revision).
var sectionOrder = []string{"what", "limits", "strengths", "coverage", "results", "next", "conditions", "method"}

// optionalSections are rendered only when they have content: #next only when a round is planned
// (internal/benchsite/page.html.tmpl {{if .Planned}}).
var optionalSections = map[string]bool{"next": true}

// coverageEntries is SPEC AC9: exactly these entries, in this order (ids from PLAN/T02).
var coverageEntries = []string{"fahis", "espresso", "maestro", "appium", "xcuitest", "katalon", "wdio", "smarttv"}

// renderedCoverageEntries is the measured subset rendered into #coverage.
var renderedCoverageEntries = []string{"fahis", "espresso", "maestro", "appium"}

// excludedNameHashes are SHA-256 hashes of the lower-cased names that must never appear on the page or in its
// published data (SPEC AC9 drop list and AC20 makers). Hashes, not names: the list itself must not be published.
var excludedNameHashes = map[string]bool{
	"0ddac8a3c2805b3db34677c593f8aec0f8c31f72acac4dbcc4afed70e24ad1f9": true,
	"82b818c5f0192223be0b142fdfaf8f8038e09f30926474648b0522bdc899527a": true,
	"e7058bef6aea4d1d70d1fa8c609cc7e8b43e988bd5d13dff5334208ec7326274": true,
	"491705617a3f28db25d7af79096a325adf4cc196f61e1a1407418f4ec58b9825": true,
	"b5238111abba4fe3f233f65f23fc3190c48e7d1d0ffc23c2c12176dda83caea4": true,
	"ea9c6e51ace8608ac2b22274879927ba10d4589992335d296c6fa2490131f6d3": true,
	"3a17ab28e5946aed60601baa1809046da8290f79d89be32b77eec69309cae531": true,
	"8b28232a8f851043c34fee2e2b5e63e43f58dc928db292b9e1c64bb2cc4a7fe4": true,
	"f7775c269ae3ad5179a353313cf949259e3cd84a27e40c05b385810bc5de475b": true,
	"6fb7fd69baaecf191ca259faeeb1fd3acf7d81d5d3ac8da903d5600b7871f859": true,
	"685a094ae9bb66cf658b1db9180f7d54aa47718ea312cbf928420621da173809": true,
	"d6ff95bbfccd25d69b65d5637d9453e3437e42200a98eadee2deb03d22a8a592": true,
	"36439742484bbc408c711c87394d67936bb9818f89b24e4710147a5a1afac8ba": true,
	"8c51d82399d47fa8334b05141cf1d468845f97800b2b65569d3c73e3faeadec3": true,
	"a89cb5a680d2599d99563564d6d3c13e8483a06d7c4fdad024818d73f0731dfb": true,
	"e87f314e6f2183a5804fc8491c946716b365e23c9a964baf584da96fb90ce13b": true,
	"7cd06d2b5fdf11528d322b84ed441bab83ee5794caad8db378e1d66243bbbe31": true,
	"ed925e3f048c02c1e1fe5195ad382750034ac5680849f32d1226aa6440cd471b": true,
	"b0dec80960c5bf12d3096fedfdf565d1389ba95f608e6f7763f263c675240cb3": true,
	"83df2437840af92d419721dde546e41370cfbe20ce2e9d9a8d428fdd1ceb1528": true,
	"fdc2dfbb843e9fb4bab02705236223d576a52a26287f50881c7bb89d6b5f97fc": true,
	"7827e8eb2cb3b95f4d0ffac324b65208ff813b66884d08327ab0abb04fe780fb": true,
	"818b3dd3ef36cc693f73dd53c4e495b42ac1b645ce3af5177a4a8a547ee29946": true,
	"eef1f5b97916754378f76947c660b07d962d0aea20b6ed9a2b6838408902ada6": true,
	"db041e4c61cffeab7b28a7f0f4ed404629183e84749d2f0c803ccd3680edcd26": true,
	"f9025168bbf7664d9269af0c3220a488cffe9e8b32c9ec607b998bd27cba3e3b": true,
	"330dcd334e716ca4cb0812c4b47a8cb314bd0a2e3623a1d96bc3fca460d32a71": true,
}

func TestQABenchsite(t *testing.T) {
	root := repoRoot(t)
	ps := pages(t, root)
	en, ar := ps[0], ps[1]
	rs := rounds(t, root)
	cov := loadCoverage(t, root)

	t.Run("benchsite AC1 — both READMEs and the page point at the Pages URL", func(t *testing.T) {
		for _, f := range []string{"README.md", "README.en.md"} {
			if !strings.Contains(readFile(t, root, f), pagesURL) {
				t.Errorf("%s has no link to %s", f, pagesURL)
			}
		}
		for _, p := range ps {
			if !strings.Contains(p.src, `rel="canonical"`) || !strings.Contains(p.src, pagesURL) {
				t.Errorf("%s: no canonical link to %s", p.name, pagesURL)
			}
		}
	})

	t.Run("benchsite AC2 — source in the repo, committed pages, one documented update path", func(t *testing.T) {
		guide := readFile(t, root, "docs/benchmark/README.md")
		if !strings.Contains(guide, "go run ./internal/benchsite/gen") {
			t.Error("docs/benchmark/README.md does not say how to regenerate the pages (go run ./internal/benchsite/gen)")
		}
		for _, f := range []string{"CONTRIBUTING.md", "CONTRIBUTING.en.md"} {
			if !strings.Contains(readFile(t, root, f), "docs/benchmark/README.md") {
				t.Errorf("%s does not link to docs/benchmark/README.md", f)
			}
		}
		if _, err := os.Stat(filepath.Join(root, "docs", ".nojekyll")); err != nil {
			t.Errorf("docs/.nojekyll missing (Pages would run Jekyll over docs/): %v", err)
		}
		for _, f := range []string{"internal/benchsite/gen/main.go", "internal/benchsite/page.html.tmpl"} {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(f))); err != nil {
				t.Errorf("site source %s not in the repo: %v", f, err)
			}
		}
	})

	t.Run("benchsite AC3 — every shown number is a data-metric element and equals the raw runs", func(t *testing.T) {
		// Visible digits outside <data> elements are only ids and names: findings and breaks (F6, B5, N1),
		// Appium 3, UiAutomator2, Fahis 0.1.5 and licence ids such as Apache-2.0.
		allow := regexp.MustCompile(`\bF\d{1,2}\b|\b[BN]\d\b|Appium 3|UiAutomator2|Fahis 0\.1\.5|\b[A-Z][A-Za-z]*-\d\.\d\b`)
		for _, p := range ps {
			body := p.src[strings.Index(p.src, "<body"):]
			body = reData.ReplaceAllString(body, " ")
			body = reScript.ReplaceAllString(body, " ")
			body = text(body)
			body = allow.ReplaceAllString(body, " ")
			for i, r := range body {
				if (r >= '0' && r <= '9') || (r >= '٠' && r <= '٩') || (r >= '۰' && r <= '۹') {
					lo, hi := max(0, i-40), min(len(body), i+40)
					t.Errorf("%s: a typed number outside a data element: …%s…", p.name, body[lo:hi])
					break
				}
			}
			ms := metrics(p.src)
			if p.lang == "en" && len(ms) < 60 {
				t.Errorf("%s: only %d data-metric elements, want ≥ 60", p.name, len(ms))
			}
			for _, m := range ms {
				if m.value != m.text {
					t.Errorf("%s: %s value=%q but shows %q", p.name, m.id, m.value, m.text)
				}
			}
		}
		// The page's clean-run counts equal the raw runs file (not only the report table).
		runs := tsv(t, filepath.Join(root, "docs", "benchmark", "rounds", headlineRound, "data", "clean", "runs.tsv"))
		type key struct{ loc, tool, col string }
		want := map[key]int{}
		for _, r := range runs {
			if !strings.HasPrefix(r["kind"], "clean-") {
				continue
			}
			want[key{r["locale"], r["tool"], "n"}]++
			switch r["result"] {
			case "PASS":
				want[key{r["locale"], r["tool"], "pass"}]++
			case "FAIL":
				want[key{r["locale"], r["tool"], "fail"}]++
			}
		}
		shown := map[string]string{}
		for _, m := range metrics(withoutOtherRounds(en.src)) {
			shown[m.id] = m.value
		}
		checked := 0
		for k, n := range want {
			id := "clean." + k.loc + "." + k.tool + "." + k.col
			v, ok := shown[id]
			if !ok {
				continue
			}
			checked++
			if v != strconv.Itoa(n) {
				t.Errorf("%s shows %s, raw clean/runs.tsv gives %d", id, v, n)
			}
		}
		if checked < 6 {
			t.Errorf("only %d clean-run counts on the page could be checked against the raw runs, want ≥ 6", checked)
		}
	})

	t.Run("benchsite AC4 — core content is static HTML, nothing hidden without JavaScript", func(t *testing.T) {
		for _, p := range ps {
			if !regexp.MustCompile(`<html[^>]*class="no-js"`).MatchString(p.src) {
				t.Errorf("%s: <html> lacks class=\"no-js\" (the CSS's no-JavaScript state)", p.name)
			}
			for _, id := range sectionOrder {
				el := element(p.src, id)
				if el == "" {
					if !optionalSections[id] {
						t.Errorf("%s: section #%s missing", p.name, id)
					}
					continue
				}
				for _, tag := range reOpenTag.FindAllStringSubmatch(el, -1) {
					a := attrs(tag[2])
					if _, hidden := a["hidden"]; hidden || regexp.MustCompile(`\shidden(\s|$|>)`).MatchString(tag[0]) {
						t.Errorf("%s: #%s has a hidden element in the static page: %s", p.name, id, tag[0])
					}
				}
				if strings.Contains(el, "<details") {
					t.Errorf("%s: #%s puts content behind <details>", p.name, id)
				}
			}
			if n := len(elements(element(p.src, "coverage"), `<tr\b[^>]*data-entry=`)); n != len(renderedCoverageEntries) {
				t.Errorf("%s: %d coverage rows in the static page, want %d", p.name, n, len(renderedCoverageEntries))
			}
			if n := len(elements(p.src, `<li\b[^>]*class="headline"`)); n < 4 {
				t.Errorf("%s: %d headline cards in the static page, want ≥ 4", p.name, n)
			}
		}
	})

	t.Run("benchsite AC5 — no trackers, no third-party script, style or request", func(t *testing.T) {
		trackers := []string{"google-analytics", "googletagmanager", "gtag(", "plausible", "matomo", "hotjar",
			"segment.io", "segment.com", "clarity.ms", "fbq(", "umami", "mixpanel", "amplitude", "posthog", "sentry"}
		for _, p := range ps {
			scripts := regexp.MustCompile(`<script\b[^>]*>`).FindAllString(p.src, -1)
			if len(scripts) != 1 {
				t.Errorf("%s: %d script tags, want exactly one (site/site.js)", p.name, len(scripts))
			}
			for _, s := range scripts {
				src := attrs(s)["src"]
				if !strings.HasSuffix(src, "site/site.js") || strings.Contains(src, "//") {
					t.Errorf("%s: script %s is not the local site/site.js", p.name, s)
				}
			}
			if strings.Contains(p.src, "<style") || strings.Contains(p.src, "<iframe") {
				t.Errorf("%s: inline <style> or <iframe>", p.name)
			}
			for _, tag := range reOpenTag.FindAllStringSubmatch(p.src, -1) {
				name := strings.ToLower(tag[1])
				a := attrs(tag[2])
				if name == "a" {
					continue // links are not requests
				}
				if name == "link" && (a["rel"] == "canonical" || a["rel"] == "alternate") {
					continue
				}
				if name == "meta" {
					continue // og:image is read by link previews, not loaded by the page
				}
				for _, k := range []string{"src", "href", "srcset", "poster", "data"} {
					if v := a[k]; strings.Contains(v, "//") {
						t.Errorf("%s: <%s %s=%q> loads from another origin", p.name, name, k, v)
					}
				}
			}
			low := strings.ToLower(p.src)
			for _, tr := range trackers {
				if strings.Contains(low, tr) {
					t.Errorf("%s: tracker/analytics marker %q", p.name, tr)
				}
			}
		}
		js := readFile(t, root, "docs/site/site.js")
		for _, bad := range []string{"http:", "https:", "fetch(", "XMLHttpRequest", "sendBeacon", "WebSocket", "import(", "eval("} {
			if strings.Contains(js, bad) {
				t.Errorf("docs/site/site.js contains %q (no requests from the page script)", bad)
			}
		}
		// Fonts: Thmanyah Sans only from PinSay's server (fontBase), the one external URL site.css may hold
		// (2026-12-13-fahis-thmanyah-fonts round 2); no font file anywhere in the repository.
		checkThmanyahFont(t, root, "docs/site/site.css")
		if ff := fontFilesUnderDocs(t, root); len(ff) > 0 {
			t.Errorf("font files under docs/: %v (the site loads Thmanyah from %s, never from the repo)", ff, fontBase)
		}
		if ff := trackedFontFiles(t, root); len(ff) > 0 {
			t.Errorf("font files tracked by git: %v (never commit a font file)", ff)
		}
	})

	t.Run("benchsite AC6 — English and Arabic pages, a switch on each, Arabic is rtl and translated", func(t *testing.T) {
		if !regexp.MustCompile(`<html\b[^>]*lang="en"[^>]*dir="ltr"`).MatchString(en.src) {
			t.Error(v1EN + `: <html> is not lang="en" dir="ltr"`)
		}
		if !regexp.MustCompile(`<html\b[^>]*lang="ar"[^>]*dir="rtl"`).MatchString(ar.src) {
			t.Error(v1AR + `: <html> is not lang="ar" dir="rtl"`)
		}
		for _, p := range ps {
			want := map[string]string{"en": "../ar/v1/", "ar": "../../v1/?lang=en"}[p.lang]
			other := map[string]string{"en": "ar", "ar": "en"}[p.lang]
			sw := elements(p.src, `<a\b[^>]*class="[^"]*lang-switch`)
			if len(sw) == 0 {
				t.Errorf("%s: no a.lang-switch", p.name)
				continue
			}
			a := openTagAttrs(sw[0])
			if a["href"] != want || a["hreflang"] != other {
				t.Errorf("%s: language switch href=%q hreflang=%q, want %q / %q", p.name, a["href"], a["hreflang"], want, other)
			}
			hdr := elements(p.src, `<header\b[^>]*class="[^"]*site`)
			if len(hdr) == 0 || !strings.Contains(hdr[0], "lang-switch") {
				t.Errorf("%s: the language switch is not in header.site (visible on every view)", p.name)
			}
		}
		// No English sentence left on the Arabic page: a run of four or more Latin words is a sentence unless every
		// word is a tool name or technical term.
		terms := map[string]bool{}
		for _, w := range strings.Fields(`Fahis Espresso Maestro Appium UiAutomator2 XCUITest Katalon WebdriverIO
			MCP YAML LLM RTL CPU adb API Android iOS tvOS TV Tizen LG webOS Samsung Apple Google AntennaPod Kotlin Java
			Swift JavaScript TypeScript Groovy Apache-2.0 MIT GitHub WebView Flutter Native DPAD JSON Xcode Gradle
			JUnit Node.js arm64-v8a google_apis_playstore emulator-5580 Chrome Smart-TV QA SDK UI Web BSD-3-Clause
			GPL-3.0 AGPL-3.0 Pages B5 B7 F3 F6 F7 F13 N1 N4 + / - · (with) and`) {
			terms[strings.ToLower(w)] = true
		}
		body := ar.src[strings.Index(ar.src, "<body"):]
		body = regexp.MustCompile(`(?is)<code\b[^>]*>.*?</code>`).ReplaceAllString(body, " ")
		body = reData.ReplaceAllString(body, " ")
		latinRun := regexp.MustCompile(`[A-Za-z][\w.'’\-]*(?:[ ,:;()]+[A-Za-z][\w.'’\-]*){3,}`)
		seen := map[string]bool{}
		for _, run := range latinRun.FindAllString(text(body), -1) {
			sentence := false
			for _, w := range regexp.MustCompile(`[A-Za-z][\w.'’\-]*`).FindAllString(run, -1) {
				// Finding, break and negative-case ids (F6, B1, N4) are names, not English words.
				if !terms[strings.ToLower(w)] && !reCaseID.MatchString(w) {
					sentence = true
				}
			}
			if sentence && !seen[run] {
				seen[run] = true
				t.Errorf("%s: English left untranslated: %q", v1AR, run)
			}
		}
		title := regexp.MustCompile(`(?s)<title>(.*?)</title>`).FindStringSubmatch(ar.src)
		if title == nil || !hasArabic(title[1]) {
			t.Error(v1AR + ": <title> is not Arabic")
		}
	})

	t.Run("benchsite AC7 — every claim exists in both languages with the same numbers and links", func(t *testing.T) {
		var cen, car map[string]string
		if err := json.Unmarshal([]byte(readFile(t, root, "docs/benchmark/copy.en.json")), &cen); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(readFile(t, root, "docs/benchmark/copy.ar.json")), &car); err != nil {
			t.Fatal(err)
		}
		ph := regexp.MustCompile(`\{\{[^}]+\}\}`)
		link := regexp.MustCompile(`\]\(([^)]+)\)`)
		for _, k := range sortedKeys(cen) {
			a, ok := car[k]
			if !ok {
				t.Errorf("copy.ar.json lacks %q", k)
				continue
			}
			e := cen[k]
			if k != "lang.switch" && e != "" && a == e && !regexp.MustCompile(`^[\s{}\w.\-/:()+]*$`).MatchString(e) {
				t.Errorf("copy.ar.json %q is still the English text: %q", k, a)
			}
			if !equalMultiset(ph.FindAllString(e, -1), ph.FindAllString(a, -1)) {
				t.Errorf("%q: placeholders differ: en %v, ar %v", k, ph.FindAllString(e, -1), ph.FindAllString(a, -1))
			}
			le, la := link.FindAllStringSubmatch(e, -1), link.FindAllStringSubmatch(a, -1)
			if len(le) != len(la) {
				t.Errorf("%q: %d links in English, %d in Arabic", k, len(le), len(la))
			}
		}
		for _, k := range sortedKeys(car) {
			if _, ok := cen[k]; !ok {
				t.Errorf("copy.ar.json has %q, which copy.en.json lacks (a claim in one language only)", k)
			}
		}
		for _, e := range cov.Entries {
			for _, a := range sortedKeys(e.Cells) {
				c := e.Cells[a]
				if c.TextEN != "" && c.TextAR == "" {
					t.Errorf("coverage.json %s.%s: text_en without text_ar", e.ID, a)
				}
			}
		}
		// Both pages show the same set of numbers.
		if a, b := metricSet(en.src), metricSet(ar.src); !equalMultiset(a, b) {
			t.Errorf("the two pages show different numbers: only en %v; only ar %v", minus(a, b), minus(b, a))
		}
	})

	t.Run("benchsite AC8 — top of the page says what Fahis is for in at most three lines", func(t *testing.T) {
		what := element(en.src, "what")
		if strings.Count(what, "<h1") != 1 {
			t.Errorf("#what has %d h1, want 1", strings.Count(what, "<h1"))
		}
		intro := what
		if i := strings.Index(what, `class="headlines"`); i > 0 {
			intro = what[:i]
		}
		lines := intro
		if i := strings.Index(intro, `class="caps"`); i > 0 {
			lines = intro[:i]
		}
		if n := strings.Count(lines, "<p"); n == 0 || n > 3 {
			t.Errorf("#what has %d positioning lines before the capabilities list, want 1..3", n)
		}
		low := strings.ToLower(text(intro))
		for _, w := range []string{"source code", "android", "ios", "smart", "tv", "ai agent", "yaml", "mcp", "arabic"} {
			if !strings.Contains(low, w) {
				t.Errorf("positioning lines and capabilities do not mention %q: %q", w, text(intro))
			}
		}
		if strings.Contains(low, "web") && !strings.Contains(low, "webview") {
			t.Logf("note: positioning mentions web: %q", text(intro))
		}
	})

	t.Run("benchsite AC9 — coverage table has exactly the eight entries, the attributes, four cell values", func(t *testing.T) {
		var ids []string
		for _, e := range cov.Entries {
			ids = append(ids, e.ID)
		}
		if strings.Join(ids, ",") != strings.Join(coverageEntries, ",") {
			t.Errorf("coverage.json entries %v, want %v", ids, coverageEntries)
		}
		var attrIDs []string
		kinds := map[string]string{}
		for _, a := range cov.Attributes {
			attrIDs = append(attrIDs, a.ID)
			kinds[a.ID] = a.Kind
		}
		for _, a := range []string{"needs_source", "android", "ios", "smart_tv", "web", "format", "ai_mcp", "arabic_rtl", "license", "determinism"} {
			if kinds[a] == "" {
				t.Errorf("coverage attribute %s missing", a)
			}
		}
		for _, p := range ps {
			tbl := elements(element(p.src, "coverage"), `<table\b`)
			if len(tbl) != 1 {
				t.Fatalf("%s: %d tables in #coverage, want 1", p.name, len(tbl))
			}
			if n := strings.Count(tbl[0], `<th scope="col"`); n < len(attrIDs) {
				t.Errorf("%s: %d column headers, want ≥ %d", p.name, n, len(attrIDs))
			}
			rows := elements(tbl[0], `<tr\b[^>]*data-entry=`)
			var got []string
			for i, r := range rows {
				id := openTagAttrs(r)["data-entry"]
				got = append(got, id)
				cells := elements(r, `<td\b`)
				if len(cells) != len(attrIDs) {
					t.Errorf("%s: row %s has %d cells, want %d", p.name, id, len(cells), len(attrIDs))
					continue
				}
				if i >= len(cov.Entries) || cov.Entries[i].ID != id {
					continue
				}
				for j, c := range cells {
					a := attrIDs[j]
					want := cov.Entries[i].Cells[a].Value
					if kinds[a] != "bool" {
						continue
					}
					v := openTagAttrs(c)["data-value"]
					if v != "yes" && v != "no" && v != "partial" && v != "unknown" {
						t.Errorf("%s: %s.%s data-value=%q, not yes/no/partial/unknown", p.name, id, a, v)
					}
					if v != want {
						t.Errorf("%s: %s.%s shows %q, coverage.json says %q (never upgraded)", p.name, id, a, v, want)
					}
				}
			}
			if strings.Join(got, ",") != strings.Join(renderedCoverageEntries, ",") {
				t.Errorf("%s: coverage rows %v, want %v", p.name, got, renderedCoverageEntries)
			}
			tv := element(p.src, "coverage")
			for _, r := range elements(tv, `<tr\b[^>]*data-entry="smarttv"`) {
				if !regexp.MustCompile(`<a\b[^>]*href="https://`).MatchString(r) {
					t.Errorf("%s: the smart-TV row cites no primary source", p.name)
				}
			}
		}
		for _, e := range cov.Entries {
			for _, a := range sortedKeys(e.Cells) {
				c := e.Cells[a]
				if e.ID != "fahis" && c.Value != "unknown" && !strings.HasPrefix(c.Source, "https://") {
					t.Errorf("coverage.json %s.%s=%q has no primary source", e.ID, a, c.Value)
				}
			}
		}
	})

	t.Run("benchsite AC10 — Fahis cells match the support matrix levels", func(t *testing.T) {
		matrix := parseTables(readFile(t, root, "docs/en/support-matrix.md"))
		var mt mdTable
		for _, tb := range matrix {
			if len(tb.cols) > 2 && tb.cols[0] == "Platform" {
				mt = tb
			}
		}
		if mt.cols == nil {
			t.Fatal("no Platform table in docs/en/support-matrix.md")
		}
		levels := map[string]bool{}
		levelOf := map[string]string{}
		notesOf := map[string]string{}
		for _, r := range mt.rows {
			if len(r) < 5 {
				continue
			}
			levels[r[2]] = true
			levelOf[r[0]] = r[2]
			notesOf[r[0]] = r[4]
		}
		row := ""
		if rs := elements(element(en.src, "coverage"), `<tr\b[^>]*data-entry="fahis"`); len(rs) == 1 {
			row = rs[0]
		} else {
			t.Fatal("no Fahis row on the English page")
		}
		attrIDs := []string{}
		for _, a := range cov.Attributes {
			attrIDs = append(attrIDs, a.ID)
		}
		cells := elements(row, `<td\b`)
		cellOf := map[string]string{}
		for i, c := range cells {
			if i < len(attrIDs) {
				cellOf[attrIDs[i]] = c
			}
		}
		for _, a := range []string{"android", "ios", "smart_tv"} {
			lv := elements(cellOf[a], `<span\b[^>]*class="level"`)
			if len(lv) == 0 {
				t.Errorf("Fahis %s cell shows no support level", a)
				continue
			}
			for _, part := range strings.Split(text(lv[0]), " / ") {
				if !levels[part] {
					t.Errorf("Fahis %s level part %q is not a Level of docs/en/support-matrix.md", a, part)
				}
			}
		}
		page := strings.ToLower(text(en.src))
		if strings.Contains(page, "supported on devices") || strings.Contains(page, "supported on real devices") {
			t.Error(`the page says "supported on devices"`)
		}
		if strings.HasPrefix(levelOf["Android phone (physical)"], "unqualified") {
			if c := strings.ToLower(text(cellOf["android"])); !strings.Contains(c, "physical") || !strings.Contains(c, "not yet qualified") {
				t.Errorf("Fahis android cell does not say physical devices are not yet qualified: %q", text(cellOf["android"]))
			}
		}
		// TestingBot real devices (fahis-testingbot, 2026-12-08): when the matrix qualifies the TestingBot cloud row,
		// the Fahis android cell says so, keeps local USB phones unqualified, and no longer says physical devices are
		// all unqualified. The Arabic cell names TestingBot too.
		if levelOf["Android phone (physical, TestingBot cloud)"] == "qualified on TestingBot real devices" {
			c := strings.ToLower(text(cellOf["android"]))
			if !strings.Contains(c, "testingbot") || !strings.Contains(c, "qualified on testingbot real devices") {
				t.Errorf("support matrix qualifies Android on TestingBot real devices; the Fahis android cell does not show it: %q", text(cellOf["android"]))
			}
			if strings.Contains(c, "physical devices not yet qualified") {
				t.Errorf("Fahis android cell still says physical devices are not yet qualified: %q", text(cellOf["android"]))
			}
			if strings.HasPrefix(levelOf["Android phone (physical, local USB)"], "unqualified") && !strings.Contains(c, "usb") {
				t.Errorf("Fahis android cell does not keep local USB phones unqualified: %q", text(cellOf["android"]))
			}
			if rs := elements(element(ar.src, "coverage"), `<tr\b[^>]*data-entry="fahis"`); len(rs) == 1 {
				if tds, i := elements(rs[0], `<td\b`), indexOf(attrIDs, "android"); i >= 0 && i < len(tds) && !strings.Contains(text(tds[i]), "TestingBot") {
					t.Errorf("Arabic Fahis android cell does not name TestingBot: %q", text(tds[i]))
				}
			}
		}
		// TestingBot real iPhones (fahis-testingbot Phase B, 2026-12-15): when the matrix qualifies the TestingBot iPhone
		// row, the Fahis ios cell says so, keeps local USB iPhones unqualified, and no longer says the physical iPhone
		// is not yet qualified. The Arabic cell names TestingBot too.
		if levelOf["iOS (physical iPhone, TestingBot cloud)"] == "qualified on TestingBot real devices" {
			c := strings.ToLower(text(cellOf["ios"]))
			if !strings.Contains(c, "testingbot") || !strings.Contains(c, "qualified on testingbot real devices") {
				t.Errorf("support matrix qualifies iOS on TestingBot real devices; the Fahis ios cell does not show it: %q", text(cellOf["ios"]))
			}
			if strings.Contains(c, "physical iphone not yet qualified") {
				t.Errorf("Fahis ios cell still says the physical iPhone is not yet qualified: %q", text(cellOf["ios"]))
			}
			if strings.HasPrefix(levelOf["iOS (physical iPhone, local USB)"], "unqualified") && !strings.Contains(c, "usb") {
				t.Errorf("Fahis ios cell does not keep local USB iPhones unqualified: %q", text(cellOf["ios"]))
			}
			if rs := elements(element(ar.src, "coverage"), `<tr\b[^>]*data-entry="fahis"`); len(rs) == 1 {
				if tds, i := elements(rs[0], `<td\b`), indexOf(attrIDs, "ios"); i >= 0 && i < len(tds) && !strings.Contains(text(tds[i]), "TestingBot") {
					t.Errorf("Arabic Fahis ios cell does not name TestingBot: %q", text(tds[i]))
				}
			}
		} else if strings.HasPrefix(levelOf["iOS (physical iPhone)"], "unqualified") {
			if c := strings.ToLower(text(cellOf["ios"])); !strings.Contains(c, "physical") || !strings.Contains(c, "not yet qualified") {
				t.Errorf("Fahis ios cell does not say the physical iPhone is not yet qualified: %q", text(cellOf["ios"]))
			}
		}
		tvc := strings.ToLower(text(cellOf["smart_tv"]))
		if levelOf["LG webOS"] == "unsupported" && !strings.Contains(tvc, "webos unsupported") && !strings.Contains(tvc, "unsupported") {
			t.Errorf("Fahis smart-TV cell does not show LG webOS as unsupported: %q", tvc)
		}
		if strings.Contains(strings.ToLower(notesOf["tvOS (simulator)"]), "driver level") && !strings.Contains(tvc, "driver level") {
			t.Errorf("support matrix says tvOS is driver level; the Fahis smart-TV cell does not: %q", tvc)
		}
		if strings.Contains(cellOf["smart_tv"], `data-value="yes"`) {
			t.Error("Fahis smart-TV is shown as plain yes while webOS is unsupported and tvOS driver level")
		}
		if !strings.Contains(ar.src, `class="level"`) {
			t.Error("the Arabic page shows no Fahis support levels")
		}
	})

	t.Run("benchsite AC12 — the SPEC's measured numbers are on both pages", func(t *testing.T) {
		want := map[string]string{
			"clean.en.espresso.pass": "220", "clean.en.fahis.pass": "220", "clean.en.maestro.pass": "218",
			"clean.en.fahis.n":       "220",
			"clean.ar.espresso.pass": "170", "clean.ar.fahis.pass": "220", "clean.ar.maestro.pass": "210",
			"arabic.espresso.total": "20/39", "arabic.fahis.total": "39/39", "arabic.maestro.total": "19/39",
			"arabic.maestro-regex.total": "39/39", "authoring.regex.wall": "45",
			"breaks.espresso.caught": "15", "breaks.espresso.n/a-resource-bound": "9",
			"breaks.fahis.caught": "21", "breaks.fahis.ok-pass": "3",
			"breaks.maestro.caught": "19", "breaks.maestro.false-alarm": "3",
			"clean.en.espresso.total_med": "2.4", "clean.en.fahis.total_med": "6.7", "clean.en.maestro.total_med": "14.6",
			"authoring.fahis.wall": "108.7", "authoring.fahis.runs": "3",
			"authoring.maestro.wall": "101.1", "authoring.maestro.runs": "2",
		}
		for _, p := range ps {
			got := map[string]map[string]bool{}
			for _, m := range metrics(withoutOtherRounds(p.src)) {
				if got[m.id] == nil {
					got[m.id] = map[string]bool{}
				}
				got[m.id][m.value] = true
			}
			for _, id := range sortedKeys(want) {
				if !got[id][want[id]] || len(got[id]) != 1 {
					t.Errorf("%s: %s shows %v, SPEC AC12 says %s", p.name, id, sortedKeys(got[id]), want[id])
				}
			}
			for _, tool := range []string{"espresso", "fahis", "maestro"} {
				for _, col := range []string{"rss_mb_med", "dev_cpu_s_med"} {
					if got["clean.en."+tool+"."+col] == nil {
						t.Errorf("%s: no host memory / device CPU value clean.en.%s.%s", p.name, tool, col)
					}
				}
			}
			// Units: the time bars carry a unit after the number.
			for _, v := range barValues(element(p.src, "panel-"+headlineRound+"-time")) {
				if !regexp.MustCompile(`^\s*[0-9.]+\s*\S+`).MatchString(v) {
					t.Errorf("%s: time bar value %q has no unit", p.name, v)
				}
			}
		}
	})

	t.Run("benchsite AC13 — every chart has the same numbers as a table, both run languages", func(t *testing.T) {
		for _, p := range ps {
			art := element(p.src, "round-"+headlineRound)
			if art == "" {
				t.Fatalf("%s: no article #round-%s", p.name, headlineRound)
			}
			if !strings.Contains(art, `data-runs="en"`) || !strings.Contains(art, `data-runs="ar"`) {
				t.Errorf("%s: no run-language switch (data-runs en/ar)", p.name)
			}
			panels := elements(art, `<section\b[^>]*role="tabpanel"`)
			if len(panels) < 6 {
				t.Errorf("%s: %d result panels, want ≥ 6 (reliability, arabic, breaks, time, resources, authoring)", p.name, len(panels))
			}
			if n := strings.Count(art, `role="tab"`); n != len(panels) {
				t.Errorf("%s: %d tabs for %d panels", p.name, n, len(panels))
			}
			for _, pn := range panels {
				id := openTagAttrs(pn)["id"]
				charts := elements(pn, `<div\b[^>]*class="chart"`)
				if len(charts) == 0 {
					t.Errorf("%s: %s has no chart", p.name, id)
				}
				tables := elements(pn, `<table\b`)
				if len(tables) == 0 {
					t.Errorf("%s: %s has %d charts but no table", p.name, id, len(charts))
				}
				tableNums := map[string]bool{}
				for _, tb := range tables {
					for _, m := range metrics(tb) {
						tableNums[m.value] = true
					}
				}
				for _, ch := range charts {
					if a := openTagAttrs(ch); a["role"] != "group" || strings.TrimSpace(a["aria-label"]) == "" {
						t.Errorf("%s: %s chart is not an accessible group with a label", p.name, id)
					}
					for _, m := range metrics(ch) {
						if !tableNums[m.value] {
							t.Errorf("%s: %s chart shows %s=%s, not in its table", p.name, id, m.id, m.value)
						}
					}
					for _, v := range barValues(ch) {
						for _, num := range reDigitNum.FindAllString(v, -1) {
							for _, part := range strings.Split(num, "/") {
								if !tableNums[part] && !containsPart(tableNums, part) {
									t.Errorf("%s: %s chart value %q is not in its table", p.name, id, v)
								}
							}
						}
					}
				}
			}
			for _, pid := range []string{"reliability", "time", "resources"} {
				pn := element(art, "panel-"+headlineRound+"-"+pid)
				if !strings.Contains(pn, `data-runs="en"`) || !strings.Contains(pn, `data-runs="ar"`) {
					t.Errorf("%s: %s panel lacks the English or Arabic runs block", p.name, pid)
				}
			}
		}
	})

	t.Run("benchsite AC14 — each headline links to its method block and the report section", func(t *testing.T) {
		report := readFile(t, root, "docs/benchmark/rounds/"+headlineRound+"/REPORT.md")
		slugs := githubSlugs(report)
		for _, p := range ps {
			cards := elements(p.src, `<li\b[^>]*class="headline"`)
			for _, c := range cards {
				m := regexp.MustCompile(`href="#(m-[a-z]+)"`).FindStringSubmatch(c)
				if m == nil {
					t.Errorf("%s: headline card without a #m-… link: %q", p.name, text(c))
					continue
				}
				if element(p.src, m[1]) == "" {
					t.Errorf("%s: headline links to #%s, which does not exist", p.name, m[1])
				}
			}
			method := element(p.src, "method")
			blocks := elements(method, `<section\b[^>]*id="m-`)
			if len(blocks) < 7 {
				t.Errorf("%s: %d method blocks, want 7", p.name, len(blocks))
			}
			for _, b := range blocks {
				id := openTagAttrs(b)["id"]
				rm := regexp.MustCompile(`href="https://github\.com/pinsay-dev/fahis/blob/main/docs/benchmark/rounds/([^/"]+)/REPORT\.md#([^"]+)"`).FindStringSubmatch(b)
				own := slugs
				if rm != nil && rm[1] != headlineRound {
					// A method block of another round (#m-ai: the AI-authoring round) links that round's report.
					own = githubSlugs(readFile(t, root, "docs/benchmark/rounds/"+rm[1]+"/REPORT.md"))
				}
				if rm == nil {
					t.Errorf("%s: %s has no link to a REPORT.md section", p.name, id)
				} else if !own[rm[2]] {
					t.Errorf("%s: %s links to REPORT.md#%s, which is no heading of REPORT.md", p.name, id, rm[2])
				}
				dm := regexp.MustCompile(`href="https://github\.com/pinsay-dev/fahis/tree/main/(docs/benchmark/rounds/[^"]+/data(?:/[a-z0-9_-]+)?)"`).FindStringSubmatch(b)
				if dm == nil {
					t.Errorf("%s: %s has no link to the raw data folder", p.name, id)
				} else if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(dm[1]))); err != nil {
					t.Errorf("%s: %s links to %s, which is not in the repo", p.name, id, dm[1])
				}
			}
		}
	})

	t.Run("benchsite AC15 — where Fahis is not ahead comes right after the headlines, never collapsed", func(t *testing.T) {
		// Once the AI-authoring round is published, its four-tool numbers replace the earlier round's authoring item in
		// #limits (SPEC 2026-12-08-fahis-site-readable AC27, checked by ai-authoring AC27).
		aiPublished := false
		for _, r := range rs {
			aiPublished = aiPublished || (r.Kind == "authoring" && r.Status == "measured")
		}
		for _, p := range ps {
			idx := []int{}
			for _, id := range sectionOrder {
				i := strings.Index(p.src, ` id="`+id+`"`)
				if i < 0 && optionalSections[id] {
					continue
				}
				idx = append(idx, i)
			}
			if !sort.IntsAreSorted(idx) || idx[0] < 0 {
				t.Errorf("%s: sections not in the order %v (offsets %v)", p.name, sectionOrder, idx)
			}
			if !regexp.MustCompile(`<nav\b[^>]*>(?s:.*?)href="#limits"`).MatchString(p.src) {
				t.Errorf("%s: nav has no link to #limits", p.name)
			}
			lim := element(p.src, "limits")
			if n := strings.Count(lim, "<li"); n < 3 {
				t.Errorf("%s: #limits has %d items, want ≥ 3 (speed, authoring, resources)", p.name, n)
			}
			ms := map[string]bool{}
			for _, m := range metrics(lim) {
				ms[m.id] = true
			}
			want := []string{"clean.en.espresso.total_med", "clean.en.fahis.total_med"}
			if !aiPublished {
				want = append(want, "authoring.fahis.wall", "authoring.maestro.wall")
			}
			for _, id := range want {
				if !ms[id] {
					t.Errorf("%s: #limits does not show %s", p.name, id)
				}
			}
		}
		lim := strings.ToLower(text(element(en.src, "limits")))
		words := []string{"espresso is faster", "source code", "android only", "not comparable"}
		if !aiPublished {
			words = append(words, "maestro")
		}
		for _, w := range words {
			if !strings.Contains(lim, w) {
				t.Errorf("English #limits does not say %q", w)
			}
		}
	})

	t.Run("benchsite AC16 — the benchmark's conditions and limits are stated", func(t *testing.T) {
		for _, p := range ps {
			c := element(p.src, "conditions")
			if n := strings.Count(c, "<li"); n < 5 {
				t.Errorf("%s: #conditions has %d items, want ≥ 5", p.name, n)
			}
			if !strings.Contains(c, `data-metric="round.device.api"`) {
				t.Errorf("%s: #conditions does not name the one emulator image (round.device.api)", p.name)
			}
		}
		c := strings.ToLower(text(element(en.src, "conditions")))
		for _, w := range []string{"one emulator image", "shared host", "fixture", "espresso source", "one ai coding agent", "make fahis"} {
			if !strings.Contains(c, w) {
				t.Errorf("English #conditions does not say %q", w)
			}
		}
	})

	t.Run("benchsite AC17 — page numbers equal the report cells verbatim, F6/F7 with status, captions", func(t *testing.T) {
		dir := filepath.Join(root, "docs", "benchmark", "rounds", headlineRound, "data", "report")
		load := func(f string) []mdTable {
			b, err := os.ReadFile(filepath.Join(dir, f))
			if err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			return parseTables(strings.ReplaceAll(string(b), "\r\n", "\n"))
		}
		cleanT := map[string][]mdTable{"en": load("03-clean-en.md"), "ar": load("03-clean-ar.md")}
		breaksT, negT, arT := load("04-breaks.md"), load("05-negative-both.md"), load("06-arabic.md")
		tools := map[string]bool{}
		for _, tl := range rs[headlineRound].Tools {
			tools[tl.ID] = true
		}
		reClean := regexp.MustCompile(`^clean\.(en|ar)\.([a-z0-9]+)\.(\w+)$`)
		reBreak := regexp.MustCompile(`^breaks\.([a-z0-9]+)\.(.+)$`)
		reArab := regexp.MustCompile(`^arabic\.([a-z0-9-]+)\.(correct accepts|correct rejects|total)$`)
		reNeg := regexp.MustCompile(`^negative\.([a-z0-9]+)\.(pass|n)$`)
		for _, p := range ps {
			checked := 0
			for _, m := range metrics(withoutOtherRounds(p.src)) {
				var want string
				var ok bool
				switch {
				case reClean.MatchString(m.id):
					s := reClean.FindStringSubmatch(m.id)
					want, ok = cell(cleanT[s[1]], "Overall per tool, raw", "tool", s[2], s[3])
				case reBreak.MatchString(m.id) && tools[reBreak.FindStringSubmatch(m.id)[1]]:
					s := reBreak.FindStringSubmatch(m.id)
					want, ok = cell(breaksT, "Per tool", "tool", s[1], s[2])
				case reArab.MatchString(m.id):
					s := reArab.FindStringSubmatch(m.id)
					want, ok = cell(arT, "Score per mode", "mode", s[1], s[2])
				case reNeg.MatchString(m.id):
					s := reNeg.FindStringSubmatch(m.id)
					want, ok = cell(negT, "Both locales", "tool", s[1], s[2])
				default:
					continue
				}
				if !ok {
					t.Errorf("%s: %s: no such report cell", p.name, m.id)
					continue
				}
				checked++
				if m.value != want {
					t.Errorf("%s: %s shows %q, the report table says %q", p.name, m.id, m.value, want)
				}
			}
			if checked < 40 {
				t.Errorf("%s: only %d numbers checked against the report tables, want ≥ 40", p.name, checked)
			}
			cond := element(p.src, "conditions")
			for _, f := range []string{"F6", "F7"} {
				if !regexp.MustCompile(`\b` + f + `\b`).MatchString(text(cond)) {
					t.Errorf("%s: #conditions does not mention finding %s", p.name, f)
				}
			}
			for _, pn := range elements(element(p.src, "round-"+headlineRound), `<section\b[^>]*role="tabpanel"`) {
				for _, c := range elements(pn, `<p\b[^>]*class="caption"`) {
					if len([]rune(text(c))) < 20 {
						t.Errorf("%s: %s has an empty or bare caption %q (a number needs its condition)", p.name, openTagAttrs(pn)["id"], text(c))
					}
				}
				if !strings.Contains(pn, `class="caption"`) {
					t.Errorf("%s: %s has no caption", p.name, openTagAttrs(pn)["id"])
				}
			}
			if !strings.Contains(p.src, `data-metric="round.tool.fahis.version"`) {
				t.Errorf("%s: the measured Fahis version is not shown", p.name)
			}
		}
		if c := strings.ToLower(text(element(en.src, "conditions"))); !strings.Contains(c, "fixed in fahis") {
			t.Errorf("English #conditions does not give F6/F7's status (fixed in Fahis …): %q", c)
		}
	})

	t.Run("benchsite AC17 — published report tables equal the original benchmark's", func(t *testing.T) {
		orig := os.Getenv("FAHIS_QA_BENCH_DIR") // the private 2026-12-04 benchmark folder (BENCHMARK.md, data/)
		if orig == "" {
			t.Skip("FAHIS_QA_BENCH_DIR not set: qa runs this against the original benchmark folder")
		}
		pub := filepath.Join(root, "docs", "benchmark", "rounds", headlineRound, "data", "report")
		files, _ := filepath.Glob(filepath.Join(pub, "0[3-7]-*.md"))
		if len(files) < 6 {
			t.Fatalf("only %d published report tables", len(files))
		}
		for _, f := range files {
			a, _ := os.ReadFile(f)
			b, err := os.ReadFile(filepath.Join(orig, "data", "report", filepath.Base(f)))
			if err != nil {
				t.Errorf("%s: no original: %v", filepath.Base(f), err)
				continue
			}
			ta, tb := parseTables(string(a)), parseTables(string(b))
			if !equalTables(ta, tb) {
				t.Errorf("%s: the published tables differ from the original benchmark's", filepath.Base(f))
			}
		}
		bm, err := os.ReadFile(filepath.Join(orig, "BENCHMARK.md"))
		if err != nil {
			t.Fatal(err)
		}
		rep := readFile(t, root, "docs/benchmark/rounds/"+headlineRound+"/REPORT.md")
		missing := 0
		for _, l := range strings.Split(string(bm), "\n") {
			if strings.HasPrefix(l, "|") && regexp.MustCompile(`[0-9]`).MatchString(l) && !strings.Contains(l, "/Users/") && !strings.Contains(rep, l) {
				missing++
				if missing <= 10 {
					t.Errorf("a BENCHMARK.md table row is not in the public REPORT.md verbatim: %s", l)
				}
			}
		}
		if missing > 10 {
			t.Errorf("… %d rows in all", missing)
		}
	})

	t.Run("benchsite AC18 — unmeasured tools are labelled and get no results", func(t *testing.T) {
		measuredTools := map[string]bool{}
		for _, r := range rs {
			if r.Status == "measured" {
				for _, tl := range r.Tools {
					measuredTools[tl.ID] = true
				}
			}
		}
		for _, p := range ps {
			covEl := element(p.src, "coverage")
			for _, e := range cov.Entries {
				rows := elements(covEl, `<tr\b[^>]*data-entry="`+e.ID+`"`)
				if len(rows) != 1 {
					continue
				}
				hasBadge := strings.Contains(rows[0], `class="badge"`)
				if !e.Measured && !hasBadge {
					t.Errorf("%s: unmeasured %s has no \"not measured\" badge", p.name, e.ID)
				}
				if e.Measured && hasBadge {
					t.Errorf("%s: measured %s carries a not-measured badge", p.name, e.ID)
				}
				if e.Measured != measuredTools[e.ID] && e.ID != "smarttv" {
					t.Errorf("coverage.json says %s measured=%v, the rounds say %v", e.ID, e.Measured, measuredTools[e.ID])
				}
			}
			res := element(p.src, "results")
			for _, m := range regexp.MustCompile(`data-tool="([^"]+)"`).FindAllStringSubmatch(res, -1) {
				// A measured tool's mode (e.g. maestro-regex in the Arabic panel) is that tool, not another one.
				if base, _, _ := strings.Cut(m[1], "-"); !measuredTools[m[1]] && !measuredTools[base] {
					t.Errorf("%s: #results has a bar for unmeasured %s", p.name, m[1])
				}
			}
			for _, sec := range []string{"what", "limits", "results"} {
				st := text(element(p.src, sec))
				for _, e := range cov.Entries {
					if e.Measured || e.ID == "smarttv" {
						continue
					}
					first := strings.Fields(e.Name)[0]
					if regexp.MustCompile(`\b` + regexp.QuoteMeta(first) + `\b`).MatchString(st) {
						t.Errorf("%s: #%s names unmeasured %s (implies a result)", p.name, sec, first)
					}
				}
			}
		}
	})

	t.Run("benchsite AC19 — planned rounds show planned, not measured yet, and no numbers", func(t *testing.T) {
		planned := 0
		for _, id := range sortedKeys(rs) {
			r := rs[id]
			if r.Status != "planned" {
				continue
			}
			planned++
			for _, p := range ps {
				next := element(p.src, "next")
				if !strings.Contains(html.UnescapeString(next), r.Tools[0].Name) {
					t.Errorf("%s: #next does not name planned round %s (%s)", p.name, id, r.Tools[0].Name)
				}
				if strings.Contains(p.src, `id="round-`+id+`"`) {
					t.Errorf("%s: planned round %s has a results article", p.name, id)
				}
			}
		}
		for _, p := range ps {
			next := element(p.src, "next")
			for _, m := range metrics(next) {
				if !strings.HasPrefix(m.id, "methods") && !strings.HasPrefix(m.id, "iterations") {
					t.Errorf("%s: #next shows a measured number %s=%s", p.name, m.id, m.value)
				}
			}
			if strings.Contains(next, `class="bar"`) {
				t.Errorf("%s: #next has a chart", p.name)
			}
		}
		if planned > 0 && !strings.Contains(text(element(en.src, "next")), "Planned, not measured yet") {
			t.Error(`English #next does not say "Planned, not measured yet"`)
		}
		if rs["next-appium"].Status == "planned" && !strings.Contains(rs["next-appium"].Tools[0].Name, "UiAutomator2") {
			t.Errorf("next round is %q, SPEC AC19 says Appium 3 + UiAutomator2", rs["next-appium"].Tools[0].Name)
		}
	})

	t.Run("benchsite AC20 — no excluded tool or maker is named on the page or in the published data", func(t *testing.T) {
		files := generatedPages(t, root) // every page the generator writes: v1 and v2
		_ = filepath.WalkDir(filepath.Join(root, "docs", "benchmark"), func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				switch filepath.Ext(path) {
				case ".md", ".json", ".tsv", ".txt":
					rel, _ := filepath.Rel(root, path)
					files = append(files, filepath.ToSlash(rel))
				}
			}
			return nil
		})
		for _, f := range files {
			if hits := excludedNames(verbatimAgentCode(f, readFile(t, root, f))); len(hits) > 0 {
				t.Errorf("%s names an excluded tool or maker (%d hits, near: %v)", f, len(hits), hits)
			}
		}
	})

	t.Run("benchsite AC21 — every measured phone round uses the 2026-12-04 method", func(t *testing.T) {
		base := rs[headlineRound]
		baseTests, baseIters := roundShape(t, root, headlineRound)
		for _, id := range sortedKeys(rs) {
			r := rs[id]
			// The method is per kind of round: a kind:tv round (2026-12-06 Android TV round) has its own app, device
			// and scenarios by its SPEC; tv-round tests check it. A kind:authoring round measures writing the tests, not
			// running them: it has no clean runs to compare (ai-authoring tests check it).
			if id == headlineRound || r.Status != "measured" || r.Kind != base.Kind {
				continue
			}
			if r.App != base.App || r.Device != base.Device {
				t.Errorf("round %s: app %+v device %+v, want the 2026-12-04 build and emulator profile %+v %+v", id, r.App, r.Device, base.App, base.Device)
			}
			tests, iters := roundShape(t, root, id)
			if strings.Join(tests, ",") != strings.Join(baseTests, ",") || iters != baseIters {
				t.Errorf("round %s: %d methods × %s runs, want the same %d methods × %s", id, len(tests), iters, len(baseTests), baseIters)
			}
		}
	})

	t.Run("benchsite AC22 — brand logo and colours, light and dark, wide tables scroll in their own box", func(t *testing.T) {
		brand := readFile(t, root, "docs/brand/README.md")
		css := strings.ToLower(readFile(t, root, "docs/site/site.css"))
		hexes := regexp.MustCompile("`(#[0-9A-Fa-f]{6})`").FindAllStringSubmatch(brand, -1)
		if len(hexes) < 3 {
			t.Fatalf("docs/brand/README.md lists %d colours", len(hexes))
		}
		for _, h := range hexes {
			if !strings.Contains(css, strings.ToLower(h[1])) {
				t.Errorf("site.css does not use brand colour %s", h[1])
			}
		}
		if !strings.Contains(css, "prefers-color-scheme: dark") && !strings.Contains(css, "prefers-color-scheme:dark") {
			t.Error("site.css has no dark scheme")
		}
		if !regexp.MustCompile(`\.scroll\s*\{[^}]*overflow-x:\s*auto`).MatchString(css) {
			t.Error(".scroll does not scroll horizontally (overflow-x:auto)")
		}
		for _, p := range ps {
			pic := elements(p.src, `<picture\b`)
			if len(pic) == 0 || !strings.Contains(pic[0], "brand/fahis-logo-gold-transparent-white.svg") || !strings.Contains(pic[0], "brand/fahis-logo-gold-transparent.svg") ||
				!strings.Contains(pic[0], "prefers-color-scheme: dark") {
				t.Errorf("%s: header logo is not the transparent gold logo with its white variant for dark", p.name)
			}
			// every table sits inside a .scroll box
			for _, loc := range regexp.MustCompile(`<table\b`).FindAllStringIndex(p.src, -1) {
				before := p.src[:loc[0]]
				open := strings.LastIndex(before, `class="scroll"`)
				closeDiv := strings.LastIndex(before, "</table>")
				if open < 0 || open < closeDiv {
					t.Errorf("%s: a table at offset %d is not inside a .scroll container", p.name, loc[0])
					break
				}
			}
			if !strings.Contains(p.src, `name="viewport"`) {
				t.Errorf("%s: no viewport meta", p.name)
			}
		}
	})

	t.Run("benchsite AC23 — text alternatives: images, charts, controls, tables", func(t *testing.T) {
		for _, p := range ps {
			for _, img := range regexp.MustCompile(`<img\b[^>]*>`).FindAllString(p.src, -1) {
				if strings.TrimSpace(attrs(img)["alt"]) == "" {
					t.Errorf("%s: image without alt: %s", p.name, img)
				}
			}
			for _, b := range elements(p.src, `<button\b`) {
				if text(b) == "" && openTagAttrs(b)["aria-label"] == "" {
					t.Errorf("%s: button without a name: %s", p.name, b)
				}
			}
			for _, tb := range elements(p.src, `<table\b`) {
				if !strings.Contains(tb, "<caption") {
					t.Errorf("%s: table without caption: %.80s", p.name, tb)
				}
			}
			for _, tab := range regexp.MustCompile(`<button\b[^>]*role="tab"[^>]*>`).FindAllString(p.src, -1) {
				a := attrs(tab)
				if a["aria-controls"] == "" || element(p.src, a["aria-controls"]) == "" {
					t.Errorf("%s: tab %s controls no panel", p.name, a["id"])
				}
			}
			for _, sc := range regexp.MustCompile(`<div\b[^>]*class="scroll"[^>]*>`).FindAllString(p.src, -1) {
				a := attrs(sc)
				if a["tabindex"] != "0" || a["aria-label"] == "" {
					t.Errorf("%s: scroll box not keyboard-reachable or unnamed: %s", p.name, sc)
				}
			}
		}
	})
}

func hasArabic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Arabic, r) {
			return true
		}
	}
	return false
}

// withoutOtherRounds removes the results articles of rounds other than the headline round, so metric ids map to it.
func withoutOtherRounds(src string) string {
	for _, art := range elements(src, `<article\b[^>]*class="round"`) {
		if openTagAttrs(art)["id"] != "round-"+headlineRound {
			src = strings.Replace(src, art, "", 1)
		}
	}
	return src
}

func barValues(fragment string) []string {
	var out []string
	for _, v := range elements(fragment, `<span\b[^>]*class="bar-value"`) {
		out = append(out, text(v))
	}
	return out
}

func containsPart(set map[string]bool, num string) bool {
	for v := range set {
		for _, part := range strings.Split(v, "/") {
			if part == num {
				return true
			}
		}
	}
	return false
}

func metricSet(src string) []string {
	var out []string
	for _, m := range metrics(src) {
		out = append(out, m.id+"="+m.value)
	}
	return out
}

func equalMultiset(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	return strings.Join(x, "\x00") == strings.Join(y, "\x00")
}

func minus(a, b []string) []string {
	in := map[string]int{}
	for _, s := range b {
		in[s]++
	}
	var out []string
	for _, s := range a {
		if in[s] > 0 {
			in[s]--
			continue
		}
		out = append(out, s)
	}
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

func equalTables(a, b []mdTable) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].heading != b[i].heading || strings.Join(a[i].cols, "|") != strings.Join(b[i].cols, "|") || len(a[i].rows) != len(b[i].rows) {
			return false
		}
		for j := range a[i].rows {
			if strings.Join(a[i].rows[j], "\x00") != strings.Join(b[i].rows[j], "\x00") {
				return false
			}
		}
	}
	return true
}

var reCaseID = regexp.MustCompile(`^[BFN]\d{1,2}$`)

var reLetter = regexp.MustCompile(`\p{L}`)

// excludedNames returns the context of every word, word pair or word part whose hash is in excludedNameHashes.
func excludedNames(s string) []string {
	toks := regexp.MustCompile(`[a-z0-9][a-z0-9.\-]*`).FindAllStringIndex(strings.ToLower(s), -1)
	low := strings.ToLower(s)
	word := func(i int) string { return strings.TrimRight(low[toks[i][0]:toks[i][1]], ".-") }
	hit := func(w string) bool {
		h := sha256.Sum256([]byte(w))
		return excludedNameHashes[hex.EncodeToString(h[:])]
	}
	var out []string
	for i := range toks {
		w := word(i)
		cands := []string{w}
		cands = append(cands, strings.Split(w, ".")...)
		cands = append(cands, strings.Split(w, "-")...)
		// A pair is two words side by side: on the Arabic page two Latin words with Arabic text between them are not.
		if i+1 < len(toks) && !reLetter.MatchString(low[toks[i][1]:toks[i+1][0]]) {
			cands = append(cands, w+" "+word(i+1))
		}
		for _, c := range cands {
			if hit(c) {
				lo, hi := max(0, toks[i][0]-30), min(len(low), toks[i][1]+30)
				out = append(out, strings.ReplaceAll(low[lo:hi], "\n", " "))
				break
			}
		}
		if len(out) >= 5 {
			break
		}
	}
	return out
}

// roundShape returns a measured round's sorted method names and the highest iteration of its clean runs.
func roundShape(t *testing.T, root, id string) ([]string, string) {
	t.Helper()
	runs := tsv(t, filepath.Join(root, "docs", "benchmark", "rounds", id, "data", "clean", "runs.tsv"))
	tests := map[string]bool{}
	maxIter := 0
	for _, r := range runs {
		if !strings.HasPrefix(r["kind"], "clean-") {
			continue
		}
		tests[r["test"]] = true
		if n, err := strconv.Atoi(r["iter"]); err == nil && n > maxIter {
			maxIter = n
		}
	}
	return sortedKeys(tests), strconv.Itoa(maxIter)
}

// indexOf returns the position of s in xs, or -1.
func indexOf(xs []string, s string) int {
	for i, x := range xs {
		if x == s {
			return i
		}
	}
	return -1
}
