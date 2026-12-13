package benchsite_test

// qa's acceptance tests for 2026-12-09-fahis-site-v2 (PLAN.md § Acceptance criteria AC1–AC8): the v2 pages (home,
// results, compare; English and Arabic) and the v1 page kept as a backup under /v1/. They read the committed files
// only, like the rest of this package; browser behaviour (requests, fonts, widths, focus, axe, popovers) is in
// ./browser/site-v2.spec.mjs. The v1 page is the reference for "nothing removed": the older tests in this package
// check v1 against the round data, so every v2 number and table is compared with v1's.

import (
	"encoding/json"
	"html"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/testspec"
)

const repoURL = "https://github.com/pinsay-dev/fahis"

// v2Page is one generated v2 page.
type v2Page struct {
	name, lang, kind string // kind: home, results, compare
	src              string
}

// v2Files maps kind → language → file.
var v2Files = map[string]map[string]string{
	"home":    {"en": "docs/index.html", "ar": "docs/ar/index.html"},
	"results": {"en": "docs/results/index.html", "ar": "docs/ar/results/index.html"},
	"compare": {"en": "docs/compare/index.html", "ar": "docs/ar/compare/index.html"},
}

var v2Kinds = []string{"home", "results", "compare"}

// v2URL is each page's published URL.
func v2URL(kind, lang string) string {
	u := pagesURL
	if lang == "ar" {
		u += "ar/"
	}
	if kind != "home" {
		u += kind + "/"
	}
	return u
}

func v2Pages(t *testing.T, root string) []v2Page {
	t.Helper()
	var out []v2Page
	for _, k := range v2Kinds {
		for _, l := range []string{"en", "ar"} {
			f := v2Files[k][l]
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(f))); err != nil {
				t.Errorf("v2 page %s is not generated (%v)", f, err)
				continue
			}
			out = append(out, v2Page{f, l, k, readFile(t, root, f)})
		}
	}
	return out
}

func v2Of(ps []v2Page, kind, lang string) (v2Page, bool) {
	for _, p := range ps {
		if p.kind == kind && p.lang == lang {
			return p, true
		}
	}
	return v2Page{}, false
}

func loadCopy(t *testing.T, root, lang string) map[string]string {
	t.Helper()
	var m map[string]string
	if err := json.Unmarshal([]byte(readFile(t, root, "docs/benchmark/copy."+lang+".json")), &m); err != nil {
		t.Fatalf("copy.%s.json: %v", lang, err)
	}
	return m
}

var (
	reHrefLike = regexp.MustCompile(`\s(href|src|srcset)="([^"]*)"`)
	reIDAttr   = regexp.MustCompile(`\sid="([^"]*)"`)
	reSample   = regexp.MustCompile(`(?s)<pre\b[^>]*class="sample"[^>]*>.*?</pre>`)
	// reSampleFile is a file name in the AI-authoring sample viewer; reV2Setup the setup values shown only on v2.
	reSampleFile = regexp.MustCompile(`(?s)<code\b[^>]*class="sample-file"[^>]*>.*?</code>`)
	reV2Setup    = regexp.MustCompile(`^ai\.(agent|app)\.[a-z]+$|^ai\.tool\.[a-z0-9-]+\.version$|^ai\.sample$`)
	reStyleAttr  = regexp.MustCompile(`\sstyle="([^"]*)"`)
	reArabic     = regexp.MustCompile(`[\x{0600}-\x{06FF}]`)
	reLinkTag    = regexp.MustCompile(`(?i)<link\b[^>]*>`)
	reAnchor     = regexp.MustCompile(`(?s)<a\b[^>]*>.*?</a>`)
)

// resolve turns a relative href of the page docs/.../index.html into a repo-relative file and fragment.
// External (scheme) links return ok=false.
func resolve(pageRel, href string) (file, frag string, ok bool) {
	if strings.Contains(href, ":") && !strings.HasPrefix(href, "#") {
		return "", "", false
	}
	p, f, _ := strings.Cut(href, "#")
	p, _, _ = strings.Cut(p, "?")
	if p == "" {
		return pageRel, f, true
	}
	target := path.Join(path.Dir(pageRel), p)
	if strings.HasSuffix(p, "/") || p == "." || p == ".." {
		target += "/index.html"
	}
	return target, f, true
}

// checkLinks checks every relative href/src/srcset of a page: the target exists under docs/, and a fragment names
// an id in the target. Links into this repo on GitHub (blob/tree main) must name an existing path.
func checkLinks(t *testing.T, root, pageRel, src string) {
	t.Helper()
	for _, m := range reHrefLike.FindAllStringSubmatch(src, -1) {
		vals := []string{m[2]}
		if m[1] == "srcset" {
			vals = nil
			for _, part := range strings.Split(m[2], ",") {
				if f := strings.Fields(part); len(f) > 0 {
					vals = append(vals, f[0])
				}
			}
		}
		for _, v := range vals {
			v = strings.ReplaceAll(v, "&amp;", "&")
			if strings.HasPrefix(v, repoURL+"/blob/main/") || strings.HasPrefix(v, repoURL+"/tree/main/") {
				rel := strings.TrimPrefix(strings.TrimPrefix(v, repoURL+"/blob/main/"), repoURL+"/tree/main/")
				rel, frag, _ := strings.Cut(rel, "#")
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
					t.Errorf("%s: %s names %s, which is not in the repo", pageRel, v, rel)
				} else if frag != "" && strings.HasSuffix(rel, ".md") && !regexp.MustCompile(`^L\d`).MatchString(frag) {
					if !githubSlugs(readFile(t, root, rel))[frag] {
						t.Errorf("%s: %s: %s has no heading #%s", pageRel, v, rel, frag)
					}
				}
				continue
			}
			file, frag, ok := resolve(pageRel, v)
			if !ok {
				continue
			}
			if !strings.HasPrefix(file, "docs/") {
				t.Errorf("%s: %s=%q leaves docs/ (%s)", pageRel, m[1], v, file)
				continue
			}
			b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
			if err != nil {
				t.Errorf("%s: %s=%q: %s does not exist", pageRel, m[1], v, file)
				continue
			}
			if frag != "" && !strings.Contains(string(b), ` id="`+frag+`"`) {
				t.Errorf("%s: %s=%q: %s has no id=%q", pageRel, m[1], v, file, frag)
			}
		}
	}
	// In-page references by id.
	ids := map[string]bool{}
	for _, m := range reIDAttr.FindAllStringSubmatch(src, -1) {
		ids[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`\s(popovertarget|aria-controls|aria-labelledby|aria-describedby|for)="([^"]*)"`).FindAllStringSubmatch(src, -1) {
		for _, id := range strings.Fields(m[2]) {
			if !ids[id] {
				t.Errorf("%s: %s=%q names no id on the page", pageRel, m[1], id)
			}
		}
	}
}

