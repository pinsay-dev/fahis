package benchsite

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

//go:embed v2.html.tmpl
var v2Template string

const (
	docsBase    = repoURL + "/blob/main/docs/"
	roundsIndex = repoURL + "/tree/main/docs/benchmark/rounds"
)

// v2Page is one page of the v2 site. Hrefs are relative to the page's own folder.
type v2Page struct {
	Lang, Dir, OtherLang               string
	Page                               string // "home", "results" or "compare"
	TitleKey, DescKey                  string
	Base                               string // to docs/ (assets)
	Canonical, AltEN, AltAR, SiteURL   string
	Other                              string // the same page in the other language
	HomeHref, ResultsHref, CompareHref string
	DocsURL, RepoURL, RawURL           string
	LogoW, LogoH                       int
	JSONLD                             template.HTML
	Home                               *v2Home
	Results                            *v2Results
	Coverage                           coverageView
}

type v2Results struct {
	Rounds            []roundView // Body = the v2round HTML, executed with that round's own Metrics
	Planned           []plannedView
	Methods           []methodView
	Strengths, Limits []pointView
}

// v2Rounds is the measured data the v2 pages draw on.
type v2Rounds struct {
	Measured, Planned []Round
	Metrics           map[string]*Metrics
	Headline          Round
	Home              Round    // the round the v2 numbers quote
	Page              *Metrics // headline metrics merged with the newest authoring round's
	Authoring         *Round   // nil when there is none
}

type v2Home struct {
	Sample template.HTML
	Bars   []v2Bar
	Stats  []pointView
	Caps   []pointView
	Steps  []pointView
	Limits []pointView
	Matrix v2Matrix
}

type v2Bar struct {
	Name, NameKey, ID string
	Fahis             bool
}

type v2Matrix struct {
	Head []string // copy keys cov.attr.<id>
	Rows []v2MatrixRow
}

type v2MatrixRow struct {
	Name, NameKey string
	Cells         []covCellView
}

var (
	v2Bars = []v2Bar{
		{Name: "Fahis", ID: "arabic.fahis.total", Fahis: true},
		{NameKey: "v2.chart.maestro_regex", ID: "arabic.maestro-regex.total"},
		{NameKey: "v2.chart.appium_regex", ID: "arabic.appium-regex.total"},
		{Name: "Espresso", ID: "arabic.espresso.total"},
		{Name: "Maestro", ID: "arabic.maestro.total"},
		{Name: "Appium", ID: "arabic.appium.total"},
	}
	// The v2 pages' cards and verdict: v2-only copy keys that quote the home round (and other rounds through
	// rounds.<id>.*); the v1 page keeps cardsList, limitsList and strengthsList.
	v2StatsList = []pointView{
		{Key: "v2.card.reliability", Icon: "check", Figure: true, Method: "reliability"},
		{Key: "v2.card.breaks", Icon: "shield", Figure: true, Method: "breaks"},
		{Key: "v2.card.time", Icon: "time", Figure: true, Method: "time"},
	}
	v2LimitsList = []pointView{
		{Key: "v2.limits.speed", Icon: "time", Figure: true, Method: "time"},
		{Key: "v2.limits.authoring", Icon: "pen", Figure: true, Round: "2026-12-13-antennapod-ai-authoring"},
		{Key: "v2.limits.resources", Icon: "cpu", Figure: true, Method: "resources"},
		{Key: "v2.limits.tv", Icon: "devices", Figure: true, Round: "2026-12-06-jellyfin-androidtv"},
		{Key: "limits.devices", Icon: "phone"},
	}
	v2StrengthsList = []pointView{
		{Key: "v2.strengths.arabic", Icon: "arabic", Figure: true, Method: "arabic"},
		{Key: "v2.strengths.reliability", Icon: "check", Figure: true, Method: "reliability"},
		{Key: "v2.strengths.breaks", Icon: "shield", Figure: true, Method: "breaks"},
		{Key: "v2.strengths.host", Icon: "memory", Figure: true, Method: "resources"},
		{Key: "strengths.authoring", Icon: "pen", Figure: true, Round: "2026-12-13-antennapod-ai-authoring"},
	}
	// v2CapsList is the v2 home's "Why Fahis" cards; the third is the replay claim (the v1 page keeps capsList).
	v2CapsList = []pointView{
		{Key: "hero.cap.source", Icon: "box"},
		{Key: "hero.cap.platforms", Icon: "devices"},
		{Key: "v2.cap.replay", Icon: "replay"},
		{Key: "hero.cap.arabic", Icon: "arabic"},
	}
	v2MatrixTools = []string{"fahis", "espresso", "maestro", "appium"}
	v2MatrixAttrs = []string{"needs_source", "ios", "smart_tv", "arabic_rtl", "ai_mcp"}
	yamlKeyRe     = regexp.MustCompile(`(?m)^(\s*(?:- )?)([A-Za-z][A-Za-z0-9]*):`)
	yamlCommentRe = regexp.MustCompile(`(?m)^(\s*)(#.*)$`)
)

