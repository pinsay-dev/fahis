package benchsite

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed v2.html.tmpl
var v2Template string

const docsBase = repoURL + "/blob/main/docs/"

// v2Page is one page of the v2 site. Hrefs are relative to the page's own folder.
type v2Page struct {
	Lang, Dir, OtherLang               string
	Page                               string // "home", "results" or "compare"
	TitleKey                           string
	Base                               string // to docs/ (assets)
	Canonical, AltEN, AltAR, SiteURL   string
	Other                              string // the same page in the other language
	HomeHref, ResultsHref, CompareHref string
	V1Href, DocsURL, RepoURL, RawURL   string
	LogoW, LogoH                       int
	Home                               *v2Home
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
		{Name: "Espresso", ID: "arabic.espresso.total"},
		{Name: "Maestro", ID: "arabic.maestro.total"},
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
		ResultsHref: "results/", CompareHref: "compare/", HomeHref: "./", V1Href: "v1/",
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
	p.HomeHref, p.ResultsHref, p.CompareHref, p.V1Href = "../", "../results/", "../compare/", "../v1/"
	if lang == "ar" {
		p.Base, p.Canonical, p.Other = "../../", p.AltAR, "../../"+page+"/"
	} else {
		p.Base, p.Canonical, p.Other = "../", p.AltEN, "../ar/"+page+"/"
	}
	return p
}

// renderV2 builds the v2 home pages, one per language. Keys are repo-relative paths.
func renderV2(repoRoot string, copies map[string]map[string]string, cvs map[string]coverageView, attrIDs []string,
	m *Metrics, headlineID string, logoW, logoH int) (map[string][]byte, error) {
	sample, err := os.ReadFile(filepath.Join(repoRoot, "docs", "benchmark", "sample.fahis.yaml"))
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, l := range []struct{ lang, file string }{{"en", "docs/index.html"}, {"ar", "docs/ar/index.html"}} {
		p := v2Hrefs(l.lang, "home")
		p.TitleKey = "v2.page.title"
		p.LogoW, p.LogoH = logoW, logoH
		p.RawURL = treeBase + headlineID
		mx, err := buildMatrix(cvs[l.lang], attrIDs)
		if err != nil {
			return nil, err
		}
		p.Home = &v2Home{
			Sample: sampleHTML(string(sample)), Bars: v2Bars, Stats: cardsList[1:],
			Caps: capsList, Steps: stepsList, Limits: limitsList, Matrix: mx,
		}
		c := &ctx{copy: copies[l.lang], m: m, base: p.Base, tpl: v2Template}
		tpl, err := c.parse()
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if err := tpl.ExecuteTemplate(&buf, "home", p); err != nil {
			return nil, fmt.Errorf("benchsite: %s: %w", l.file, err)
		}
		out[l.file] = tidy(buf.String())
	}
	return out, nil
}