// linksTo returns the anchors of fragment whose relative href resolves (from pageRel) to file.
func linksTo(fragment, pageRel, file string) []string {
	var out []string
	for _, a := range reAnchor.FindAllString(fragment, -1) {
		href := openTagAttrs(a)["href"]
		if f, _, ok := resolve(pageRel, href); ok && f == file {
			out = append(out, a)
		}
	}
	return out
}

// scopedMetrics splits a page's metrics into those outside any results article (the headline round's) and those
// of each article.round (keyed by its round id), as id → set of values.
func scopedMetrics(src string) (outside map[string]map[string]bool, perRound map[string]map[string]map[string]bool) {
	add := func(m map[string]map[string]bool, ms []metric) {
		for _, x := range ms {
			if m[x.id] == nil {
				m[x.id] = map[string]bool{}
			}
			m[x.id][x.value] = true
		}
	}
	outside = map[string]map[string]bool{}
	perRound = map[string]map[string]map[string]bool{}
	rest := src
	for _, art := range elements(src, `<article\b[^>]*class="round"`) {
		id := strings.TrimPrefix(openTagAttrs(art)["id"], "round-")
		perRound[id] = map[string]map[string]bool{}
		add(perRound[id], metrics(art))
		rest = strings.Replace(rest, art, " ", 1)
	}
	add(outside, metrics(rest))
	return outside, perRound
}

// liTexts returns the visible text of each <li> of the first list matching openTag in fragment.
func liTexts(fragment, openTag string) []string {
	ls := elements(fragment, openTag)
	if len(ls) == 0 {
		return nil
	}
	var out []string
	for _, li := range elements(ls[0], `<li\b`) {
		out = append(out, text(li))
	}
	return out
}

func h3Texts(fragment string) []string {
	var out []string
	for _, h := range elements(fragment, `<h3\b`) {
		out = append(out, text(h))
	}
	return out
}

func metricKeys(ms []metric) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.id+"="+m.value)
	}
	sort.Strings(out)
	return out
}

func idOrder(src string, ids ...string) []int {
	var out []int
	for _, id := range ids {
		out = append(out, strings.Index(src, id))
	}
	return out
}

