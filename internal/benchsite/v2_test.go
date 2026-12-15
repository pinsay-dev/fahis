package benchsite

import (
	"encoding/json"
	"encoding/xml"
	"html"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/testspec"
)

var ldJSONRe = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)

// fontBase is the one external origin the site may load: Thmanyah Sans from PinSay's own server (CEO 2026-12-13).
// The font files are never in this repository (TestNoFontFiles, .gitignore).
const fontBase = "https://pinsay.dev/fonts/thmanyah/"

var cssURLRe = regexp.MustCompile(`(?i)url\(([^)]*)\)`)

func stripOneLDJSON(t *testing.T, name, s string) string {
	t.Helper()
	if n := len(ldJSONRe.FindAllString(s, -1)); n != 1 {
		t.Errorf("%s: %d application/ld+json scripts, want 1", name, n)
	}
	return ldJSONRe.ReplaceAllString(s, "")
}

// listItems counts the <li> elements between a list's opening tag and its closing tag.
func listItems(t *testing.T, name, s, open, closeTag string) int {
	t.Helper()
	i := strings.Index(s, open)
	if i < 0 {
		t.Errorf("%s: no %s", name, open)
		return -1
	}
	j := strings.Index(s[i:], closeTag)
	if j < 0 {
		t.Errorf("%s: %s is not closed", name, open)
		return -1
	}
	return strings.Count(s[i:i+j], "<li>") + strings.Count(s[i:i+j], "<li ")
}

func TestV2Home(t *testing.T) {
	pages := rendered(t)
	for _, c := range []struct{ file, lang, dir, css, sw string }{
		{"docs/index.html", "en", "ltr", `href="site/v2.css"`, `href="ar/"`},
		{"docs/ar/index.html", "ar", "rtl", `href="../site/v2.css"`, `href="../"`},
	} {
		b, ok := pages[c.file]
		if !ok {
			t.Fatalf("%s not rendered", c.file)
		}
		s := string(b)
		if !strings.HasPrefix(s, "<!doctype html>") {
			t.Errorf("%s: no doctype first", c.file)
		}
		if !strings.Contains(s, `<html lang="`+c.lang+`" dir="`+c.dir+`">`) {
			t.Errorf("%s: wrong html lang/dir", c.file)
		}
		if n := strings.Count(s, "<h1"); n != 1 {
			t.Errorf("%s: %d <h1>, want 1", c.file, n)
		}
		if strings.Contains(stripOneLDJSON(t, c.file, s), "<script") || strings.Contains(s, "<style") {
			t.Errorf("%s: has <script or <style", c.file)
		}
		if len(b) > 40000 {
			t.Errorf("%s: %d bytes, over 40000", c.file, len(b))
		}
		pos := strings.Index(s, `<section class="hero"`)
		if pos < 0 {
			t.Errorf("%s: no hero section", c.file)
		}
		for _, id := range []string{"numbers", "why", "how", "not-ahead", "compare"} {
			i := strings.Index(s, `<section id="`+id+`"`)
			if i < 0 || i < pos {
				t.Errorf("%s: section %s missing or out of order", c.file, id)
				continue
			}
			pos = i
		}
		if i := strings.Index(s, `<section class="cta"`); i < pos {
			t.Errorf("%s: cta section missing or not last", c.file)
		}
		if n := strings.Count(s, `<li class="bar`); n != len(v2Bars) {
			t.Errorf("%s: %d bars, want %d", c.file, n, len(v2Bars))
		}
		if n := strings.Count(s, `<li class="stat">`); n != 3 {
			t.Errorf("%s: %d stats, want 3", c.file, n)
		}
		if n := listItems(t, c.file, s, `<ul class="features">`, "</ul>"); n != 4 {
			t.Errorf("%s: %d features, want 4", c.file, n)
		}
		if n := listItems(t, c.file, s, `<ol class="steps">`, "</ol>"); n != 4 {
			t.Errorf("%s: %d steps, want 4", c.file, n)
		}
		if n := listItems(t, c.file, s, `<ul class="limits">`, "</ul>"); n != len(v2LimitsList) {
			t.Errorf("%s: %d limits, want %d", c.file, n, len(v2LimitsList))
		}
		body := s[strings.Index(s, "<tbody>"):]
		body = body[:strings.Index(body, "</tbody>")]
		if n := strings.Count(body, "<tr>"); n != 4 {
			t.Errorf("%s: %d matrix rows, want 4", c.file, n)
		}
		if n := strings.Count(body, "<td"); n != 20 {
			t.Errorf("%s: %d matrix cells, want 20 (5 per row)", c.file, n)
		}
		for _, want := range []string{
			`<link rel="stylesheet" ` + c.css + `>`, `href="results/"`, `href="compare/"`,
			`<pre class="sample" dir="ltr"`, c.sw,
		} {
			if !strings.Contains(s, want) {
				t.Errorf("%s: missing %s", c.file, want)
			}
		}
	}
}

func TestV2SampleParses(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "benchmark", "sample.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testspec.Parse(data, "sample.fahis.yaml"); err != nil {
		t.Fatalf("sample.fahis.yaml does not parse: %v", err)
	}
}

