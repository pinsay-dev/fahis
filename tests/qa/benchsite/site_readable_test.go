package benchsite_test

// qa's acceptance tests for SPEC 2026-12-08-fahis-site-readable, Part A (SPEC "Phase 1", AC1–AC18): the coverage
// table lists only the measured tools, the "not ahead" / "ahead" boxes become icon + title + figure + one sentence,
// icons, a "How Fahis works" section and inspectable charts. Like the rest of this package they read the committed
// pages, copy and data as files (no browser, no network, no device), so they run on every `go test ./...` and
// `scripts/check.sh`. What only a browser decides (JavaScript on/off, hover, focus, keys, timing, widths, colour
// schemes, right-to-left layout, contrast) is in ./browser/site-readable.spec.mjs. Titles: `site-readable AC<n> — …`.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode"
)

// srMeasuredTools are the four tools SPEC AC1 names for the coverage table.
var srMeasuredTools = []string{"fahis", "espresso", "maestro", "appium"}

// srNeeds are the filter chips of SPEC AC3.
var srNeeds = []string{"no_source", "smart_tv", "ai_mcp", "arabic_rtl", "ios"}

// srStatusIcons are the coverage values that get a status icon (SPEC AC8).
var srStatusIcons = map[string]bool{"yes": true, "no": true, "partial": true, "unknown": true}

// srFigureWords are the only words a figure may hold besides <data> numbers (SPEC AC4: figures come from data).
var srFigureWords = map[string]map[string]bool{
	"en": {"vs": true, "of": true, "s": true, "min": true, "MB": true},
	"ar": {"مقابل": true, "من": true, "ثانية": true, "دقيقة": true, "ميغابايت": true},
}

// srSeries is what each multi-metric panel must offer (SPEC AC14), in order; arabic adds one "form-<f>" per form.
var srSeries = map[string][]string{
	"time":      {"total_med", "tool_med"},
	"resources": {"dev_cpu_s_med", "rss_mb_med", "host_cpu_s_med"},
	"breaks":    {"caught", "false-alarm", "false-pass"},
}

// srBetter is which value is better per series (the readout's comparison direction).
var srBetter = map[string]string{
	"total_med": "lower", "tool_med": "lower", "dev_cpu_s_med": "lower", "rss_mb_med": "lower", "host_cpu_s_med": "lower",
	"caught": "higher", "false-alarm": "lower", "false-pass": "lower", "total": "higher",
}

// srNotComparable: series whose Espresso bar is host-only (adb), shown but marked not comparable (SPEC AC14).
var srNotComparable = map[string]bool{"rss_mb_med": true, "host_cpu_s_med": true}

var (
	reSrIcon      = regexp.MustCompile(`<svg\b[^>]*class="icon[^"]*"[^>]*>`)
	reSrUse       = regexp.MustCompile(`<use\b[^>]*href="([^"]*)"`)
	reSrDataEl    = regexp.MustCompile(`<data\b[^>]*>[^<]*</data>`)
	reSrSentence  = regexp.MustCompile(`[.!?؟](\s|$)`)
	reSrDigit     = regexp.MustCompile(`[0-9\x{0660}-\x{0669}\x{06F0}-\x{06F9}]`)
	reSrOpenTag   = regexp.MustCompile(`<[a-zA-Z][a-zA-Z0-9-]*\s[^>]*>`)
	reSrHarakat   = regexp.MustCompile(`[\x{064B}-\x{065F}\x{0670}]`)
	reSrMdLink    = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	reSrPlacehold = regexp.MustCompile(`\{\{[^}]*\}\}`)
	reSrScriptTok = regexp.MustCompile(`\{(x|tool)\}`)
	reSrComment   = regexp.MustCompile(`(?s)<!--.*?-->`)
	// reSrXmlns is an XML namespace declaration: a name, not a fetched resource.
	reSrXmlns  = regexp.MustCompile(`\sxmlns(:[a-z]+)?="http://www\.w3\.org/[^"]*"`)
	reSrSymbol = regexp.MustCompile(`<symbol\b[^>]*\bid="([^"]+)"`)
)

func srCopy(t *testing.T, root, lang string) map[string]string {
	t.Helper()
	m := map[string]string{}
	if err := json.Unmarshal([]byte(readFile(t, root, "docs/benchmark/copy."+lang+".json")), &m); err != nil {
		t.Fatalf("copy.%s.json: %v", lang, err)
	}
	return m
}

// srHasClass reports whether an element's open tag has the class.
func srHasClass(el, class string) bool {
	for _, c := range strings.Fields(openTagAttrs(el)["class"]) {
		if c == class {
			return true
		}
	}
	return false
}

// srByClass returns the elements with the tag and class inside a fragment.
func srByClass(fragment, tag, class string) []string {
	var out []string
	for _, el := range elements(fragment, `<`+tag+`\b[^>]*class="[^"]*\b`+regexp.QuoteMeta(class)+`\b[^"]*"`) {
		if srHasClass(el, class) {
			out = append(out, el)
		}
	}
	return out
}