func TestQASiteV2(t *testing.T) {
	root := repoRoot(t)
	v1 := pages(t, root) // en, ar
	v1Of := map[string]page{"en": v1[0], "ar": v1[1]}
	ps := v2Pages(t, root)
	copies := map[string]map[string]string{"en": loadCopy(t, root, "en"), "ar": loadCopy(t, root, "ar")}
	cov := loadCoverage(t, root)

	t.Run("site-v2 AC1 — v1 kept at /v1/ and /ar/v1/: noindex, own canonical, switch between the v1 pages, own script and CSS", func(t *testing.T) {
		for _, f := range []string{"docs/site/site.css", "docs/site/site.js", "docs/site/icons.svg"} {
			if _, err := os.Stat(filepath.Join(root, f)); err != nil {
				t.Errorf("v1 asset %s is gone", f)
			}
		}
		for _, p := range v1 {
			canon := map[string]string{"en": pagesURL + "v1/", "ar": pagesURL + "ar/v1/"}[p.lang]
			sw := map[string]string{"en": "../ar/v1/", "ar": "../../v1/?lang=en"}[p.lang]
			base := map[string]string{"en": "../", "ar": "../../"}[p.lang]
			for _, want := range []string{
				`<meta name="robots" content="noindex">`,
				`<link rel="canonical" href="` + canon + `">`,
				`<meta property="og:url" content="` + canon + `">`,
				`href="` + base + `site/site.css"`,
				`src="` + base + `site/site.js"`,
			} {
				if !strings.Contains(p.src, want) {
					t.Errorf("%s: lacks %s", p.name, want)
				}
			}
			a := elements(p.src, `<a\b[^>]*class="[^"]*lang-switch`)
			if len(a) == 0 || openTagAttrs(a[0])["href"] != sw || openTagAttrs(a[0])["id"] != "lang-switch" {
				t.Errorf("%s: language switch is not a#lang-switch href=%q (the Arabic-browser redirect follows it)", p.name, sw)
			} else if f, _, _ := resolve(p.name, sw); f != map[string]string{"en": v1AR, "ar": v1EN}[p.lang] {
				t.Errorf("%s: language switch resolves to %s, not the other v1 page", p.name, f)
			}
			if n := strings.Count(p.src, "<script"); n != 1 {
				t.Errorf("%s: %d <script> tags, v1 keeps exactly its own one", p.name, n)
			}
			checkLinks(t, root, p.name, p.src)
		}
		js := readFile(t, root, "docs/site/site.js")
		if !strings.Contains(js, "lang-switch") || strings.Contains(js, "location.replace('ar/'") {
			t.Error("docs/site/site.js: the Arabic-browser redirect must follow #lang-switch (to ar/v1/), not 'ar/'")
		}
		// v1's own content checks are the moved 2026-12-05 / coverage-unknowns / site-readable tests of this package;
		// the byte diff against main 3066c0d is a hand-off step (QA-PLAN § By hand).
	})

	// Changed on purpose by 2026-12-13-fahis-benchmark-growth-review (F4): v2 footers no longer link v1 (growth-review AC6).
	t.Run("site-v2 AC2 — v2 is the site root, the READMEs lead to it, no v2 footer links v1 any more", func(t *testing.T) {
		if !strings.Contains(readFile(t, root, "README.md"), pagesURL+"ar/") {
			t.Errorf("README.md no longer links %sar/", pagesURL)
		}
		if !strings.Contains(readFile(t, root, "README.en.md"), pagesURL) {
			t.Errorf("README.en.md no longer links %s", pagesURL)
		}
		for _, p := range ps {
			if strings.Contains(p.src, "site/site.js") || strings.Contains(p.src, "site/site.css") {
				t.Errorf("%s: still uses v1's site.js/site.css", p.name)
			}
			if strings.Contains(p.src, `name="robots"`) {
				t.Errorf("%s: a v2 page carries a robots meta (only v1 is noindex)", p.name)
			}
			canon := v2URL(p.kind, p.lang)
			if !strings.Contains(p.src, `<link rel="canonical" href="`+canon+`">`) {
				t.Errorf("%s: canonical is not %s", p.name, canon)
			}
			foot := elements(p.src, `<footer\b`)
			if len(foot) != 1 {
				t.Errorf("%s: %d footers, want 1", p.name, len(foot))
				continue
			}
			v1File := map[string]string{"en": v1EN, "ar": v1AR}[p.lang]
			if ls := linksTo(foot[0], p.name, v1File); len(ls) != 0 {
				t.Errorf("%s: footer still links %s", p.name, v1File)
			}
		}
	})

	t.Run("site-v2 AC3 — home page: header, hero with YAML sample, numbers, why, how, not-ahead, compare, call to action, footer", func(t *testing.T) {
		sample := strings.TrimRight(strings.ReplaceAll(readFile(t, root, "docs/benchmark/sample.fahis.yaml"), "\r\n", "\n"), "\n")
		for _, lang := range []string{"en", "ar"} {
			p, ok := v2Of(ps, "home", lang)
			if !ok {
				continue
			}
			c := copies[lang]
			old := v1Of[lang]
			// Header: logo, Benchmark, GitHub, Compare, Docs, language switch, in this order (GitHub second since
			// 2026-12-13-fahis-benchmark-growth-review F9: the phone header shows the first two).
			hdr := elements(p.src, `<header\b`)
			if len(hdr) == 0 {
				t.Errorf("%s: no <header>", p.name)
				continue
			}
			h := hdr[0]
			pos := func(what string, a []string) int {
				if len(a) != 1 {
					t.Errorf("%s: header has %d %s links, want 1", p.name, len(a), what)
					return -1
				}
				return strings.Index(h, a[0])
			}
			var logo []string
			for _, a := range reAnchor.FindAllString(h, -1) {
				// The Arabic logo's alt is «فاحِص (Fahis)» since 2026-12-13-fahis-benchmark-growth-review F14 (T03).
				if strings.Contains(a, "<img") && regexp.MustCompile(`alt="[^"]*\bFahis\b[^"]*"`).MatchString(a) {
					logo = append(logo, a)
				}
			}
			docs := repoURL + "/blob/main/docs/" + lang + "/quick-start.md"
			order := []int{
				pos("logo", logo),
				pos("Benchmark (results page)", linksTo(h, p.name, v2Files["results"][lang])),
				pos("GitHub", regexp.MustCompile(`(?s)<a\b[^>]*href="`+regexp.QuoteMeta(repoURL)+`"[^>]*>.*?</a>`).FindAllString(h, -1)),
				pos("Compare", linksTo(h, p.name, v2Files["compare"][lang])),
				pos("Docs ("+docs+")", regexp.MustCompile(`(?s)<a\b[^>]*href="`+regexp.QuoteMeta(docs)+`"[^>]*>.*?</a>`).FindAllString(h, -1)),
				pos("language switch", elements(h, `<a\b[^>]*class="[^"]*lang-switch`)),
			}
			if !sort.IntsAreSorted(order) || slicesContains(order, -1) {
				t.Errorf("%s: header order logo, Benchmark, GitHub, Compare, Docs, language switch: positions %v", p.name, order)
			}
			for _, k := range []string{"v2.nav.benchmark", "v2.nav.compare", "v2.nav.docs"} {
				if !strings.Contains(text(h), text(c[k])) {
					t.Errorf("%s: header lacks %q", p.name, c[k])
				}
			}

			// Section order.
			mains := elements(p.src, `<main\b`)
			if len(mains) != 1 {
				t.Errorf("%s: %d <main>, want 1", p.name, len(mains))
				continue
			}
			mn := mains[0]
			ord := idOrder(mn, `<section class="hero"`, `<section id="numbers"`, `<section id="why"`, `<section id="how"`,
				`<section id="not-ahead"`, `<section id="compare"`, `<section class="cta"`)
			if !sort.IntsAreSorted(ord) || slicesContains(ord, -1) {
				t.Errorf("%s: main sections not in the order hero, #numbers, #why, #how, #not-ahead, #compare, cta: %v", p.name, ord)
			}
			if strings.Index(p.src, "<footer") < strings.Index(p.src, "</main>") {
				t.Errorf("%s: footer is not after main", p.name)
			}

			// Hero: one h1, one paragraph, two links (Get started → quick start, See the benchmark → #numbers), YAML sample.
			if n := strings.Count(p.src, "<h1"); n != 1 {
				t.Errorf("%s: %d <h1>, want 1", p.name, n)
			}
			heroes := elements(mn, `<section\b[^>]*class="hero"`)
			if len(heroes) == 0 {
				continue
			}
			hero := heroes[0]
			figs := elements(hero, `<figure\b`)
			heroText := hero
			for _, f := range figs {
				heroText = strings.Replace(heroText, f, " ", 1)
			}
			// The install line and the devices line (2026-12-13 growth review F6, F8) are checked in growth-review AC12/AC13.
			for _, f := range elements(heroText, `<div\b[^>]*class="install"`) {
				heroText = strings.Replace(heroText, f, " ", 1)
			}
			for _, f := range elements(heroText, `<p\b[^>]*class="hero-devices"`) {
				heroText = strings.Replace(heroText, f, " ", 1)
			}
			if !strings.Contains(heroText, "<h1") {
				t.Errorf("%s: the h1 is not in the hero", p.name)
			}
			prose := 0
			for _, para := range elements(heroText, `<p\b`) {
				if !strings.Contains(para, "<a") {
					prose++
				}
			}
			if prose != 1 {
				t.Errorf("%s: hero has %d text paragraphs, want 1", p.name, prose)
			}
			as := reAnchor.FindAllString(heroText, -1)
			if len(as) != 2 {
				t.Errorf("%s: hero has %d links, want 2", p.name, len(as))
			} else {
				if href := openTagAttrs(as[0])["href"]; href != docs || text(as[0]) != text(c["v2.hero.start"]) {
					t.Errorf("%s: first hero link %q → %q, want %q → %s", p.name, text(as[0]), href, c["v2.hero.start"], docs)
				}
				if href := openTagAttrs(as[1])["href"]; href != "#numbers" || text(as[1]) != text(c["v2.hero.numbers"]) {
					t.Errorf("%s: second hero link %q → %q, want %q → #numbers", p.name, text(as[1]), href, c["v2.hero.numbers"])
				}
			}
			pres := elements(hero, `<pre\b[^>]*class="sample"`)
			if len(pres) != 1 {
				t.Errorf("%s: hero has %d <pre>, want the one YAML sample", p.name, len(pres))
			} else {
				a := openTagAttrs(pres[0])
				if a["class"] != "sample" || a["dir"] != "ltr" {
					t.Errorf("%s: the sample is not pre.sample dir=ltr: %v", p.name, a)
				}
				got := strings.TrimRight(htmlText(pres[0]), "\n")
				if got != sample {
					t.Errorf("%s: the YAML sample on the page differs from docs/benchmark/sample.fahis.yaml:\n%s", p.name, got)
				}
			}

			// #numbers: one chart of 6 bars (Arabic text matching, with Appium since 2026-12-13-fahis-benchmark-growth-review
			// F3), three big figures, the round line, a link to results.
			num := element(mn, "numbers")
			charts := elements(num, `<figure\b[^>]*class="chart"`)
			if len(charts) != 1 {
				t.Errorf("%s: #numbers has %d charts, want 1", p.name, len(charts))
			} else {
				bars := elements(charts[0], `<li\b[^>]*class="bar`)
				if len(bars) != 6 {
					t.Errorf("%s: the chart has %d bars, want 6", p.name, len(bars))
				}
				var ids []string
				for _, b := range bars {
					ms := metrics(b)
					if len(ms) != 1 {
						t.Errorf("%s: a bar shows %d data values, want 1: %s", p.name, len(ms), text(b))
						continue
					}
					ids = append(ids, ms[0].id)
					checkBarWidth(t, p.name, b, ms[0].value)
				}
				sort.Strings(ids)
				if want := []string{"arabic.appium-regex.total", "arabic.appium.total", "arabic.espresso.total", "arabic.fahis.total", "arabic.maestro-regex.total", "arabic.maestro.total"}; strings.Join(ids, " ") != strings.Join(want, " ") {
					t.Errorf("%s: chart bars %v, want Fahis, Espresso, Maestro, Appium and Maestro and Appium with a hand-written regex (%v)", p.name, ids, want)
				}
			}
			stats := elements(num, `<li\b[^>]*class="stat"`)
			if len(stats) != 3 {
				t.Errorf("%s: #numbers has %d big figures, want 3", p.name, len(stats))
			}
			for _, s := range stats {
				if len(metrics(s)) == 0 {
					t.Errorf("%s: big figure without a data value: %s", p.name, text(s))
				}
			}
			rl := elements(num, `<p\b[^>]*class="round-line"`)
			if len(rl) != 1 || len(metrics(rl[0])) == 0 {
				t.Errorf("%s: #numbers has no round line with its round's data", p.name)
			}
			if len(linksTo(num, p.name, v2Files["results"][lang])) == 0 {
				t.Errorf("%s: #numbers has no link to the results page", p.name)
			}

			// #why: v1's four capabilities, the third replaced by v2.cap.replay since
			// 2026-12-13-fahis-benchmark-growth-review F19 (T06), the second by
			// v2.cap.platforms since CEO Amendment 1 (T09).
			why := liTexts(element(mn, "why"), `<ul\b`)
			oldCaps := liTexts(old.src, `<ul\b[^>]*class="caps"`)
			if len(oldCaps) == 4 {
				oldCaps[1] = text(c["v2.cap.platforms.title"]) + " " + text(c["v2.cap.platforms.text"])
				oldCaps[2] = text(c["v2.cap.replay.title"]) + " " + text(c["v2.cap.replay.text"])
			}
			if c["v2.cap.platforms.title"] == "" || c["v2.cap.platforms.text"] == "" {
				t.Errorf("%s: copy lacks v2.cap.platforms.title/text", p.name)
			}
			if len(why) != 4 || strings.Join(why, "|") != strings.Join(oldCaps, "|") {
				t.Errorf("%s: #why items %q, want v1's capabilities with v2.cap.platforms second and v2.cap.replay third %q", p.name, why, oldCaps)
			}

			// #how: four numbered static steps, v1's titles.
			how := element(mn, "how")
			ols := elements(how, `<ol\b`)
			if len(ols) != 1 || len(elements(ols[0], `<li\b`)) != 4 {
				t.Errorf("%s: #how is not one <ol> of 4 steps", p.name)
			}
			if strings.Contains(how, "<button") {
				t.Errorf("%s: #how has controls; v2 steps are static", p.name)
			}
			if got, want := h3Texts(how), h3Texts(element(old.src, "how")); strings.Join(got, "|") != strings.Join(want, "|") {
				t.Errorf("%s: #how steps %q, want v1's %q", p.name, got, want)
			}

			// #not-ahead: five limits since 2026-12-13-fahis-benchmark-growth-review (F1 adds TV, F3 quotes the home round
			// with Appium): v2 keys for the items whose numbers changed, v1's own text for the two that did not; one link each.
			na := element(mn, "not-ahead")
			items := elements(na, `<li\b`)
			oldItems := elements(element(old.src, "limits"), `<li\b`)
			naKeys := []string{"v2.limits.speed", "v2.limits.authoring", "v2.limits.resources", "v2.limits.tv", "limits.devices"}
			if len(items) != len(naKeys) {
				t.Errorf("%s: #not-ahead has %d items, want %d", p.name, len(items), len(naKeys))
			} else {
				for i, k := range naKeys {
					if got, want := strings.Join(h3Texts(items[i]), ""), text(c[k+".title"]); got != want {
						t.Errorf("%s: #not-ahead item %d title %q, want %s.title %q", p.name, i+1, got, k, want)
					}
					if n := len(reAnchor.FindAllString(items[i], -1)); n != 1 {
						t.Errorf("%s: #not-ahead item %d has %d links, want 1", p.name, i+1, n)
					}
					if strings.HasPrefix(k, "limits.") {
						for _, o := range oldItems {
							if strings.Join(h3Texts(o), "") == text(c[k+".title"]) && text(o) != text(items[i]) {
								t.Errorf("%s: #not-ahead %s reads %q, v1 %q", p.name, k, text(items[i]), text(o))
							}
						}
					}
				}
			}

			// #compare: 4 tools × 5 columns from coverage.json, and a link to the compare page.
			cmp := element(mn, "compare")
			tools := []string{"fahis", "espresso", "maestro", "appium"}
			attrsWant := []string{"needs_source", "ios", "smart_tv", "arabic_rtl", "ai_mcp"}
			heads := elements(cmp, `<thead\b`)
			if len(heads) != 1 {
				t.Errorf("%s: #compare has no table head", p.name)
			} else {
				var got, want []string
				for _, th := range elements(heads[0], `<th\b`) {
					got = append(got, text(th))
				}
				want = append(want, text(c["cov.tool"]))
				for _, a := range attrsWant {
					want = append(want, text(c["cov.attr."+a]))
				}
				if strings.Join(got, "|") != strings.Join(want, "|") {
					t.Errorf("%s: matrix columns %q, want %q", p.name, got, want)
				}
			}
			rows := elements(strings.Join(elements(cmp, `<tbody\b`), ""), `<tr\b`)
			if len(rows) != 4 {
				t.Errorf("%s: matrix has %d rows, want 4", p.name, len(rows))
			}
			for i, r := range rows {
				if i >= len(tools) {
					break
				}
				var entryName string
				cells := map[string]string{}
				for _, e := range cov.Entries {
					if e.ID == tools[i] {
						entryName = e.Name
						for k, v := range e.Cells {
							cells[k] = v.Value
						}
					}
				}
				if th := elements(r, `<th\b`); lang == "en" && (len(th) != 1 || text(th[0]) != entryName) {
					t.Errorf("%s: matrix row %d is not %s", p.name, i+1, entryName)
				}
				tds := elements(r, `<td\b`)
				if len(tds) != 5 {
					t.Errorf("%s: matrix row %s has %d cells, want 5", p.name, tools[i], len(tds))
					continue
				}
				for j, td := range tds {
					if got, want := openTagAttrs(td)["data-value"], cells[attrsWant[j]]; got != want {
						t.Errorf("%s: matrix %s × %s = %q, coverage.json says %q", p.name, tools[i], attrsWant[j], got, want)
					}
					if text(td) == "" {
						t.Errorf("%s: matrix %s × %s has no visible text", p.name, tools[i], attrsWant[j])
					}
				}
			}
			if len(linksTo(cmp, p.name, v2Files["compare"][lang])) == 0 {
				t.Errorf("%s: #compare has no link to the compare page", p.name)
			}

			// Closing call to action.
			cta := elements(mn, `<section\b[^>]*class="cta"`)
			if len(cta) != 1 || !strings.Contains(cta[0], "<h2") || len(reAnchor.FindAllString(cta[0], -1)) == 0 {
				t.Errorf("%s: no closing call to action (h2 and a link)", p.name)
			}
		}
	})

	// "No script" allows the JSON-LD data blocks since 2026-12-13-fahis-benchmark-growth-review (PLAN D6, growth-review AC10).
	t.Run("site-v2 AC4 — fast: no script, home pages ≤ 40000 bytes, v2.css ≤ 16000 bytes, nothing from another host, no motion over 0.2 s", func(t *testing.T) {
		for _, p := range ps {
			if strings.Contains(withoutLD(p.src), "<script") {
				t.Errorf("%s: has a <script> other than JSON-LD", p.name)
			}
			if strings.Contains(p.src, "<style") {
				t.Errorf("%s: has a <style> element", p.name)
			}
			if p.kind == "home" && len(p.src) > 40000 {
				t.Errorf("%s: %d bytes, budget 40000", p.name, len(p.src))
			}
			sheets := 0
			for _, l := range reLinkTag.FindAllString(p.src, -1) {
				a := openTagAttrs(l)
				switch strings.ToLower(a["rel"]) {
				case "canonical", "alternate", "preload":
					continue
				case "stylesheet":
					sheets++
					base := map[string]string{"docs/index.html": "", "docs/ar/index.html": "../"}[p.name]
					if p.kind != "home" {
						base = map[string]string{"en": "../", "ar": "../../"}[p.lang]
					}
					if a["href"] != base+"site/v2.css" {
						t.Errorf("%s: stylesheet %q, want only %ssite/v2.css", p.name, a["href"], base)
					}
				}
				if strings.Contains(a["href"], "//") {
					t.Errorf("%s: <link> loads from another host: %s", p.name, l)
				}
			}
			if sheets != 1 {
				t.Errorf("%s: %d stylesheets, want 1 (site/v2.css)", p.name, sheets)
			}
			for _, m := range reHrefLike.FindAllStringSubmatch(p.src, -1) {
				if m[1] != "href" && strings.Contains(m[2], "//") {
					t.Errorf("%s: %s=%q loads from another host", p.name, m[1], m[2])
				}
			}
			for _, m := range reStyleAttr.FindAllStringSubmatch(p.src, -1) {
				if !regexp.MustCompile(`^--v:[0-9.]+;?$`).MatchString(m[1]) {
					t.Errorf("%s: inline style %q (only a bar's --v is allowed)", p.name, m[1])
				}
			}
		}
		css := readFile(t, root, "docs/site/v2.css")
		if len(css) > 16000 {
			t.Errorf("docs/site/v2.css: %d bytes, budget 16000", len(css))
		}
		if strings.Contains(css, "@import") {
			t.Error("docs/site/v2.css has an @import")
		}
		for _, m := range regexp.MustCompile(`url\(\s*["']?([^"')]*)["']?\s*\)`).FindAllStringSubmatch(css, -1) {
			u := m[1]
			if !strings.HasPrefix(u, "fonts/") || strings.Contains(u, "..") {
				t.Errorf("docs/site/v2.css url(%q): only the site's own fonts/", u)
			} else if _, err := os.Stat(filepath.Join(root, "docs/site", filepath.FromSlash(u))); err != nil {
				t.Errorf("docs/site/v2.css url(%q): docs/site/%s does not exist", u, u)
			}
		}
		// Every @font-face is limited to Arabic letters (unicode-range), so an English page never needs a font file.
		for _, ff := range regexp.MustCompile(`(?s)@font-face\s*\{[^}]*\}`).FindAllString(css, -1) {
			if !strings.Contains(ff, "unicode-range") {
				t.Errorf("docs/site/v2.css: @font-face without unicode-range: %s", ff)
			}
		}
		for _, m := range regexp.MustCompile(`(?i)(transition|animation)(-duration)?\s*:\s*([^;}]*)`).FindAllStringSubmatch(css, -1) {
			for _, d := range regexp.MustCompile(`(\d*\.?\d+)(ms|s)\b`).FindAllStringSubmatch(m[3], -1) {
				v, _ := strconv.ParseFloat(d[1], 64)
				if d[2] == "ms" {
					v /= 1000
				}
				if v > 0.2 {
					t.Errorf("docs/site/v2.css: %s: %s lasts %gs, budget 0.2 s", m[1], m[3], v)
				}
			}
		}
		if regexp.MustCompile(`@keyframes`).MatchString(css) {
			t.Error("docs/site/v2.css defines @keyframes (no animation on v2)")
		}
	})

	t.Run("site-v2 AC5 — results and compare pages hold every v1 table, condition, verdict item, method, planned round and coverage detail", func(t *testing.T) {
		for _, lang := range []string{"en", "ar"} {
			old := v1Of[lang]
			res, ok := v2Of(ps, "results", lang)
			if ok {
				// Rounds: same articles, panels, tables (captions and numbers); tables in a closed <details>.
				for _, art := range elements(old.src, `<article\b[^>]*class="round"`) {
					id := openTagAttrs(art)["id"]
					nu := element(res.src, id)
					if nu == "" {
						t.Errorf("%s: no article #%s (v1 has it)", res.name, id)
						continue
					}
					rid := strings.TrimPrefix(id, "round-")
					var oldPanels, newPanels []string
					for _, pn := range elements(art, `<section\b[^>]*role="tabpanel"`) {
						oldPanels = append(oldPanels, strings.TrimPrefix(openTagAttrs(pn)["id"], "panel-"+rid+"-"))
					}
					for _, pn := range elements(nu, `<section\b[^>]*class="panel"`) {
						newPanels = append(newPanels, strings.TrimPrefix(openTagAttrs(pn)["id"], "r-"+rid+"-"))
					}
					if strings.Join(oldPanels, " ") != strings.Join(newPanels, " ") {
						t.Errorf("%s: #%s panels %v, v1 %v", res.name, id, newPanels, oldPanels)
					}
					ot, nt := elements(art, `<table\b`), elements(nu, `<table\b`)
					if len(ot) != len(nt) {
						t.Errorf("%s: #%s has %d tables, v1 %d", res.name, id, len(nt), len(ot))
					}
					capsOf := func(ts []string) []string {
						var out []string
						for _, tb := range ts {
							for _, c := range elements(tb, `<caption\b`) {
								out = append(out, text(c))
							}
						}
						sort.Strings(out)
						return out
					}
					if a, b := capsOf(nt), capsOf(ot); strings.Join(a, "|") != strings.Join(b, "|") {
						t.Errorf("%s: #%s table captions differ from v1:\n v2 %q\n v1 %q", res.name, id, a, b)
					}
					if a, b := metricKeys(metrics(strings.Join(nt, ""))), metricKeys(metrics(strings.Join(ot, ""))); strings.Join(a, " ") != strings.Join(b, " ") {
						t.Errorf("%s: #%s table numbers differ from v1 (%d vs %d values)", res.name, id, len(a), len(b))
					}
					for _, tb := range nt {
						d := strings.LastIndex(nu[:strings.Index(nu, tb)], "<details")
						if d < 0 || strings.LastIndex(nu[:strings.Index(nu, tb)], "</details>") > d {
							t.Errorf("%s: #%s: a table is not inside <details>", res.name, id)
							break
						}
					}
					for _, det := range elements(nu, `<details\b`) {
						if slices.Contains(strings.Fields(openTagAttrs(det)["class"]), "sample-tool") {
							continue // the AI-authoring sample viewer: all samples shown side by side (PLAN B6), checked in ai-authoring AC26
						}
						if _, open := attrs(reOpenTag.FindStringSubmatch(det)[2])["open"]; open || regexp.MustCompile(`<details\b[^>]*\sopen[\s>]`).MatchString(det) {
							t.Errorf("%s: #%s: a <details> is open at load (detail is one click away)", res.name, id)
						}
					}
					if v := openTagAttrs(art)["id"]; v != "" && !strings.Contains(nu, "<h3") {
						t.Errorf("%s: #%s has no round heading", res.name, id)
					}
				}
				// Conditions: as many as v1 (since 2026-12-13-fahis-benchmark-growth-review the v2 ones quote the home round
				// and name each round's version: growth-review AC3).
				if a, b := liTexts(element(res.src, "conditions"), `<ul\b`), liTexts(element(old.src, "conditions"), `<ul\b`); len(b) == 0 || len(a) != len(b) {
					t.Errorf("%s: #conditions has %d items, v1 %d", res.name, len(a), len(b))
				}
				// Ahead / not ahead: the v2 lists of 2026-12-13-fahis-benchmark-growth-review (PLAN D3, T08: v2.limits.authoring); the strengths authoring and
				// devices items keep v1's keys and so v1's full text.
				verdict := element(res.src, "verdict")
				lists := elements(verdict, `<ul\b[^>]*class="points"`)
				vKeys := [][]string{
					{"v2.strengths.arabic", "v2.strengths.reliability", "v2.strengths.breaks", "v2.strengths.host", "strengths.authoring"},
					{"v2.limits.speed", "v2.limits.authoring", "v2.limits.resources", "v2.limits.tv", "limits.devices"},
				}
				if len(lists) != 2 {
					t.Errorf("%s: #verdict has %d lists, want 2", res.name, len(lists))
				} else {
					for i, keys := range vKeys {
						lis := elements(lists[i], `<li\b`)
						if len(lis) != len(keys) {
							t.Errorf("%s: #verdict list %d has %d items, want %d", res.name, i+1, len(lis), len(keys))
							continue
						}
						for j, k := range keys {
							if got, want := text(strings.Join(elements(lis[j], `<h4\b`), "")), text(copies[lang][k+".title"]); got != want {
								t.Errorf("%s: #verdict list %d item %d title %q, want %s.title %q", res.name, i+1, j+1, got, k, want)
							}
							if strings.HasPrefix(k, "v2.") {
								continue
							}
							sec := map[int]string{0: "strengths", 1: "limits"}[i]
							found := false
							for _, li := range elements(element(old.src, sec), `<li\b`) {
								found = found || text(li) == text(lis[j])
							}
							if !found {
								t.Errorf("%s: #verdict %s reads %q, not as v1's #%s item", res.name, k, text(lis[j]), sec)
							}
						}
					}
				}
				// Methods.
				for _, m := range regexp.MustCompile(` id="(m-[a-z0-9-]+)"`).FindAllStringSubmatch(old.src, -1) {
					nu := element(res.src, m[1])
					if nu == "" {
						t.Errorf("%s: no #%s (v1 has it)", res.name, m[1])
						continue
					}
					om := element(old.src, m[1])
					if a, b := h3Texts(nu), h3Texts(om); strings.Join(a, "") != strings.Join(b, "") {
						t.Errorf("%s: #%s title %q, v1 %q", res.name, m[1], a, b)
					}
					for _, para := range elements(om, `<p\b`) {
						if !strings.Contains(text(nu), text(para)) {
							t.Errorf("%s: #%s lacks v1's paragraph %q", res.name, m[1], text(para))
						}
					}
				}
				// Planned rounds.
				var op, np []string
				for _, a := range elements(old.src, `<article\b[^>]*class="planned"`) {
					op = append(op, text(a))
				}
				for _, a := range elements(res.src, `<article\b[^>]*class="planned"`) {
					np = append(np, text(a))
				}
				if len(op) != len(np) {
					t.Errorf("%s: %d planned rounds, v1 %d", res.name, len(np), len(op))
				}
			}

			cmp, ok := v2Of(ps, "compare", lang)
			if !ok {
				continue
			}
			oc, nc := element(old.src, "coverage"), element(cmp.src, "coverage")
			if nc == "" {
				t.Errorf("%s: no #coverage", cmp.name)
				continue
			}
			rowTexts := func(s string) []string {
				var out []string
				for _, r := range elements(s, `<tr\b[^>]*data-entry=`) {
					out = append(out, openTagAttrs(r)["data-entry"]+": "+text(r))
				}
				return out
			}
			if a, b := rowTexts(nc), rowTexts(oc); len(b) == 0 || strings.Join(a, "\n") != strings.Join(b, "\n") {
				t.Errorf("%s: coverage rows differ from v1:\n v2 %q\n v1 %q", cmp.name, a, b)
			}
			heads := func(s string) string { return text(strings.Join(elements(s, `<thead\b`), "")) }
			if heads(nc) != heads(oc) {
				t.Errorf("%s: coverage columns %q, v1 %q", cmp.name, heads(nc), heads(oc))
			}
			for _, cls := range []string{"info-btn", "tip"} {
				a, b := elements(nc, `<[a-z]+\b[^>]*class="`+cls+`"`), elements(oc, `<[a-z]+\b[^>]*class="`+cls+`"`)
				if len(a) != len(b) {
					t.Errorf("%s: %d .%s, v1 %d", cmp.name, len(a), cls, len(b))
				}
			}
			hrefs := func(s string) []string {
				var out []string
				for _, a := range elements(s, `<a\b[^>]*class="source"`) {
					out = append(out, openTagAttrs(a)["href"])
				}
				sort.Strings(out)
				return out
			}
			if a, b := hrefs(nc), hrefs(oc); strings.Join(a, " ") != strings.Join(b, " ") {
				t.Errorf("%s: source links differ from v1 (%d vs %d)", cmp.name, len(a), len(b))
			}
			lg := func(s string) string { return text(strings.Join(elements(s, `<p\b[^>]*class="cov-legend"`), "")) }
			// The legend moved under its own heading (#reading) in 2026-12-13-fahis-benchmark-growth-review (F16).
			if lg(cmp.src) == "" || lg(cmp.src) != lg(oc) {
				t.Errorf("%s: legend %q, v1 %q", cmp.name, lg(cmp.src), lg(oc))
			}
			if strings.Contains(nc, `class="chip"`) || strings.Contains(nc, "coverage-count") {
				t.Errorf("%s: the compare page keeps v1's filter chips or live count (they need JavaScript)", cmp.name)
			}
		}
	})

	// Since 2026-12-13-fahis-benchmark-growth-review the v2 pages quote the home round (PLAN D1) and other rounds as
	// rounds.<id>.*: values outside the round articles are checked against that round's data (growth_review_test.go).
	t.Run("site-v2 AC6 — every digit on a v2 page is a data element with v1's value for the same round; the YAML sample is the committed, valid test", func(t *testing.T) {
		g := loadGrRefs(t, root)
		// The same ids and names the 2026-12-05 check allows outside data elements (benchsite AC3).
		allow := regexp.MustCompile(`\bF\d{1,2}\b|\b[BN]\d\b|Appium 3|UiAutomator2|Fahis 0\.1\.5|\b[A-Z][A-Za-z]*-\d\.\d\b`)
		for _, p := range ps {
			old := v1Of[p.lang]
			_, oldRounds := scopedMetrics(old.src)
			body := p.src[strings.Index(p.src, "<body"):]
			body = reSample.ReplaceAllString(body, " ")
			body = reSampleFile.ReplaceAllString(body, " ") // the AI-authoring samples' file names (S03-…), as the agent named them
			body = reData.ReplaceAllString(body, " ")
			body = allow.ReplaceAllString(text(body), " ")
			for i, r := range body {
				if (r >= '0' && r <= '9') || (r >= '٠' && r <= '٩') || (r >= '۰' && r <= '۹') {
					lo, hi := max(0, i-40), min(len(body), i+40)
					t.Errorf("%s: a typed number outside a data element: …%s…", p.name, body[lo:hi])
					break
				}
			}
			src := reSample.ReplaceAllString(p.src, " ")
			// The results jump list names each round with its own title (and that round's numbers).
			for _, nav := range elements(src, `<nav\b[^>]*class="round-jump"`) {
				for _, a := range reAnchor.FindAllString(nav, -1) {
					rid := strings.TrimPrefix(openTagAttrs(a)["href"], "#round-")
					for _, m := range metrics(a) {
						if !g.byRound[rid][m.id][m.value] {
							t.Errorf("%s: jump link to %s: %s=%q is not that round's (%v)", p.name, rid, m.id, m.value, sortedKeys(g.byRound[rid][m.id]))
						}
					}
				}
				src = strings.Replace(src, nav, " ", 1)
			}
			newOut, newRounds := scopedMetrics(src)
			check := func(scope string, got, ref map[string]map[string]bool) {
				for id, vs := range got {
					if reV2Setup.MatchString(id) {
						continue // the AI-authoring setup line is v2 only (PLAN B6); ai-authoring AC26/AC27 check it against round.json
					}
					for v := range vs {
						if !ref[id][v] {
							t.Errorf("%s: %s %s=%q is not a v1 value of that round (v1: %v)", p.name, scope, id, v, sortedKeys(ref[id]))
						}
					}
				}
			}
			for id, vs := range newOut {
				for v := range vs {
					if why := g.check(id, v); why != "" {
						t.Errorf("%s: (outside the round articles) %s", p.name, why)
					}
				}
			}
			for rid, got := range newRounds {
				if oldRounds[rid] == nil {
					t.Errorf("%s: round %s is not on v1", p.name, rid)
					continue
				}
				check("round "+rid, got, oldRounds[rid])
			}
			for _, m := range metrics(p.src) {
				if m.value != m.text {
					t.Errorf("%s: %s value=%q but shows %q", p.name, m.id, m.value, m.text)
				}
			}
			if p.kind == "home" && len(metrics(p.src)) < 8 {
				t.Errorf("%s: only %d data values on the home page", p.name, len(metrics(p.src)))
			}
		}
		b, err := os.ReadFile(filepath.Join(root, "docs", "benchmark", "sample.fahis.yaml"))
		if err != nil {
			t.Fatalf("the YAML sample is not committed: %v", err)
		}
		if _, err := testspec.Parse(b, "sample.fahis.yaml"); err != nil {
			t.Errorf("docs/benchmark/sample.fahis.yaml is not a valid Fahis test: %v", err)
		}
	})

	t.Run("site-v2 AC7 — English and Arabic pages have the same content; Arabic is rtl in Thmanyah Sans; aria-current on the current nav item", func(t *testing.T) {
		for _, k := range v2Kinds {
			en, ok1 := v2Of(ps, k, "en")
			ar, ok2 := v2Of(ps, k, "ar")
			if !ok1 || !ok2 {
				continue
			}
			if !strings.Contains(en.src, `<html lang="en" dir="ltr">`) {
				t.Errorf(`%s: <html> is not lang="en" dir="ltr"`, en.name)
			}
			if !strings.Contains(ar.src, `<html lang="ar" dir="rtl">`) {
				t.Errorf(`%s: <html> is not lang="ar" dir="rtl"`, ar.name)
			}
			idsOf := func(s string) string {
				var out []string
				for _, m := range reIDAttr.FindAllStringSubmatch(s, -1) {
					out = append(out, m[1])
				}
				return strings.Join(out, " ")
			}
			if idsOf(en.src) != idsOf(ar.src) {
				t.Errorf("%s and %s: different ids (sections, rounds, methods)", en.name, ar.name)
			}
			if a, b := metricKeys(metrics(en.src)), metricKeys(metrics(ar.src)); strings.Join(a, " ") != strings.Join(b, " ") {
				t.Errorf("%s and %s: different numbers (%d vs %d data values)", en.name, ar.name, len(a), len(b))
			}
			// Whole tags only ("<li" no longer catches the Arabic pages' <link rel="preload">, growth-review F20).
			for _, tag := range []string{"<li", "<table", "<tr", "<a ", "<h2", "<h3", "<details", "<data"} {
				re := regexp.MustCompile(regexp.QuoteMeta(strings.TrimSpace(tag)) + `[\s>]`)
				if a, b := len(re.FindAllString(en.src, -1)), len(re.FindAllString(ar.src, -1)); a != b {
					t.Errorf("%s has %d %s, %s has %d", en.name, a, tag, ar.name, b)
				}
			}
			at := text(ar.src[strings.Index(ar.src, "<main"):])
			if n := len(reArabic.FindAllString(at, -1)); n < len(at)/4 {
				t.Errorf("%s: only %d Arabic letters in %d characters of main text", ar.name, n, len(at))
			}
			titleOf := func(s string) string { return text(strings.Join(elements(s, `<title\b`), "")) }
			if titleOf(en.src) == titleOf(ar.src) || !reArabic.MatchString(titleOf(ar.src)) {
				t.Errorf("%s: <title> %q is not Arabic", ar.name, titleOf(ar.src))
			}
			for _, p := range []v2Page{en, ar} {
				cur := regexp.MustCompile(`(?s)<a\b[^>]*aria-current="page"[^>]*>.*?</a>`).FindAllString(p.src, -1)
				switch k {
				case "home":
					if len(cur) > 1 {
						t.Errorf("%s: %d aria-current links", p.name, len(cur))
					}
				default:
					if len(cur) != 1 {
						t.Errorf("%s: %d aria-current=page links, want 1 (its nav item)", p.name, len(cur))
					} else if f, _, _ := resolve(p.name, openTagAttrs(cur[0])["href"]); f != p.name {
						t.Errorf("%s: aria-current=page is on a link to %s", p.name, f)
					} else if !strings.Contains(strings.Join(elements(p.src, `<nav\b`), ""), cur[0]) {
						t.Errorf("%s: the aria-current link is not in a nav", p.name)
					}
				}
			}
		}
		css := readFile(t, root, "docs/site/v2.css")
		if !strings.Contains(strings.ToLower(css), "thmanyah") || !strings.Contains(css, ":lang(ar)") {
			t.Error("docs/site/v2.css: no Thmanyah Sans @font-face with a :lang(ar) rule")
		}
		if !strings.Contains(css, "prefers-color-scheme: dark") && !strings.Contains(css, "prefers-color-scheme:dark") {
			t.Error("docs/site/v2.css: no dark colour scheme")
		}
		if !strings.Contains(css, ":focus-visible") {
			t.Error("docs/site/v2.css: no :focus-visible style")
		}
	})

	t.Run("site-v2 AC8 — every relative link of every v2 page resolves, with its #id; each language switch goes to the same page in the other language", func(t *testing.T) {
		for _, p := range ps {
			checkLinks(t, root, p.name, p.src)
			other := map[string]string{"en": "ar", "ar": "en"}[p.lang]
			sw := elements(p.src, `<a\b[^>]*class="[^"]*lang-switch`)
			if len(sw) != 1 {
				t.Errorf("%s: %d language switches, want 1", p.name, len(sw))
				continue
			}
			a := openTagAttrs(sw[0])
			if f, _, _ := resolve(p.name, a["href"]); f != v2Files[p.kind][other] {
				t.Errorf("%s: language switch %q goes to %s, want %s", p.name, a["href"], f, v2Files[p.kind][other])
			}
			if a["hreflang"] != other || a["lang"] != other {
				t.Errorf("%s: language switch hreflang=%q lang=%q, want %q", p.name, a["hreflang"], a["lang"], other)
			}
		}
	})
}