// sampleHTML escapes the YAML sample and marks comment lines (span.c) and keys (span.k).
func sampleHTML(src string) template.HTML {
	esc := template.HTMLEscapeString(strings.TrimRight(src, "\n"))
	esc = yamlCommentRe.ReplaceAllString(esc, `$1<span class="c">$2</span>`)
	esc = yamlKeyRe.ReplaceAllString(esc, `$1<span class="k">$2</span>:`)
	return template.HTML(esc) //nolint:gosec // escaped above, markup from fixed patterns
}

// arabicRunRe is a run of Arabic script (spaces inside a run stay in it).
var arabicRunRe = regexp.MustCompile(`\p{Arabic}[\p{Arabic}\x{064B}-\x{065F}\x{0670}\x{0640} ]*`)

// sampleCodeHTML escapes a sample file and marks each run of Arabic text with lang="ar" (WCAG 2.2 3.1.2).
func sampleCodeHTML(src string) template.HTML {
	esc := template.HTMLEscapeString(src)
	esc = arabicRunRe.ReplaceAllStringFunc(esc, func(run string) string {
		trimmed := strings.TrimRight(run, " ")
		return `<span lang="ar">` + trimmed + `</span>` + run[len(trimmed):]
	})
	return template.HTML(esc) //nolint:gosec // escaped above; markup from fixed patterns
}

// buildMatrix picks the home page's small yes/no matrix out of the coverage view.
func buildMatrix(cv coverageView, attrIDs []string) (v2Matrix, error) {
	var m v2Matrix
	idx := map[string]int{}
	for i, id := range attrIDs {
		idx[id] = i
	}
	cols := make([]int, 0, len(v2MatrixAttrs))
	for _, a := range v2MatrixAttrs {
		i, ok := idx[a]
		if !ok {
			return m, fmt.Errorf("benchsite: v2 matrix: no coverage attribute %s", a)
		}
		cols = append(cols, i)
		m.Head = append(m.Head, "cov.attr."+a)
	}
	for _, id := range v2MatrixTools {
		var found *covEntryView
		for i := range cv.Entries {
			if cv.Entries[i].ID == id {
				found = &cv.Entries[i]
			}
		}
		if found == nil {
			return m, fmt.Errorf("benchsite: v2 matrix: no measured coverage entry %s", id)
		}
		row := v2MatrixRow{Name: found.Name, NameKey: found.NameKey}
		for _, c := range cols {
			row.Cells = append(row.Cells, found.Cells[c])
		}
		m.Rows = append(m.Rows, row)
	}
	return m, nil
}