func TestV2CSS(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "site", "v2.css"))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 16000 {
		t.Errorf("v2.css is %d bytes, over 16000", len(b))
	}
	s := string(b)
	for _, bad := range []string{"@import", "animation", "transition"} {
		if strings.Contains(s, bad) {
			t.Errorf("v2.css contains %s", bad)
		}
	}
	if !strings.Contains(s, "html[lang=en] .lang-switch{font-family:") {
		t.Error("v2.css: English pages must not trigger the Arabic font for the language switch")
	}
	wantFonts := map[string]bool{"thmanyahsans-Regular.woff2": true, "thmanyahsans-Medium.woff2": true, "thmanyahsans-Bold.woff2": true}
	for _, name := range []string{"v2.css", "site.css"} {
		c, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "site", name))
		if err != nil {
			t.Fatal(err)
		}
		css := string(c)
		if n := strings.Count(css, "@font-face"); n != 3 {
			t.Errorf("%s: %d @font-face rules, want 3 (Thmanyah Sans 400/500/700)", name, n)
		}
		if n := strings.Count(css, "font-display:swap"); n != 3 {
			t.Errorf("%s: %d font-display:swap, want 3", name, n)
		}
		seen := map[string]bool{}
		for _, m := range cssURLRe.FindAllStringSubmatch(css, -1) {
			file, ok := strings.CutPrefix(strings.Trim(m[1], `"'`), fontBase)
			if !ok || !wantFonts[file] {
				t.Errorf("%s: url(%s): the only URLs allowed are the three Thmanyah files under %s", name, m[1], fontBase)
				continue
			}
			seen[file] = true
		}
		if len(seen) != len(wantFonts) {
			t.Errorf("%s: loads %d of the 3 Thmanyah files", name, len(seen))
		}
		if !strings.Contains(css, `:lang(ar){font-family:"thmanyah sans","SF Arabic","Geeza Pro","Noto Sans Arabic","Segoe UI",Tahoma,system-ui,sans-serif;`) {
			t.Errorf("%s: :lang(ar) must start with \"thmanyah sans\" and keep the system Arabic fallbacks", name)
		}
	}
}