// checkBarWidth: a bar's fill width (--v) is its value's share: a/b for "a/b", else the value itself in [0, 1].
func checkBarWidth(t *testing.T, page, bar, value string) {
	t.Helper()
	m := regexp.MustCompile(`--v:([0-9.]+)`).FindStringSubmatch(bar)
	if m == nil {
		t.Errorf("%s: bar %q has no --v width", page, value)
		return
	}
	got, _ := strconv.ParseFloat(m[1], 64)
	num, den, frac := value, "", strings.Contains(value, "/")
	if frac {
		num, den, _ = strings.Cut(value, "/")
	}
	a, err1 := strconv.ParseFloat(num, 64)
	if !frac || err1 != nil {
		return // a plain number's scale is the chart's (peers); only fractions are pinned here
	}
	b, err2 := strconv.ParseFloat(den, 64)
	if err2 != nil || b == 0 {
		return
	}
	if d := got - a/b; d > 0.011 || d < -0.011 {
		t.Errorf("%s: bar %s is drawn at %.3f, its value is %.3f", page, value, got, a/b)
	}
}

// htmlText decodes an element's text keeping line breaks (for <pre>).
func htmlText(el string) string {
	s := reTag.ReplaceAllString(el, "")
	return html.UnescapeString(s)
}

func slicesContains(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}
