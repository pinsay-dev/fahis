package benchsite_test

// Acceptance tests for the Android TV benchmark round on the site (round 2026-12-06-jellyfin-androidtv,
// SPEC AC16–AC18). Like the rest of this package they read the committed pages and data as files: no
// device, no browser, no network (the external-link check runs only with QA_NET=1). The browser part (the limits are
// visible with the same weight as the results, without a click) is ./browser/tv-round.spec.mjs.
//
// The numbers' source of truth is the round's own data folder (docs/benchmark/rounds/<tvRound>/data/report/*.md and
// authoring.tsv), published there with no number changed.

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// tvRound is the TV round's id.
const tvRound = "2026-12-06-jellyfin-androidtv"

// tvPanels is the panel order of the TV round's layout (kind: tv) (no arabic, no errors panel).
var tvPanels = []string{"reliability", "focus", "breaks", "time", "resources", "authoring"}

// privateTokenHashes are SHA-256 hashes of words (case-sensitive, [A-Za-z0-9]+) that must never appear in a
// published round folder: a private account and folder name. Hashes, not words: the list itself is public.
var privateTokenHashes = map[string]bool{
	"e296664720fc36db5fd638ef2b503a2ce687174366fc6b260a71b1dd65cce5e2": true,
	"7109ec0807d8f2bd40aa93347ea112977e316242f2d457864041f59dfb684fc0": true,
}

var reWord = regexp.MustCompile(`[A-Za-z0-9]+`)

var tvTools = []string{"espresso", "fahis", "appium", "maestro"}

// tvResultPages are the four pages that show results rounds: v1 (backup) and v2 results, English and Arabic.
// panelPrefix is how each template names a round's panel ids.
type tvResultPage struct {
	name, lang, panelPrefix string
}

func tvPages() []tvResultPage {
	return []tvResultPage{
		{"docs/v1/index.html", "en", "panel-" + tvRound + "-"},
		{"docs/ar/v1/index.html", "ar", "panel-" + tvRound + "-"},
		{"docs/results/index.html", "en", "r-" + tvRound + "-"},
		{"docs/ar/results/index.html", "ar", "r-" + tvRound + "-"},
	}
}

// tvReport returns the tables of the round's published report files.
func tvReport(t *testing.T, root, file string) []mdTable {
	t.Helper()
	return parseTables(readFile(t, root, "docs/benchmark/rounds/"+tvRound+"/data/report/"+file))
}

// tableWithCols returns the first table whose header has every one of cols.
func tableWithCols(ts []mdTable, cols ...string) (mdTable, bool) {
	for _, tb := range ts {
		ok := true
		for _, c := range cols {
			if indexOf(tb.cols, c) < 0 {
				ok = false
				break
			}
		}
		if ok {
			return tb, true
		}
	}
	return mdTable{}, false
}

// rowCell returns the cell of column col in the row whose first cell equals key (case-insensitive).
func rowCell(tb mdTable, key, col string) string {
	ci := indexOf(tb.cols, col)
	for _, r := range tb.rows {
		if len(r) > 0 && strings.EqualFold(r[0], key) && ci >= 0 && ci < len(r) {
			return r[ci]
		}
	}
	return ""
}

// toolRow returns the <tr data-tool="tool"> rows of a fragment, joined.
func toolRows(fragment, tool string) string {
	return strings.Join(elements(fragment, `<tr\b[^>]*data-tool="`+tool+`"`), "\n")
}

// hasValue reports whether a data element in fragment has value v (or v with a trailing % removed / added).
func hasValue(fragment, v string) bool {
	for _, m := range metrics(fragment) {
		if m.value == v || m.value+"%" == v || m.value == v+"%" || m.text == v {
			return true
		}
	}
	return false
}

// outsideDetails reports whether position i of src is not inside an open <details> element.
func outsideDetails(src string, i int) bool {
	before := src[:i]
	return strings.Count(before, "<details") <= strings.Count(before, "</details>")
}