// TestNoFontFiles: no font file is published with the site (Thmanyah's licence forbids hosting its files).
func TestNoFontFiles(t *testing.T) {
	docs := filepath.Join(repoRoot(t), "docs")
	err := filepath.WalkDir(docs, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".woff2", ".woff", ".otf", ".ttf":
			t.Errorf("font file %s: the site publishes no font file", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestV2SubPages(t *testing.T) {
	pages := rendered(t)
	for _, c := range []struct {
		file, lang, dir, self, sw string
		max                       int
	}{
		{"docs/results/index.html", "en", "ltr", `href="../results/" aria-current="page"`, `href="../ar/results/"`, 0},
		{"docs/ar/results/index.html", "ar", "rtl", `href="../results/" aria-current="page"`, `href="../../results/"`, 0},
		{"docs/compare/index.html", "en", "ltr", `href="../compare/" aria-current="page"`, `href="../ar/compare/"`, 80000},
		{"docs/ar/compare/index.html", "ar", "rtl", `href="../compare/" aria-current="page"`, `href="../../compare/"`, 80000},
	} {
		b, ok := pages[c.file]
		if !ok {
			t.Fatalf("%s not rendered", c.file)
		}
		s := string(b)
		if !strings.HasPrefix(s, "<!doctype html>") {
			t.Errorf("%s: no doctype first", c.file)
		}
		if !strings.Contains(s, `<html lang="`+c.lang+`" dir="`+c.dir+`">`) {
			t.Errorf("%s: wrong html lang/dir", c.file)
		}
		if n := strings.Count(s, "<h1"); n != 1 {
			t.Errorf("%s: %d <h1>, want 1", c.file, n)
		}
		if strings.Contains(stripOneLDJSON(t, c.file, s), "<script") || strings.Contains(s, "<style") {
			t.Errorf("%s: has <script or <style", c.file)
		}
		max := c.max
		if max == 0 {
			rounds := strings.Count(s, `<article class="round" id="round-`)
			if rounds < 1 {
				t.Errorf("%s: no measured round", c.file)
			}
			max = 60000 + 70000*rounds
		}
		if len(b) > max {
			t.Errorf("%s: %d bytes, over %d", c.file, len(b), max)
		}
		for _, want := range []string{c.self, c.sw} {
			if !strings.Contains(s, want) {
				t.Errorf("%s: missing %s", c.file, want)
			}
		}
	}
}

var (
	captionRe  = regexp.MustCompile(`(?s)<caption>(.*?)</caption>`)
	methodIDRe = regexp.MustCompile(`id="(m-[a-z]+)"`)
	h3Re       = regexp.MustCompile(`(?s)<h3>(.*?)</h3>`)
	liRe       = regexp.MustCompile(`(?s)<li>(.*?)</li>`)
)

// between returns the text from the first start marker up to the first of the end markers after it.
func between(t *testing.T, name, s, start string, ends ...string) string {
	t.Helper()
	i := strings.Index(s, start)
	if i < 0 {
		t.Fatalf("%s: no %s", name, start)
	}
	rest := s[i:]
	end := len(rest)
	for _, e := range ends {
		if j := strings.Index(rest, e); j > 0 && j < end {
			end = j
		}
	}
	return rest[:end]
}

func TestV2ResultsHasAllV1Detail(t *testing.T) {
	pages := rendered(t)
	for _, c := range []struct{ lang, v1, results, compare string }{
		{"en", "docs/v1/index.html", "docs/results/index.html", "docs/compare/index.html"},
		{"ar", "docs/ar/v1/index.html", "docs/ar/results/index.html", "docs/ar/compare/index.html"},
	} {
		v1, res, cmp := string(pages[c.v1]), string(pages[c.results]), string(pages[c.compare])
		sec := between(t, c.v1, v1, `<section id="results">`, `<section id="next">`, `<section id="conditions">`)
		if a, b := strings.Count(sec, "<table"), strings.Count(res, "<table"); a == 0 || a != b {
			t.Errorf("%s: %d tables, v1 has %d", c.results, b, a)
		}
		for _, m := range captionRe.FindAllString(sec, -1) {
			if !strings.Contains(res, m) {
				t.Errorf("%s: missing %s", c.results, m)
			}
		}
		for _, m := range methodIDRe.FindAllString(v1, -1) {
			if !strings.Contains(res, m) {
				t.Errorf("%s: missing %s", c.results, m)
			}
		}
		items := 0
		for _, m := range liRe.FindAllStringSubmatch(between(t, c.v1, v1, `<section id="conditions">`, "</section>"), -1) {
			// v2 replaces cond.host (1), cond.fixture (2), cond.ports (3), cond.authors (5), cond.findings (6) with v2.cond.*
			if items == 0 || items == 4 {
				if !strings.Contains(res, m[1]) {
					t.Errorf("%s: missing condition %s", c.results, m[1])
				}
			}
			items++
		}
		if items != 7 {
			t.Errorf("%s: v1 has %d conditions, want 7", c.v1, items)
		}
		if n := listItems(t, c.results, res, `<ul class="conditions">`, "</ul>"); n != 7 {
			t.Errorf("%s: v2 has %d conditions, want 7", c.results, n)
		}
		for _, id := range []string{"limits", "strengths"} {
			titles := h3Re.FindAllStringSubmatch(between(t, c.v1, v1, `<section id="`+id+`"`, "</section>"), -1)
			want := 4
			if id == "strengths" {
				want = len(strengthsList)
			}
			if len(titles) != want {
				t.Errorf("%s: %d %s titles, want %d", c.v1, len(titles), id, want)
			}
		}
		verdict := between(t, c.results, res, `<section id="verdict"`, "</section>")
		if n := strings.Count(verdict, "<h4>"); n != len(v2StrengthsList)+len(v2LimitsList) {
			t.Errorf("%s: %d verdict items, want %d", c.results, n, len(v2StrengthsList)+len(v2LimitsList))
		}
		for _, k := range []string{"<tr data-entry=", `class="info-btn"`, `class="source"`} {
			if a, b := strings.Count(v1, k), strings.Count(cmp, k); a == 0 || a != b {
				t.Errorf("%s: %d of %s, v1 has %d", c.compare, b, k, a)
			}
		}
	}
}

var (
	refRe   = regexp.MustCompile(`\s(?:href|src|srcset)="([^"]*)"`)
	idRefRe = regexp.MustCompile(`\s(?:popovertarget|aria-controls|aria-labelledby|aria-describedby)="([^"]*)"`)
)

func TestV2Links(t *testing.T) {
	pages := rendered(t)
	root := repoRoot(t)
	files := []string{
		"docs/index.html", "docs/ar/index.html", "docs/results/index.html",
		"docs/ar/results/index.html", "docs/compare/index.html", "docs/ar/compare/index.html",
	}
	target := func(rel string) (string, bool) {
		if b, ok := pages[rel]; ok {
			return string(b), true
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		return string(b), err == nil
	}
	for _, f := range files {
		page := string(pages[f])
		if page == "" {
			t.Errorf("%s not rendered", f)
			continue
		}
		for _, m := range refRe.FindAllStringSubmatch(page, -1) {
			ref := html.UnescapeString(m[1])
			if fs := strings.Fields(ref); len(fs) > 0 {
				ref = fs[0]
			}
			if ref == "" || strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") ||
				strings.HasPrefix(ref, "mailto:") || strings.HasPrefix(ref, "data:") {
				continue
			}
			p, frag, _ := strings.Cut(ref, "#")
			p, _, _ = strings.Cut(p, "?")
			var body string
			if p == "" {
				body = page
			} else {
				rel := path.Join(path.Dir(f), p)
				if strings.HasSuffix(p, "/") {
					rel = path.Join(rel, "index.html")
				}
				if !strings.HasPrefix(rel, "docs/") {
					t.Errorf("%s: %q leaves docs/ (%s)", f, ref, rel)
					continue
				}
				var ok bool
				if body, ok = target(rel); !ok {
					t.Errorf("%s: %q resolves to %s, which does not exist", f, ref, rel)
					continue
				}
			}
			if frag != "" && !strings.Contains(body, `id="`+frag+`"`) {
				t.Errorf("%s: %q: no id=%q in the target", f, ref, frag)
			}
		}
		for _, m := range idRefRe.FindAllStringSubmatch(page, -1) {
			for _, id := range strings.Fields(m[1]) {
				if !strings.Contains(page, ` id="`+id+`"`) {
					t.Errorf("%s: %s names id %q, which is not in the page", f, m[0], id)
				}
			}
		}
	}
}

func TestV2PageMetrics(t *testing.T) {
	rounds := measuredRounds(t)
	measured := make([]Round, len(rounds))
	byID := make(map[string]*Metrics, len(rounds))
	for i, rr := range rounds {
		measured[i] = rr.r
		byID[rr.r.ID] = rr.m
	}
	root := repoRoot(t)
	changelog, err := os.ReadFile(filepath.Join(root, "CHANGELOG.en.md"))
	if err != nil {
		t.Fatal(err)
	}
	relMatch := regexp.MustCompile(`(?m)^## (\d+\.\d+\.\d+) \(`).FindSubmatch(changelog)
	if relMatch == nil {
		t.Fatal("CHANGELOG.en.md: no release heading")
	}
	wantRelease := string(relMatch[1])
	release, err := currentRelease(root)
	if err != nil {
		t.Fatal(err)
	}
	m, home, err := v2PageMetrics(measured, byID, release)
	if err != nil {
		t.Fatal(err)
	}
	tvPass, err := byID["2026-12-06-jellyfin-androidtv"].Lookup("clean.en.fahis.pass")
	if err != nil {
		t.Fatal(err)
	}
	gotTVPass, err := m.Lookup("rounds.2026-12-06-jellyfin-androidtv.clean.en.fahis.pass")
	if err != nil {
		t.Fatal(err)
	}
	if gotTVPass != tvPass {
		t.Errorf("rounds.2026-12-06-jellyfin-androidtv.clean.en.fahis.pass = %q, want %q", gotTVPass, tvPass)
	}
	gotRel, err := m.Lookup("site.release")
	if err != nil {
		t.Fatal(err)
	}
	if gotRel != wantRelease {
		t.Errorf("site.release = %q, want %q", gotRel, wantRelease)
	}
	if home.ID != "2026-12-07-antennapod-appium" {
		t.Errorf("home.ID = %q, want 2026-12-07-antennapod-appium", home.ID)
	}
	var phoneVer string
	for _, rr := range rounds {
		if rr.r.Kind != "" {
			continue
		}
		v, err := rr.m.Lookup("round.tool.fahis.version")
		if err != nil {
			t.Fatal(err)
		}
		if phoneVer == "" {
			phoneVer = v
		} else if v != phoneVer {
			t.Errorf("phone round %s has round.tool.fahis.version %q != %q; update v2.cond.findings", rr.r.ID, v, phoneVer)
		}
	}
}

func TestLoadRoundsHome(t *testing.T) {
	writeRound := func(t *testing.T, dir, id, status, kind string, headline, home bool) {
		t.Helper()
		var extra string
		if headline {
			extra += `"headline": true, `
		}
		if home {
			extra += `"home": true, `
		}
		if kind != "" {
			extra += `"kind": "` + kind + `", `
		}
		if err := os.MkdirAll(filepath.Join(dir, id), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id, "report.md"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		body := `{"id": "` + id + `", "status": "` + status + `", ` + extra + `"report": "report.md", "tools": [{"id": "fahis", "name": "Fahis", "version": "1"}]}`
		if err := os.WriteFile(filepath.Join(dir, id, "round.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("two home rounds", func(t *testing.T) {
		dir := t.TempDir()
		writeRound(t, dir, "a", "measured", "", true, true)
		writeRound(t, dir, "b", "measured", "", false, true)
		_, err := LoadRounds(dir)
		wantErr(t, err, `at most one round may have "home": true, found 2`)
	})
	t.Run("planned home round", func(t *testing.T) {
		dir := t.TempDir()
		writeRound(t, dir, "a", "measured", "", true, false)
		writeRound(t, dir, "b", "planned", "", false, true)
		_, err := LoadRounds(dir)
		wantErr(t, err, "round b: the home round must be a measured phone round")
	})
	t.Run("tv home round", func(t *testing.T) {
		dir := t.TempDir()
		writeRound(t, dir, "a", "measured", "", true, false)
		writeRound(t, dir, "b", "measured", "tv", false, true)
		_, err := LoadRounds(dir)
		wantErr(t, err, "round b: the home round must be a measured phone round")
	})
}

func TestV2ResultsJumpAndOrder(t *testing.T) {
	pages := rendered(t)
	rounds := measuredRounds(t)
	sorted := make([]Round, len(rounds))
	for i, rr := range rounds {
		sorted[i] = rr.r
	}
	slices.SortStableFunc(sorted, func(a, b Round) int {
		if c := strings.Compare(b.Date, a.Date); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	wantOrder := make([]string, len(sorted))
	for i, r := range sorted {
		wantOrder[i] = r.ID
	}

	articleRe := regexp.MustCompile(`<article class="round" id="round-([^"]+)">`)
	jumpHrefRe := regexp.MustCompile(`<a href="#round-([^"]+)">`)
	for _, f := range []string{"docs/results/index.html", "docs/ar/results/index.html"} {
		s := string(pages[f])
		var gotArticles []string
		for _, m := range articleRe.FindAllStringSubmatch(s, -1) {
			gotArticles = append(gotArticles, m[1])
		}
		if !slices.Equal(gotArticles, wantOrder) {
			t.Errorf("%s: article order = %v, want %v", f, gotArticles, wantOrder)
		}
		jumpNav := between(t, f, s, `<nav class="round-jump"`, `</nav>`)
		var gotJumps []string
		for _, m := range jumpHrefRe.FindAllStringSubmatch(jumpNav, -1) {
			gotJumps = append(gotJumps, m[1])
		}
		if !slices.Equal(gotJumps, wantOrder) {
			t.Errorf("%s: jump list = %v, want %v", f, gotJumps, wantOrder)
		}
	}

	v2Files := []string{
		"docs/index.html", "docs/ar/index.html",
		"docs/results/index.html", "docs/ar/results/index.html",
		"docs/compare/index.html", "docs/ar/compare/index.html",
	}
	footerDataRe := regexp.MustCompile(`<footer class="foot"><div class="wrap">\s*<p><a href="([^"]+)">`)
	const wantRawURL = "https://github.com/pinsay-dev/fahis/tree/main/docs/benchmark/rounds"
	for _, f := range v2Files {
		s := string(pages[f])
		for _, bad := range []string{`href="v1/"`, `href="../v1/"`, `href="../../v1/"`} {
			if strings.Contains(s, bad) {
				t.Errorf("%s: unexpectedly contains %s", f, bad)
			}
		}
		m := footerDataRe.FindStringSubmatch(s)
		if len(m) < 2 {
			t.Errorf("%s: footer data link not found", f)
			continue
		}
		if m[1] != wantRawURL {
			t.Errorf("%s: footer data link = %q, want %q", f, m[1], wantRawURL)
		}
	}
}

func TestV2Head(t *testing.T) {
	pages := rendered(t)
	titleRe := regexp.MustCompile(`<title>(.*?)</title>`)
	metaNameRe := func(name string) *regexp.Regexp {
		return regexp.MustCompile(`<meta name="` + regexp.QuoteMeta(name) + `" content="([^"]*)">`)
	}
	metaPropRe := func(prop string) *regexp.Regexp {
		return regexp.MustCompile(`<meta property="` + regexp.QuoteMeta(prop) + `" content="([^"]*)">`)
	}
	preloadRe := regexp.MustCompile(`<link rel="preload" href="([^"]*)" as="font" type="font/woff2" crossorigin>`)

	mustAttr := func(f, s string, re *regexp.Regexp, label string) string {
		m := re.FindStringSubmatch(s)
		if len(m) < 2 {
			t.Errorf("%s: missing %s", f, label)
			return ""
		}
		return html.UnescapeString(m[1])
	}

	titles := map[string]string{}
	descs := map[string]string{}
	for _, c := range []struct {
		file, lang, loc, altLoc string
	}{
		{"docs/index.html", "en", "en_US", "ar_AR"},
		{"docs/ar/index.html", "ar", "ar_AR", "en_US"},
		{"docs/results/index.html", "en", "en_US", "ar_AR"},
		{"docs/ar/results/index.html", "ar", "ar_AR", "en_US"},
		{"docs/compare/index.html", "en", "en_US", "ar_AR"},
		{"docs/ar/compare/index.html", "ar", "ar_AR", "en_US"},
	} {
		b, ok := pages[c.file]
		if !ok {
			t.Fatalf("%s not rendered", c.file)
		}
		s := string(b)

		title := mustAttr(c.file, s, titleRe, "<title>")
		desc := mustAttr(c.file, s, metaNameRe("description"), "meta description")
		if n := utf8.RuneCountInString(title); n == 0 || n > 65 {
			t.Errorf("%s: title rune count = %d, want 1..65 (%q)", c.file, n, title)
		}
		if n := utf8.RuneCountInString(desc); n == 0 || n > 155 {
			t.Errorf("%s: description rune count = %d, want 1..155 (%q)", c.file, n, desc)
		}
		if prev, dup := titles[title]; dup {
			t.Errorf("%s: duplicate title %q (also in %s)", c.file, title, prev)
		}
		titles[title] = c.file
		if prev, dup := descs[desc]; dup {
			t.Errorf("%s: duplicate description %q (also in %s)", c.file, desc, prev)
		}
		descs[desc] = c.file

		for _, want := range []string{
			`<meta property="og:type" content="website">`,
			`<meta property="og:site_name" content="Fahis">`,
			`<meta property="og:locale" content="` + c.loc + `">`,
			`<meta property="og:locale:alternate" content="` + c.altLoc + `">`,
			`<meta property="og:image:width" content="1280">`,
			`<meta property="og:image:height" content="640">`,
			`<meta name="twitter:card" content="summary_large_image">`,
		} {
			if !strings.Contains(s, want) {
				t.Errorf("%s: missing %s", c.file, want)
			}
		}

		if got := mustAttr(c.file, s, metaPropRe("og:title"), "og:title"); got != title {
			t.Errorf("%s: og:title = %q, want %q", c.file, got, title)
		}
		if got := mustAttr(c.file, s, metaNameRe("twitter:title"), "twitter:title"); got != title {
			t.Errorf("%s: twitter:title = %q, want %q", c.file, got, title)
		}
		if got := mustAttr(c.file, s, metaPropRe("og:description"), "og:description"); got != desc {
			t.Errorf("%s: og:description = %q, want %q", c.file, got, desc)
		}
		if got := mustAttr(c.file, s, metaNameRe("twitter:description"), "twitter:description"); got != desc {
			t.Errorf("%s: twitter:description = %q, want %q", c.file, got, desc)
		}
		ogImg := mustAttr(c.file, s, metaPropRe("og:image"), "og:image")
		if ogImg == "" {
			t.Errorf("%s: empty og:image", c.file)
		}
		if got := mustAttr(c.file, s, metaNameRe("twitter:image"), "twitter:image"); got != ogImg {
			t.Errorf("%s: twitter:image = %q, want %q", c.file, got, ogImg)
		}
		ogAlt := mustAttr(c.file, s, metaPropRe("og:image:alt"), "og:image:alt")
		if ogAlt == "" {
			t.Errorf("%s: empty og:image:alt", c.file)
		}
		if got := mustAttr(c.file, s, metaNameRe("twitter:image:alt"), "twitter:image:alt"); got != ogAlt {
			t.Errorf("%s: twitter:image:alt = %q, want %q", c.file, got, ogAlt)
		}
		if got := mustAttr(c.file, s, metaPropRe("og:url"), "og:url"); got == "" {
			t.Errorf("%s: empty og:url", c.file)
		}

		if c.lang == "ar" && !strings.Contains(title, "فاحِص") {
			t.Errorf("%s: title %q missing Arabic name فاحِص", c.file, title)
		}
		var preloads []string
		for _, m := range preloadRe.FindAllStringSubmatch(s, -1) {
			preloads = append(preloads, m[1])
		}
		if c.lang == "ar" {
			want := []string{fontBase + "thmanyahsans-Regular.woff2", fontBase + "thmanyahsans-Bold.woff2"}
			if !slices.Equal(preloads, want) {
				t.Errorf("%s: font preloads %v, want %v", c.file, preloads, want)
			}
		}
		if n := strings.Count(s, `rel="preload"`); n != len(preloads) || (c.lang != "ar" && n != 0) {
			t.Errorf("%s: %d rel=\"preload\" links; only Arabic pages preload, and only the two Thmanyah files", c.file, n)
		}

		if strings.HasSuffix(c.file, "/compare/index.html") {
			if n := strings.Count(s, "<h1"); n != 1 {
				t.Errorf("%s: %d <h1>, want 1", c.file, n)
			}
			if n := strings.Count(s, "<h2"); n < 2 {
				t.Errorf("%s: %d <h2>, want >= 2", c.file, n)
			}
		}
	}
}

func TestV2StructuredData(t *testing.T) {
	pages := rendered(t)
	rounds, err := LoadRounds(filepath.Join(repoRoot(t), "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	var measuredCount int
	var newestDate string
	for _, r := range rounds {
		if r.Status != "measured" {
			continue
		}
		measuredCount++
		if r.Date > newestDate {
			newestDate = r.Date
		}
	}
	canonRe := regexp.MustCompile(`<link rel="canonical" href="([^"]*)">`)
	descRe := regexp.MustCompile(`<meta name="description" content="([^"]*)">`)

	for _, c := range []struct {
		file, lang, home string
		wantTypes        []string
	}{
		{"docs/index.html", "en", siteURL, []string{"SoftwareApplication", "WebSite"}},
		{"docs/ar/index.html", "ar", siteURL + "ar/", []string{"SoftwareApplication", "WebSite"}},
		{"docs/results/index.html", "en", siteURL, []string{"Dataset", "BreadcrumbList"}},
		{"docs/ar/results/index.html", "ar", siteURL + "ar/", []string{"Dataset", "BreadcrumbList"}},
		{"docs/compare/index.html", "en", siteURL, []string{"BreadcrumbList"}},
		{"docs/ar/compare/index.html", "ar", siteURL + "ar/", []string{"BreadcrumbList"}},
	} {
		s := string(pages[c.file])
		matches := ldJSONRe.FindAllStringSubmatch(s, -1)
		if len(matches) != 1 {
			t.Fatalf("%s: %d ld+json blocks, want 1", c.file, len(matches))
		}
		var items []map[string]any
		if err := json.Unmarshal([]byte(matches[0][1]), &items); err != nil {
			t.Fatalf("%s: unmarshal ld+json: %v", c.file, err)
		}
		cm := canonRe.FindStringSubmatch(s)
		if len(cm) < 2 {
			t.Fatalf("%s: missing canonical", c.file)
		}
		canonical := cm[1]
		dm := descRe.FindStringSubmatch(s)
		if len(dm) < 2 {
			t.Fatalf("%s: missing meta description", c.file)
		}
		metaDesc := html.UnescapeString(dm[1])

		var gotTypes []string
		for _, item := range items {
			typ, _ := item["@type"].(string)
			gotTypes = append(gotTypes, typ)
			if u, ok := item["url"].(string); ok && u != canonical {
				t.Errorf("%s: %s url = %q, want %q", c.file, typ, u, canonical)
			}
			switch typ {
			case "SoftwareApplication":
				if got, _ := item["description"].(string); got != metaDesc {
					t.Errorf("%s: SoftwareApplication description = %q, want %q", c.file, got, metaDesc)
				}
			case "Dataset":
				if _, has := item["license"]; has {
					t.Errorf("%s: Dataset has a license key", c.file)
				}
				if got, _ := item["dateModified"].(string); got != newestDate {
					t.Errorf("%s: Dataset dateModified = %q, want %q", c.file, got, newestDate)
				}
				if !strings.Contains(s, `<data value="`+newestDate+`"`) {
					t.Errorf("%s: missing <data value=%q> matching Dataset dateModified", c.file, newestDate)
				}
				dist, ok := item["distribution"].([]any)
				if !ok || len(dist) != measuredCount {
					t.Errorf("%s: Dataset distribution len = %d, want %d", c.file, len(dist), measuredCount)
				}
			case "BreadcrumbList":
				elems, ok := item["itemListElement"].([]any)
				if !ok || len(elems) == 0 {
					t.Errorf("%s: BreadcrumbList missing itemListElement", c.file)
					continue
				}
				for _, e := range elems {
					m, _ := e.(map[string]any)
					it, _ := m["item"].(string)
					if it != canonical && it != c.home {
						t.Errorf("%s: BreadcrumbList item = %q, want %q or %q", c.file, it, c.home, canonical)
					}
				}
			}
		}
		if !slices.Equal(gotTypes, c.wantTypes) {
			t.Errorf("%s: ld+json @types = %v, want %v", c.file, gotTypes, c.wantTypes)
		}
	}
}

func TestSitemap(t *testing.T) {
	pages := rendered(t)
	smBytes, ok := pages["docs/sitemap.xml"]
	if !ok {
		t.Fatal("docs/sitemap.xml not rendered")
	}
	type xhtmlLink struct {
		Rel      string `xml:"rel,attr"`
		Hreflang string `xml:"hreflang,attr"`
		Href     string `xml:"href,attr"`
	}
	type urlEntry struct {
		Loc     string      `xml:"loc"`
		Lastmod string      `xml:"lastmod"`
		Links   []xhtmlLink `xml:"link"`
	}
	var urlset struct {
		URLs []urlEntry `xml:"url"`
	}
	if err := xml.Unmarshal(smBytes, &urlset); err != nil {
		t.Fatalf("docs/sitemap.xml xml.Unmarshal: %v", err)
	}
	if len(urlset.URLs) != 6 {
		t.Fatalf("docs/sitemap.xml has %d <loc>, want 6", len(urlset.URLs))
	}
	allRounds, err := LoadRounds(filepath.Join(repoRoot(t), "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	var newestMeasured string
	for _, r := range allRounds {
		if r.Status == "measured" && r.Date > newestMeasured {
			newestMeasured = r.Date
		}
	}
	for _, u := range urlset.URLs {
		if u.Lastmod != newestMeasured {
			t.Errorf("docs/sitemap.xml: %s lastmod = %q, want %q", u.Loc, u.Lastmod, newestMeasured)
		}
	}
	byLoc := map[string]urlEntry{}
	for _, u := range urlset.URLs {
		byLoc[u.Loc] = u
	}
	canonRe := regexp.MustCompile(`<link rel="canonical" href="([^"]*)">`)
	altRe := regexp.MustCompile(`<link rel="alternate" hreflang="([^"]*)" href="([^"]*)">`)
	for _, f := range []string{
		"docs/index.html", "docs/ar/index.html",
		"docs/results/index.html", "docs/ar/results/index.html",
		"docs/compare/index.html", "docs/ar/compare/index.html",
	} {
		s := string(pages[f])
		cm := canonRe.FindStringSubmatch(s)
		if len(cm) < 2 {
			t.Fatalf("%s: missing canonical", f)
		}
		entry, ok := byLoc[cm[1]]
		if !ok {
			t.Errorf("docs/sitemap.xml missing loc %q for %s", cm[1], f)
			continue
		}
		wantAlts := map[string]string{}
		for _, m := range altRe.FindAllStringSubmatch(s, -1) {
			wantAlts[m[1]] = m[2]
		}
		gotAlts := map[string]string{}
		for _, l := range entry.Links {
			if l.Rel == "alternate" {
				gotAlts[l.Hreflang] = l.Href
			}
		}
		if len(gotAlts) != len(wantAlts) {
			t.Errorf("%s: sitemap alternates = %v, want %v", f, gotAlts, wantAlts)
			continue
		}
		for k, w := range wantAlts {
			if gotAlts[k] != w {
				t.Errorf("%s: sitemap alternate %s = %q, want %q", f, k, gotAlts[k], w)
			}
		}
	}

	robots, ok := pages["docs/robots.txt"]
	if !ok {
		t.Fatal("docs/robots.txt not rendered")
	}
	if !strings.Contains(string(robots), siteURL+"sitemap.xml") {
		t.Errorf("docs/robots.txt missing sitemap URL %s", siteURL+"sitemap.xml")
	}
}

func TestV2Conversion(t *testing.T) {
	pages := rendered(t)
	root := repoRoot(t)
	copies := map[string]map[string]string{}
	for _, lang := range []string{"en", "ar"} {
		c, err := loadCopy(filepath.Join(root, "docs", "benchmark", "copy."+lang+".json"))
		if err != nil {
			t.Fatalf("loadCopy(%s): %v", lang, err)
		}
		copies[lang] = c
	}

	const installSnippet = `<pre dir="ltr" tabindex="0"><code>npm i -g @pinsay/fahis &amp;&amp; fahis doctor</code></pre>`
	ctaTitleRe := regexp.MustCompile(`(?s)<section class="cta"[^>]*>.*?<h2 id="cta-title">([^<]*)</h2>`)

	for _, tc := range []struct {
		file, lang string
		installs   int
		isHome     bool
	}{
		{"docs/index.html", "en", 2, true},
		{"docs/ar/index.html", "ar", 2, true},
		{"docs/results/index.html", "en", 1, false},
		{"docs/ar/results/index.html", "ar", 1, false},
		{"docs/compare/index.html", "en", 1, false},
		{"docs/ar/compare/index.html", "ar", 1, false},
	} {
		b, ok := pages[tc.file]
		if !ok {
			t.Fatalf("%s not rendered", tc.file)
		}
		s := string(b)

		// (a) install line count
		if got := strings.Count(s, installSnippet); got != tc.installs {
			t.Errorf("%s: %d install snippets, want %d", tc.file, got, tc.installs)
		}

		// (b) CTA section with v2.cta.title h2
		m := ctaTitleRe.FindStringSubmatch(s)
		wantTitle := copies[tc.lang]["v2.cta.title"]
		if len(m) < 2 || html.UnescapeString(m[1]) != wantTitle {
			t.Errorf("%s: CTA <h2> = %v, want %q", tc.file, m, wantTitle)
		}

		// (c) second <li> in header links to GitHub repo
		hdr := between(t, tc.file, s, `<header class="top"`, "</header>")
		nav := between(t, tc.file, hdr, "<nav", "</nav>")
		lis := liRe.FindAllStringSubmatch(nav, -1)
		if len(lis) < 2 || !strings.Contains(lis[1][1], `href="https://github.com/pinsay-dev/fahis"`) {
			t.Errorf("%s: header 2nd <li> = %v, want GitHub link", tc.file, lis)
		}

		// (d) home hero has class="hero-devices"
		if tc.isHome {
			hero := between(t, tc.file, s, `<section class="hero"`, "</section>")
			if !strings.Contains(hero, `class="hero-devices"`) {
				t.Errorf("%s: hero missing class=\"hero-devices\"", tc.file)
			}
		}
	}
}

func TestV2ArabicNoMaqis(t *testing.T) {
	pages := rendered(t)
	for _, f := range []string{"docs/ar/index.html", "docs/ar/results/index.html", "docs/ar/compare/index.html"} {
		s, ok := pages[f]
		if !ok {
			t.Fatalf("%s not rendered", f)
		}
		for _, w := range []string{"مقيس", "مقيسة"} {
			if strings.Contains(string(s), w) {
				t.Errorf("%s contains %q", f, w)
			}
		}
	}
}

// TestV2CompareExplore: the #explore section on both compare pages (EN, AR): once, both upstream links, the docs link
// of its language, no digit in its text, and #coverage keeps one row per measured tool.
func TestV2CompareExplore(t *testing.T) {
	cov, err := LoadCoverage(filepath.Join("..", "..", "docs", "benchmark", "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, e := range cov.Entries {
		if e.Measured {
			rows++
		}
	}
	pages := rendered(t)
	secRe := regexp.MustCompile(`(?s)<section id="explore".*?</section>`)
	covRe := regexp.MustCompile(`(?s)<section id="coverage".*?</section>`)
	tagRe := regexp.MustCompile(`(?s)<[^>]*>`)
	digitRe := regexp.MustCompile(`[0-9٠-٩۰-۹]`)
	for _, c := range []struct{ file, lang string }{
		{"docs/compare/index.html", "en"},
		{"docs/ar/compare/index.html", "ar"},
	} {
		s := string(pages[c.file])
		if n := strings.Count(s, `id="explore"`); n != 1 {
			t.Fatalf("%s: %d id=\"explore\", want 1", c.file, n)
		}
		sec := secRe.FindString(s)
		for _, want := range []string{
			`href="https://github.com/pierridotite/mobile-agent-testers"`,
			`href="https://github.com/pierridotite/explore-compile-replay"`,
			`href="https://github.com/pinsay-dev/fahis/blob/main/docs/` + c.lang + `/ecr-replay.md"`,
		} {
			if !strings.Contains(sec, want) {
				t.Errorf("%s: #explore missing %s", c.file, want)
			}
		}
		text := html.UnescapeString(tagRe.ReplaceAllString(sec, " "))
		if d := digitRe.FindString(text); d != "" {
			t.Errorf("%s: #explore text has digit %q", c.file, d)
		}
		if n := strings.Count(covRe.FindString(s), `<tr data-entry=`); n != rows {
			t.Errorf("%s: #coverage has %d rows, want %d", c.file, n, rows)
		}
	}
}