// v2Hrefs fills the path-dependent fields of a page: Page, Base, Canonical, AltEN, AltAR, Other and the nav hrefs.
func v2Hrefs(lang, page string) v2Page {
	p := v2Page{
		Lang: lang, Page: page, SiteURL: siteURL, RepoURL: repoURL,
		Dir: "ltr", OtherLang: "ar",
		ResultsHref: "results/", CompareHref: "compare/", HomeHref: "./",
		DocsURL: docsBase + lang + "/quick-start.md",
	}
	if lang == "ar" {
		p.Dir, p.OtherLang = "rtl", "en"
	}
	if page == "home" {
		p.AltEN, p.AltAR = siteURL, siteURL+"ar/"
		if lang == "ar" {
			p.Base, p.Canonical, p.Other = "../", siteURL+"ar/", "../"
		} else {
			p.Base, p.Canonical, p.Other = "", siteURL, "ar/"
		}
		return p
	}
	p.AltEN, p.AltAR = siteURL+page+"/", siteURL+"ar/"+page+"/"
	p.HomeHref, p.ResultsHref, p.CompareHref = "../", "../results/", "../compare/"
	if lang == "ar" {
		p.Base, p.Canonical, p.Other = "../../", p.AltAR, "../../"+page+"/"
	} else {
		p.Base, p.Canonical, p.Other = "../", p.AltEN, "../ar/"+page+"/"
	}
	return p
}