func TestQATVRound(t *testing.T) {
	root := repoRoot(t)
	rs := rounds(t, root)
	cp := map[string]map[string]string{"en": loadCopy(t, root, "en"), "ar": loadCopy(t, root, "ar")}

	t.Run("tv-round AC16 — the round folder is measured, kind tv, with its report and data files; phone rounds stay phone", func(t *testing.T) {
		r, ok := rs[tvRound]
		if !ok {
			t.Fatalf("no docs/benchmark/rounds/%s/round.json", tvRound)
		}
		if r.ID != tvRound || r.Status != "measured" || r.Kind != "tv" {
			t.Errorf("round.json: id %q status %q kind %q, want %q measured tv", r.ID, r.Status, r.Kind, tvRound)
		}
		if r.Headline {
			t.Errorf("round.json: the TV round is the headline; the headline stays %s", headlineRound)
		}
		if !rs[headlineRound].Headline {
			t.Errorf("%s is no longer the headline round", headlineRound)
		}
		var ids []string
		for _, tl := range r.Tools {
			ids = append(ids, tl.ID)
		}
		if strings.Join(ids, ",") != strings.Join(tvTools, ",") {
			t.Errorf("round.json tools %v, want %v (SPEC AC5)", ids, tvTools)
		}
		for _, tl := range r.Tools {
			if tl.ID == "fahis" && tl.Version != "0.1.6" {
				t.Errorf("round.json: Fahis %q, SPEC AC5 measured the released 0.1.6", tl.Version)
			}
		}
		if !strings.HasPrefix(r.Device.Kind, "android") || !strings.Contains(r.Device.Kind, "emulator") || !strings.Contains(r.Device.Image, "tv") {
			t.Errorf("round.json device %+v: want the Android TV emulator image (SPEC AC10)", r.Device)
		}
		dir := "docs/benchmark/rounds/" + tvRound + "/"
		for _, f := range []string{"REPORT.md", "data/profile.json", "data/report/03-clean-en.md", "data/report/03-clean-ar.md",
			"data/report/04-focus.md", "data/report/05-breaks.md", "data/report/authoring.tsv",
			"data/clean-en/runs.tsv", "data/clean-ar/runs.tsv", "data/breaks/breaks.tsv", "data/tables/FOCUS.tsv",
			"data/tables/PARITY.tsv", "data/tables/SCENARIOS.tsv"} {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(dir+f))); err != nil {
				t.Errorf("%s%s missing (the round folder holds data/ and REPORT.md)", dir, f)
			}
		}
		// Published files carry no internal ids or private paths (SPEC AC16).
		reInternal := regexp.MustCompile(`/Users/|(^|[^A-Za-z0-9_.~-])/home/|\bT[0-9]{2}[a-z]?\b|bench/fahis|company/|CHOICE\.md|\bD7[a-d]?\b`)
		_ = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			txt := readFile(t, root, filepath.ToSlash(rel))
			if hits := reInternal.FindAllString(txt, 5); len(hits) > 0 {
				t.Errorf("%s holds internal ids or private paths: %v", rel, hits)
			}
			for _, w := range reWord.FindAllString(txt, -1) {
				sum := sha256.Sum256([]byte(w))
				if privateTokenHashes[hex.EncodeToString(sum[:])] {
					t.Errorf("%s holds a private name (hashed list in tv_round_test.go)", rel)
					break
				}
			}
			return nil
		})
		// The phone rounds keep the phone layout; besides the TV round only an AI-authoring round has a kind
		// ("authoring", fahis-site-readable Part B), which is not a phone runtime round either.
		for id, pr := range rs {
			if id != tvRound && pr.Kind != "" && pr.Kind != "authoring" {
				t.Errorf("round %s: kind %q, only the TV round (and an AI-authoring round, kind authoring) has a kind", id, pr.Kind)
			}
		}
	})

	t.Run("tv-round AC16 — its own article on v1 and v2 results, English and Arabic, with the TV panels in order and the TV title", func(t *testing.T) {
		for _, p := range tvPages() {
			src := readFile(t, root, p.name)
			arts := elements(src, `<article\b[^>]*id="round-`+tvRound+`"`)
			if len(arts) != 1 {
				t.Errorf("%s: %d articles #round-%s, want 1", p.name, len(arts), tvRound)
				continue
			}
			art := arts[0]
			if !strings.Contains(openTagAttrs(art)["class"], "round") {
				t.Errorf("%s: the TV article is not an article.round", p.name)
			}
			// Panels in the TV round's order, nothing else.
			var got []string
			for _, m := range regexp.MustCompile(`<section\b[^>]*\sid="`+regexp.QuoteMeta(p.panelPrefix)+`([a-z]+)"`).FindAllStringSubmatch(art, -1) {
				got = append(got, m[1])
			}
			if strings.Join(got, " ") != strings.Join(tvPanels, " ") {
				t.Errorf("%s: TV panels %v, want %v", p.name, got, tvPanels)
			}
			// The title says it is the Android TV round (copy round.<id>.title).
			title := cp[p.lang]["round."+tvRound+".title"]
			if title == "" {
				t.Errorf("copy.%s.json: no round.%s.title", p.lang, tvRound)
			}
			h := text(strings.Join(elements(art, `<h3\b`), " "))
			if !strings.Contains(h, "Android TV") || (title != "" && !copyMatches(title, h, false)) {
				t.Errorf("%s: TV round heading %q does not say Android TV / copy title %q", p.name, h, title)
			}
			// The app is Jellyfin for Android TV with its version (SPEC AC16 asks for no repo link; neither template
			// renders app.url, as on the phone rounds).
			if r := rs[tvRound]; !strings.Contains(h, r.App.Name) || !strings.Contains(h, r.App.Version) {
				t.Errorf("%s: TV round heading %q does not name the app %s %s", p.name, h, r.App.Name, r.App.Version)
			}
			if p.lang == "ar" && !strings.Contains(src, `dir="rtl"`) {
				t.Errorf("%s: Arabic page is not rtl", p.name)
			}
		}
		// English and Arabic copy of the round: same keys.
		for _, lang := range []string{"en", "ar"} {
			other := map[string]string{"en": "ar", "ar": "en"}[lang]
			for k := range cp[lang] {
				if strings.HasPrefix(k, "round."+tvRound+".") {
					if _, ok := cp[other][k]; !ok {
						t.Errorf("copy.%s.json has %s, copy.%s.json does not", lang, k, other)
					}
				}
			}
		}
	})

	t.Run("tv-round AC16 — every number in the TV article is a data element taken from the round's data files", func(t *testing.T) {
		// Every cell of every report table and authoring.tsv, plus round.json values: the only allowed values.
		allowed := map[string]bool{}
		files, _ := filepath.Glob(filepath.Join(root, "docs", "benchmark", "rounds", tvRound, "data", "report", "*.md"))
		for _, f := range files {
			rel, _ := filepath.Rel(root, f)
			for _, tb := range parseTables(readFile(t, root, filepath.ToSlash(rel))) {
				for _, r := range tb.rows {
					for _, c := range r {
						addCellValues(allowed, c)
					}
				}
			}
		}
		for _, row := range tsv(t, filepath.Join(root, "docs", "benchmark", "rounds", tvRound, "data", "report", "authoring.tsv")) {
			for _, v := range row {
				addCellValues(allowed, v)
			}
		}
		r := rs[tvRound]
		for _, v := range []string{r.Date, r.App.Name, r.App.Version, r.App.Commit} {
			allowed[v] = true
		}
		for _, tl := range r.Tools {
			allowed[tl.Version] = true
		}
		for _, p := range tvPages() {
			art := element(readFile(t, root, p.name), "round-"+tvRound)
			ms := metrics(art)
			if art == "" || len(ms) == 0 {
				t.Errorf("%s: no TV article or no data elements in it", p.name)
				continue
			}
			for _, m := range ms {
				if !allowed[m.value] && !allowed[strings.TrimSuffix(m.value, "%")] {
					t.Errorf("%s: %s=%q is not a value of the round's report tables, authoring.tsv or round.json", p.name, m.id, m.value)
				}
			}
			// No bare digits outside data elements in the article's visible text (scripts, attributes aside).
			stripped := reData.ReplaceAllString(art, " ")
			stripped = regexp.MustCompile(`(?s)<h3\b.*?</h3>`).ReplaceAllString(stripped, " ") // the round date is a data element there
			for _, d := range regexp.MustCompile(`\b[0-9]+(?:[.,][0-9]+)?\b`).FindAllString(text(stripped), -1) {
				if !tvAllowedBareDigit(d) {
					t.Errorf("%s: TV article shows %q outside a data element", p.name, d)
					break
				}
			}
		}
	})

	t.Run("tv-round AC16 — reliability, breaks and authoring rows show the report's numbers per tool", func(t *testing.T) {
		overall, ok := tableWithCols(tvSection(t, root, "03-clean-en.md", "(b)"), "tool", "n", "pass", "fail")
		if !ok {
			t.Fatal("03-clean-en.md: no (b) overall table with tool, n, pass, fail")
		}
		brk, ok := tableWithCols(tvReport(t, root, "05-breaks.md"), "tool", "runs", "caught", "fail-other", "n/a-resource-bound")
		if !ok {
			t.Fatal("05-breaks.md: no per-tool table")
		}
		auth := tsv(t, filepath.Join(root, "docs", "benchmark", "rounds", tvRound, "data", "report", "authoring.tsv"))
		for _, p := range tvPages() {
			src := readFile(t, root, p.name)
			rel := element(src, p.panelPrefix+"reliability")
			br := element(src, p.panelPrefix+"breaks")
			au := element(src, p.panelPrefix+"authoring")
			for _, tool := range tvTools {
				// The reliability panel shows 03-clean table (b) (all 10 scenarios, first tries), as the article text says.
				rr := toolRows(rel, tool)
				for _, col := range []string{"n", "pass"} {
					if v := rowCell(overall, tool, col); v == "" || !hasValue(rr, v) {
						t.Errorf("%s: reliability row %s lacks %s=%q (03-clean-en.md (b))", p.name, tool, col, v)
					}
				}
				bt := toolRows(br, tool)
				for _, col := range []string{"runs", "caught", "fail-other", "n/a-resource-bound"} {
					if v := rowCell(brk, toolName(tool), col); v == "" || !hasValue(bt, v) {
						t.Errorf("%s: breaks row %s lacks %s=%q (05-breaks.md)", p.name, tool, col, v)
					}
				}
				ar := toolRows(au, tool)
				found := false
				for _, row := range auth {
					if row["tool"] == tool {
						found = true
						if !hasValue(ar, row["wall_min"]) {
							t.Errorf("%s: authoring row %s lacks wall_min=%q (authoring.tsv)", p.name, tool, row["wall_min"])
						}
					}
				}
				if !found {
					t.Errorf("authoring.tsv has no row for %s (authoring shows all four tools)", tool)
				}
			}
			// B6 (Fahis fail-other on the delayed search) is a place Fahis is behind: its row is on the page.
			if !strings.Contains(text(br), "B6") {
				t.Errorf("%s: breaks panel does not show B6", p.name)
			}
		}
	})

	t.Run("tv-round AC17 — the focus metric: per-tool support table, per-check table, focus-break table, from 04-focus.md", func(t *testing.T) {
		ft := tvReport(t, root, "04-focus.md")
		perTool, ok := tableWithCols(ft, "tool", "native", "workaround", "cannot", "sum of loc_lines")
		if !ok {
			t.Fatal("04-focus.md: no per-tool table")
		}
		perCheck, ok := tableWithCols(ft, "check_id", "Espresso", "Fahis", "Appium", "Maestro")
		if !ok {
			t.Fatal("04-focus.md: no per-check table")
		}
		brk, ok := tableWithCols(tvReport(t, root, "05-breaks.md"), "break", "focus break")
		if !ok {
			t.Fatal("05-breaks.md: no breaks table")
		}
		var focusBreaks []string
		for _, r := range brk.rows {
			if c := indexOf(brk.cols, "focus break"); c >= 0 && r[c] == "focus" {
				focusBreaks = append(focusBreaks, r[0])
			}
		}
		if len(focusBreaks) < 3 {
			t.Errorf("05-breaks.md: %d focus breaks, SPEC AC9/AC13 want at least 3", len(focusBreaks))
		}
		for _, p := range tvPages() {
			fp := element(readFile(t, root, p.name), p.panelPrefix+"focus")
			if fp == "" {
				t.Errorf("%s: no focus panel", p.name)
				continue
			}
			// A table equivalent of every chart (AC17): at least the per-tool, per-check and focus-break tables.
			if n := len(elements(fp, `<table\b`)); n < 3 {
				t.Errorf("%s: focus panel has %d tables, want the per-tool, per-check and focus-break tables", p.name, n)
			}
			for _, tool := range tvTools {
				rr := toolRows(fp, tool)
				for _, col := range []string{"native", "workaround", "cannot", "sum of loc_lines"} {
					v := rowCell(perTool, toolName(tool), col)
					if v == "" || !hasValue(rr, v) {
						t.Errorf("%s: focus row %s lacks %s=%q (04-focus.md)", p.name, tool, col, v)
					}
				}
			}
			// Every focus check id of 04-focus.md is a row of the per-check table (none dropped, AC8).
			ft := text(fp)
			for _, r := range perCheck.rows {
				if !strings.Contains(ft, r[0]) {
					t.Errorf("%s: focus panel has no row for check %s", p.name, r[0])
				}
			}
			// Maestro cannot make S06.1: shown, not hidden (places where a tool is behind are stated).
			if rowCell(perCheck, "S06.1", "Maestro") != "" && !strings.Contains(ft, "cannot") && p.lang == "en" {
				t.Errorf("%s: focus panel never says cannot (Maestro S06.1)", p.name)
			}
			// The focus breaks themselves (AC9) are rows of the breaks panel's per-break table (every seeded
			// break is there, focus or not).
			bp := element(readFile(t, root, p.name), p.panelPrefix+"breaks")
			for _, b := range focusBreaks {
				if !regexp.MustCompile(`<th scope="row">` + regexp.QuoteMeta(b) + `</th>`).MatchString(bp) {
					t.Errorf("%s: breaks panel has no row for focus break %s (AC9)", p.name, b)
				}
			}
		}
	})

	t.Run("tv-round AC17 — the round's limits are a visible list after the note, before the panels, in both languages", func(t *testing.T) {
		limits := map[string][]string{}
		raw := map[string][]string{}
		for _, lang := range []string{"en", "ar"} {
			for i := 1; ; i++ {
				v, ok := cp[lang]["round."+tvRound+".limit."+itoa(i)]
				if !ok {
					break
				}
				limits[lang] = append(limits[lang], plainCopy(v))
				raw[lang] = append(raw[lang], v)
			}
		}
		if len(limits["en"]) != len(limits["ar"]) {
			t.Errorf("limits: %d in English, %d in Arabic", len(limits["en"]), len(limits["ar"]))
		}
		// SPEC AC15's limits, each said at least once in English.
		all := strings.ToLower(strings.Join(limits["en"], " "))
		for what, re := range map[string]string{
			"one emulator and image, no TV hardware":          `emulator`,
			"a local backend (Jellyfin server)":               `server|backend`,
			"tests written by AI agents from a scenario list": `agent`,
			"no original tests by the app's developers":       `developers|original tests|own tests|tests of its own`,
			"Espresso written by us for this benchmark":       `espresso`,
			"a shared host with its load":                     `host|load`,
			"the people who ran it make Fahis":                `make fahis|makers of fahis|fahis team|build fahis|made by`,
		} {
			if !regexp.MustCompile(re).MatchString(all) {
				t.Errorf("round limits do not state: %s (SPEC AC15/AC17)", what)
			}
		}
		for _, p := range tvPages() {
			src := readFile(t, root, p.name)
			start := strings.Index(src, ` id="round-`+tvRound+`"`)
			art := element(src, "round-"+tvRound)
			if start < 0 || art == "" {
				t.Errorf("%s: no TV article", p.name)
				continue
			}
			want := limits[p.lang]
			// The list: <section class="round-limits"><h4>…</h4><ul><li>… (placeholders filled from the data).
			listAt := -1
			for _, l := range elements(art, `<section\b[^>]*class="round-limits"`) {
				items := liTexts(l, `<ul\b`)
				ok := len(items) == len(raw[p.lang])
				for i := 0; ok && i < len(items); i++ {
					ok = copyMatches(raw[p.lang][i], items[i], true)
				}
				if ok {
					listAt = strings.Index(art, l)
					break
				}
			}
			if listAt < 0 || len(want) == 0 {
				t.Errorf("%s: no list in the TV article whose items are the %d copy limits", p.name, len(want))
				continue
			}
			note := strings.Index(art, `class="round-note"`)
			firstPanel := strings.Index(art, ` id="`+p.panelPrefix)
			if note < 0 || firstPanel < 0 || !(note < listAt && listAt < firstPanel) {
				t.Errorf("%s: limits list at %d, want after the round note (%d) and before the first panel (%d)", p.name, listAt, note, firstPanel)
			}
			if !outsideDetails(art, listAt) {
				t.Errorf("%s: limits list is inside a <details> (behind a click)", p.name)
			}
			if strings.Contains(art[:listAt], `role="tabpanel"`) && strings.Count(art[:listAt], "<section") > strings.Count(art[:listAt], "</section>") {
				t.Errorf("%s: limits list is inside a tab panel", p.name)
			}
			// The note says the numbers are not comparable with the phone rounds.
			nt := strings.ToLower(text(strings.Join(elements(art, `<p\b[^>]*class="round-note"`), " ")))
			if p.lang == "en" && !(strings.Contains(nt, "not comparable") || strings.Contains(nt, "not be compared") || strings.Contains(nt, "do not compare")) {
				t.Errorf("%s: TV round note %q does not say its numbers are not comparable with the phone rounds", p.name, nt)
			}
		}
	})

	t.Run("tv-round AC16/AC17 — where Fahis is behind is stated in the captions, as plainly as where it is ahead", func(t *testing.T) {
		// SPEC AC17: captions state pass rate, time vs Espresso/Appium, device CPU, focus code size, suite size, B6.
		// The copy keys are round.<id>.* (not the limits); each behind-point must be named in their English text.
		points := map[string]string{
			"pass rate":         `pass|passed|reliab`,
			"time":              `slower|time|second`,
			"device CPU":        `cpu`,
			"focus code size":   `lines|code`,
			"B6 delayed search": `b6|delay`,
		}
		var caps []string
		for k, v := range cp["en"] {
			if strings.HasPrefix(k, "round."+tvRound+".") && !strings.Contains(k, ".limit.") {
				caps = append(caps, strings.ToLower(plainCopy(v)))
			}
		}
		joined := strings.Join(caps, " ")
		if !strings.Contains(joined, "fahis") {
			t.Errorf("no TV round copy names Fahis")
		}
		for what, re := range points {
			if !regexp.MustCompile(re).MatchString(joined) {
				t.Errorf("TV round copy does not state where Fahis is behind on %s", what)
			}
		}
	})

	t.Run("tv-round AC16 — no TV number outside its article: no home, compare, headline or phone element shows one", func(t *testing.T) {
		// The TV article's (id, value) pairs; a pair that a phone round or the headline scope also shows is allowed.
		tv := map[string]map[string]bool{}
		phone := map[string]map[string]bool{}
		merge := func(dst, src map[string]map[string]bool) {
			for id, vs := range src {
				if dst[id] == nil {
					dst[id] = map[string]bool{}
				}
				for v := range vs {
					dst[id][v] = true
				}
			}
		}
		for _, f := range []string{"docs/v1/index.html", "docs/ar/v1/index.html", "docs/results/index.html", "docs/ar/results/index.html"} {
			src := readFile(t, root, f)
			if art := element(src, "round-"+tvRound); art != "" {
				ms := map[string]map[string]bool{}
				for _, m := range metrics(art) {
					if ms[m.id] == nil {
						ms[m.id] = map[string]bool{}
					}
					ms[m.id][m.value] = true
				}
				merge(tv, ms)
				src = strings.Replace(src, art, " ", 1)
			}
			_, per := scopedMetrics(src)
			for _, m := range per {
				merge(phone, m)
			}
		}
		if len(tv) == 0 {
			t.Fatalf("no metrics in the TV article")
		}
		for _, f := range generatedPages(t, root) {
			src := readFile(t, root, f)
			// Remove the TV article; what is left must show no TV-only pair and no focus metric.
			if art := element(src, "round-"+tvRound); art != "" {
				src = strings.Replace(src, art, "", 1)
			}
			// Since 2026-12-13-fahis-benchmark-growth-review the v2 pages also name the TV round on purpose: the results
			// jump list (F10) and a TV item in the not-ahead lists that quotes it as rounds.<TV>.* and links its article
			// (F1, growth-review AC2). Those are taken out here; everything else still may not show a TV number.
			for _, nav := range elements(src, `<nav\b[^>]*class="round-jump"`) {
				src = strings.Replace(src, nav, "", 1)
			}
			for _, li := range elements(src, `<li\b`) {
				if strings.Contains(li, `#round-`+tvRound+`"`) && strings.Count(li, "<li") == 1 {
					src = strings.Replace(src, li, "", 1)
				}
			}
			for _, m := range metrics(src) {
				// The conditions name each round's Fahis version (growth-review AC3).
				if strings.HasPrefix(m.id, "rounds."+tvRound+".") && m.id != "rounds."+tvRound+".round.tool.fahis.version" {
					t.Errorf("%s: %s outside the not-ahead TV item", f, m.id)
				}
				if strings.HasPrefix(m.id, "focus.") || strings.HasPrefix(m.id, "focusbreaks.") {
					t.Errorf("%s: focus metric %s outside the TV article", f, m.id)
				}
			}
			for _, m := range metrics(src) {
				if vs, ok := tv[m.id]; ok && vs[m.value] && !(phone[m.id] != nil && phone[m.id][m.value]) {
					t.Errorf("%s: %s=%q is a TV round value, not the headline round's", f, m.id, m.value)
				}
			}
			isHomeOrCompare := !strings.Contains(f, "results/") && !strings.Contains(f, "/v1/")
			if !isHomeOrCompare {
				continue
			}
			if strings.Contains(src, "round-"+tvRound) || strings.Contains(src, tvRound) {
				// A link to the round is not a number, but the home and compare pages quote only the headline round.
				// The TV round is not linked from home or compare.
				t.Errorf("%s: names the TV round (home and compare quote only the headline round)", f)
			}
		}
	})

	t.Run("tv-round AC18 — the coverage TV cell still follows the support matrix; Android TV stays qualified on the emulator only", func(t *testing.T) {
		cov := loadCoverage(t, root)
		sm := readFile(t, root, "docs/en/support-matrix.md")
		if !regexp.MustCompile(`(?m)^\| Android TV \(emulator\) \|[^|]*\| qualified`).MatchString(sm) {
			t.Errorf("support matrix: Android TV (emulator) is no longer qualified (the support matrix is outside this SPEC)")
		}
		if !regexp.MustCompile(`(?m)^\| Android TV \(physical\) \|[^|]*\| unqualified`).MatchString(sm) {
			t.Errorf("support matrix: Android TV (physical) changed (out of scope)")
		}
		found := false
		for _, e := range cov.Entries {
			if e.ID != "fahis" {
				continue
			}
			c, ok := e.Cells["smart_tv"]
			if !ok {
				continue
			}
			found = true
			if !strings.Contains(c.TextEN, "Android TV emulator") {
				t.Errorf("coverage fahis smart_tv text_en %q no longer says Android TV emulator", c.TextEN)
			}
			if c.Value != "partial" {
				t.Errorf("coverage fahis smart_tv value %q, want partial (unchanged by this round)", c.Value)
			}
			// Each matrix row is [platform, surfaces] of the support matrix's row of that platform.
			seenTVRow := false
			for _, row := range c.Matrix {
				if len(row) != 2 {
					continue
				}
				re := `(?m)^\| ` + regexp.QuoteMeta(row[0]) + ` \| ` + regexp.QuoteMeta(row[1]) + ` \|`
				if row[0] == "Android TV (emulator)" {
					seenTVRow = true
				}
				if row[0] == "Android TV (emulator)" && !regexp.MustCompile(re).MatchString(sm) {
					t.Errorf("coverage fahis smart_tv row %v does not match the support matrix", row)
				}
			}
			if !seenTVRow {
				t.Errorf("coverage fahis smart_tv: no Android TV (emulator) row")
			}
		}
		if !found {
			t.Errorf("coverage.json: no fahis smart_tv cell")
		}
	})

	t.Run("tv-round AC18 — every external link of the TV round resolves (QA_NET=1)", func(t *testing.T) {
		if os.Getenv("QA_NET") == "" {
			t.Skip("network check: qa runs it with QA_NET=1")
		}
		links := map[string]bool{}
		reHref := regexp.MustCompile(`href="(https?://[^"#]+)[^"]*"`)
		for _, p := range tvPages() {
			for _, m := range reHref.FindAllStringSubmatch(element(readFile(t, root, p.name), "round-"+tvRound), -1) {
				links[m[1]] = true
			}
		}
		for _, m := range regexp.MustCompile(`\((https?://[^)\s#]+)`).FindAllStringSubmatch(readFile(t, root, "docs/benchmark/rounds/"+tvRound+"/REPORT.md"), -1) {
			links[m[1]] = true
		}
		if u := rs[tvRound].App.URL; u != "" {
			links[u] = true
		}
		checked := 0
		cl := &http.Client{Timeout: 20 * time.Second}
		for _, u := range sortedKeys(links) {
			if strings.Contains(u, "/blob/main/docs/benchmark/rounds/"+tvRound) {
				continue // resolves once the round is pushed; the relative file is checked by site-v2 AC8
			}
			resp, err := cl.Get(u)
			checked++
			if err != nil {
				t.Errorf("%s: %v", u, err)
				continue
			}
			resp.Body.Close()
			if resp.StatusCode >= 400 {
				t.Errorf("%s: HTTP %d", u, resp.StatusCode)
			}
		}
		if checked == 0 {
			t.Errorf("no external link of the TV round was fetched")
		}
	})
}

