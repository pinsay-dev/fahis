package benchsite_test

// qa's acceptance tests for 2026-12-13-fahis-benchmark-growth-review (PLAN.md § Acceptance AC1–AC14, plus AC15 for F17 = GROWTH-REVIEW-B5.md, tasks T07/T08): the growth
// review's fixes to the v2 pages. Like the rest of this package they read the committed pages and data as files and
// import nothing from internal/benchsite. What only a browser shows (the phone header, the install line's direction
// and fit, the Arabic font preload) is in ./browser/growth-review.spec.mjs.

import (
	"encoding/json"
	"encoding/xml"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"
)

// grHomeRound is the round the v2 pages' numbers quote (PLAN D1: round.json "home": true).
const grHomeRound = "2026-12-07-antennapod-appium"

// grInstall is the install line's text as the page source writes it (PLAN D8).
const grInstall = `npm i -g @pinsay/fahis &amp;&amp; fahis doctor`

// grArabicName is the Arabic name (REQUEST.md orchestrator notes, F14).
const grArabicName = "فاحِص"

var (
	reLD       = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)
	reMetaTag  = regexp.MustCompile(`(?i)<meta\b[^>]*>`)
	reRelease  = regexp.MustCompile(`(?m)^## (\d+\.\d+\.\d+) \(`)
	reRoundsID = regexp.MustCompile(`^rounds\.([0-9]{4}-[0-9]{2}-[0-9]{2}-[a-z0-9-]+?)\.(round|clean|breaks|arabic|ai|authoring|negative|score|noswitch|iterations|tv)(\..*)?$`)
)

// grRefs is, per measured round, every value the data gives each metric: the v1 page's article of that round (the
// older tests check v1 against the round data), round.json (date, tool versions) and, for a phone round, the
// "Overall per tool, raw" tables of data/report/03-clean-<locale>.md read here directly. The v1 page outside its
// articles quotes the headline round merged with the newest authoring round (ai.*).
type grRefs struct {
	byRound   map[string]map[string]map[string]bool
	authoring string // newest measured authoring round
	release   string // first "## X.Y.Z (" heading of CHANGELOG.en.md
	rs        map[string]round
}

func loadGrRefs(t *testing.T, root string) grRefs {
	t.Helper()
	g := grRefs{byRound: map[string]map[string]map[string]bool{}, rs: rounds(t, root)}
	add := func(rid, id, v string) {
		if g.byRound[rid] == nil {
			g.byRound[rid] = map[string]map[string]bool{}
		}
		if g.byRound[rid][id] == nil {
			g.byRound[rid][id] = map[string]bool{}
		}
		g.byRound[rid][id][v] = true
	}
	for rid, r := range g.rs {
		if r.Status == "measured" && r.Kind == "authoring" && rid > g.authoring {
			g.authoring = rid
		}
	}
	outside, per := scopedMetrics(readFile(t, root, v1EN))
	for rid, ms := range per {
		for id, vs := range ms {
			for v := range vs {
				add(rid, id, v)
			}
		}
	}
	for id, vs := range outside {
		rid := headlineRound
		if strings.HasPrefix(id, "ai.") {
			rid = g.authoring
		}
		for v := range vs {
			add(rid, id, v)
		}
	}
	for rid, r := range g.rs {
		if r.Status != "measured" {
			continue
		}
		pre := "round."
		if r.Kind == "authoring" {
			pre = "ai."
		}
		add(rid, pre+"date", r.Date)
		add(rid, pre+"app.name", r.App.Name)
		add(rid, pre+"app.version", r.App.Version)
		add(rid, pre+"app.commit", r.App.Commit)
		add(rid, pre+"device.api", r.Device.API)
		add(rid, pre+"device.abi", r.Device.ABI)
		for _, tl := range r.Tools {
			add(rid, pre+"tool."+tl.ID+".version", tl.Version)
			add(rid, pre+"tool."+tl.ID+".name", tl.Name)
		}
		if r.Kind != "" {
			continue
		}
		for _, loc := range []string{"en", "ar"} {
			ts := parseTables(readFile(t, root, "docs/benchmark/rounds/"+rid+"/data/report/03-clean-"+loc+".md"))
			for _, tl := range r.Tools {
				for _, col := range []string{"n", "pass", "fail", "total_med", "total_p95", "tool_med", "tool_p95",
					"load1_med", "rss_mb_med", "host_cpu_s_med", "adb_cpu_s_med", "dev_cpu_s_med"} {
					if v, ok := cell(ts, "Overall per tool, raw", "tool", tl.ID, col); ok {
						add(rid, "clean."+loc+"."+tl.ID+"."+col, v)
					}
				}
			}
		}
	}
	m := reRelease.FindStringSubmatch(readFile(t, root, "CHANGELOG.en.md"))
	if m == nil {
		t.Fatal("CHANGELOG.en.md has no release heading \"## X.Y.Z (\"")
	}
	g.release = m[1]
	return g
}

// check says why a v2 page value (outside any round article) is not what the data gives, or "" when it is:
// rounds.<id>.<metric> against round <id>, site.release against CHANGELOG.en.md, ai.* against the newest authoring
// round, everything else against the home round (PLAN D1).
func (g grRefs) check(id, value string) string {
	rid, mid := grHomeRound, id
	switch {
	case id == "site.release":
		if value != g.release {
			return "site.release=" + value + ", CHANGELOG.en.md's first release is " + g.release
		}
		return ""
	case strings.HasPrefix(id, "rounds."):
		m := reRoundsID.FindStringSubmatch(id)
		if m == nil {
			return id + ": not rounds.<round id>.<metric>"
		}
		rid, mid = m[1], strings.TrimPrefix(id, "rounds."+m[1]+".")
		if _, ok := g.rs[rid]; !ok {
			return id + ": no round " + rid
		}
	case strings.HasPrefix(id, "ai."):
		rid = g.authoring
	}
	ref := g.byRound[rid][mid]
	if len(ref) == 0 {
		return id + "=" + value + ": round " + rid + " has no " + mid + " in its data or on v1"
	}
	if !ref[value] {
		return id + "=" + value + ": round " + rid + " gives " + strings.Join(sortedKeys(ref), ", ")
	}
	return ""
}

// one returns the single reference value of a round's metric, or "".
func (g grRefs) one(rid, mid string) string {
	ref := g.byRound[rid][mid]
	if len(ref) != 1 {
		return ""
	}
	return sortedKeys(ref)[0]
}

func (g grRefs) fahisVersion(rid string) string {
	for _, tl := range g.rs[rid].Tools {
		if tl.ID == "fahis" {
			return tl.Version
		}
	}
	return ""
}