// srPlain is a copy value as page text: markdown links and bold markers removed, placeholders cut off.
func srPlain(v string) string {
	v = reSrMdLink.ReplaceAllString(v, "$1")
	v = strings.ReplaceAll(v, "**", "")
	if i := strings.Index(v, "{{"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(reSpace.ReplaceAllString(v, " "))
}

// srPrefix is the first n runes of s.
func srPrefix(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return strings.TrimSpace(string(r))
}

func srWords(s string) int { return len(strings.Fields(s)) }

// srIconOK checks that a fragment holds a decorative sprite icon: aria-hidden, a <use> into the page's sprite.
func srIconOK(t *testing.T, p page, where, fragment string) bool {
	t.Helper()
	ic := reSrIcon.FindString(fragment)
	if ic == "" {
		t.Errorf("%s: %s has no <svg class=\"icon\">", p.name, where)
		return false
	}
	if attrs(ic)["aria-hidden"] != "true" {
		t.Errorf("%s: %s icon is not aria-hidden=\"true\": %s", p.name, where, ic)
	}
	if reSrUse.FindStringSubmatch(fragment) == nil {
		t.Errorf("%s: %s icon has no <use href>", p.name, where)
	}
	return true
}

func TestQASiteReadable(t *testing.T) {
	root := repoRoot(t)
	ps := pages(t, root)
	cov := loadCoverage(t, root)
	copies := map[string]map[string]string{"en": srCopy(t, root, "en"), "ar": srCopy(t, root, "ar")}
	rs := rounds(t, root)

	measured := []string{}
	unmeasured := map[string]string{}
	for _, e := range cov.Entries {
		if e.Measured {
			measured = append(measured, e.ID)
		} else {
			unmeasured[e.ID] = e.Name
		}
	}

	t.Run("site-readable AC1 — the coverage table lists only the four measured tools", func(t *testing.T) {
		got := append([]string(nil), measured...)
		sort.Strings(got)
		want := append([]string(nil), srMeasuredTools...)
		sort.Strings(want)
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("coverage.json measured entries = %v, SPEC AC1 names %v", measured, srMeasuredTools)
		}
		for _, p := range ps {
			sec := element(p.src, "coverage")
			if sec == "" {
				t.Fatalf("%s: no #coverage", p.name)
			}
			var ids []string
			for _, tr := range elements(sec, `<tr\b[^>]*data-entry=`) {
				ids = append(ids, openTagAttrs(tr)["data-entry"])
			}
			if strings.Join(ids, " ") != strings.Join(measured, " ") {
				t.Errorf("%s: coverage rows %v, want the measured entries in coverage.json order %v", p.name, ids, measured)
			}
			for _, tb := range elements(sec, `<table\b`) {
				for id, name := range unmeasured {
					if strings.Contains(tb, `data-entry="`+id+`"`) || strings.Contains(text(tb), name) {
						t.Errorf("%s: the coverage table still shows unmeasured %s (%s)", p.name, id, name)
					}
				}
			}
		}
	})

	t.Run("site-readable AC2 — nothing in #coverage says not measured; the method sentences outside it stay", func(t *testing.T) {
		for _, p := range ps {
			sec := element(p.src, "coverage")
			all := strings.ToLower(text(sec)) // includes every popover note and level: they are static HTML
			if strings.Contains(all, "not measured") {
				t.Errorf("%s: #coverage says \"not measured\"", p.name)
			}
			if strings.Contains(reSrHarakat.ReplaceAllString(all, ""), "لم يقس") {
				t.Errorf("%s: #coverage says \"لم يُقَس\"", p.name)
			}
			if regexp.MustCompile(`class="[^"]*\bbadge\b`).MatchString(sec) {
				t.Errorf("%s: #coverage still renders a badge", p.name)
			}
			cp := copies[p.lang]
			cond, meth := text(element(p.src, "conditions")), text(element(p.src, "m-time"))
			if want := srPrefix(srPlain(cp["cond.fixture"]), 40); want == "" || !strings.Contains(cond, want) {
				t.Errorf("%s: #conditions lost the setup sentence (cond.fixture %q)", p.name, want)
			}
			if want := srPrefix(srPlain(cp["method.time.body"]), 40); want == "" || !strings.Contains(meth, want) {
				t.Errorf("%s: #m-time lost its method text (method.time.body %q)", p.name, want)
			}
		}
	})

	t.Run("site-readable AC3 — filter chips and row needs match the data; sources and details kept", func(t *testing.T) {
		attrIdx := map[string]int{}
		for i, a := range cov.Attributes {
			attrIdx[a.ID] = i
		}
		for _, p := range ps {
			sec := element(p.src, "coverage")
			var chips []string
			for _, b := range elements(sec, `<button\b[^>]*data-need=`) {
				chips = append(chips, openTagAttrs(b)["data-need"])
			}
			if strings.Join(chips, " ") != strings.Join(srNeeds, " ") {
				t.Errorf("%s: need chips %v, want %v", p.name, chips, srNeeds)
			}
			cnt := element(sec, "coverage-count")
			if cnt == "" || openTagAttrs(cnt)["aria-live"] == "" {
				t.Errorf("%s: no live #coverage-count", p.name)
			}
			for _, e := range cov.Entries {
				if !e.Measured {
					continue
				}
				rows := elements(sec, `<tr\b[^>]*data-entry="`+e.ID+`"`)
				if len(rows) != 1 {
					continue // AC1 reports it
				}
				tr := rows[0]
				var want []string
				for _, n := range srNeeds {
					switch n {
					case "no_source":
						if e.Cells["needs_source"].Value == "no" {
							want = append(want, n)
						}
					default:
						if v := e.Cells[n].Value; v == "yes" || v == "partial" {
							want = append(want, n)
						}
					}
				}
				if got := openTagAttrs(tr)["data-needs"]; got != strings.Join(want, " ") {
					t.Errorf("%s: %s data-needs=%q, the cells say %q", p.name, e.ID, got, strings.Join(want, " "))
				}
				tds := elements(tr, `<td\b`)
				if len(tds) != len(cov.Attributes) {
					t.Errorf("%s: %s has %d cells, want %d", p.name, e.ID, len(tds), len(cov.Attributes))
					continue
				}
				for a, c := range e.Cells {
					td := tds[attrIdx[a]]
					if e.ID != "fahis" && c.Source != "" && !strings.Contains(td, `href="`+c.Source+`"`) {
						t.Errorf("%s: %s/%s lost its source link %s", p.name, e.ID, a, c.Source)
					}
					note := c.TextEN
					if p.lang == "ar" && c.TextAR != "" {
						note = c.TextAR
					}
					if (note != "" || c.Level != "") && !strings.Contains(td, `class="info-btn"`) {
						t.Errorf("%s: %s/%s has a note or level but no info button", p.name, e.ID, a)
					}
				}
			}
		}
	})

	t.Run("site-readable AC4 — every not-ahead and ahead item: icon, short title, data figure, one sentence, link", func(t *testing.T) {
		for _, p := range ps {
			for _, id := range []string{"limits", "strengths"} {
				sec := element(p.src, id)
				if sec == "" {
					t.Errorf("%s: no #%s", p.name, id)
					continue
				}
				items := elements(sec, `<li\b`)
				points := srByClass(sec, "li", "point")
				if len(points) < 3 || len(points) != len(items) {
					t.Errorf("%s: #%s has %d li.point among %d items, want every item a point (≥ 3)", p.name, id, len(points), len(items))
				}
				noFigure := 0
				for i, li := range points {
					where := "#" + id + " item " + itoa(i+1)
					srIconOK(t, p, where, li)
					h3 := elements(li, `<h3\b`)
					if len(h3) != 1 || text(h3[0]) == "" {
						t.Errorf("%s: %s has %d h3 titles, want 1", p.name, where, len(h3))
					} else if max := map[string]int{"en": 6, "ar": 7}[p.lang]; srWords(text(h3[0])) > max {
						t.Errorf("%s: %s title %q has %d words, want ≤ %d", p.name, where, text(h3[0]), srWords(text(h3[0])), max)
					}
					figs := srByClass(li, "p", "figure")
					links := elements(li, `<a\b`)
					linked := false
					for _, a := range links {
						h := openTagAttrs(a)["href"]
						if strings.HasPrefix(h, "#m-") && element(p.src, h[1:]) != "" {
							linked = true
						}
						if strings.Contains(h, "support-matrix.md") {
							linked = true
						}
					}
					if !linked {
						t.Errorf("%s: %s links to no #m- method section and no support-matrix.md", p.name, where)
					}
					switch len(figs) {
					case 0:
						noFigure++
						if id != "limits" || !strings.Contains(li, "support-matrix.md") {
							t.Errorf("%s: %s has no figure (only the device-qualification limit, linking support-matrix.md, may)", p.name, where)
						}
						if strings.Contains(li, "<data") {
							t.Errorf("%s: %s (no figure) shows a number", p.name, where)
						}
					case 1:
						f := figs[0]
						if len(metrics(f)) == 0 {
							t.Errorf("%s: %s figure has no <data data-metric>", p.name, where)
						}
						for _, w := range strings.Fields(text(reSrDataEl.ReplaceAllString(f, " "))) {
							if !srFigureWords[p.lang][w] {
								t.Errorf("%s: %s figure has %q besides its data numbers", p.name, where, w)
							}
						}
					default:
						t.Errorf("%s: %s has %d figures, want 1", p.name, where, len(figs))
					}
					var expl []string
					for _, pp := range elements(li, `<p\b`) {
						if !srHasClass(pp, "figure") {
							expl = append(expl, text(pp))
						}
					}
					if len(expl) != 1 {
						t.Errorf("%s: %s has %d explanation paragraphs, want 1", p.name, where, len(expl))
					} else if n := len(reSrSentence.FindAllString(expl[0], -1)); n > 1 {
						t.Errorf("%s: %s explanation has %d sentences, want 1: %q", p.name, where, n, expl[0])
					}
				}
				if id == "limits" && noFigure > 1 {
					t.Errorf("%s: #limits has %d items without a figure, want at most the device item", p.name, noFigure)
				}
			}
		}
	})

	t.Run("site-readable AC5 — not-ahead and ahead form one pair, not-ahead first, never collapsed", func(t *testing.T) {
		for _, p := range ps {
			l, s := strings.Index(p.src, ` id="limits"`), strings.Index(p.src, ` id="strengths"`)
			if l < 0 || s < 0 || l > s {
				t.Errorf("%s: #limits (%d) must come before #strengths (%d)", p.name, l, s)
				continue
			}
			for _, id := range []string{"limits", "strengths"} {
				sec := element(p.src, id)
				a := openTagAttrs(sec)
				if _, ok := a["hidden"]; ok || strings.Contains(sec, "<details") || a["aria-expanded"] != "" {
					t.Errorf("%s: #%s is hidden or behind a disclosure", p.name, id)
				}
				h := elements(sec, `<h2\b`)
				if len(h) != 1 || text(h[0]) == "" {
					t.Errorf("%s: #%s has %d headings, want 1", p.name, id, len(h))
					continue
				}
				srIconOK(t, p, "#"+id+" heading", h[0])
			}
			lu := reSrUse.FindStringSubmatch(elements(element(p.src, "limits"), `<h2\b`)[0])
			su := reSrUse.FindStringSubmatch(elements(element(p.src, "strengths"), `<h2\b`)[0])
			if lu != nil && su != nil && lu[1] == su[1] {
				t.Errorf("%s: #limits and #strengths headings use the same icon %s (cue must not be colour alone)", p.name, lu[1])
			}
		}
	})

	t.Run("site-readable AC7 — short hero, figure-first headline cards, conditions and method intact", func(t *testing.T) {
		for _, p := range ps {
			what := element(p.src, "what")
			intro := what // the 1..3 line count covers only the <p> before ul.caps
			if i := strings.Index(what, `class="caps"`); i > 0 {
				intro = what[:i]
			} else if i := strings.Index(what, `class="headlines"`); i > 0 {
				intro = what[:i]
			}
			if n := strings.Count(intro, "<p"); n < 1 || n > 3 {
				t.Errorf("%s: hero has %d summary lines before the capabilities, want 1..3", p.name, n)
			}
			caps := srByClass(what, "li", "cap")
			if len(caps) != 4 {
				t.Errorf("%s: hero has %d capability items, want 4 (source, platforms, AI/MCP, Arabic/RTL)", p.name, len(caps))
			}
			for i, c := range caps {
				if n := len(reSrSentence.FindAllString(text(c), -1)); n > 1 {
					t.Errorf("%s: capability %d has %d sentences, want 1: %q", p.name, i+1, n, text(c))
				}
			}
			capText := strings.ToLower(text(strings.Join(caps, " ")))
			for _, w := range map[string][]string{
				"en": {"source code", "android", "ios", "tv", "mcp", "llm", "arabic", "rtl"},
				"ar": {"android", "ios", "mcp", "llm", "rtl"},
			}[p.lang] {
				if !strings.Contains(capText, w) {
					t.Errorf("%s: hero capabilities do not mention %q", p.name, w)
				}
			}
			// Positioning words (benchsite AC8, amended 2026-12-08): read from the lede plus the caps list.
			if p.lang == "en" {
				head := what
				if i := strings.Index(what, `class="headlines"`); i > 0 {
					head = what[:i]
				}
				low := strings.ToLower(text(head))
				for _, w := range []string{"source code", "android", "ios", "smart tv", "ai agent", "yaml", "mcp", "arabic"} {
					if !strings.Contains(low, w) {
						t.Errorf("%s: lede and capabilities do not mention %q", p.name, w)
					}
				}
			}
			cards := srByClass(what, "li", "headline")
			if len(cards) < 4 {
				t.Errorf("%s: %d headline cards, want ≥ 4", p.name, len(cards))
			}
			for i, c := range cards {
				where := "headline card " + itoa(i+1)
				fi := strings.Index(c, `class="figure"`)
				pi := -1
				for _, loc := range regexp.MustCompile(`<p\b[^>]*>`).FindAllStringIndex(c, -1) {
					if !strings.Contains(c[loc[0]:loc[1]], `class="figure"`) {
						pi = loc[0]
						break
					}
				}
				if fi < 0 {
					t.Errorf("%s: %s has no figure", p.name, where)
					continue
				}
				if pi >= 0 && pi < fi {
					t.Errorf("%s: %s explains before its figure", p.name, where)
				}
				f := srByClass(c, "p", "figure")
				if len(f) == 1 {
					if len(metrics(f[0])) == 0 {
						t.Errorf("%s: %s figure has no data number", p.name, where)
					}
					for _, w := range strings.Fields(text(reSrDataEl.ReplaceAllString(f[0], " "))) {
						if !srFigureWords[p.lang][w] {
							t.Errorf("%s: %s figure has %q besides its data numbers", p.name, where, w)
						}
					}
				}
				if !regexp.MustCompile(`href="#m-[a-z]+"`).MatchString(c) {
					t.Errorf("%s: %s has no method link", p.name, where)
				}
			}
			cp := copies[p.lang]
			for _, sid := range []string{"conditions", "method"} {
				sec := element(p.src, sid)
				if sec == "" {
					t.Errorf("%s: no #%s", p.name, sid)
					continue
				}
				if _, ok := openTagAttrs(sec)["hidden"]; ok || strings.Contains(sec, "<details") {
					t.Errorf("%s: #%s is hidden or collapsed", p.name, sid)
				}
				prefix := map[string]string{"conditions": "cond.", "method": "method."}[sid]
				body := text(sec)
				for _, k := range sortedKeys(cp) {
					if !strings.HasPrefix(k, prefix) || k == "method.raw" || k == "method.report" {
						continue
					}
					if want := srPrefix(srPlain(cp[k]), 30); want != "" && !strings.Contains(body, want) {
						t.Errorf("%s: #%s does not show %s (%q)", p.name, sid, k, want)
					}
				}
			}
		}
	})

	t.Run("site-readable AC8 — self-hosted decorative icons on capabilities, points, coverage values and result tabs", func(t *testing.T) {
		spriteB, err := os.ReadFile(filepath.Join(root, "docs", "site", "icons.svg"))
		if err != nil {
			t.Fatalf("no icon sprite docs/site/icons.svg: %v", err)
		}
		sprite := string(spriteB)
		if strings.Contains(strings.ToLower(reSrXmlns.ReplaceAllString(reSrComment.ReplaceAllString(sprite, ""), "")), "http") ||
			strings.Contains(sprite, "<image") || strings.Contains(sprite, "@import") {
			t.Errorf("icons.svg references something outside itself (only a licence comment may hold a URL)")
		}
		symbols := map[string]bool{}
		for _, m := range reSrSymbol.FindAllStringSubmatch(sprite, -1) {
			symbols[m[1]] = true
		}
		for _, p := range ps {
			base := map[string]string{"en": "../site/icons.svg#", "ar": "../../site/icons.svg#"}[p.lang]
			for _, ic := range elements(p.src, `<svg\b[^>]*class="icon`) {
				a := openTagAttrs(ic)
				if a["aria-hidden"] != "true" || a["focusable"] != "false" {
					t.Errorf("%s: icon not aria-hidden=\"true\" focusable=\"false\": %.120s", p.name, ic)
				}
				u := reSrUse.FindStringSubmatch(ic)
				if u == nil {
					t.Errorf("%s: icon without <use href>: %.120s", p.name, ic)
					continue
				}
				id, ok := strings.CutPrefix(u[1], base)
				if !ok {
					t.Errorf("%s: icon href %q is not the page's own sprite %s…", p.name, u[1], base)
				} else if !symbols[id] {
					t.Errorf("%s: icon %q is not a <symbol> in icons.svg", p.name, id)
				}
				if strings.Contains(a["class"], "icon-dir") != (id == "i-arrow") {
					t.Errorf("%s: icon-dir must mark exactly the directional arrow icons (got %q on %s)", p.name, a["class"], id)
				}
			}
			for i, c := range srByClass(element(p.src, "what"), "li", "cap") {
				if srIconOK(t, p, "capability "+itoa(i+1), c) && text(c) == "" {
					t.Errorf("%s: capability %d has an icon but no text", p.name, i+1)
				}
			}
			for _, id := range []string{"limits", "strengths"} {
				for i, li := range srByClass(element(p.src, id), "li", "point") {
					if srIconOK(t, p, "#"+id+" item "+itoa(i+1), li) && text(li) == "" {
						t.Errorf("%s: #%s item %d has no text", p.name, id, i+1)
					}
				}
			}
			for _, td := range elements(element(p.src, "coverage"), `<td\b[^>]*data-value=`) {
				v := openTagAttrs(td)["data-value"]
				if !srStatusIcons[v] {
					continue
				}
				u := reSrUse.FindStringSubmatch(td)
				if u == nil || !strings.HasSuffix(u[1], "#i-"+v) {
					t.Errorf("%s: coverage cell %q has no i-%s status icon: %.160s", p.name, v, v, td)
				}
				if strings.TrimSpace(text(td)) == "" {
					t.Errorf("%s: coverage cell %q has an icon but no visible value", p.name, v)
				}
			}
			for _, tab := range elements(p.src, `<button\b[^>]*role="tab"`) {
				if srIconOK(t, p, "result tab "+openTagAttrs(tab)["id"], tab) && text(tab) == "" {
					t.Errorf("%s: tab %s has an icon but no label", p.name, openTagAttrs(tab)["id"])
				}
			}
		}
	})

	t.Run("site-readable AC10 — How Fahis works: four real steps between the summary and the verdict", func(t *testing.T) {
		facts := map[string][][]string{
			"en": {
				{"source code", "android", "ios", "smart tv", "emulator", "simulator", "headless chrome"},
				{"fahis mcp", "mcp", "ui tree", "arabic", "rtl"},
				{"fahis save", "fahis validate", ".fahis.yaml"},
				{"fahis run", "llm", "ci", "html", "json", "junit"},
			},
			"ar": {
				{"android", "ios", "chrome"},
				{"fahis mcp", "mcp", "rtl"},
				{"fahis save", "fahis validate", ".fahis.yaml"},
				{"fahis run", "llm", "ci", "html", "json", "junit"},
			},
		}
		for _, p := range ps {
			how := element(p.src, "how")
			if how == "" {
				t.Errorf("%s: no section#how", p.name)
				continue
			}
			w, h, l, r := strings.Index(p.src, ` id="what"`), strings.Index(p.src, ` id="how"`), strings.Index(p.src, ` id="limits"`), strings.Index(p.src, ` id="results"`)
			if !(w < h && h < l && h < r) {
				t.Errorf("%s: #how must sit after #what and before the verdict and #results (offsets what %d how %d limits %d results %d)", p.name, w, h, l, r)
			}
			if len(elements(how, `<h2\b`)) != 1 {
				t.Errorf("%s: #how needs one h2", p.name)
			}
			steps := srByClass(how, "li", "how-step")
			if len(steps) != 4 {
				t.Errorf("%s: #how has %d steps, want 4", p.name, len(steps))
				continue
			}
			for i, s := range steps {
				low := strings.ToLower(text(s))
				for _, f := range facts[p.lang][i] {
					if !strings.Contains(low, f) {
						t.Errorf("%s: step %d does not say %q: %q", p.name, i+1, f, text(s))
					}
				}
				if p.lang == "ar" && !hasArabic(text(s)) {
					t.Errorf("%s: step %d is not in Arabic", p.name, i+1)
				}
				for _, bad := range []string{"physical", "real device", "real phone", "lg webos"} {
					if strings.Contains(low, bad) {
						t.Errorf("%s: step %d claims %q, which the support matrix does not qualify", p.name, i+1, bad)
					}
				}
				if len(elements(s, `<h3\b`)) != 1 || len(elements(s, `<p\b`)) == 0 {
					t.Errorf("%s: step %d needs an h3 title and a text", p.name, i+1)
				}
				srIconOK(t, p, "step "+itoa(i+1), s)
			}
		}
	})

	t.Run("site-readable AC11/AC12 — the steps are static HTML; play and step controls are named buttons", func(t *testing.T) {
		for _, p := range ps {
			how := element(p.src, "how")
			if how == "" {
				t.Errorf("%s: no section#how", p.name)
				continue
			}
			steps := srByClass(how, "li", "how-step")
			for i, s := range steps {
				if _, ok := openTagAttrs(s)["hidden"]; ok || strings.Contains(openTagAttrs(s)["style"], "display:none") {
					t.Errorf("%s: step %d is hidden in the static page", p.name, i+1)
				}
				if reSrDigit.MatchString(text(s)) {
					t.Errorf("%s: step %d text holds a digit (step numbers come from CSS)", p.name, i+1)
				}
			}
			play := elements(how, `<button\b[^>]*class="[^"]*\bhow-play\b`)
			if len(play) != 1 {
				t.Errorf("%s: #how has %d play/pause buttons, want 1", p.name, len(play))
			} else if text(play[0]) == "" && openTagAttrs(play[0])["aria-label"] == "" {
				t.Errorf("%s: play/pause button has no name", p.name)
			} else if _, pr := openTagAttrs(play[0])["aria-pressed"]; pr {
				// Lead's answer to d-01m9b3mcgx7jddv1vj631fkew0: the label swaps, no aria-pressed ("Pause, pressed").
				t.Errorf("%s: play/pause button carries aria-pressed; its label says the state", p.name)
			}
			gos := elements(how, `<button\b[^>]*class="[^"]*\bhow-go\b`)
			if len(gos) != len(steps) {
				t.Errorf("%s: %d step buttons for %d steps", p.name, len(gos), len(steps))
			}
			for i, g := range gos {
				if i >= len(steps) {
					break
				}
				a := openTagAttrs(g)
				name := a["aria-label"]
				if name == "" {
					name = text(g)
				}
				h3 := elements(steps[i], `<h3\b`)
				if a["type"] != "button" || len(h3) == 0 || name != text(h3[0]) {
					t.Errorf("%s: step button %d is named %q, want its step title", p.name, i+1, name)
				}
			}
		}
	})

	t.Run("site-readable AC13–AC16 — charts: named groups of bar buttons, one series per metric, picker, readout, paired rows", func(t *testing.T) {
		for _, p := range ps {
			cp := copies[p.lang]
			if strings.Contains(p.src, `class="chart" aria-hidden`) {
				t.Errorf("%s: a chart is still hidden from assistive technology", p.name)
			}
			// PLAN A2 (amended 2026-12-08): no hidden attribute anywhere in the static HTML, so with JavaScript off every
			// chart and table reads (benchsite AC4); the script hides the inactive charts and the empty readout at load.
			for _, tag := range reSrOpenTag.FindAllString(reSrComment.ReplaceAllString(p.src, ""), -1) {
				if _, hid := openTagAttrs(tag)["hidden"]; hid {
					t.Errorf("%s: the static HTML has a hidden attribute: %.120s", p.name, tag)
				}
			}
			for _, art := range elements(p.src, `<article\b[^>]*class="round"`) {
				aid := strings.TrimPrefix(openTagAttrs(art)["id"], "round-")
				rd, ok := rs[aid]
				if !ok || rd.Status != "measured" {
					continue
				}
				aa := openTagAttrs(art)
				for _, k := range []string{"ratio", "more", "less", "same"} {
					if v := aa["data-vs-"+k]; v == "" || v != cp["chart.cmp."+k] {
						t.Errorf("%s: %s data-vs-%s=%q, want copy chart.cmp.%s %q", p.name, aid, k, v, k, cp["chart.cmp."+k])
					}
				}
				if aa["data-na"] == "" || aa["data-na"] != cp["chart.na"] {
					t.Errorf("%s: %s data-na=%q, want copy chart.na", p.name, aid, aa["data-na"])
				}
				tools := map[string]bool{}
				var toolIDs []string
				for _, tl := range rd.Tools {
					tools[tl.ID] = true
					toolIDs = append(toolIDs, tl.ID)
				}
				picks := srByClass(art, "div", "tool-pick")
				if len(picks) != 1 {
					t.Errorf("%s: %s has %d tool pickers, want 1", p.name, aid, len(picks))
				} else {
					pa := openTagAttrs(picks[0])
					if pa["role"] != "group" || pa["aria-label"] == "" {
						t.Errorf("%s: %s tool picker is not a named group", p.name, aid)
					}
					var got []string
					for _, b := range elements(picks[0], `<button\b`) {
						ba := openTagAttrs(b)
						got = append(got, ba["data-pick"])
						if ba["type"] != "button" || ba["aria-pressed"] != "false" || text(b) == "" {
							t.Errorf("%s: %s picker button %q must be type=button aria-pressed=false with a name", p.name, aid, ba["data-pick"])
						}
					}
					if strings.Join(got, " ") != strings.Join(toolIDs, " ") {
						t.Errorf("%s: %s picker %v, want the round's tools %v", p.name, aid, got, toolIDs)
					}
				}
				for _, pn := range elements(art, `<section\b[^>]*role="tabpanel"`) {
					pid := strings.TrimPrefix(openTagAttrs(pn)["id"], "panel-"+aid+"-")
					rowTools := map[string]bool{}
					for _, tr := range elements(pn, `<tr\b[^>]*data-tool=`) {
						rowTools[openTagAttrs(tr)["data-tool"]] = true
					}
					blocks := elements(pn, `<div\b[^>]*data-runs=`)
					if len(blocks) == 0 {
						blocks = []string{pn}
					}
					for bi, blk := range blocks {
						where := aid + " " + pid + " block " + itoa(bi+1)
						charts := srByClass(blk, "div", "chart")
						if len(charts) == 0 {
							t.Errorf("%s: %s has no chart", p.name, where)
							continue
						}
						if n := len(srByClass(blk, "p", "readout")); n != 1 {
							t.Errorf("%s: %s has %d readouts, want 1", p.name, where, n)
						} else {
							ro := srByClass(blk, "p", "readout")[0]
							if ra := openTagAttrs(ro); ra["aria-live"] != "polite" || strings.TrimSpace(text(ro)) != "" {
								t.Errorf("%s: %s readout must be aria-live=polite and empty in the static page", p.name, where)
							}
						}
						var series []string
						var switchNames []string
						if sw := srByClass(blk, "div", "metric-switch"); len(sw) == 1 {
							for _, b := range elements(sw[0], `<button\b`) {
								switchNames = append(switchNames, text(b))
							}
						}
						for ci, ch := range charts {
							ca := openTagAttrs(ch)
							s := ca["data-series"]
							series = append(series, s)
							if ca["role"] != "group" || strings.TrimSpace(ca["aria-label"]) == "" {
								t.Errorf("%s: %s chart %q is not a named group", p.name, where, s)
							}
							if ca["data-better"] != "higher" && ca["data-better"] != "lower" {
								t.Errorf("%s: %s chart %q data-better=%q", p.name, where, s, ca["data-better"])
							}
							if want, ok := srBetter[s]; ok && ca["data-better"] != want {
								t.Errorf("%s: %s chart %q data-better=%q, want %s", p.name, where, s, ca["data-better"], want)
							}
							if strings.HasPrefix(s, "form-") && ca["data-better"] != "higher" {
								t.Errorf("%s: %s chart %q: a form score is better when higher", p.name, where, s)
							}
							// A multi-chart block stacks its charts with JavaScript off, so each one starts with its caption:
							// p.chart-cap, the same series label as its switch button.
							if len(charts) > 1 {
								body := strings.TrimSpace(ch[strings.Index(ch, ">")+1:])
								caps := srByClass(ch, "p", "chart-cap")
								if !strings.HasPrefix(body, `<p class="chart-cap"`) || len(caps) != 1 || text(caps[0]) == "" {
									t.Errorf("%s: %s chart %q must start with one non-empty p.chart-cap", p.name, where, s)
								} else if ci < len(switchNames) && text(caps[0]) != switchNames[ci] {
									t.Errorf("%s: %s chart %q caption %q, want its switch label %q", p.name, where, s, text(caps[0]), switchNames[ci])
								}
							}
							bars := elements(ch, `<button\b[^>]*class="bar"`)
							if len(bars) == 0 || len(bars) != strings.Count(ch, `class="bar"`) {
								t.Errorf("%s: %s chart %q: bars must be <button class=\"bar\"> (%d buttons)", p.name, where, s, len(bars))
							}
							for _, b := range bars {
								ba := openTagAttrs(b)
								tool := ba["data-tool"]
								base, _, _ := strings.Cut(tool, "-")
								if ba["type"] != "button" || ba["aria-pressed"] != "false" || !tools[base] {
									t.Errorf("%s: %s bar %q must be type=button aria-pressed=false of a round tool", p.name, where, tool)
								}
								if !rowTools[tool] {
									t.Errorf("%s: %s bar %q has no table row tr[data-tool=%q] to highlight", p.name, where, tool, tool)
								}
								ms := metrics(b)
								if len(ms) == 0 || len(elements(b, `<span\b[^>]*class="bar-label"`)) != 1 {
									t.Errorf("%s: %s bar %q needs a label and a data value", p.name, where, tool)
									continue
								}
								if tr := elements(b, `<span\b[^>]*class="bar-track"`); len(tr) != 1 || openTagAttrs(tr[0])["aria-hidden"] != "true" {
									t.Errorf("%s: %s bar %q needs one aria-hidden bar-track", p.name, where, tool)
								}
								id := ms[0].id
								switch {
								case s == "total":
									if id != "arabic."+tool+".total" {
										t.Errorf("%s: %s total chart bar shows %s", p.name, where, id)
									}
								case strings.HasPrefix(s, "form-"):
									if id != "arabic.form."+strings.TrimPrefix(s, "form-")+"."+tool {
										t.Errorf("%s: %s chart %q bar shows %s", p.name, where, s, id)
									}
								case s != "":
									if !strings.HasSuffix(id, "."+tool+"."+s) {
										t.Errorf("%s: %s chart %q bar shows %s", p.name, where, s, id)
									}
								}
								na := ba["data-na"] == "true"
								wantNA := srNotComparable[s] && tool == "espresso"
								if na != wantNA {
									t.Errorf("%s: %s chart %q bar %q data-na=%v, want %v", p.name, where, s, tool, na, wantNA)
								}
								if na && !strings.Contains(text(b), cp["chart.na"]) {
									t.Errorf("%s: %s bar %q is not comparable but does not say %q", p.name, where, tool, cp["chart.na"])
								}
							}
							if srNotComparable[s] && !strings.Contains(text(ch), cp["chart.note.adb"]) {
								t.Errorf("%s: %s chart %q lacks the adb note", p.name, where, s)
							}
							// Phone rounds only: on the TV round every tool launches the app inside its own time, so the
							// phone note would be false there (R3 finding 1; the product's TestTVTimeHasNoPhoneNote guards
							// both sides). qa note 2026-12-09.
							if s == "tool_med" && rd.Kind != "tv" && !strings.Contains(text(ch), cp["chart.note.tool_time"]) {
								t.Errorf("%s: %s tool-time chart lacks its not-like-for-like note", p.name, where)
							}
						}
						want := srSeries[pid]
						if pid == "arabic" {
							want = []string{"total"}
							for _, s := range series[1:] {
								if strings.HasPrefix(s, "form-") {
									want = append(want, s)
								}
							}
							if len(want) < 2 {
								t.Errorf("%s: %s offers no per-form accuracy", p.name, where)
							}
						}
						if want != nil && strings.Join(series, " ") != strings.Join(want, " ") {
							t.Errorf("%s: %s series %v, want %v", p.name, where, series, want)
						}
						sw := srByClass(blk, "div", "metric-switch")
						if (len(charts) > 1) != (len(sw) == 1) {
							t.Errorf("%s: %s has %d charts and %d metric switches", p.name, where, len(charts), len(sw))
						}
						if len(sw) == 1 {
							sa := openTagAttrs(sw[0])
							if sa["role"] != "group" || sa["aria-label"] == "" {
								t.Errorf("%s: %s metric switch is not a named group", p.name, where)
							}
							var got []string
							for i, b := range elements(sw[0], `<button\b`) {
								ba := openTagAttrs(b)
								got = append(got, ba["data-series"])
								if want := map[bool]string{true: "true", false: "false"}[i == 0]; ba["aria-pressed"] != want || text(b) == "" {
									t.Errorf("%s: %s switch button %q: aria-pressed=%q (want %s) name %q", p.name, where, ba["data-series"], ba["aria-pressed"], want, text(b))
								}
							}
							if strings.Join(got, " ") != strings.Join(series, " ") {
								t.Errorf("%s: %s switch %v does not match its charts %v", p.name, where, got, series)
							}
						}
					}
				}
			}
		}
	})

	t.Run("site-readable AC17 — new copy in both languages with the same placeholders; nothing unfilled on the page", func(t *testing.T) {
		en, ar := copies["en"], copies["ar"]
		prefixes := []string{"chart.", "how.", "hero.cap.", "card.", "limits.", "strengths.", "cov.intro"}
		count := func(re *regexp.Regexp, s string) string {
			m := re.FindAllString(s, -1)
			sort.Strings(m)
			return strings.Join(m, " ")
		}
		for _, k := range sortedKeys(en) {
			hit := false
			for _, pre := range prefixes {
				if strings.HasPrefix(k, pre) {
					hit = true
				}
			}
			if !hit {
				continue
			}
			a, ok := ar[k]
			if !ok || strings.TrimSpace(a) == "" {
				t.Errorf("copy.ar.json lacks %s", k)
				continue
			}
			e := en[k]
			if count(reSrPlacehold, e) != count(reSrPlacehold, a) {
				t.Errorf("%s: placeholders differ: en %q ar %q", k, count(reSrPlacehold, e), count(reSrPlacehold, a))
			}
			if count(reSrScriptTok, e) != count(reSrScriptTok, a) {
				t.Errorf("%s: {x}/{tool} differ between en and ar", k)
			}
			if strings.Count(e, "](") != strings.Count(a, "](") || strings.Count(e, "**") != strings.Count(a, "**") {
				t.Errorf("%s: links or bold marks differ between en and ar", k)
			}
			if a == e && strings.IndexFunc(reSrPlacehold.ReplaceAllString(a, ""), unicode.IsLetter) >= 0 {
				t.Errorf("%s: the Arabic copy is the English text %q", k, a)
			}
		}
		for k := range ar {
			if _, ok := en[k]; !ok {
				t.Errorf("copy.ar.json has %s, copy.en.json lacks it", k)
			}
		}
		for _, p := range ps {
			body := text(p.src)
			if strings.Contains(body, "{{") || reSrScriptTok.MatchString(body) {
				t.Errorf("%s: page text shows an unfilled placeholder", p.name)
			}
		}
	})
}