// tvSection returns the tables of a report file that follow a heading containing marker (e.g. "(b)").
func tvSection(t *testing.T, root, file, marker string) []mdTable {
	t.Helper()
	var out []mdTable
	for _, tb := range tvReport(t, root, file) {
		if strings.Contains(tb.heading, marker) {
			out = append(out, tb)
		}
	}
	return out
}

// toolName is the report's spelling of a tool id in 04-focus.md and 05-breaks.md.
func toolName(id string) string {
	return map[string]string{"espresso": "Espresso", "fahis": "Fahis", "appium": "Appium", "maestro": "Maestro"}[id]
}

// addCellValues adds a report cell and each number in it ("5/10 (5 not reached)" → 5/10, 5, 10).
func addCellValues(m map[string]bool, cell string) {
	m[cell] = true
	m[strings.TrimSuffix(cell, "%")] = true
	for _, n := range regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?(?:/[0-9]+)?`).FindAllString(cell, -1) {
		m[n] = true
		if a, b, ok := strings.Cut(n, "/"); ok {
			m[a], m[b] = true, true
		}
	}
	for _, part := range regexp.MustCompile(`\s*[/,]\s*`).Split(cell, -1) {
		m[strings.TrimSpace(part)] = true
	}
}

// tvAllowedBareDigit allows digits that are part of names, not numbers: API 34, S01–S10, B1–B7, F1–F4, Android 14.
func tvAllowedBareDigit(d string) bool {
	return d == "34" || d == "14"
}

// plainCopy is a copy string as the page shows it: tags dropped, placeholders dropped, spaces collapsed.
// copyMatches reports whether a page's text shows the copy string cp, with each {{placeholder}} filled by any value;
// whole = the text is exactly the copy, else it contains it.
func copyMatches(cp, got string, whole bool) bool {
	cp = strings.TrimSpace(reSpace.ReplaceAllString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(cp, ""), " "))
	parts := regexp.MustCompile(`\{\{[^}]*\}\}`).Split(cp, -1)
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	pat := strings.Join(parts, `.+?`)
	if whole {
		pat = "^" + pat + "$"
	}
	return regexp.MustCompile(pat).MatchString(strings.TrimSpace(reSpace.ReplaceAllString(got, " ")))
}

func plainCopy(s string) string {
	s = regexp.MustCompile(`<[^>]*>`).ReplaceAllString(s, " ")
	s = regexp.MustCompile(`\{\{[^}]*\}\}`).ReplaceAllString(s, " ")
	return strings.TrimSpace(reSpace.ReplaceAllString(s, " "))
}
