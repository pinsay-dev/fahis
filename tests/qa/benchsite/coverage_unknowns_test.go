package benchsite_test

// qa's acceptance tests for the coverage-table revision of 2026-12-08: the "unknown" cells filled from primary
// sources or explained, cell notes behind an info button (popover), and the "Where Fahis is ahead" section.
// Like the rest of this package they read the committed pages and data as files (no browser, no network). What only
// a browser decides (hover, focus, tap, Escape, placement, colour schemes) is in ./browser/coverage-unknowns.spec.mjs.
//
// Checks marked "this revision" compare with the data as published before it (testdata/*-2026-12-06.json) and run
// only while coverage.json says "checked": "2026-12-08"; a later revision of the table moves that date and with it
// the baseline, so they never pin a later, sourced change.

import (
	"bytes"
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// thisRevision is the "checked" date of the coverage data this feature publishes.
const thisRevision = "2026-12-08"

// rawCoverage is coverage.json with every cell kept as raw JSON (to prove untouched cells are byte-for-byte equal).
type rawCoverage struct {
	Checked    string            `json:"checked"`
	Attributes []json.RawMessage `json:"attributes"`
	Entries    []struct {
		ID       string                     `json:"id"`
		Name     string                     `json:"name"`
		Measured bool                       `json:"measured"`
		Cells    map[string]json.RawMessage `json:"cells"`
	} `json:"entries"`
}

// covCell is one cell with every field the page shows.
type covCell struct {
	Value   string     `json:"value"`
	ValueAR string     `json:"value_ar"`
	TextEN  string     `json:"text_en"`
	TextAR  string     `json:"text_ar"`
	Source  string     `json:"source"`
	Matrix  [][]string `json:"matrix"`
	Level   string     `json:"level"`
}

func loadRawCoverage(t *testing.T, root, rel string) rawCoverage {
	t.Helper()
	var c rawCoverage
	if err := json.Unmarshal([]byte(readFile(t, root, rel)), &c); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return c
}

func decodeCell(t *testing.T, raw json.RawMessage) covCell {
	t.Helper()
	var c covCell
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func compactJSON(raw json.RawMessage) string {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return string(raw)
	}
	return b.String()
}

// The round reports a measured Arabic / RTL cell may cite (section "Arabic text matching").
var reRoundReport = regexp.MustCompile(`^https://github\.com/pinsay-dev/fahis/blob/main/docs/benchmark/rounds/([^/]+)/REPORT\.md#arabic-text-matching$`)

// primarySources are the hosts (and path prefixes) of each tool's own documentation, repository or licence.
var primarySources = map[string][]string{
	"espresso": {"developer.android.com/", "github.com/android/"},
	"maestro":  {"docs.maestro.dev/", "maestro.dev/", "maestro.mobile.dev/", "github.com/mobile-dev-inc/"},
	"appium":   {"appium.io/", "github.com/appium/"},
	"xcuitest": {"developer.apple.com/", "www.apple.com/legal/"},
	"katalon":  {"docs.katalon.com/", "katalon.com/"},
	"wdio":     {"webdriver.io/", "github.com/webdriverio/"},
}

// formerlyUnknown is every cell that was "unknown" on 2026-12-06 and the values the plan allows for it (each still
// needs a source that says it; "unknown" needs a note). Fixed decisions have one value.
var formerlyUnknown = map[string][]string{
	"espresso.smart_tv":    {"partial", "unknown"},
	"espresso.ai_mcp":      {"yes", "partial", "unknown"},
	"espresso.arabic_rtl":  {"partial"},
	"maestro.smart_tv":     {"partial", "no", "unknown"},
	"maestro.arabic_rtl":   {"partial"},
	"appium.ai_mcp":        {"yes", "unknown"},
	"appium.arabic_rtl":    {"partial"},
	"appium.determinism":   {"both", "deterministic"},
	"xcuitest.web":         {"partial", "unknown"},
	"xcuitest.ai_mcp":      {"partial", "unknown"},
	"xcuitest.arabic_rtl":  {"partial", "unknown"},
	"xcuitest.license":     {"Proprietary (Xcode license)"},
	"katalon.needs_source": {"no", "unknown"},
	"katalon.smart_tv":     {"partial", "unknown"},
	"katalon.ai_mcp":       {"yes", "partial", "unknown"},
	"katalon.arabic_rtl":   {"yes", "partial", "no", "unknown"},
	"katalon.determinism":  {"both", "unknown"},
	"wdio.needs_source":    {"no", "unknown"},
	"wdio.arabic_rtl":      {"yes", "partial", "no", "unknown"},
	"smarttv.needs_source": {"unknown"},
	"smarttv.android":      {"unknown"},
	"smarttv.ios":          {"unknown"},
	"smarttv.web":          {"unknown"},
	"smarttv.format":       {"unknown"},
	"smarttv.ai_mcp":       {"unknown"},
	"smarttv.arabic_rtl":   {"unknown"},
	"smarttv.license":      {"unknown"},
	"smarttv.determinism":  {"unknown"},
}

// Which round each measured Arabic / RTL cell cites.
var measuredArabicRound = map[string]string{
	"espresso": headlineRound,
	"maestro":  headlineRound,
	"appium":   "2026-12-07-antennapod-appium",
}

// covPageCell is one <td> of the coverage table on a page.
type covPageCell struct {
	entry, attr string
	tool, col   string // the row's tool name and the column header as the page shows them
	html        string
}

// coveragePageCells returns every cell of the coverage table, in row and column order.
func coveragePageCells(t *testing.T, p page, attrIDs []string) []covPageCell {
	t.Helper()
	tbl := elements(element(p.src, "coverage"), `<table\b`)
	if len(tbl) != 1 {
		t.Fatalf("%s: %d tables in #coverage, want 1", p.name, len(tbl))
	}
	var heads []string
	for _, th := range elements(tbl[0], `<th scope="col"`) {
		heads = append(heads, text(th))
	}
	if len(heads) != len(attrIDs)+1 {
		t.Fatalf("%s: %d column headers, want %d", p.name, len(heads), len(attrIDs)+1)
	}
	var out []covPageCell
	for _, r := range elements(tbl[0], `<tr\b[^>]*data-entry=`) {
		id := openTagAttrs(r)["data-entry"]
		th := elements(r, `<th scope="row"`)
		tool := ""
		if len(th) == 1 {
			if a := elements(th[0], `<a\b`); len(a) > 0 {
				tool = text(a[0])
			}
		}
		for j, td := range elements(r, `<td\b`) {
			if j < len(attrIDs) {
				out = append(out, covPageCell{entry: id, attr: attrIDs[j], tool: tool, col: heads[j+1], html: td})
			}
		}
	}
	return out
}

// tipOf returns the popover element inside a cell ("" when there is none) and the cell without it.
func tipOf(td string) (tip, rest string) {
	tips := elements(td, `<span\b[^>]*class="tip"`)
	if len(tips) == 0 {
		return "", td
	}
	return tips[0], strings.Replace(td, tips[0], "", 1)
}

func TestQACoverageUnknowns(t *testing.T) {
	root := repoRoot(t)
	ps := pages(t, root)
	rs := rounds(t, root)
	cur := loadRawCoverage(t, root, "docs/benchmark/coverage.json")
	before := loadRawCoverage(t, root, "tests/qa/benchsite/testdata/coverage-2026-12-06.json")
	revision := cur.Checked == thisRevision
	var attrIDs []string
	for _, a := range loadCoverage(t, root).Attributes {
		attrIDs = append(attrIDs, a.ID)
	}
	copyOf := map[string]map[string]string{}
	for _, lang := range []string{"en", "ar"} {
		m := map[string]string{}
		if err := json.Unmarshal([]byte(readFile(t, root, "docs/benchmark/copy."+lang+".json")), &m); err != nil {
			t.Fatal(err)
		}
		copyOf[lang] = m
	}
	cellsOf := func(c rawCoverage) map[string]json.RawMessage {
		out := map[string]json.RawMessage{}
		for _, e := range c.Entries {
			for a, raw := range e.Cells {
				out[e.ID+"."+a] = raw
			}
		}
		return out
	}
	now, was := cellsOf(cur), cellsOf(before)

	t.Run("coverage-unknowns AC1 — every filled cell has a primary https source; cells that were known are unchanged", func(t *testing.T) {
		if !revision {
			t.Logf("coverage.json checked %q, not %s: the comparison with 2026-12-06 is skipped", cur.Checked, thisRevision)
		}
		if cur.Checked != thisRevision && cur.Checked <= before.Checked {
			t.Errorf("coverage.json \"checked\" is %q; this revision sets it to %s", cur.Checked, thisRevision)
		}
		for _, k := range sortedKeys(now) {
			c := decodeCell(t, now[k])
			if strings.HasPrefix(k, "fahis.") || c.Value == "unknown" {
				continue
			}
			if !strings.HasPrefix(c.Source, "https://") {
				t.Errorf("%s = %q has no https source", k, c.Value)
			}
		}
		if !revision {
			return
		}
		if len(cur.Entries) != len(before.Entries) || len(cur.Attributes) != len(before.Attributes) {
			t.Errorf("entries or attributes added or removed: %d/%d entries, %d/%d attributes (now/before)",
				len(cur.Entries), len(before.Entries), len(cur.Attributes), len(before.Attributes))
		}
		for i := range cur.Attributes {
			if i < len(before.Attributes) && compactJSON(cur.Attributes[i]) != compactJSON(before.Attributes[i]) {
				t.Errorf("attribute %d changed: %s, was %s", i, compactJSON(cur.Attributes[i]), compactJSON(before.Attributes[i]))
			}
		}
		for _, k := range sortedKeys(was) {
			old := decodeCell(t, was[k])
			raw, ok := now[k]
			if !ok {
				t.Errorf("%s was removed", k)
				continue
			}
			if old.Value != "unknown" || strings.HasPrefix(k, "fahis.") {
				// fahis.android and fahis.ios may move past their 2026-12-06 value only to the TestingBot real-device
				// qualification (qualification/testingbot-real-devices.md: Android 2026-12-08, iOS 2026-12-15); their
				// content is checked by benchsite AC10.
				if k == "fahis.android" || k == "fahis.ios" {
					if c := decodeCell(t, raw); c.Value == old.Value && strings.Contains(c.Level, "qualified on TestingBot real devices") {
						continue
					}
				}
				// fahis.smart_tv and fahis.web may change their wording only (value, value_ar, level and source unchanged), to
				// exactly these texts, and rename one matrix row: Samsung Tizen browser targets run through fahis run and MCP
				// (qualification/tizen-browser-headless.md, qualification/tizen-browser-chromium63.md; no television).
				tizenWording := map[string][2]string{
					"fahis.smart_tv": {"Android TV emulator; tvOS driver level only; Tizen web apps in a browser (headless Chrome and an old Chromium), no TV; LG webOS unsupported",
						"محاكي Android TV؛ tvOS على مستوى المشغّل فقط؛ تطبيقات ويب Tizen في متصفح (Chrome بلا واجهة وChromium قديم) دون تلفاز؛ LG webOS غير مدعوم"},
					"fahis.web": {"WebView in apps; Tizen web apps in a browser through fahis run and MCP; not a browser test tool",
						"WebView في التطبيقات؛ تطبيقات ويب Tizen في متصفح عبر fahis run وMCP؛ ليس أداة اختبار متصفحات"},
				}
				tizenRow := map[string][2]string{"Samsung Tizen\x00Web app driver in Chrome": {"Samsung Tizen (browser / DevTools port)", "Web app via `fahis run` and MCP"}}
				if w, ok := tizenWording[k]; ok {
					c := decodeCell(t, raw)
					same := c.Value == old.Value && c.ValueAR == old.ValueAR && c.Level == old.Level && c.Source == old.Source &&
						len(c.Matrix) == len(old.Matrix)
					for i := 0; same && i < len(c.Matrix); i++ {
						want := old.Matrix[i]
						if r, ok := tizenRow[strings.Join(old.Matrix[i], "\x00")]; ok {
							want = r[:]
						}
						same = strings.Join(c.Matrix[i], "\x00") == strings.Join(want, "\x00")
					}
					if same && c.TextEN == w[0] && c.TextAR == w[1] {
						continue
					}
				}
				if compactJSON(raw) != compactJSON(was[k]) {
					t.Errorf("%s was %q with a source; it changed (no upgrade or downgrade without a new source):\n now    %s\n before %s",
						k, old.Value, compactJSON(raw), compactJSON(was[k]))
				}
				continue
			}
			allowed, planned := formerlyUnknown[k]
			if !planned {
				t.Errorf("%s was unknown but is not in qa's list of the plan's cells: add it (test-only) after reading the plan", k)
				continue
			}
			c := decodeCell(t, raw)
			if !contains(allowed, c.Value) {
				t.Errorf("%s = %q; the plan allows only %v for this cell", k, c.Value, allowed)
			}
			if c.Value == "unknown" {
				continue
			}
			entry, attr, _ := strings.Cut(k, ".")
			if m := reRoundReport.FindStringSubmatch(c.Source); m != nil {
				if attr != "arabic_rtl" {
					t.Errorf("%s cites a round report (%s); only Arabic / RTL cells come from our measurements", k, c.Source)
				}
				continue // AC3 checks the round
			}
			if !fromPrimarySource(entry, c.Source) {
				t.Errorf("%s = %q cites %q, which is not the tool's own documentation, repository or licence (%v)", k, c.Value, c.Source, primarySources[entry])
			}
			if k == "appium.ai_mcp" && strings.Contains(c.Source, "github.com") {
				t.Errorf("appium.ai_mcp cites a repository (%s); the plan allows only a page on appium.io", c.Source)
			}
		}
		for _, k := range sortedKeys(now) {
			if _, ok := was[k]; !ok {
				t.Errorf("%s is a new cell (no rows or columns are added in this revision)", k)
			}
		}
	})

	t.Run("coverage-unknowns AC2 — every unknown cell says why, in both languages, without digits", func(t *testing.T) {
		digit := regexp.MustCompile(`[0-9٠-٩۰-۹]`)
		for _, k := range sortedKeys(now) {
			c := decodeCell(t, now[k])
			for _, note := range []string{c.TextEN, c.TextAR} {
				if digit.MatchString(note) {
					t.Errorf("%s: a note holds a digit (numbers on the page come from data): %q", k, note)
				}
			}
			if c.Value != "unknown" {
				continue
			}
			if strings.TrimSpace(c.TextEN) == "" || strings.TrimSpace(c.TextAR) == "" {
				t.Errorf("%s is unknown without a reason in both languages (text_en %q, text_ar %q)", k, c.TextEN, c.TextAR)
				continue
			}
			if !hasArabic(c.TextAR) {
				t.Errorf("%s: text_ar is not Arabic: %q", k, c.TextAR)
			}
			if low := strings.ToLower(strings.TrimSpace(c.TextEN)); low == "unknown" || low == "n/a" || low == "?" {
				t.Errorf("%s: the note %q does not say why", k, c.TextEN)
			}
			if revision && strings.HasPrefix(k, "smarttv.") {
				if !strings.Contains(strings.ToLower(c.TextEN), "several makers") {
					t.Errorf("%s: the smart-TV row's unknown note should say the row groups several makers' tools: %q", k, c.TextEN)
				}
			}
		}
		// On the page: every unknown cell carries its reason (in the cell's popover, in the page's language).
		for _, p := range ps {
			for _, pc := range coveragePageCells(t, p, attrIDs) {
				if openTagAttrs(pc.html)["data-value"] != "unknown" {
					continue
				}
				tip, _ := tipOf(pc.html)
				c := decodeCell(t, now[pc.entry+"."+pc.attr])
				want := c.TextEN
				if p.lang == "ar" {
					want = c.TextAR
				}
				if want == "" || !strings.Contains(html.UnescapeString(tip), want) {
					t.Errorf("%s: %s.%s shows unknown without its reason %q in the cell's details", p.name, pc.entry, pc.attr, want)
				}
			}
		}
	})

	t.Run("coverage-unknowns AC3 — measured cells cite the round report; the page says what Arabic / RTL values mean and where cells come from", func(t *testing.T) {
		for _, k := range sortedKeys(now) {
			c := decodeCell(t, now[k])
			m := reRoundReport.FindStringSubmatch(c.Source)
			entry, attr, _ := strings.Cut(k, ".")
			if m == nil {
				if strings.Contains(c.Source, "/docs/benchmark/rounds/") {
					t.Errorf("%s cites a round file %q, not a REPORT.md#arabic-text-matching section", k, c.Source)
				}
				if revision && attr == "arabic_rtl" && measuredArabicRound[entry] != "" {
					t.Errorf("%s: a measured tool's Arabic / RTL cell must cite round %s (REPORT.md#arabic-text-matching), cites %q", k, measuredArabicRound[entry], c.Source)
				}
				continue
			}
			id := m[1]
			r, ok := rs[id]
			if !ok {
				t.Errorf("%s cites round %s, which is not in docs/benchmark/rounds", k, id)
				continue
			}
			if r.Status != "measured" {
				t.Errorf("%s cites round %s, which is %q, not measured", k, id, r.Status)
			}
			inRound := false
			for _, tl := range r.Tools {
				inRound = inRound || tl.ID == entry
			}
			if !inRound {
				t.Errorf("%s cites round %s, which did not measure %s", k, id, entry)
			}
			if want := measuredArabicRound[entry]; revision && want != "" && want != id {
				t.Errorf("%s cites round %s; the plan says %s", k, id, want)
			}
			if !githubSlugs(readFile(t, root, "docs/benchmark/rounds/"+id+"/REPORT.md"))["arabic-text-matching"] {
				t.Errorf("round %s: REPORT.md has no heading \"Arabic text matching\" (anchor #arabic-text-matching)", id)
			}
			// The value follows the measurement: yes only when the tool matched every case with plain text.
			report := parseTables(readFile(t, root, "docs/benchmark/rounds/"+id+"/data/report/06-arabic.md"))
			total, ok := cell(report, "Score per mode", "mode", entry, "total")
			if !ok {
				t.Errorf("round %s: 06-arabic.md has no total for %s", id, entry)
				continue
			}
			full := false
			if a, b, ok := strings.Cut(total, "/"); ok && a == b {
				full = true
			}
			if full != (c.Value == "yes") {
				t.Errorf("%s = %q, but %s matched %s of the Arabic cases with plain text in round %s", k, c.Value, entry, total, id)
			}
		}
		for _, p := range ps {
			covEl := element(p.src, "coverage")
			legends := elements(covEl, `<p\b[^>]*class="cov-legend"`)
			if len(legends) != 1 {
				t.Errorf("%s: %d p.cov-legend in #coverage, want 1 (what the Arabic / RTL values mean)", p.name, len(legends))
				continue
			}
			if strings.Index(covEl, legends[0]) < strings.Index(covEl, "</table>") {
				t.Errorf("%s: the legend comes before the coverage table", p.name)
			}
			lt := text(legends[0])
			col := text(copyOf[p.lang]["cov.attr.arabic_rtl"])
			if !strings.Contains(lt, col) {
				t.Errorf("%s: the legend does not name the column %q: %q", p.name, col, lt)
			}
			// Every value used in the Arabic / RTL column (other than unknown) is explained by the legend.
			used := map[string]bool{}
			for _, k := range sortedKeys(now) {
				if strings.HasSuffix(k, ".arabic_rtl") && !strings.HasPrefix(k, "fahis.") {
					used[decodeCell(t, now[k]).Value] = true
				}
			}
			for _, v := range []string{"yes", "partial", "no"} {
				if used[v] && !strings.Contains(lt, copyOf[p.lang]["cov.value."+v]) {
					t.Errorf("%s: the Arabic / RTL column uses %q, the legend does not say what it means: %q", p.name, v, lt)
				}
			}
		}
		intro := strings.ToLower(copyOf["en"]["cov.intro"])
		for _, w := range []string{"round report", "unknown"} {
			if !strings.Contains(intro, w) {
				t.Errorf("English cov.intro does not say %q (cells may come from our measured rounds; what unknown means): %q", w, copyOf["en"]["cov.intro"])
			}
		}
		if !strings.Contains(copyOf["ar"]["cov.intro"], "تقارير") {
			t.Errorf("Arabic cov.intro does not mention our round reports: %q", copyOf["ar"]["cov.intro"])
		}
	})

	t.Run("coverage-unknowns AC4 — a cell shows only its value; notes and levels sit behind a named info button and popover", func(t *testing.T) {
		for _, p := range ps {
			label := map[string]string{"en": copyOf["en"]["cov.details"], "ar": copyOf["ar"]["cov.details"]}[p.lang]
			if label == "" {
				t.Errorf("copy.%s.json has no cov.details (the info button's name)", p.lang)
				label = "?"
			}
			sep := map[string]string{"en": ", ", "ar": "، "}[p.lang]
			ids := map[string]bool{}
			buttons := 0
			for _, pc := range coveragePageCells(t, p, attrIDs) {
				k := pc.entry + "." + pc.attr
				c := decodeCell(t, now[k])
				note := c.TextEN
				if p.lang == "ar" && c.TextAR != "" {
					note = c.TextAR
				}
				hasDetails := note != "" || c.Level != ""
				btns := elements(pc.html, `<button\b[^>]*class="info-btn"`)
				tip, rest := tipOf(pc.html)
				if !hasDetails {
					if len(btns) != 0 || tip != "" {
						t.Errorf("%s: %s has an info button but no note or level", p.name, k)
					}
				} else {
					if len(btns) != 1 || tip == "" {
						t.Errorf("%s: %s has a note or level but %d info buttons and popover %t", p.name, k, len(btns), tip != "")
						continue
					}
					buttons++
					b := openTagAttrs(btns[0])
					ta := openTagAttrs(tip)
					if b["type"] != "button" {
						t.Errorf("%s: %s info button is type=%q, want button", p.name, k, b["type"])
					}
					if ta["id"] == "" || b["popovertarget"] != ta["id"] || b["aria-describedby"] != ta["id"] {
						t.Errorf("%s: %s button popovertarget=%q aria-describedby=%q, popover id=%q: must all be the same", p.name, k, b["popovertarget"], b["aria-describedby"], ta["id"])
					}
					if ids[ta["id"]] {
						t.Errorf("%s: popover id %q used twice", p.name, ta["id"])
					}
					ids[ta["id"]] = true
					if pv, ok := ta["popover"]; !ok && !regexp.MustCompile(`\spopover(\s|>|$)`).MatchString(reOpenTag.FindString(tip)) {
						t.Errorf("%s: %s details are not a popover: %s", p.name, k, reOpenTag.FindString(tip))
					} else if ok && pv != "" && pv != "auto" {
						t.Errorf("%s: %s popover=%q; only auto closes on Escape and a tap elsewhere without JavaScript", p.name, k, pv)
					}
					if want := label + ": " + pc.tool + sep + pc.col; b["aria-label"] != want {
						t.Errorf("%s: %s info button is named %q, want %q", p.name, k, b["aria-label"], want)
					}
					if _, hidden := ta["hidden"]; hidden || strings.Contains(tip, "<details") {
						t.Errorf("%s: %s details are hidden or behind <details> in the static page", p.name, k)
					}
					tt := text(tip)
					if note != "" && !strings.Contains(tt, text(note)) {
						t.Errorf("%s: %s popover does not hold the note %q: %q", p.name, k, note, tt)
					}
					if c.Level != "" && len(elements(tip, `<span\b[^>]*class="level"`)) != 1 {
						t.Errorf("%s: %s popover does not hold the support level", p.name, k)
					}
				}
				// What remains in the cell (outside the popover) is the value, the button and the source link only.
				for _, cls := range []string{"note", "level"} {
					if len(elements(rest, `<span\b[^>]*class="`+cls+`"`)) != 0 {
						t.Errorf("%s: %s shows a %s inline, outside the popover", p.name, k, cls)
					}
				}
				for _, a := range elements(rest, `<a\b[^>]*class="source"`) {
					rest = strings.Replace(rest, a, " ", 1)
				}
				want := c.Value
				switch {
				case contains([]string{"yes", "no", "partial", "unknown"}, c.Value):
					want = copyOf[p.lang]["cov.value."+c.Value]
				case p.lang == "ar" && c.ValueAR != "":
					want = c.ValueAR
				}
				if got := text(rest); got != text(want) {
					t.Errorf("%s: %s shows %q outside its details, want only the value %q", p.name, k, got, want)
				}
			}
			if buttons == 0 {
				t.Errorf("%s: no info buttons in the coverage table", p.name)
			}
			// Outside the coverage table no note or level is left inline either.
			for _, cls := range []string{"note", "level"} {
				all := len(elements(element(p.src, "coverage"), `<span\b[^>]*class="`+cls+`"`))
				inTips := 0
				for _, tip := range elements(element(p.src, "coverage"), `<span\b[^>]*class="tip"`) {
					inTips += len(elements(tip, `<span\b[^>]*class="`+cls+`"`))
				}
				if all != inTips {
					t.Errorf("%s: %d .%s spans in #coverage, %d inside a popover", p.name, all, cls, inTips)
				}
			}
		}
		// Browsers without the popover API show the details inline: the CSS has a fallback for them.
		css := readFile(t, root, "docs/site/site.css")
		if !regexp.MustCompile(`@supports\s+not\s+selector\(\s*:popover-open\s*\)\s*\{[^@]*\.tip\s*\{[^}]*display:\s*block`).MatchString(css) {
			t.Error("site.css: no @supports not selector(:popover-open) fallback that shows .tip inline in browsers without popover")
		}
	})

	t.Run("coverage-unknowns AC5 — every sourced cell keeps a visible source link outside its details", func(t *testing.T) {
		for _, p := range ps {
			srcLabel := copyOf[p.lang]["cov.source"]
			for _, pc := range coveragePageCells(t, p, attrIDs) {
				k := pc.entry + "." + pc.attr
				c := decodeCell(t, now[k])
				tip, rest := tipOf(pc.html)
				if strings.Contains(tip, `class="source"`) {
					t.Errorf("%s: %s source link is inside the popover", p.name, k)
				}
				links := elements(rest, `<a\b[^>]*class="source"`)
				if c.Source == "" {
					if len(links) != 0 {
						t.Errorf("%s: %s has a source link but no source in coverage.json", p.name, k)
					}
					continue
				}
				if len(links) != 1 {
					t.Errorf("%s: %s has source %s but %d visible source links", p.name, k, c.Source, len(links))
					continue
				}
				a := openTagAttrs(links[0])
				if a["href"] != c.Source {
					t.Errorf("%s: %s links %q, coverage.json says %q", p.name, k, a["href"], c.Source)
				}
				if text(links[0]) != srcLabel {
					t.Errorf("%s: %s source link reads %q, want %q", p.name, k, text(links[0]), srcLabel)
				}
				if _, hidden := a["hidden"]; hidden || a["tabindex"] == "-1" {
					t.Errorf("%s: %s source link is hidden or out of the tab order", p.name, k)
				}
			}
		}
	})

	t.Run("coverage-unknowns AC6 — where Fahis is ahead: after not-ahead, linked, measured points only", func(t *testing.T) {
		measured := map[string]bool{}
		for _, r := range rs {
			if r.Status == "measured" {
				for _, tl := range r.Tools {
					measured[tl.ID] = true
				}
			}
		}
		cov := loadCoverage(t, root)
		for _, p := range ps {
			lim, str, cv := strings.Index(p.src, `<section id="limits"`), strings.Index(p.src, `<section id="strengths"`), strings.Index(p.src, `<section id="coverage">`)
			if str < 0 {
				t.Errorf("%s: no section#strengths", p.name)
				continue
			}
			if !(lim >= 0 && lim < str && str < cv) {
				t.Errorf("%s: want #limits < #strengths < #coverage, offsets %d %d %d", p.name, lim, str, cv)
			}
			nav := ""
			if n := elements(p.src, `<nav\b`); len(n) > 0 {
				nav = n[0]
			}
			if li, si := strings.Index(nav, `href="#limits"`), strings.Index(nav, `href="#strengths"`); si < 0 || li < 0 || si < li {
				t.Errorf("%s: the nav has no link to #strengths after the one to #limits", p.name)
			}
			sec := element(p.src, "strengths")
			if strings.Count(sec, "<h2") != 1 || strings.Count(element(p.src, "limits"), "<h2") != 1 {
				t.Errorf("%s: #strengths and #limits must each have one h2 (same heading level, neither more prominent)", p.name)
			}
			if strings.Contains(sec, "<details") || regexp.MustCompile(`\shidden[\s>=]`).MatchString(sec) {
				t.Errorf("%s: #strengths hides content", p.name)
			}
			items := elements(sec, `<li\b`)
			if len(items) < 4 {
				t.Errorf("%s: #strengths has %d items, want ≥ 4", p.name, len(items))
			}
			for i, it := range items {
				ms := metrics(it)
				if len(ms) == 0 {
					t.Errorf("%s: #strengths item %d shows no measured number: %q", p.name, i+1, text(it))
				}
				m := regexp.MustCompile(`<a\b[^>]*href="#(m-[a-z]+)"`).FindStringSubmatch(it)
				if m == nil {
					t.Errorf("%s: #strengths item %d links no method section", p.name, i+1)
				} else if element(p.src, m[1]) == "" {
					t.Errorf("%s: #strengths item %d links #%s, which does not exist", p.name, i+1, m[1])
				}
				// The claim holds in the data: Fahis is ahead of every tool it is compared with, never behind.
				if why := aheadInData(ms); why != "" {
					t.Errorf("%s: #strengths item %d: %s (%q)", p.name, i+1, why, text(it))
				}
			}
			// #limits: every point with numbers shows a column where another tool is ahead of Fahis.
			for i, it := range elements(element(p.src, "limits"), `<li\b`) {
				ms := metrics(it)
				if len(ms) == 0 {
					continue
				}
				if why := behindInData(ms); why != "" {
					t.Errorf("%s: #limits item %d: %s (%q)", p.name, i+1, why, text(it))
				}
			}
			// Only measured tools are named.
			st := text(sec)
			for _, e := range cov.Entries {
				if e.ID == "smarttv" || measured[e.ID] {
					continue
				}
				first := strings.Fields(e.Name)[0]
				if regexp.MustCompile(`\b` + regexp.QuoteMeta(first) + `\b`).MatchString(st) {
					t.Errorf("%s: #strengths names unmeasured %s", p.name, first)
				}
			}
			// Its numbers belong to the headline round (the one the not-ahead section quotes).
			head := map[string]bool{}
			for _, m := range metrics(withoutOtherRounds(p.src)) {
				head[m.id+"="+m.value] = true
			}
			for _, m := range metrics(sec) {
				if !head[m.id+"="+m.value] {
					t.Errorf("%s: #strengths shows %s=%s, not a headline-round number", p.name, m.id, m.value)
				}
			}
		}
		if !revision {
			return
		}
		// #limits and #strengths share one box (the verdict pair, fahis-site-readable): only the accent colour differs.
		css := readFile(t, root, "docs/site/site.css")
		decl := cssRules(css)
		for _, r := range []struct{ sel, body string }{
			{".verdict", "display:grid;gap:1rem;grid-template-columns:1fr;margin-block-start:1rem"},
			{"#limits", "background:var(--surface);border:1px solid var(--line);border-block-start:4px solid var(--part);border-radius:.75rem;padding:1.25rem 1.1rem;min-inline-size:0"},
			{"#strengths", "border-block-start-color:var(--yes)"},
			{".points", "list-style:none;margin:0;padding:0"},
		} {
			if got, ok := decl[r.sel]; !ok || got != cssBody(r.body) {
				t.Errorf("site.css %s {%s}, was {%s}", r.sel, got, r.body)
			}
		}
	})

	t.Run("coverage-unknowns AC7 — English and Arabic pages show the same cells, details, sources and strengths numbers", func(t *testing.T) {
		type sig struct{ value, tip, source string }
		get := func(p page) map[string]sig {
			out := map[string]sig{}
			for _, pc := range coveragePageCells(t, p, attrIDs) {
				tip, rest := tipOf(pc.html)
				src := ""
				if a := elements(rest, `<a\b[^>]*class="source"`); len(a) > 0 {
					src = openTagAttrs(a[0])["href"]
				}
				out[pc.entry+"."+pc.attr] = sig{openTagAttrs(pc.html)["data-value"], strconv.FormatBool(tip != ""), src}
			}
			return out
		}
		a, b := get(ps[0]), get(ps[1])
		if len(a) != len(b) || len(a) == 0 {
			t.Errorf("coverage cells: %d in English, %d in Arabic", len(a), len(b))
		}
		for _, k := range sortedKeys(a) {
			if a[k] != b[k] {
				t.Errorf("%s: English %+v, Arabic %+v", k, a[k], b[k])
			}
		}
		if x, y := metricSet(element(ps[0].src, "strengths")), metricSet(element(ps[1].src, "strengths")); !equalMultiset(x, y) {
			t.Errorf("#strengths numbers differ: only en %v; only ar %v", minus(x, y), minus(y, x))
		}
		if x, y := len(elements(element(ps[0].src, "strengths"), `<li\b`)), len(elements(element(ps[1].src, "strengths"), `<li\b`)); x != y {
			t.Errorf("#strengths: %d items in English, %d in Arabic", x, y)
		}
	})
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func fromPrimarySource(entry, src string) bool {
	u, err := url.Parse(src)
	if err != nil || u.Scheme != "https" {
		return false
	}
	hp := u.Host + u.Path
	for _, pre := range primarySources[entry] {
		if strings.HasPrefix(hp, pre) || strings.HasPrefix(hp, "www."+pre) {
			return true
		}
	}
	return false
}

// cssBody normalises a declaration block: whitespace collapsed, no trailing semicolon.
func cssBody(s string) string {
	return strings.TrimSuffix(strings.Join(strings.Fields(s), " "), ";")
}

// cssRules maps every selector of site.css (each part of a selector list, outside @media blocks) to its declarations
// (normalised by cssBody).
func cssRules(css string) map[string]string {
	out := map[string]string{}
	css = regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css, "")
	// Drop @media / @supports blocks: the rules compared here live at the top level.
	for {
		loc := regexp.MustCompile(`@(media|supports)[^{]*\{`).FindStringIndex(css)
		if loc == nil {
			break
		}
		depth, end := 0, len(css)
		for i := loc[1] - 1; i < len(css); i++ {
			if css[i] == '{' {
				depth++
			} else if css[i] == '}' {
				depth--
				if depth == 0 {
					end = i + 1
					break
				}
			}
		}
		css = css[:loc[0]] + css[end:]
	}
	for _, m := range regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`).FindAllStringSubmatch(css, -1) {
		body := cssBody(m[2])
		for _, s := range strings.Split(m[1], ",") {
			out[strings.Join(strings.Fields(s), " ")] = body
		}
	}
	return out
}

// higherIsBetter tells, per metric column, which way is ahead.
var higherIsBetter = map[string]bool{
	"pass": true, "total": true, "ok-pass": true, "caught": true, "correct accepts": true, "correct rejects": true,
	"false-alarm": false, "rss_mb_med": false, "host_cpu_s_med": false, "dev_cpu_s_med": false, "total_med": false,
	"fail": false, "missed": false, "wall": false,
	// The AI-authoring round's dimensions (ai.<tool>.<col>, PLAN B1): fewer is better except passes.
	"tokens_total": false, "tokens_uncached": false, "wall_min": false, "attempts": false, "failed_attempts": false,
	"fix_iterations": false, "workarounds": false, "code_lines": false, "lines": false,
	"first_pass": true, "en_pass": true, "ar_pass": true,
}

// fahisArm tells whether a tool id is Fahis: the AI-authoring round's fifth arm fahis-src is Fahis with the app's
// source (SPEC Amendment 1), never a rival.
func fahisArm(tool string) bool { return tool == "fahis" || tool == "fahis-src" }

// fahisValue is Fahis's value in one column: the black-box arm's, or fahis-src's when only that arm is shown.
func fahisValue(tools map[string]float64) (float64, bool) {
	if f, ok := tools["fahis"]; ok {
		return f, true
	}
	f, ok := tools["fahis-src"]
	return f, ok
}

// key names one metric column of one group; columns collects the measured value of each tool in every column.
type key struct{ group, col string }

func columns(ms []metric) map[key]map[string]float64 {
	re := regexp.MustCompile(`^(.+)\.([a-z0-9-]+)\.([a-z_/-]+)$`)
	vals := map[key]map[string]float64{}
	for _, m := range ms {
		s := re.FindStringSubmatch(m.id)
		if s == nil {
			continue
		}
		v, ok := ratio(m.value)
		if !ok {
			continue
		}
		k := key{s[1], s[3]}
		if vals[k] == nil {
			vals[k] = map[string]float64{}
		}
		vals[k][s[2]] = v
	}
	return vals
}

// aheadInData checks the numbers of one "ahead" point: for each metric column it shows for Fahis and another tool,
// Fahis must not be behind, and in at least one it must be strictly ahead. It returns "" when the point holds.
func aheadInData(ms []metric) string {
	vals := columns(ms)
	ahead := false
	var keys []key
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].group+keys[i].col < keys[j].group+keys[j].col })
	for _, k := range keys {
		hb, known := higherIsBetter[k.col]
		f, hasF := fahisValue(vals[k])
		if !known || !hasF {
			continue
		}
		for tool, v := range vals[k] {
			if fahisArm(tool) {
				continue
			}
			better, worse := f > v, f < v
			if !hb {
				better, worse = f < v, f > v
			}
			if worse {
				return "Fahis is behind " + tool + " on " + k.group + "." + k.col + " in the data"
			}
			if better {
				ahead = true
			}
		}
	}
	if !ahead {
		return "no number in it shows Fahis ahead of another measured tool"
	}
	return ""
}

// behindInData says why a #limits claim does not hold in the data: it must show at least one column in which
// another measured tool is strictly ahead of Fahis (a third tool may sit behind Fahis there). "" when it holds.
func behindInData(ms []metric) string {
	vals := columns(ms)
	for k, tools := range vals {
		hb, known := higherIsBetter[k.col]
		f, hasF := fahisValue(tools)
		if !known || !hasF {
			continue
		}
		for tool, v := range tools {
			if fahisArm(tool) {
				continue
			}
			if (hb && v > f) || (!hb && v < f) {
				return ""
			}
		}
	}
	return "no number in it shows another measured tool ahead of Fahis"
}

func ratio(v string) (float64, bool) {
	if a, b, ok := strings.Cut(v, "/"); ok {
		x, err1 := strconv.ParseFloat(a, 64)
		y, err2 := strconv.ParseFloat(b, 64)
		if err1 != nil || err2 != nil || y == 0 {
			return 0, false
		}
		return x / y, true
	}
	x, err := strconv.ParseFloat(v, 64)
	return x, err == nil
}