// measuredNewestFirst is every measured round, newest round.json date first, ties by id descending (PLAN D4).
func (g grRefs) measuredNewestFirst() []string {
	var ids []string
	for id, r := range g.rs {
		if r.Status == "measured" {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := g.rs[ids[i]], g.rs[ids[j]]
		if a.Date != b.Date {
			return a.Date > b.Date
		}
		return ids[i] > ids[j]
	})
	return ids
}

// metas returns the page's <meta> tags as property-or-name → content values (in order).
func metas(src string) map[string][]string {
	out := map[string][]string{}
	head := src
	if i := strings.Index(src, "</head>"); i > 0 {
		head = src[:i]
	}
	for _, tag := range reMetaTag.FindAllString(head, -1) {
		a := attrs(tag)
		k := a["property"]
		if k == "" {
			k = a["name"]
		}
		if k != "" {
			out[k] = append(out[k], a["content"])
		}
	}
	return out
}

func titleText(src string) string { return text(strings.Join(elements(src, `<title\b`), "")) }

// withoutLD removes the JSON-LD blocks (the only script a v2 page may carry, PLAN D6).
func withoutLD(src string) string { return reLD.ReplaceAllString(src, " ") }

func TestQAGrowthReview(t *testing.T) {
	root := repoRoot(t)
	g := loadGrRefs(t, root)
	ps := v2Pages(t, root)
	copies := map[string]map[string]string{"en": loadCopy(t, root, "en"), "ar": loadCopy(t, root, "ar")}
	tv := "2026-12-06-jellyfin-androidtv"

	t.Run("growth-review AC1 — v2 home numbers quote 2026-12-07-antennapod-appium, cross-round numbers their own round; Appium in the lede, chart and three cards", func(t *testing.T) {
		if !g.rs[grHomeRound].Home {
			t.Errorf("round.json %s: \"home\" is not true", grHomeRound)
		}
		for id, r := range g.rs {
			if r.Home && id != grHomeRound {
				t.Errorf("round.json %s: \"home\": true; only %s may be the home round", id, grHomeRound)
			}
		}
		if !g.rs[headlineRound].Headline {
			t.Errorf("%s lost \"headline\": true (it still drives v1, PLAN D1)", headlineRound)
		}
		for _, lang := range []string{"en", "ar"} {
			p, ok := v2Of(ps, "home", lang)
			if !ok {
				continue
			}
			ms := metrics(reSample.ReplaceAllString(p.src, " "))
			if len(ms) < 8 {
				t.Errorf("%s: only %d data values", p.name, len(ms))
			}
			for _, m := range ms {
				if why := g.check(m.id, m.value); why != "" {
					t.Errorf("%s: %s", p.name, why)
				}
			}
			num := element(p.src, "numbers")
			lede := elements(num, `<p\b[^>]*class="section-lede"`)
			if len(lede) != 1 || !strings.Contains(text(lede[0]), "Appium") {
				t.Errorf("%s: the #numbers lede does not name Appium", p.name)
			}
			var bars []string
			for _, b := range elements(num, `<li\b[^>]*class="bar`) {
				for _, m := range metrics(b) {
					bars = append(bars, m.id)
				}
			}
			for _, want := range []string{"arabic.fahis.total", "arabic.appium.total", "arabic.appium-regex.total",
				"arabic.maestro.total", "arabic.maestro-regex.total", "arabic.espresso.total"} {
				if !slices.Contains(bars, want) {
					t.Errorf("%s: the chart has no %s bar (bars %v)", p.name, want, bars)
				}
			}
			stats := elements(num, `<li\b[^>]*class="stat"`)
			if len(stats) != 3 {
				t.Errorf("%s: %d cards in #numbers, want 3", p.name, len(stats))
			}
			for i, s := range stats {
				if !strings.Contains(text(s), "Appium") {
					t.Errorf("%s: card %d does not name Appium: %q", p.name, i+1, text(s))
				}
				hasAppium := false
				for _, m := range metrics(s) {
					hasAppium = hasAppium || strings.Contains(m.id, ".appium.")
				}
				if !hasAppium {
					t.Errorf("%s: card %d has no Appium number as a data value", p.name, i+1)
				}
			}
		}
	})

	t.Run("growth-review AC2 — home and results not-ahead lists have a TV item with the TV round's Fahis English pass count, linking #round-2026-12-06-jellyfin-androidtv", func(t *testing.T) {
		want := g.one(tv, "clean.en.fahis.pass")
		if want == "" {
			t.Fatalf("round %s: no single clean.en.fahis.pass in its data (%v)", tv, g.byRound[tv]["clean.en.fahis.pass"])
		}
		for _, lang := range []string{"en", "ar"} {
			lists := map[string]string{}
			if p, ok := v2Of(ps, "home", lang); ok {
				if l := elements(element(p.src, "not-ahead"), `<ul\b[^>]*class="limits"`); len(l) == 1 {
					lists[p.name] = l[0]
				} else {
					t.Errorf("%s: #not-ahead has %d ul.limits, want 1", p.name, len(l))
				}
			}
			if p, ok := v2Of(ps, "results", lang); ok {
				if l := elements(element(p.src, "verdict"), `<ul\b[^>]*class="points"`); len(l) == 2 {
					lists[p.name] = l[1] // the second list is "Where Fahis is not ahead"
				} else {
					t.Errorf("%s: #verdict has %d ul.points, want 2", p.name, len(l))
				}
			}
			for name, ul := range lists {
				var items []string
				for _, li := range elements(ul, `<li\b`) {
					for _, a := range reAnchor.FindAllString(li, -1) {
						if strings.HasSuffix(openTagAttrs(a)["href"], "#round-"+tv) {
							items = append(items, li)
						}
					}
				}
				if len(items) != 1 {
					t.Errorf("%s: %d not-ahead items link #round-%s, want 1", name, len(items), tv)
					continue
				}
				li := items[0]
				for _, a := range reAnchor.FindAllString(li, -1) {
					if f, frag, ok := resolve(name, openTagAttrs(a)["href"]); ok && frag == "round-"+tv {
						if f != v2Files["results"][lang] || element(readFile(t, root, f), frag) == "" {
							t.Errorf("%s: the TV item's link goes to %s#%s, which is not the round on the results page", name, f, frag)
						}
					}
				}
				figs := elements(li, `<p\b[^>]*class="limit-figure"`)
				if len(figs) != 1 {
					t.Errorf("%s: the TV item has %d figures, want 1", name, len(figs))
					continue
				}
				got := ""
				for _, m := range metrics(figs[0]) {
					if m.id == "rounds."+tv+".clean.en.fahis.pass" {
						got = m.value
					}
				}
				if got != want {
					t.Errorf("%s: the TV item's figure shows Fahis English pass %q, the TV round's data says %q", name, got, want)
				}
				for _, m := range metrics(li) {
					if why := g.check(m.id, m.value); why != "" {
						t.Errorf("%s: TV item: %s", name, why)
					}
				}
			}
		}
	})

	t.Run("growth-review AC3 — no page says every Fahis number is one version; conditions name each round's Fahis version and the current release from CHANGELOG.en.md", func(t *testing.T) {
		reOneVersion := regexp.MustCompile(`(?i)every fahis number|all fahis numbers|all the fahis numbers`)
		for _, p := range ps {
			if reOneVersion.MatchString(text(p.src)) {
				t.Errorf("%s: still says every Fahis number is one version", p.name)
			}
			if old := text(copies[p.lang]["cond.findings"]); old != "" && strings.Contains(text(p.src), old) {
				t.Errorf("%s: shows v1's conditions item (cond.findings) with its one-version sentence", p.name)
			}
			if p.kind != "results" {
				continue
			}
			cond := element(p.src, "conditions")
			if cond == "" {
				t.Errorf("%s: no #conditions", p.name)
				continue
			}
			shown := map[string]bool{}
			release := ""
			for _, m := range metrics(cond) {
				if why := g.check(m.id, m.value); why != "" {
					t.Errorf("%s: #conditions: %s", p.name, why)
				}
				if strings.HasPrefix(m.id, "rounds.") && strings.HasSuffix(m.id, "tool.fahis.version") {
					shown[m.value] = true
				}
				if m.id == "site.release" {
					release = m.value
				}
			}
			for _, rid := range g.measuredNewestFirst() {
				v := g.fahisVersion(rid)
				if v == "" {
					t.Errorf("round %s: no Fahis version in its data", rid)
				} else if !shown[v] {
					t.Errorf("%s: #conditions does not name Fahis %s, the version of round %s (shown: %v)", p.name, v, rid, sortedKeys(shown))
				}
			}
			if release != g.release {
				t.Errorf("%s: #conditions names current release %q, CHANGELOG.en.md's first release is %s", p.name, release, g.release)
			}
		}
	})

	t.Run("growth-review AC4 — a line under Measured, not claimed names the home round's Fahis version and date", func(t *testing.T) {
		wantV, wantD := g.fahisVersion(grHomeRound), g.rs[grHomeRound].Date
		for _, lang := range []string{"en", "ar"} {
			p, ok := v2Of(ps, "home", lang)
			if !ok {
				continue
			}
			num := element(p.src, "numbers")
			lines := elements(num, `<p\b[^>]*class="numbers-version"`)
			if len(lines) != 1 {
				t.Errorf("%s: #numbers has %d p.numbers-version, want 1", p.name, len(lines))
				continue
			}
			if strings.Index(num, lines[0]) < strings.Index(num, "</h2>") {
				t.Errorf("%s: the version line is above the #numbers heading", p.name)
			}
			got := map[string]string{}
			for _, m := range metrics(lines[0]) {
				got[m.id] = m.value
			}
			if got["round.tool.fahis.version"] != wantV || got["round.date"] != wantD {
				t.Errorf("%s: version line shows Fahis %q measured %q, round %s is Fahis %s, %s", p.name,
					got["round.tool.fahis.version"], got["round.date"], grHomeRound, wantV, wantD)
			}
		}
	})

	t.Run("growth-review AC5 — results lede names the rounds without per-round numbers; a jump list links every measured round; rounds newest first", func(t *testing.T) {
		order := g.measuredNewestFirst()
		for _, lang := range []string{"en", "ar"} {
			p, ok := v2Of(ps, "results", lang)
			if !ok {
				continue
			}
			head := elements(p.src, `<header\b[^>]*class="page-head"`)
			var lede []string
			if len(head) == 1 {
				lede = elements(head[0], `<p\b[^>]*class="section-lede"`)
			}
			if len(lede) != 1 {
				t.Errorf("%s: no lede under the results heading", p.name)
			} else {
				lt := text(lede[0])
				if want := text(copies[lang]["v2.res.intro"]); want == "" || lt != want {
					t.Errorf("%s: lede %q, want v2.res.intro %q", p.name, lt, want)
				}
				if strings.Contains(lede[0], "<data") || regexp.MustCompile(`[0-9٠-٩]`).MatchString(lt) {
					t.Errorf("%s: the lede carries a per-round number: %q", p.name, lt)
				}
				for _, app := range []string{"AntennaPod", "Jellyfin"} {
					if !strings.Contains(lt, app) {
						t.Errorf("%s: the lede does not name %s", p.name, app)
					}
				}
			}
			rs := element(p.src, "rounds")
			var arts []string
			for _, a := range elements(rs, `<article\b[^>]*class="round"`) {
				arts = append(arts, strings.TrimPrefix(openTagAttrs(a)["id"], "round-"))
			}
			if strings.Join(arts, " ") != strings.Join(order, " ") {
				t.Errorf("%s: round articles %v, want newest first %v", p.name, arts, order)
			}
			jump := elements(rs, `<nav\b[^>]*class="round-jump"`)
			if len(jump) != 1 {
				t.Errorf("%s: #rounds has %d nav.round-jump, want 1", p.name, len(jump))
				continue
			}
			if openTagAttrs(jump[0])["aria-label"] == "" {
				t.Errorf("%s: the jump list nav has no aria-label", p.name)
			}
			if strings.Index(rs, jump[0]) > strings.Index(rs, "<article") {
				t.Errorf("%s: the jump list is not above the first round", p.name)
			}
			var hrefs []string
			for _, a := range reAnchor.FindAllString(jump[0], -1) {
				hrefs = append(hrefs, openTagAttrs(a)["href"])
				if text(a) == "" {
					t.Errorf("%s: a jump link has no text", p.name)
				}
			}
			var want []string
			for _, id := range order {
				want = append(want, "#round-"+id)
			}
			if strings.Join(hrefs, " ") != strings.Join(want, " ") {
				t.Errorf("%s: jump links %v, want %v", p.name, hrefs, want)
			}
		}
	})

	t.Run("growth-review AC6 — no v2 page links v1; the v1 pages still exist with noindex", func(t *testing.T) {
		for _, p := range ps {
			for _, m := range reHrefLike.FindAllStringSubmatch(p.src, -1) {
				v := m[2]
				if strings.HasPrefix(v, pagesURL) {
					v = strings.TrimPrefix(v, pagesURL)
					if strings.HasPrefix(v, "v1/") || strings.HasPrefix(v, "ar/v1/") {
						t.Errorf("%s: links the v1 page %s", p.name, m[2])
					}
					continue
				}
				if f, _, ok := resolve(p.name, v); ok && (strings.HasPrefix(f, "docs/v1/") || strings.HasPrefix(f, "docs/ar/v1/")) {
					t.Errorf("%s: %s=%q goes to the v1 page %s", p.name, m[1], m[2], f)
				}
			}
			for _, a := range elements(p.src, `<footer\b`) {
				for _, l := range reAnchor.FindAllString(a, -1) {
					if href := openTagAttrs(l)["href"]; strings.HasPrefix(href, repoURL+"/tree/main/docs/benchmark/rounds") && href != repoURL+"/tree/main/docs/benchmark/rounds" {
						t.Errorf("%s: footer data link %s, want the rounds index", p.name, href)
					}
				}
				if !strings.Contains(a, `href="`+repoURL+`/tree/main/docs/benchmark/rounds"`) {
					t.Errorf("%s: footer has no link to the rounds index", p.name)
				}
			}
		}
		for _, f := range []string{v1EN, v1AR} {
			if !strings.Contains(readFile(t, root, f), `<meta name="robots" content="noindex">`) {
				t.Errorf("%s: no noindex", f)
			}
		}
	})

	t.Run("growth-review AC7 — every v2 page has full Twitter and Open Graph cards", func(t *testing.T) {
		for _, p := range ps {
			m := metas(p.src)
			loc, alt := map[string][2]string{"en": {"en_US", "ar_AR"}, "ar": {"ar_AR", "en_US"}}[p.lang][0], map[string][2]string{"en": {"en_US", "ar_AR"}, "ar": {"ar_AR", "en_US"}}[p.lang][1]
			for k, want := range map[string]string{
				"twitter:card": "summary_large_image", "og:site_name": "Fahis", "og:locale": loc,
				"og:locale:alternate": alt, "og:image:width": "1280", "og:image:height": "640",
			} {
				if got := m[k]; len(got) != 1 || got[0] != want {
					t.Errorf("%s: %s = %q, want %q", p.name, k, got, want)
				}
			}
			for _, k := range []string{"twitter:title", "twitter:description", "twitter:image", "og:image", "og:image:alt", "og:title", "og:description", "og:url"} {
				if got := m[k]; len(got) != 1 || strings.TrimSpace(got[0]) == "" {
					t.Errorf("%s: %s = %q, want one non-empty value", p.name, k, got)
				}
			}
			if len(m["og:image"]) == 1 && len(m["twitter:image"]) == 1 {
				img := m["og:image"][0]
				if m["twitter:image"][0] != img || !strings.HasPrefix(img, pagesURL) {
					t.Errorf("%s: og:image %q, twitter:image %q: want the same image on the site", p.name, img, m["twitter:image"][0])
				} else if rel := "docs/" + strings.TrimPrefix(img, pagesURL); !fileExists(root, rel) {
					t.Errorf("%s: og:image %s is not in the repo (%s)", p.name, img, rel)
				}
			}
			if len(m["og:url"]) == 1 && m["og:url"][0] != v2URL(p.kind, p.lang) {
				t.Errorf("%s: og:url %q, want %s", p.name, m["og:url"][0], v2URL(p.kind, p.lang))
			}
		}
	})

	t.Run("growth-review AC8 — title ≤ 65 and description ≤ 155 characters, unique per page, copied into og and twitter", func(t *testing.T) {
		titles, descs := map[string]string{}, map[string]string{}
		for _, p := range ps {
			m := metas(p.src)
			title := titleText(p.src)
			desc := ""
			if d := m["description"]; len(d) == 1 {
				desc = d[0]
			} else {
				t.Errorf("%s: %d description metas, want 1", p.name, len(d))
			}
			if n := utf8.RuneCountInString(title); n == 0 || n > 65 {
				t.Errorf("%s: title is %d characters (≤ 65): %q", p.name, n, title)
			}
			if n := utf8.RuneCountInString(desc); n == 0 || n > 155 {
				t.Errorf("%s: description is %d characters (≤ 155): %q", p.name, n, desc)
			}
			if o, ok := titles[title]; ok {
				t.Errorf("%s and %s: the same title %q", o, p.name, title)
			}
			titles[title] = p.name
			if o, ok := descs[desc]; ok {
				t.Errorf("%s and %s: the same description %q", o, p.name, desc)
			}
			descs[desc] = p.name
			for _, k := range []string{"og:title", "twitter:title"} {
				if got := m[k]; len(got) != 1 || html.UnescapeString(got[0]) != title {
					t.Errorf("%s: %s = %q, want the title %q", p.name, k, got, title)
				}
			}
			for _, k := range []string{"og:description", "twitter:description"} {
				if got := m[k]; len(got) != 1 || got[0] != desc {
					t.Errorf("%s: %s = %q, want the description %q", p.name, k, got, desc)
				}
			}
		}
	})

	t.Run("growth-review AC9 — every Arabic title says فاحِص; the Arabic home H1 says الصندوق الأسود", func(t *testing.T) {
		for _, p := range ps {
			if p.lang != "ar" {
				continue
			}
			if !strings.Contains(titleText(p.src), grArabicName) {
				t.Errorf("%s: title %q lacks %s", p.name, titleText(p.src), grArabicName)
			}
			if p.kind == "home" {
				h1 := elements(p.src, `<h1\b`)
				if len(h1) != 1 || !strings.Contains(text(h1[0]), "الصندوق الأسود") {
					t.Errorf("%s: the H1 does not say الصندوق الأسود: %q", p.name, text(strings.Join(h1, "")))
				}
			}
		}
	})

	t.Run("growth-review AC10 — valid JSON-LD on every v2 page with the planned types, numbers that are on the page, and no other script", func(t *testing.T) {
		types := map[string][]string{"home": {"SoftwareApplication", "WebSite"}, "results": {"BreadcrumbList", "Dataset"}, "compare": {"BreadcrumbList"}}
		newest := ""
		for _, id := range g.measuredNewestFirst() {
			if d := g.rs[id].Date; d > newest {
				newest = d
			}
		}
		for _, p := range ps {
			if n := strings.Count(withoutLD(p.src), "<script"); n != 0 {
				t.Errorf("%s: %d <script> other than application/ld+json", p.name, n)
			}
			blocks := reLD.FindAllStringSubmatch(p.src, -1)
			if len(blocks) == 0 {
				t.Errorf("%s: no <script type=\"application/ld+json\">", p.name)
				continue
			}
			var items []map[string]any
			for _, b := range blocks {
				var v any
				if err := json.Unmarshal([]byte(b[1]), &v); err != nil {
					t.Errorf("%s: JSON-LD does not parse: %v", p.name, err)
					continue
				}
				switch x := v.(type) {
				case []any:
					for _, e := range x {
						if m, ok := e.(map[string]any); ok {
							items = append(items, m)
						}
					}
				case map[string]any:
					items = append(items, x)
				}
			}
			var got []string
			for _, it := range items {
				if it["@context"] != "https://schema.org" {
					t.Errorf("%s: %v has @context %v", p.name, it["@type"], it["@context"])
				}
				ty, _ := it["@type"].(string)
				got = append(got, ty)
			}
			sort.Strings(got)
			if want := types[p.kind]; strings.Join(got, " ") != strings.Join(want, " ") {
				t.Errorf("%s: JSON-LD types %v, want %v", p.name, got, want)
			}
			pageValues := map[string]bool{}
			for _, m := range metrics(p.src) {
				pageValues[m.value] = true
			}
			home := v2URL("home", p.lang)
			canon := v2URL(p.kind, p.lang)
			desc := ""
			if d := metas(p.src)["description"]; len(d) == 1 {
				desc = d[0]
			}
			var walk func(path string, v any)
			walk = func(path string, v any) {
				switch x := v.(type) {
				case map[string]any:
					for k, e := range x {
						walk(path+"."+k, e)
					}
				case []any:
					for _, e := range x {
						walk(path, e)
					}
				case float64:
					if !strings.HasSuffix(path, ".position") && !pageValues[jsonNum(x)] {
						t.Errorf("%s: JSON-LD %s = %v is not a number shown on the page", p.name, path, x)
					}
				case string:
					if regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(x) && !pageValues[x] {
						t.Errorf("%s: JSON-LD %s = %s is not a date shown on the page", p.name, path, x)
					}
					if (strings.HasSuffix(path, ".url") || strings.HasSuffix(path, ".item")) && strings.HasPrefix(x, pagesURL) && x != canon && x != home {
						t.Errorf("%s: JSON-LD %s = %s, want this page (%s) or its home (%s)", p.name, path, x, canon, home)
					}
				}
			}
			for _, it := range items {
				walk("", it)
				switch it["@type"] {
				case "SoftwareApplication":
					if it["name"] != "Fahis" || it["description"] != desc || it["url"] != canon {
						t.Errorf("%s: SoftwareApplication name %v, url %v, description %q (page description %q)", p.name, it["name"], it["url"], it["description"], desc)
					}
				case "Dataset":
					if it["dateModified"] != newest {
						t.Errorf("%s: Dataset dateModified %v, newest measured round date %s", p.name, it["dateModified"], newest)
					}
					if _, ok := it["license"]; ok {
						t.Errorf("%s: Dataset has a license the rounds folder does not state", p.name)
					}
					dist, _ := it["distribution"].([]any)
					if len(dist) != len(g.measuredNewestFirst()) {
						t.Errorf("%s: Dataset has %d distributions, %d measured rounds", p.name, len(dist), len(g.measuredNewestFirst()))
					}
					for _, d := range dist {
						dm, _ := d.(map[string]any)
						u, _ := dm["contentUrl"].(string)
						if rel, ok := strings.CutPrefix(u, repoURL+"/tree/main/"); !ok || !fileExists(root, rel) {
							t.Errorf("%s: Dataset distribution %q is not a folder of this repo", p.name, u)
						}
					}
				case "BreadcrumbList":
					els, _ := it["itemListElement"].([]any)
					if len(els) != 2 {
						t.Errorf("%s: breadcrumb has %d items, want 2 (home, this page)", p.name, len(els))
						continue
					}
					first, _ := els[0].(map[string]any)
					last, _ := els[1].(map[string]any)
					if first["item"] != home || last["item"] != canon {
						t.Errorf("%s: breadcrumb %v → %v, want %s → %s", p.name, first["item"], last["item"], home, canon)
					}
				}
			}
		}
	})

	t.Run("growth-review AC11 — docs/sitemap.xml lists the six v2 URLs with en, ar and x-default alternates; docs/robots.txt names it", func(t *testing.T) {
		var sm struct {
			URLs []struct {
				Loc     string `xml:"loc"`
				LastMod string `xml:"lastmod"`
				Links   []struct {
					Rel      string `xml:"rel,attr"`
					Hreflang string `xml:"hreflang,attr"`
					Href     string `xml:"href,attr"`
				} `xml:"link"`
			} `xml:"url"`
		}
		src := readFile(t, root, "docs/sitemap.xml")
		if err := xml.Unmarshal([]byte(src), &sm); err != nil {
			t.Fatalf("docs/sitemap.xml: %v", err)
		}
		newest := g.rs[g.measuredNewestFirst()[0]].Date
		var locs, want []string
		for _, k := range v2Kinds {
			for _, l := range []string{"en", "ar"} {
				want = append(want, v2URL(k, l))
			}
		}
		for _, u := range sm.URLs {
			locs = append(locs, u.Loc)
			kind := ""
			for _, k := range v2Kinds {
				for _, l := range []string{"en", "ar"} {
					if v2URL(k, l) == u.Loc {
						kind = k
					}
				}
			}
			if kind == "" {
				continue
			}
			got := map[string]string{}
			for _, ln := range u.Links {
				if ln.Rel == "alternate" {
					got[ln.Hreflang] = ln.Href
				}
			}
			if got["en"] != v2URL(kind, "en") || got["ar"] != v2URL(kind, "ar") || got["x-default"] != v2URL(kind, "en") || len(got) != 3 {
				t.Errorf("sitemap %s: alternates %v, want en %s, ar %s, x-default %s", u.Loc, got, v2URL(kind, "en"), v2URL(kind, "ar"), v2URL(kind, "en"))
			}
			if u.LastMod != newest {
				t.Errorf("sitemap %s: lastmod %q, want the newest measured round's date %s", u.Loc, u.LastMod, newest)
			}
		}
		sort.Strings(locs)
		sort.Strings(want)
		if strings.Join(locs, " ") != strings.Join(want, " ") {
			t.Errorf("sitemap locs %v, want the six v2 URLs %v", locs, want)
		}
		// Each page's own hreflang links agree with the sitemap.
		for _, p := range ps {
			for _, hl := range []string{"en", "ar", "x-default"} {
				target := v2URL(p.kind, map[string]string{"en": "en", "ar": "ar", "x-default": "en"}[hl])
				if !strings.Contains(p.src, `<link rel="alternate" hreflang="`+hl+`" href="`+target+`">`) {
					t.Errorf("%s: no hreflang %s link to %s (the sitemap says so)", p.name, hl, target)
				}
			}
		}
		robots := strings.Split(strings.TrimSpace(readFile(t, root, "docs/robots.txt")), "\n")
		for _, line := range []string{"User-agent: *", "Allow: /", "Sitemap: " + pagesURL + "sitemap.xml"} {
			if !slices.Contains(robots, line) {
				t.Errorf("docs/robots.txt lacks %q: %q", line, robots)
			}
		}
	})

	t.Run("growth-review AC12 — the install line is on home (hero and call to action), compare and results, left to right; compare and results end with a call to action", func(t *testing.T) {
		for _, p := range ps {
			mains := elements(p.src, `<main\b`)
			if len(mains) != 1 {
				t.Errorf("%s: %d <main>", p.name, len(mains))
				continue
			}
			mn := mains[0]
			var installs []string
			for _, pre := range elements(mn, `<pre\b`) {
				if strings.Contains(pre, grInstall) {
					installs = append(installs, pre)
				}
			}
			want := map[string]int{"home": 2, "results": 1, "compare": 1}[p.kind]
			if len(installs) != want {
				t.Errorf("%s: %d install lines (%s), want %d", p.name, len(installs), grInstall, want)
			}
			for _, pre := range installs {
				if openTagAttrs(pre)["dir"] != "ltr" {
					t.Errorf("%s: the install line is not dir=ltr", p.name)
				}
				if htmlText(pre) != html.UnescapeString(grInstall) {
					t.Errorf("%s: install line reads %q", p.name, htmlText(pre))
				}
			}
			ctas := elements(mn, `<section\b[^>]*class="cta"`)
			if len(ctas) != 1 {
				t.Errorf("%s: %d section.cta, want 1", p.name, len(ctas))
				continue
			}
			cta := ctas[0]
			if !strings.Contains(cta, grInstall) {
				t.Errorf("%s: the call to action has no install line", p.name)
			}
			if h := elements(cta, `<h2\b`); len(h) != 1 || text(h[0]) != text(copies[p.lang]["v2.cta.title"]) {
				t.Errorf("%s: the call to action's heading is not v2.cta.title", p.name)
			}
			// Nothing but closing tags after the call to action inside <main>.
			if rest := mn[strings.Index(mn, cta)+len(cta):]; strings.TrimSpace(reTag.ReplaceAllStringFunc(rest, func(tag string) string {
				if strings.HasPrefix(tag, "</") {
					return ""
				}
				return tag
			})) != "" {
				t.Errorf("%s: content after the call to action: %q", p.name, text(rest))
			}
			if p.kind == "home" {
				hero := elements(mn, `<section\b[^>]*class="hero"`)
				if len(hero) != 1 || !strings.Contains(hero[0], grInstall) {
					t.Errorf("%s: no install line in the hero", p.name)
				}
			}
		}
	})

	t.Run("growth-review AC13 — the hero names where Fahis is qualified; the phone header keeps GitHub", func(t *testing.T) {
		matrix := readFile(t, root, "docs/en/support-matrix.md")
		for _, p := range ps {
			hdr := elements(p.src, `<header\b`)
			if len(hdr) == 0 {
				t.Errorf("%s: no header", p.name)
				continue
			}
			lis := elements(strings.Join(elements(hdr[0], `<nav\b`), ""), `<li\b`)
			if len(lis) < 2 || !strings.Contains(lis[1], `href="`+repoURL+`"`) {
				t.Errorf("%s: the header's second nav item is not GitHub (the phone header shows the first two)", p.name)
			}
			if p.kind != "home" {
				continue
			}
			hero := elements(p.src, `<section\b[^>]*class="hero"`)
			var dev []string
			if len(hero) == 1 {
				dev = elements(hero[0], `<p\b[^>]*class="hero-devices"`)
			}
			if len(dev) != 1 {
				t.Errorf("%s: the hero has no p.hero-devices", p.name)
				continue
			}
			if got, want := text(dev[0]), text(copies[p.lang]["v2.hero.devices"]); want == "" || got != want {
				t.Errorf("%s: devices line %q, want v2.hero.devices %q", p.name, got, want)
			}
			if !strings.Contains(text(dev[0]), "TestingBot") || !strings.Contains(matrix, "TestingBot") {
				t.Errorf("%s: the devices line names TestingBot only if docs/en/support-matrix.md does (line %q)", p.name, text(dev[0]))
			}
		}
		css := readFile(t, root, "docs/site/v2.css")
		if !strings.Contains(css, ".top li:nth-child(n+3){display:none}") {
			t.Error("docs/site/v2.css: the phone header no longer hides from the third nav item on (the browser test checks what shows)")
		}
	})

	t.Run("growth-review AC14 — compare H1 names Espresso, Maestro and Appium, three H2s (four with the exploration section); Arabic pages preload the two Thmanyah fonts from pinsay.dev, English none", func(t *testing.T) {
		for _, p := range ps {
			if p.kind == "compare" {
				h1 := elements(p.src, `<h1\b`)
				if len(h1) != 1 {
					t.Errorf("%s: %d H1", p.name, len(h1))
				} else {
					for _, tool := range []string{"Espresso", "Maestro", "Appium"} {
						if !strings.Contains(text(h1[0]), tool) {
							t.Errorf("%s: H1 %q does not name %s", p.name, text(h1[0]), tool)
						}
					}
				}
				var h2 []string
				for _, h := range elements(p.src, `<h2\b`) {
					h2 = append(h2, text(h))
				}
				want := []string{text(copies[p.lang]["cov.title"]), text(copies[p.lang]["v2.compare.reading"])}
				// 2026-12-15-fahis-mobile-agent-testers (PLAN D9, task T09): the "exploration vs deterministic tests"
				// section (#explore) adds a fourth H2 between #reading and the CTA. Once its copy key exists, the page
				// must carry it there; before that the page keeps three.
				if ex := text(copies[p.lang]["v2.compare.explore.title"]); ex != "" {
					want = append(want, ex)
				}
				want = append(want, text(copies[p.lang]["v2.cta.title"]))
				if strings.Join(h2, "|") != strings.Join(want, "|") {
					t.Errorf("%s: H2s %q, want %q", p.name, h2, want)
				}
			}
			// F20: Arabic pages preload Thmanyah Regular and Bold; since 2026-12-13-fahis-thmanyah-fonts round 2 they come
			// from PinSay's server (fontBase), never from the repo. English pages preload nothing.
			var fonts []string
			for _, l := range reLinkTag.FindAllString(p.src, -1) {
				a := openTagAttrs(l)
				if strings.ToLower(a["rel"]) != "preload" {
					continue
				}
				_, cross := a["crossorigin"]
				if !cross {
					cross = regexp.MustCompile(`\scrossorigin[\s>]`).MatchString(l)
				}
				if a["as"] != "font" || a["type"] != "font/woff2" || !cross {
					t.Errorf("%s: preload %s is not as=font type=font/woff2 crossorigin", p.name, l)
				}
				if !allowedFontURL(a["href"]) {
					t.Errorf("%s: preload %q is not a Thmanyah file under %s", p.name, a["href"], fontBase)
				}
				fonts = append(fonts, a["href"])
			}
			var want []string
			if p.lang == "ar" {
				want = []string{fontBase + "thmanyahsans-Regular.woff2", fontBase + "thmanyahsans-Bold.woff2"}
			}
			if strings.Join(fonts, " ") != strings.Join(want, " ") {
				t.Errorf("%s: font preloads %v, want %v", p.name, fonts, want)
			}
		}
		css := readFile(t, root, "docs/site/v2.css")
		for _, f := range []string{"thmanyahsans-Regular.woff2", "thmanyahsans-Bold.woff2"} {
			if !strings.Contains(css, fontBase+f) {
				t.Errorf("Arabic pages preload %s, which docs/site/v2.css never uses", f)
			}
		}
	})

	// F17: growth's GROWTH-REVIEW-B5.md on the AI-authoring round (lead's spec change, tasks T07 and T08).
	t.Run("growth-review AC15 — the AI test-writing round has its note and eight limits; results titles name AI test writing; phone rounds have distinct titles; AI cards link the round; the sample viewer marks Arabic text and names each tool's link", func(t *testing.T) {
		ai := g.authoring
		if ai != "2026-12-13-antennapod-ai-authoring" {
			t.Fatalf("newest measured authoring round is %q, want 2026-12-13-antennapod-ai-authoring", ai)
		}
		// Arabic letters plus the harakat (U+064B–U+065F, U+0670, Script=Inherited) and tatweel (U+0640, Common):
		// none of them may sit outside <span lang="ar"> in a sample (T08 Amendment 1).
		arabicLetter := regexp.MustCompile(`[\p{Arabic}\x{064B}-\x{065F}\x{0670}\x{0640}]`)
		// (a) Note and limits of the round, on the v2 results pages and the v1 backups (they share the round copy).
		type pg struct{ name, lang, src string }
		var roundPages []pg
		for _, lang := range []string{"en", "ar"} {
			if p, ok := v2Of(ps, "results", lang); ok {
				roundPages = append(roundPages, pg{p.name, lang, p.src})
			}
		}
		roundPages = append(roundPages, pg{v1EN, "en", readFile(t, root, v1EN)}, pg{v1AR, "ar", readFile(t, root, v1AR)})
		for _, p := range roundPages {
			cp := copies[p.lang]
			art := element(p.src, "round-"+ai)
			if art == "" {
				t.Errorf("%s: no article#round-%s", p.name, ai)
				continue
			}
			notes := elements(art, `<p\b[^>]*class="round-note"`)
			if len(notes) != 1 || !strings.HasPrefix(text(notes[0]), srPlain(cp["round."+ai+".note"])) || srPlain(cp["round."+ai+".note"]) == "" {
				t.Errorf("%s: the AI round has %d round-note paragraphs, want one reading round.%s.note", p.name, len(notes), ai)
			}
			lims := elements(art, `<section\b[^>]*class="round-limits"`)
			if len(lims) != 1 {
				t.Errorf("%s: the AI round has %d round-limits sections, want 1", p.name, len(lims))
				continue
			}
			lis := elements(lims[0], `<li\b`)
			if len(lis) != 8 {
				t.Errorf("%s: the AI round lists %d limits, want 8 (B5-1/2)", p.name, len(lis))
			}
			for i, li := range lis {
				k := "round." + ai + ".limit." + jsonNum(float64(i+1))
				if want := srPlain(cp[k]); want == "" || !strings.HasPrefix(text(li), want) {
					t.Errorf("%s: limit %d reads %q, want %s", p.name, i+1, text(li), k)
				}
			}
			for _, m := range metrics(strings.Join(append(notes, lims[0]), " ")) {
				if why := g.check(m.id, m.value); why != "" {
					t.Errorf("%s: AI round note/limits: %s", p.name, why)
				}
			}
		}
		// (b) Results title and description name AI test writing (B5-6).
		for lang, phrase := range map[string]string{"en": "AI test writing", "ar": "كتابة الاختبارات بالذكاء الاصطناعي"} {
			if p, ok := v2Of(ps, "results", lang); ok {
				if !strings.Contains(titleText(p.src), phrase) {
					t.Errorf("%s: title %q does not name %q", p.name, titleText(p.src), phrase)
				}
				if d := metas(p.src)["description"]; len(d) != 1 || !strings.Contains(d[0], phrase) {
					t.Errorf("%s: description %q does not name %q", p.name, d, phrase)
				}
			}
		}
		// (c) Phone round titles (B5-9), v2 and v1: "Phone round:" and "Phone round with Appium:"; every round title differs.
		prefixes := map[string]map[string]string{
			"en": {"2026-12-04-antennapod": "Phone round:", "2026-12-07-antennapod-appium": "Phone round with Appium:"},
			"ar": {"2026-12-04-antennapod": "جولة الهاتف:", "2026-12-07-antennapod-appium": "جولة الهاتف مع Appium:"},
		}
		for _, p := range roundPages {
			seen := map[string]string{}
			for _, art := range elements(p.src, `<article\b[^>]*class="round[ "]`) {
				id := strings.TrimPrefix(openTagAttrs(art)["id"], "round-")
				hs := elements(art, `<h[23]\b`)
				if len(hs) == 0 {
					t.Errorf("%s: round %s has no heading", p.name, id)
					continue
				}
				h := text(hs[0])
				if o, dup := seen[h]; dup {
					t.Errorf("%s: rounds %s and %s share the title %q", p.name, o, id, h)
				}
				seen[h] = id
				if want, ok := prefixes[p.lang][id]; ok {
					if !strings.HasPrefix(h, want) || (want == prefixes[p.lang]["2026-12-04-antennapod"] && strings.Contains(h, "Appium")) {
						t.Errorf("%s: round %s title %q, want it to start %q", p.name, id, h, want)
					}
				}
			}
			for id := range prefixes[p.lang] {
				if element(p.src, "round-"+id) == "" {
					t.Errorf("%s: no article#round-%s", p.name, id)
				}
			}
		}
		// (d) The two AI cards link the round (B5-8 c); v2 uses v2.limits.authoring, never v1's limits.authoring.
		for _, p := range ps {
			cp := copies[p.lang]
			if strings.Contains(text(p.src), text(cp["limits.authoring.title"])) && text(cp["limits.authoring.title"]) != text(cp["v2.limits.authoring.title"]) {
				t.Errorf("%s: shows v1's limits.authoring card; v2 uses v2.limits.authoring", p.name)
			}
			if p.kind == "compare" {
				continue
			}
			found := 0
			for _, li := range elements(p.src, `<li\b`) {
				hs := elements(li, `<h[34]\b`)
				if len(hs) == 0 {
					continue
				}
				h := text(hs[0])
				if h != text(cp["strengths.authoring.title"]) && h != text(cp["v2.limits.authoring.title"]) {
					continue
				}
				found++
				as := reAnchor.FindAllString(li, -1)
				if len(as) != 1 {
					t.Errorf("%s: AI card %q has %d links, want 1", p.name, h, len(as))
					continue
				}
				f, frag, ok := resolve(p.name, openTagAttrs(as[0])["href"])
				if !ok || frag != "round-"+ai || f != v2Files["results"][p.lang] || element(readFile(t, root, f), frag) == "" {
					t.Errorf("%s: AI card %q links %q, want the round article #round-%s on the results page", p.name, h, openTagAttrs(as[0])["href"], ai)
				}
				for _, m := range metrics(li) {
					if why := g.check(m.id, m.value); why != "" {
						t.Errorf("%s: AI card %q: %s", p.name, h, why)
					}
				}
			}
			want := 1 // home: the not-ahead card
			if p.kind == "results" {
				want = 2
			}
			if found != want {
				t.Errorf("%s: %d AI cards (strengths.authoring, v2.limits.authoring), want %d", p.name, found, want)
			}
		}
		// (e) Sample viewer (B5-3): code is lang=en, every Arabic letter sits in <span lang="ar">, each "all tests" link
		// names its tool.
		for _, lang := range []string{"en", "ar"} {
			p, ok := v2Of(ps, "results", lang)
			if !ok {
				continue
			}
			art := element(p.src, "round-"+ai)
			arabicSeen := 0
			for _, pre := range srByClass(art, "pre", "sample") {
				for _, c := range elements(pre, `<code\b`) {
					if openTagAttrs(c)["lang"] != "en" {
						t.Errorf("%s: a sample <code> is not lang=\"en\"", p.name)
					}
					inner := c[strings.Index(c, ">")+1 : strings.LastIndex(c, "</code>")]
					for _, sp := range regexp.MustCompile(`<span lang="ar">[^<]*</span>`).FindAllString(inner, -1) {
						arabicSeen += len(arabicLetter.FindAllString(sp, -1))
					}
					rest := regexp.MustCompile(`<span lang="ar">[^<]*</span>`).ReplaceAllString(inner, "")
					if l := arabicLetter.FindString(html.UnescapeString(rest)); l != "" {
						t.Errorf("%s: a sample holds Arabic text outside <span lang=\"ar\"> (%q)", p.name, l)
					}
				}
			}
			if arabicSeen == 0 {
				t.Errorf("%s: no Arabic text marked lang=ar in the samples (the S03 samples type Arabic)", p.name)
			}
			links := map[string]bool{}
			dets := elements(art, `<details\b[^>]*class="sample-tool"`)
			for _, d := range dets {
				ls := srByClass(d, "p", "sample-link")
				if len(ls) != 1 {
					t.Errorf("%s: sample %s has %d sample-link paragraphs, want 1", p.name, openTagAttrs(d)["data-tool"], len(ls))
					continue
				}
				lt := text(ls[0])
				name := text(strings.Join(elements(d, `<summary\b`), ""))
				if !strings.HasPrefix(lt, text(copies[lang]["ai.sample.full_of"])) || !strings.HasSuffix(lt, name) {
					t.Errorf("%s: sample link %q, want ai.sample.full_of + the tool %q", p.name, lt, name)
				}
				links[lt] = true
			}
			if len(dets) != 5 || len(links) != 5 {
				t.Errorf("%s: %d samples with %d distinct link texts, want 5 and 5", p.name, len(dets), len(links))
			}
		}
	})

	t.Run("growth-review AC16 — Arabic v2 pages say التي تم قياسها, never مقيس; the results H1 is v2.res.title; the platforms card is v2.cap.platforms", func(t *testing.T) {
		// CEO Amendment 1 in REQUEST.md (2026-12-13), built in T09.
		ar, en := copies["ar"], copies["en"]
		if ar["v2.res.title"] != "النتائج التي تم قياسها" {
			t.Errorf("copy.ar.json v2.res.title = %q, want النتائج التي تم قياسها", ar["v2.res.title"])
		}
		if en["v2.res.title"] == "" {
			t.Errorf("copy.en.json lacks v2.res.title")
		}
		for _, k := range []string{"v2.res.title", "v2.numbers.title", "v2.notahead.text", "v2.res.intro", "v2.results.rounds", "v2.page.description", "round.2026-12-07-antennapod-appium.note"} {
			if v := ar[k]; v == "" || strings.Contains(v, "مقيس") || !strings.Contains(v, "تم قياس") {
				t.Errorf("copy.ar.json %s = %q, want the relative form (تم قياس…) and no مقيس", k, v)
			}
		}
		if en["v2.cap.platforms.text"] != "Android, iOS and smart TV targets; the support matrix lists what is qualified on each." {
			t.Errorf("copy.en.json v2.cap.platforms.text = %q", en["v2.cap.platforms.text"])
		}
		seen := 0
		for _, p := range ps {
			c := copies[p.lang]
			if p.lang == "ar" {
				seen++
				// Visible text, head metas and JSON-LD alike: no form of مقيس anywhere on the page.
				if n := strings.Count(p.src, "مقيس"); n > 0 {
					i := strings.Index(p.src, "مقيس")
					lo, hi := i-120, i+120
					if lo < 0 {
						lo = 0
					}
					if hi > len(p.src) {
						hi = len(p.src)
					}
					t.Errorf("%s: %d × مقيس on the page, e.g. …%s…", p.name, n, strings.ToValidUTF8(p.src[lo:hi], ""))
				}
			}
			if p.kind == "results" {
				h1 := elements(p.src, `<h1\b`)
				if len(h1) != 1 || text(h1[0]) != text(c["v2.res.title"]) {
					t.Errorf("%s: H1 %q, want v2.res.title %q", p.name, text(strings.Join(h1, "")), c["v2.res.title"])
				}
			}
			if p.kind == "home" {
				why := element(p.src, "why")
				want := text(c["v2.cap.platforms.text"])
				if !strings.Contains(text(why), want) || !strings.Contains(text(why), text(c["v2.cap.platforms.title"])) {
					t.Errorf("%s: #why lacks the v2.cap.platforms card %q", p.name, want)
				}
				if old := text(c["hero.cap.platforms.text"]); old != "" && old != want && strings.Contains(text(why), old) {
					t.Errorf("%s: #why still shows the old hero.cap.platforms text", p.name)
				}
			}
		}
		if seen != 3 {
			t.Errorf("%d Arabic v2 pages, want 3", seen)
		}
	})
}

func fileExists(root, rel string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	return err == nil
}

func jsonNum(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}
