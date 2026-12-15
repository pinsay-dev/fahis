package benchsite_test

// qa's acceptance tests for 2026-12-15-fahis-mobile-agent-testers, Workstream B (SPEC AC13–AC16; PLAN D9, task T09):
// the compare page's "exploration vs deterministic tests" section (#explore) in English and Arabic, while #coverage
// stays the four measured tools. What only a browser shows (no page scroll at 360–1440 px, contrast in both
// schemes, the section in RTL) is in browser/mobile-agent-testers.spec.mjs and site-v2 AC7 (axe on every compare page).
// Test titles: `mobile-agent-testers AC<n> — <criterion>`.

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

// exploreSources are the primary sources the section must link (SPEC AC14).
var exploreSources = []string{
	"https://github.com/pierridotite/mobile-agent-testers",
	"https://github.com/pierridotite/explore-compile-replay",
}

// untranslatedNames are the only values the Arabic copy may keep as written: tool and product names
// (SPEC AC15). Any other text, such as "Use both", must be in Arabic.
var untranslatedNames = map[string]bool{"Fahis": true, "mobile-agent-testers": true, "Maestro": true}

func TestQAExploreSection(t *testing.T) {
	root := repoRoot(t)
	ps := v2Pages(t, root)
	copies := map[string]map[string]string{"en": loadCopy(t, root, "en"), "ar": loadCopy(t, root, "ar")}
	reDigit := regexp.MustCompile(`[0-9\x{0660}-\x{0669}\x{06F0}-\x{06F9}]`)

	t.Run("mobile-agent-testers AC13 — #coverage stays the four measured tools: no exploration tool and no not-measured cell", func(t *testing.T) {
		for _, p := range ps {
			if p.kind != "compare" {
				continue
			}
			cov := element(p.src, "coverage")
			if cov == "" {
				t.Fatalf("%s: no #coverage", p.name)
			}
			low := strings.ToLower(text(cov))
			for _, w := range []string{"mobile-agent-testers", "explore-compile-replay", "not measured", "لم يُقَس", "لم يقس"} {
				if strings.Contains(low, w) {
					t.Errorf("%s: #coverage holds %q", p.name, w)
				}
			}
			if strings.Contains(cov, `id="explore"`) {
				t.Errorf("%s: #explore sits inside #coverage", p.name)
			}
		}
	})

	t.Run("mobile-agent-testers AC14 — compare pages carry #explore between #reading and the CTA: title, a table contrasting the two, three steps to use both, primary sources", func(t *testing.T) {
		for _, p := range ps {
			if p.kind != "compare" {
				continue
			}
			if n := strings.Count(p.src, `<section id="explore"`); n != 1 {
				t.Fatalf("%s: %d <section id=\"explore\">, want 1", p.name, n)
			}
			o := idOrder(p.src, `<section id="reading"`, `<section id="explore"`, `<section class="cta"`)
			if !(o[0] >= 0 && o[0] < o[1] && o[1] < o[2]) {
				t.Errorf("%s: #reading, #explore, CTA at %v, want that order", p.name, o)
			}
			sec := element(p.src, "explore")
			if a := openTagAttrs(sec); a["aria-labelledby"] != "explore-title" {
				t.Errorf("%s: #explore aria-labelledby %q, want explore-title", p.name, a["aria-labelledby"])
			}
			title := text(copies[p.lang]["v2.compare.explore.title"])
			h2 := elements(sec, `<h2\b`)
			if title == "" || len(h2) != 1 || text(h2[0]) != title || openTagAttrs(h2[0])["id"] != "explore-title" {
				t.Errorf("%s: #explore H2 %q, want one h2#explore-title %q", p.name, h2, title)
			}
			if len(elements(sec, `<p\b`)) < 2 {
				t.Errorf("%s: #explore has no intro and sources paragraphs", p.name)
			}
			tables := elements(sec, `<table\b`)
			if len(tables) != 1 {
				t.Fatalf("%s: %d tables in #explore, want 1", p.name, len(tables))
			}
			tb := tables[0]
			if c := elements(tb, `<caption\b`); len(c) != 1 || text(c[0]) != title {
				t.Errorf("%s: table caption %q, want the section title", p.name, c)
			}
			head := text(strings.Join(elements(tb, `<thead\b`), ""))
			if !strings.Contains(head, "mobile-agent-testers") {
				t.Errorf("%s: table head %q does not name mobile-agent-testers", p.name, head)
			}
			// the Fahis column is named in the page's language (Arabic: «فاحص»)
			for _, k := range []string{"col.question", "col.mat", "col.fahis"} {
				if w := text(copies[p.lang]["v2.compare.explore."+k]); w == "" || !strings.Contains(head, w) {
					t.Errorf("%s: table head %q does not hold v2.compare.explore.%s %q", p.name, head, k, w)
				}
			}
			rows := elements(strings.Join(elements(tb, `<tbody\b`), ""), `<tr\b`)
			// SPEC AC14's six contrasts: five table rows (T09's row keys, in this order) and the
			// Explore → Compile → Replay workflow as the ordered list below (PLAN D9).
			rowKeys := []string{"write", "find", "same", "model", "platforms"}
			if len(rows) != len(rowKeys) {
				t.Errorf("%s: %d table rows, want the five contrast rows of SPEC AC14 (%v)", p.name, len(rows), rowKeys)
			}
			for i, k := range rowKeys {
				if i >= len(rows) {
					break
				}
				th, td := elements(rows[i], `<th\b`), elements(rows[i], `<td\b`)
				want := []string{"v2.compare.explore.row." + k, "v2.compare.explore.row." + k + ".mat", "v2.compare.explore.row." + k + ".fahis"}
				for _, w := range want {
					if text(copies[p.lang][w]) == "" {
						t.Errorf("%s: copy key %s is empty", p.name, w)
					}
				}
				if len(th) != 1 || len(td) != 2 || text(th[0]) != text(copies[p.lang][want[0]]) ||
					text(td[0]) != text(copies[p.lang][want[1]]) || text(td[1]) != text(copies[p.lang][want[2]]) {
					t.Errorf("%s: row %d is not the %q contrast (%s): %s", p.name, i+1, k, want[0], text(rows[i]))
				}
			}
			for i, r := range rows {
				th := elements(r, `<th\b`)
				if len(th) != 1 || openTagAttrs(th[0])["scope"] != "row" || len(elements(r, `<td\b`)) != 2 {
					t.Errorf("%s: row %d is not one th scope=row and two cells: %s", p.name, i+1, text(r))
				}
			}
			if h3 := elements(sec, `<h3\b`); len(h3) != 1 {
				t.Errorf("%s: %d h3 in #explore, want one (use both)", p.name, len(h3))
			}
			if ol := elements(sec, `<ol\b`); len(ol) != 1 || len(elements(ol[0], `<li\b`)) != 3 {
				t.Errorf("%s: want one ordered list of three steps", p.name)
			} else {
				for i, k := range []string{"explore", "compile", "replay"} {
					li, w := text(elements(ol[0], `<li\b`)[i]), text(copies[p.lang]["v2.compare.explore.step."+k])
					if w == "" || li != w {
						t.Errorf("%s: workflow step %d is %q, want v2.compare.explore.step.%s %q", p.name, i+1, li, k, w)
					}
				}
			}
			hrefs := map[string]bool{}
			for _, m := range reHrefLike.FindAllStringSubmatch(sec, -1) {
				hrefs[strings.TrimSuffix(m[2], "/")] = true
			}
			for _, src := range exploreSources {
				if !hrefs[src] {
					t.Errorf("%s: #explore does not link %s (have %v)", p.name, src, sortedKeys(hrefs))
				}
			}
			for h := range hrefs {
				if strings.Contains(h, "://") && !strings.HasPrefix(h, "https://github.com/pierridotite/") && !strings.HasPrefix(h, repoURL) {
					t.Errorf("%s: #explore links %s, which is neither a primary source nor this repo", p.name, h)
				}
			}
			// No measured or unmeasured figure in this section (PLAN D9; qa site-v2 AC6 counts digits as numbers).
			if d := reDigit.FindString(text(sec)); d != "" || strings.Contains(sec, "<data") {
				t.Errorf("%s: #explore holds a digit or a <data> value: %q", p.name, text(sec))
			}
			checkLinks(t, root, p.name, sec)
		}
	})

	t.Run("mobile-agent-testers AC14 — no page of the site names Mobilewright or mobile-mcp", func(t *testing.T) {
		for _, rel := range generatedPages(t, root) {
			low := strings.ToLower(readFile(t, root, rel))
			for _, w := range []string{"mobilewright", "mobile-mcp", "mobile-next"} {
				if strings.Contains(low, w) {
					t.Errorf("%s names %s", rel, w)
				}
			}
		}
		for _, lang := range []string{"en", "ar"} {
			for k, v := range copies[lang] {
				if strings.Contains(strings.ToLower(v), "mobilewright") || strings.Contains(strings.ToLower(v), "mobile-mcp") {
					t.Errorf("copy.%s.json %s names a refused tool", lang, k)
				}
			}
		}
	})

	t.Run("mobile-agent-testers AC15 — every v2.compare.explore key exists in English and Arabic; Arabic copy is Arabic; no digits typed by hand", func(t *testing.T) {
		keys := map[string][]string{}
		for _, lang := range []string{"en", "ar"} {
			for k := range copies[lang] {
				if strings.HasPrefix(k, "v2.compare.explore.") {
					keys[lang] = append(keys[lang], k)
				}
			}
			sort.Strings(keys[lang])
		}
		if len(keys["en"]) == 0 || strings.Join(keys["en"], " ") != strings.Join(keys["ar"], " ") {
			t.Fatalf("explore keys en %v, ar %v: want the same, non-empty", keys["en"], keys["ar"])
		}
		for _, k := range keys["ar"] {
			en, ar := copies["en"][k], copies["ar"][k]
			if strings.TrimSpace(ar) == "" || strings.TrimSpace(en) == "" {
				t.Errorf("%s is empty in one language", k)
				continue
			}
			// Only a value that is just a tool or product name may stay as written; every other value is Arabic.
			if ar == en && !untranslatedNames[en] {
				t.Errorf("%s: the Arabic copy is the English text %q", k, ar)
			} else if ar != en && !reArabic.MatchString(ar) {
				t.Errorf("%s: the Arabic copy %q has no Arabic letter", k, ar)
			}
			for lang, v := range map[string]string{"en": en, "ar": ar} {
				if d := reDigit.FindString(text(v)); d != "" {
					t.Errorf("copy.%s.json %s holds a digit typed by hand: %q", lang, k, v)
				}
			}
		}
	})
}