// renderV2 builds the v2 pages (home, results, compare), one per language. Keys are repo-relative paths.
func renderV2(repoRoot string, copies map[string]map[string]string, cvs map[string]coverageView, attrIDs []string,
	rd v2Rounds, logoW, logoH int) (map[string][]byte, error) {
	sample, err := os.ReadFile(filepath.Join(repoRoot, "docs", "benchmark", "sample.fahis.yaml"))
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	byDate := slices.Clone(rd.Measured)
	slices.SortStableFunc(byDate, func(a, b Round) int {
		if c := strings.Compare(b.Date, a.Date); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	newest := byDate[0].Date
	dist := make([]map[string]any, 0, len(byDate))
	for _, r := range byDate {
		dist = append(dist, map[string]any{
			"@type":          "DataDownload",
			"name":           r.ID,
			"contentUrl":     treeBase + r.ID + "/data",
			"encodingFormat": "text/tab-separated-values",
		})
	}
	run := func(file, name string, c *ctx, p v2Page) error {
		tpl, err := c.parse()
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := tpl.ExecuteTemplate(&buf, name, p); err != nil {
			return fmt.Errorf("benchsite: %s: %w", file, err)
		}
		out[file] = tidy(buf.String())
		return nil
	}
	for _, l := range []struct{ lang, home, results, compare string }{
		{"en", "docs/index.html", "docs/results/index.html", "docs/compare/index.html"},
		{"ar", "docs/ar/index.html", "docs/ar/results/index.html", "docs/ar/compare/index.html"},
	} {
		p := v2Hrefs(l.lang, "home")
		p.TitleKey = "v2.page.title"
		p.DescKey = "v2.page.description"
		p.LogoW, p.LogoH = logoW, logoH
		p.RawURL = roundsIndex
		mx, err := buildMatrix(cvs[l.lang], attrIDs)
		if err != nil {
			return nil, err
		}
		p.Home = &v2Home{
			Sample: sampleHTML(string(sample)), Bars: v2Bars, Stats: v2StatsList,
			Caps: v2CapsList, Steps: stepsList, Limits: v2LimitsList, Matrix: mx,
		}
		p.JSONLD, err = ldScript([]map[string]any{
			{"@context": "https://schema.org", "@type": "SoftwareApplication", "name": "Fahis", "alternateName": "فاحِص",
				"applicationCategory": "DeveloperApplication", "operatingSystem": "Android, iOS, macOS, Linux, Windows",
				"license": "https://www.apache.org/licenses/LICENSE-2.0", "url": p.Canonical, "sameAs": []string{repoURL},
				"inLanguage": l.lang, "description": copies[l.lang]["v2.page.description"], "isAccessibleForFree": true},
			{"@context": "https://schema.org", "@type": "WebSite", "name": "Fahis", "url": p.Canonical, "inLanguage": l.lang},
		})
		if err != nil {
			return nil, err
		}
		hc := &ctx{copy: copies[l.lang], m: rd.Page, base: p.Base, tpl: v2Template}
		if err := run(l.home, "home", hc, p); err != nil {
			return nil, err
		}

		rp := v2Hrefs(l.lang, "results")
		rp.TitleKey = "v2.results.page_title"
		rp.DescKey = "v2.results.description"
		rp.LogoW, rp.LogoH = logoW, logoH
		rp.RawURL = roundsIndex
		views, err := prepareRounds(byDate, rd.Metrics, copies[l.lang], rp.Base)
		if err != nil {
			return nil, err
		}
		for i := range views {
			rc := &ctx{copy: copies[l.lang], m: rd.Metrics[views[i].ID], base: rp.Base, tpl: v2Template}
			tpl, err := rc.parse()
			if err != nil {
				return nil, err
			}
			var buf bytes.Buffer
			if err := tpl.ExecuteTemplate(&buf, "v2round", views[i]); err != nil {
				return nil, fmt.Errorf("benchsite: %s: round %s: %w", l.results, views[i].ID, err)
			}
			views[i].Body = template.HTML(buf.String()) //nolint:gosec // produced by html/template above
			label, err := rc.t(views[i].TitleKey)
			if err != nil {
				return nil, err
			}
			views[i].JumpLabel = label
		}
		rp.Results = &v2Results{
			Rounds: views, Planned: plannedViews(rd.Planned), Methods: methodViews(rd.Headline, rd.Authoring),
			Strengths: v2StrengthsList, Limits: v2LimitsList,
		}
		rp.JSONLD, err = ldScript([]map[string]any{
			{"@context": "https://schema.org", "@type": "Dataset", "name": copies[l.lang]["v2.ld.dataset"],
				"description": copies[l.lang]["v2.results.description"], "url": rp.Canonical, "inLanguage": l.lang,
				"creator":             map[string]any{"@type": "Organization", "name": "Fahis", "url": repoURL},
				"isAccessibleForFree": true, "dateModified": newest, "distribution": dist},
			breadcrumb(l.lang, rp, copies[l.lang]["v2.nav.benchmark"]),
		})
		if err != nil {
			return nil, err
		}
		if err := run(l.results, "results", hc.with(rp.Base), rp); err != nil {
			return nil, err
		}

		cp := v2Hrefs(l.lang, "compare")
		cp.TitleKey = "v2.compare.page_title"
		cp.DescKey = "v2.compare.description"
		cp.LogoW, cp.LogoH = logoW, logoH
		cp.RawURL = roundsIndex
		cp.Coverage = cvs[l.lang]
		cp.JSONLD, err = ldScript([]map[string]any{
			breadcrumb(l.lang, cp, copies[l.lang]["v2.nav.compare"]),
		})
		if err != nil {
			return nil, err
		}
		if err := run(l.compare, "compare", hc.with(cp.Base), cp); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (c *ctx) with(base string) *ctx {
	n := *c
	n.base = base
	return &n
}

// ldScript renders the page's schema.org data as one <script type="application/ld+json"> element. Values come from
// the copy and the round data; json.Marshal escapes <, > and & so the block cannot end the element early.
func ldScript(items []map[string]any) (template.HTML, error) {
	b, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return template.HTML(`<script type="application/ld+json">` + string(b) + `</script>`), nil //nolint:gosec // marshalled JSON, HTML-escaped by encoding/json
}

func breadcrumb(lang string, p v2Page, name string) map[string]any {
	home := siteURL
	if lang == "ar" {
		home = siteURL + "ar/"
	}
	return map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": []map[string]any{
		{"@type": "ListItem", "position": 1, "name": "Fahis", "item": home},
		{"@type": "ListItem", "position": 2, "name": name, "item": p.Canonical},
	}}
}
