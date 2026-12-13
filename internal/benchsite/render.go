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
	"strconv"
	"strings"
)

//go:embed page.html.tmpl
var pageTemplate string

const (
	siteURL    = "https://pinsay-dev.github.io/fahis/"
	repoURL    = "https://github.com/pinsay-dev/fahis"
	reportBase = repoURL + "/blob/main/docs/benchmark/rounds/"
	treeBase   = repoURL + "/tree/main/docs/benchmark/rounds/"
)

// methodDefs lists the method blocks: id, the report heading's GitHub slug.
var methodDefs = []struct{ ID, Anchor string }{
	{"reliability", "clean-runs-english"},
	{"arabic", "arabic-text-matching"},
	{"breaks", "seeded-breaks"},
	{"time", "clean-runs-english"},
	{"resources", "clean-runs-english"},
	{"authoring", "authoring-cost"},
	{"errors", "error-paths"},
}

var (
	placeholderRe = regexp.MustCompile(`\{\{([^{}]+)\}\}`)
	boldRe        = regexp.MustCompile(`\*\*(.+?)\*\*`)
	linkRe        = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
)

// Render builds the v2 pages and the v1 backup from the data under repoRoot. Keys are repo-relative paths.
func Render(repoRoot string) (map[string][]byte, error) {
	rounds, err := LoadRounds(filepath.Join(repoRoot, "docs", "benchmark", "rounds"))
	if err != nil {
		return nil, err
	}
	cov, err := LoadCoverage(filepath.Join(repoRoot, "docs", "benchmark", "coverage.json"))
	if err != nil {
		return nil, err
	}
	en, err := loadCopy(filepath.Join(repoRoot, "docs", "benchmark", "copy.en.json"))
	if err != nil {
		return nil, err
	}
	ar, err := loadCopy(filepath.Join(repoRoot, "docs", "benchmark", "copy.ar.json"))
	if err != nil {
		return nil, err
	}
	if missing := keyDiff(en, ar); missing != "" {
		return nil, fmt.Errorf("benchsite: copy.en.json and copy.ar.json differ in keys: %s", missing)
	}
	logoW, logoH, err := logoSize(filepath.Join(repoRoot, "docs", "brand", "fahis-logo-gold-transparent.svg"))
	if err != nil {
		return nil, err
	}

	var measured []Round
	var planned []Round
	metrics := map[string]*Metrics{}
	for _, r := range rounds {
		if r.Status == "measured" {
			m, err := LoadMetrics(r)
			if err != nil {
				return nil, err
			}
			metrics[r.ID] = m
			measured = append(measured, r)
		} else {
			planned = append(planned, r)
		}
	}
	if len(measured) == 0 {
		return nil, fmt.Errorf("benchsite: no measured round under docs/benchmark/rounds")
	}
	var headline Round
	var newestAuthoring *Round
	for i, r := range measured {
		if r.Headline {
			if r.Kind == "authoring" {
				return nil, fmt.Errorf("benchsite: round %s: an authoring round cannot be the headline", r.ID)
			}
			headline = r
		}
		if r.Kind == "authoring" && (newestAuthoring == nil || r.ID > newestAuthoring.ID) {
			newestAuthoring = &measured[i]
		}
	}
	pageMetrics := metrics[headline.ID]
	if newestAuthoring != nil {
		merged, err := pageMetrics.Merge(metrics[newestAuthoring.ID])
		if err != nil {
			return nil, err
		}
		pageMetrics = merged
	}
	release, err := currentRelease(repoRoot)
	if err != nil {
		return nil, err
	}
	v2Metrics, _, err := v2PageMetrics(measured, metrics, release)
	if err != nil {
		return nil, err
	}

	out := map[string][]byte{}
	copies := map[string]map[string]string{"en": en, "ar": ar}
	covViews := map[string]coverageView{}
	for _, lang := range []struct {
		code, dir, base, other, otherCode, canonical, file string
		copy                                               map[string]string
	}{
		{"en", "ltr", "../", "../ar/v1/", "ar", siteURL + "v1/", "docs/v1/index.html", en},
		{"ar", "rtl", "../../", "../../v1/?lang=en", "en", siteURL + "ar/v1/", "docs/ar/v1/index.html", ar},
	} {
		p := pageData{
			Lang: lang.code, Dir: lang.dir, Base: lang.base, Other: lang.other, OtherLang: lang.otherCode,
			Canonical: lang.canonical, SiteURL: siteURL, RepoURL: repoURL,
			AltEN: siteURL + "v1/", AltAR: siteURL + "ar/v1/",
			LogoW: logoW, LogoH: logoH,
			Caps: capsList, Cards: cardsList, Limits: limitsList, Strengths: strengthsList, Steps: stepsList,
			Headline: headline.ID,
			RawURL:   treeBase + headline.ID,
		}
		pageCtx := &ctx{copy: lang.copy, m: pageMetrics, base: lang.base}
		views, err := prepareRounds(measured, metrics, lang.copy, lang.base)
		if err != nil {
			return nil, err
		}
		for _, rv := range views {
			roundCtx := &ctx{copy: lang.copy, m: metrics[rv.ID], base: lang.base}
			tpl, err := roundCtx.parse()
			if err != nil {
				return nil, err
			}
			var buf bytes.Buffer
			if err := tpl.ExecuteTemplate(&buf, "round", rv); err != nil {
				return nil, fmt.Errorf("benchsite: %s: round %s: %w", lang.file, rv.ID, err)
			}
			rv.Body = template.HTML(buf.String()) //nolint:gosec // produced by html/template above
			p.Rounds = append(p.Rounds, rv)
		}
		p.Planned = plannedViews(planned)
		p.Methods = methodViews(headline, newestAuthoring)
		p.Coverage, err = buildCoverage(cov, lang.code, lang.copy)
		if err != nil {
			return nil, err
		}
		covViews[lang.code] = p.Coverage
		tpl, err := pageCtx.parse()
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if err := tpl.ExecuteTemplate(&buf, "page", p); err != nil {
			return nil, fmt.Errorf("benchsite: %s: %w", lang.file, err)
		}
		out[lang.file] = tidy(buf.String())
	}
	attrIDs := make([]string, 0, len(cov.Attributes))
	for _, a := range cov.Attributes {
		attrIDs = append(attrIDs, a.ID)
	}
	v2, err := renderV2(repoRoot, copies, covViews, attrIDs, v2Rounds{Measured: measured, Planned: planned, Metrics: metrics, Headline: headline, Page: v2Metrics, Authoring: newestAuthoring}, logoW, logoH)
	if err != nil {
		return nil, err
	}
	for k, v := range v2 {
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("benchsite: v2 page %s collides with an existing page", k)
		}
		out[k] = v
	}
	for k, v := range map[string][]byte{
		"docs/sitemap.xml": sitemap(newestMeasuredDate(measured)),
		"docs/robots.txt":  []byte(robotsTxt),
	} {
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("benchsite: %s collides with an existing page", k)
		}
		out[k] = v
	}
	return out, nil
}

// newestMeasuredDate returns the largest Date across measured rounds.
func newestMeasuredDate(measured []Round) string {
	var newest string
	for _, r := range measured {
		if r.Date > newest {
			newest = r.Date
		}
	}
	return newest
}

// sitemap lists the six v2 pages with their language alternates; lastmod is the newest measured round's date.
func sitemap(lastmod string) []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">` + "\n")
	for _, page := range []string{"", "results/", "compare/"} {
		en, ar := siteURL+page, siteURL+"ar/"+page
		for _, loc := range []string{en, ar} {
			b.WriteString("<url><loc>" + loc + "</loc><lastmod>" + lastmod + "</lastmod>")
			b.WriteString(`<xhtml:link rel="alternate" hreflang="en" href="` + en + `"/>`)
			b.WriteString(`<xhtml:link rel="alternate" hreflang="ar" href="` + ar + `"/>`)
			b.WriteString(`<xhtml:link rel="alternate" hreflang="x-default" href="` + en + `"/></url>` + "\n")
		}
	}
	b.WriteString("</urlset>\n")
	return []byte(b.String())
}

const robotsTxt = "User-agent: *\nAllow: /\nSitemap: " + siteURL + "sitemap.xml\n"

// releaseRe finds the newest release heading of CHANGELOG.en.md ("## 0.1.7 (2026-12-08)").
var releaseRe = regexp.MustCompile(`(?m)^## (\d+\.\d+\.\d+) \(`)

// currentRelease is the version of the first release heading in CHANGELOG.en.md: the one place the site reads it.
func currentRelease(repoRoot string) (string, error) {
	b, err := os.ReadFile(filepath.Join(repoRoot, "CHANGELOG.en.md"))
	if err != nil {
		return "", err
	}
	m := releaseRe.FindSubmatch(b)
	if m == nil {
		return "", fmt.Errorf("benchsite: CHANGELOG.en.md: no release heading \"## X.Y.Z (\"")
	}
	return string(m[1]), nil
}

// v2PageMetrics is what the v2 pages' own copy resolves against: the home round (the headline when no round sets
// "home") merged with the newest authoring round, every measured round's metrics under "rounds.<id>.<metric>",
// and "site.release".
func v2PageMetrics(measured []Round, metrics map[string]*Metrics, release string) (*Metrics, Round, error) {
	var home, headline Round
	var authoring *Round
	for i, r := range measured {
		if r.Headline {
			headline = r
		}
		if r.Home {
			home = r
		}
		if r.Kind == "authoring" && (authoring == nil || r.ID > authoring.ID) {
			authoring = &measured[i]
		}
	}
	if home.ID == "" {
		home = headline
	}
	out := &Metrics{values: map[string]string{}}
	for k, v := range metrics[home.ID].values {
		out.values[k] = v
	}
	if authoring != nil {
		merged, err := out.Merge(metrics[authoring.ID])
		if err != nil {
			return nil, Round{}, err
		}
		out = merged
	}
	for _, r := range measured {
		for k, v := range metrics[r.ID].values {
			out.values["rounds."+r.ID+"."+k] = v
		}
	}
	out.values["site.release"] = release
	return out, home, nil
}

var preOpen = regexp.MustCompile(`<pre[\s>]`)

// tidy drops blank lines and trailing spaces and ends the file with one newline. Lines inside a <pre> element
// (open at the line's start or still open at its end) are kept verbatim: code samples are shown unedited.
func tidy(s string) []byte {
	var b strings.Builder
	inPre := false
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		open := inPre
		inPre = preState(inPre, line)
		if open || inPre {
			b.WriteString(line)
			b.WriteByte('\n')
			continue
		}
		line = strings.TrimRight(line, " \t")
		if line == "" {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// preState reports whether a <pre> element is open after line, given whether one was open before it.
func preState(open bool, line string) bool {
	for {
		if open {
			i := strings.Index(line, "</pre>")
			if i < 0 {
				return true
			}
			line, open = line[i+len("</pre>"):], false
			continue
		}
		loc := preOpen.FindStringIndex(line)
		if loc == nil {
			return false
		}
		line, open = line[loc[1]:], true
	}
}

func loadCopy(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c map[string]string
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if dec.More() {
		return nil, fmt.Errorf("%s: more than one JSON value", path)
	}
	return c, nil
}

func keyDiff(a, b map[string]string) string {
	var parts []string
	for k := range a {
		if _, ok := b[k]; !ok {
			parts = append(parts, "missing in copy.ar.json: "+k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			parts = append(parts, "missing in copy.en.json: "+k)
		}
	}
	slices.Sort(parts)
	return strings.Join(parts, "; ")
}

var viewBoxRe = regexp.MustCompile(`viewBox="\s*[-\d.]+\s+[-\d.]+\s+([\d.]+)\s+([\d.]+)\s*"`)

// logoSize returns the logo's width and height for a height of 40, from the SVG's viewBox.
func logoSize(path string) (int, int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, err
	}
	m := viewBoxRe.FindSubmatch(data)
	if m == nil {
		return 0, 0, fmt.Errorf("%s: no viewBox", path)
	}
	w, err1 := strconv.ParseFloat(string(m[1]), 64)
	h, err2 := strconv.ParseFloat(string(m[2]), 64)
	if err1 != nil || err2 != nil || h <= 0 {
		return 0, 0, fmt.Errorf("%s: bad viewBox", path)
	}
	const height = 40
	return int(w/h*height + 0.5), height, nil
}

// ctx binds the copy and one round's metrics to the template functions.
type ctx struct {
	copy map[string]string
	m    *Metrics
	base string
	tpl  string // template source; empty means the v1 page template
}

func (c *ctx) parse() (*template.Template, error) {
	src := c.tpl
	if src == "" {
		src = pageTemplate
	}
	return template.New("root").Funcs(template.FuncMap{
		"t":    c.t,
		"tx":   c.tx,
		"m":    c.metric,
		"frac": c.frac,
	}).Parse(src)
}

func dataElement(id, v string) string {
	ev := template.HTMLEscapeString(v)
	return `<data value="` + ev + `" data-metric="` + template.HTMLEscapeString(id) + `">` + ev + `</data>`
}

// t renders a copy value: escaped, {{id}} as <data> elements, **bold**, [text](href).
func (c *ctx) t(key string) (template.HTML, error) {
	s, ok := c.copy[key]
	if !ok {
		return "", fmt.Errorf("benchsite: unknown copy key %q", key)
	}
	var perr error
	esc := template.HTMLEscapeString(s)
	esc = placeholderRe.ReplaceAllStringFunc(esc, func(p string) string {
		id := strings.TrimSpace(p[2 : len(p)-2])
		v, err := c.m.Lookup(id)
		if err != nil && perr == nil {
			perr = fmt.Errorf("copy key %q: %w", key, err)
		}
		return dataElement(id, v)
	})
	if perr != nil {
		return "", perr
	}
	esc = linkRe.ReplaceAllStringFunc(esc, func(l string) string {
		sub := linkRe.FindStringSubmatch(l)
		href := sub[2]
		switch {
		case strings.HasPrefix(href, "#"), strings.HasPrefix(href, "https://"):
		case strings.HasPrefix(href, "data/"):
			href = c.base + href
		default:
			if perr == nil {
				perr = fmt.Errorf("copy key %q: link %q must start with #, https:// or data/", key, href)
			}
		}
		return `<a href="` + href + `">` + sub[1] + `</a>`
	})
	if perr != nil {
		return "", perr
	}
	esc = boldRe.ReplaceAllString(esc, "<strong>$1</strong>")
	return template.HTML(esc), nil //nolint:gosec // escaped above, markup added from fixed patterns
}

// tx returns a copy value as plain text for attributes; it refuses placeholders.
func (c *ctx) tx(key string) (string, error) {
	s, ok := c.copy[key]
	if !ok {
		return "", fmt.Errorf("benchsite: unknown copy key %q", key)
	}
	if strings.Contains(s, "{{") || strings.Contains(s, "**") {
		return "", fmt.Errorf("benchsite: copy key %q has markup and cannot be used as plain text", key)
	}
	return s, nil
}

func (c *ctx) metric(id string) (template.HTML, error) {
	v, err := c.m.Lookup(id)
	if err != nil {
		return "", err
	}
	return template.HTML(dataElement(id, v)), nil //nolint:gosec // escaped by dataElement
}

// frac is a bar's fraction 0..1: with of set, id divided by of; a cell "a/b" is a divided by b; a number is divided by
// the largest number among peers; anything else is 0.
func (c *ctx) frac(id, of string, peers []string) (string, error) {
	v, err := c.m.Lookup(id)
	if err != nil {
		return "", err
	}
	f := 0.0
	if of != "" {
		d, err := c.m.Lookup(of)
		if err != nil {
			return "", err
		}
		f = ratio(v, d)
	} else if a, b, ok := strings.Cut(v, "/"); ok {
		f = ratio(a, b)
	} else if x, err := strconv.ParseFloat(v, 64); err == nil {
		largest := 0.0
		for _, p := range peers {
			pv, err := c.m.Lookup(p)
			if err != nil {
				return "", err
			}
			if y, err := strconv.ParseFloat(pv, 64); err == nil && y > largest {
				largest = y
			}
		}
		if largest > 0 {
			f = x / largest
		}
	}
	if f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	return strconv.FormatFloat(f, 'f', 3, 64), nil
}

func ratio(a, b string) float64 {
	x, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
	y, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if err1 != nil || err2 != nil || y <= 0 {
		return 0
	}
	return x / y
}

func (m *Metrics) has(id string) bool {
	_, ok := m.values[id]
	return ok
}

// ---- view models ----

type pageData struct {
	Lang, Dir, Base, Other, OtherLang string
	Canonical, SiteURL, RepoURL       string
	AltEN, AltAR                      string
	LogoW, LogoH                      int
	Headline, RawURL                  string
	Rounds                            []roundView
	Planned                           []plannedView
	Methods                           []methodView
	Coverage                          coverageView
	Caps, Cards, Limits, Strengths    []pointView
	Steps                             []pointView
}

// pointView is one item of the hero capabilities, the headline cards, #limits or #strengths.
type pointView struct {
	Key    string // copy key prefix: Key+".title", Key+".text", and Key+".figure" when Figure
	Icon   string // sprite id without "i-"
	Figure bool
	Method string // "#m-<Method>" link with card.more; "" for none
	Round  string // "#round-<Round>" link with card.more; "" for none
}

var (
	capsList = []pointView{
		{Key: "hero.cap.source", Icon: "box"},
		{Key: "hero.cap.platforms", Icon: "devices"},
		{Key: "hero.cap.ai", Icon: "agent"},
		{Key: "hero.cap.arabic", Icon: "arabic"},
	}
	cardsList = []pointView{
		{"card.arabic", "arabic", true, "arabic", ""},
		{"card.reliability", "check", true, "reliability", ""},
		{"card.breaks", "shield", true, "breaks", ""},
		{"card.time", "time", true, "time", ""},
	}
	// limitsList and strengthsList carry an authoring item that quotes ai.* metrics: the pages render only while
	// docs/benchmark/rounds holds a measured authoring round (its metrics are merged into the page's).
	limitsList = []pointView{
		{"limits.speed", "time", true, "time", ""},
		{"limits.authoring", "pen", true, "ai", ""},
		{"limits.resources", "cpu", true, "resources", ""},
		{"limits.devices", "phone", false, "", ""},
	}
	strengthsList = []pointView{
		{"strengths.arabic", "arabic", true, "arabic", ""},
		{"strengths.reliability", "check", true, "reliability", ""},
		{"strengths.breaks", "shield", true, "breaks", ""},
		{"strengths.host", "memory", true, "resources", ""},
		{"strengths.authoring", "pen", true, "ai", ""},
	}
	stepsList = []pointView{
		{Key: "how.connect", Icon: "plug"},
		{Key: "how.explore", Icon: "agent"},
		{Key: "how.save", Icon: "file"},
		{Key: "how.replay", Icon: "replay"},
	}
	tabIcons = map[string]string{
		"reliability": "check", "arabic": "arabic", "breaks": "bug", "time": "time",
		"resources": "cpu", "authoring": "pen", "errors": "alert", "focus": "devices",
	}
)

// prepareRounds builds each measured round's view (without Body) for one language.
func prepareRounds(measured []Round, metrics map[string]*Metrics, copy map[string]string, base string) ([]roundView, error) {
	var out []roundView
	for _, r := range measured {
		rv, err := buildRound(r, metrics[r.ID])
		if err != nil {
			return nil, err
		}
		rv.Base = base
		rv.TabIcons = tabIcons
		rv.ReportURL = reportBase + r.ID + "/" + r.Report
		if v, ok := copy["round."+r.ID+".note"]; ok && strings.TrimSpace(v) != "" {
			rv.NoteKey = "round." + r.ID + ".note"
		}
		rv.TitleKey = "res.round"
		if r.Kind == "authoring" {
			rv.TitleKey = "ai.round"
		}
		if v, ok := copy["round."+r.ID+".title"]; ok && strings.TrimSpace(v) != "" {
			rv.TitleKey = "round." + r.ID + ".title"
		}
		for i := 1; ; i++ {
			k := "round." + r.ID + ".limit." + strconv.Itoa(i)
			if v, ok := copy[k]; !ok || strings.TrimSpace(v) == "" {
				break
			}
			rv.LimitKeys = append(rv.LimitKeys, k)
		}
		for i := range rv.Panels {
			k := "round." + r.ID + "." + rv.Panels[i].ID + ".caption"
			if v, ok := copy[k]; !ok || strings.TrimSpace(v) == "" {
				k = "res." + rv.Panels[i].ID + ".caption"
				if r.Kind == "authoring" {
					k = "ai.caption"
				}
			}
			rv.Panels[i].CaptionKey = k
		}
		out = append(out, rv)
	}
	return out, nil
}

func methodViews(headline Round, ai *Round) []methodView {
	var out []methodView
	for _, md := range methodDefs {
		out = append(out, methodView{
			ID: md.ID, TitleKey: "method." + md.ID + ".title", BodyKey: "method." + md.ID + ".body",
			ReportURL: reportBase + headline.ID + "/" + headline.Report + "#" + md.Anchor,
			RawURL:    treeBase + headline.ID + "/data",
		})
	}
	if ai != nil {
		out = append(out, methodView{
			ID: "ai", TitleKey: "ai.method.title", BodyKey: "ai.method.body",
			ReportURL: reportBase + ai.ID + "/" + ai.Report + "#setup", RawURL: treeBase + ai.ID + "/data/ai",
		})
	}
	return out
}

func plannedViews(planned []Round) []plannedView {
	var out []plannedView
	for _, r := range planned {
		pv := plannedView{ID: r.ID}
		for _, t := range r.Tools {
			pv.Tools = append(pv.Tools, t.Name)
		}
		out = append(out, pv)
	}
	return out
}

type plannedView struct {
	ID    string
	Tools []string
}

type methodView struct {
	ID, TitleKey, BodyKey, ReportURL, RawURL string
}

type roundView struct {
	ID          string
	Base        string
	TabIcons    map[string]string
	Tools       []RoundTool
	Versions    []RoundTool
	Panels      []panelView
	Body        template.HTML
	NoteKey     string
	ReportURL   string
	Kind        string
	Agent       *RoundAgent
	Samples     []sampleView
	AIVersions  []RoundTool
	SampleTools []sampleTool
	TitleKey    string        // copy key of the round's heading
	JumpLabel   template.HTML // the round's title, for the v2 jump list
	LimitKeys   []string      // copy keys of "what this round does not show", in order
}

// sampleView is one tool's sample file of an authoring round, for the side-by-side viewer.
type sampleView struct {
	Tool, Name, NameKey, Lang, File, URL, Code string
	CodeHTML                                   template.HTML
}

// sampleTool is one tool's sample files of an authoring round, for the static viewer.
type sampleTool struct {
	Tool, Name, NameKey, TestsURL string
	Files                         []sampleView
}

// toolLabel is the label of a tool: its name, or, when the name is empty, the copy key ai.tool.<id>.name.
func toolLabel(t RoundTool) (name, key string) {
	if t.Name != "" {
		return t.Name, ""
	}
	return "", "ai.tool." + t.ID + ".name"
}

type panelView struct {
	ID         string
	Blocks     []blockView
	CaptionKey string
}

type blockView struct {
	Runs   string      // "en", "ar" or ""
	Charts []chartView // the first is shown by default; more than one => a metric switch
	Tables []tableView
}

// chartView is one metric of a block: its bars scale to the largest bar of this chart.
type chartView struct {
	Series   string // metric key inside the panel; "" when the block has one chart
	LabelKey string // copy key of the switch button; "" when the block has one chart
	Better   string // "higher" or "lower"
	NoteKey  string // copy key of a note shown under this chart, or ""
	Bars     []barView
}

type barView struct {
	Tool, Name string
	NameKey    string // copy key of the label, when Name is empty
	ID, Of     string
	Peers      []string
	Unit       string // copy key of the unit, or ""
	NA         bool   // not comparable with the other bars (Espresso's host-only numbers)
}

type rowView struct {
	Tool  string // tool or mode id of the row; "" when the row is not one tool
	Cells []cell
}

type tableView struct {
	CaptionKey string
	Head       []cell
	Rows       []rowView
}

// cell Kind: "metric" (ID), "key" (copy Key), "verdicts" (Words), "text" (Text).
type cell struct {
	Kind, ID, Key, Text string
	Words               []string
}

func metricCell(id string) cell { return cell{Kind: "metric", ID: id} }
func keyCell(key string) cell   { return cell{Kind: "key", Key: key} }
func textCell(s string) cell    { return cell{Kind: "text", Text: s} }

func buildRound(r Round, m *Metrics) (roundView, error) {
	rv := roundView{ID: r.ID, Tools: r.Tools, Kind: r.Kind, Agent: r.Agent}
	for _, t := range r.Tools {
		if t.Version != "" {
			rv.Versions = append(rv.Versions, t)
		}
	}
	if r.Kind == "tv" {
		return buildTVRound(r, m, rv)
	}
	bld := builder{r: r, m: m}
	need, chart, perToolTable := bld.need, bld.chart, bld.perToolTable
	clean := func(loc string) func(tool, col string) string {
		return func(tool, col string) string { return "clean." + loc + "." + tool + "." + col }
	}
	cleanID := func(loc, series, ofCol string) func(string) (string, string) {
		return func(tool string) (string, string) {
			id := "clean." + loc + "." + tool + "." + series
			if ofCol == "" {
				return id, ""
			}
			return id, "clean." + loc + "." + tool + "." + ofCol
		}
	}

	if r.Kind == "authoring" {
		panel, samples, err := buildAuthoringPanel(r, chart, need)
		if err != nil {
			return rv, err
		}
		rv.Panels = []panelView{panel}
		rv.Samples = samples
		rv.AIVersions = rv.Versions
		rv.Versions = nil
		for _, t := range r.Tools {
			name, key := toolLabel(t)
			st := sampleTool{Tool: t.ID, Name: name, NameKey: key, TestsURL: treeBase + r.ID + "/data/ai/tests/" + t.ID}
			for _, sv := range samples {
				if sv.Tool == t.ID {
					st.Files = append(st.Files, sv)
				}
			}
			rv.SampleTools = append(rv.SampleTools, st)
		}
		return rv, nil
	}

	var panels []panelView
	type chartSpec struct {
		series, label, better, unit, note, of string
		naTool                                string
	}
	// reliability, time, resources: one block per run language.
	for _, spec := range []struct {
		id     string
		charts []chartSpec
		cols   []string
	}{
		{
			id:     "reliability",
			charts: []chartSpec{{better: "higher", of: "n"}},
			cols:   []string{"n", "pass", "fail"},
		},
		{
			id: "time",
			charts: []chartSpec{
				{series: "total_med", label: "tbl.total_med", better: "lower", unit: "unit.s"},
				{series: "tool_med", label: "tbl.tool_med", better: "lower", unit: "unit.s", note: "chart.note.tool_time"},
			},
			cols: []string{"total_med", "tool_med"},
		},
		{
			id: "resources",
			charts: []chartSpec{
				{series: "dev_cpu_s_med", label: "tbl.dev_cpu_s_med", better: "lower", unit: "unit.s"},
				{series: "rss_mb_med", label: "tbl.rss_mb_med", better: "lower", unit: "unit.mb", note: "chart.note.adb", naTool: "espresso"},
				{series: "host_cpu_s_med", label: "tbl.host_cpu_s_med", better: "lower", unit: "unit.s", note: "chart.note.adb", naTool: "espresso"},
			},
			cols: []string{"rss_mb_med", "host_cpu_s_med", "adb_cpu_s_med", "dev_cpu_s_med"},
		},
	} {
		p := panelView{ID: spec.id}
		for _, loc := range []string{"en", "ar"} {
			b := blockView{Runs: loc}
			for _, cs := range spec.charts {
				col := cs.series
				if col == "" {
					col = "pass"
				}
				cv, err := chart(cs.series, cs.label, cs.better, cs.unit, cs.note, cleanID(loc, col, cs.of), r.Tools...)
				if err != nil {
					return rv, err
				}
				if cs.naTool != "" {
					markNA(&cv, cs.naTool)
				}
				b.Charts = append(b.Charts, cv)
			}
			tbl, err := perToolTable("res."+spec.id+".title", spec.cols, clean(loc))
			if err != nil {
				return rv, err
			}
			b.Tables = []tableView{tbl}
			p.Blocks = append(p.Blocks, b)
		}
		panels = append(panels, p)
	}

	// arabic
	{
		modes := arabicModes(m, r.Tools)
		names := map[string]cell{}
		for _, mode := range modes {
			if i := slices.IndexFunc(r.Tools, func(t RoundTool) bool { return t.ID == mode }); i >= 0 {
				names[mode] = textCell(r.Tools[i].Name)
			} else {
				names[mode] = keyCell("mode." + mode)
			}
		}
		arabicChart := func(series, label string, idFor func(mode string) string) (chartView, error) {
			cv := chartView{Series: series, LabelKey: label, Better: "higher"}
			var peers []string
			for _, mode := range modes {
				peers = append(peers, idFor(mode))
			}
			for _, mode := range modes {
				id := idFor(mode)
				if err := need(id); err != nil {
					return cv, err
				}
				cv.Bars = append(cv.Bars, barView{Tool: mode, Name: names[mode].Text, NameKey: names[mode].Key, ID: id, Peers: peers})
			}
			return cv, nil
		}
		b := blockView{}
		totalChart, err := arabicChart("total", "tbl.total", func(mode string) string { return "arabic." + mode + ".total" })
		if err != nil {
			return rv, err
		}
		b.Charts = append(b.Charts, totalChart)
		forms := arabicForms(m)
		for _, f := range forms {
			fc, err := arabicChart("form-"+f, "form."+f, func(mode string) string { return "arabic.form." + f + "." + mode })
			if err != nil {
				return rv, err
			}
			b.Charts = append(b.Charts, fc)
		}
		score := tableView{CaptionKey: "res.arabic.title",
			Head: []cell{keyCell("tbl.mode"), keyCell("tbl.correct_accepts"), keyCell("tbl.correct_rejects"), keyCell("tbl.total")}}
		for _, mode := range modes {
			id := "arabic." + mode + ".total"
			score.Rows = append(score.Rows, rowView{Tool: mode, Cells: []cell{names[mode],
				metricCell("arabic." + mode + ".correct accepts"), metricCell("arabic." + mode + ".correct rejects"), metricCell(id)}})
		}
		form := tableView{CaptionKey: "res.arabic.form", Head: []cell{keyCell("tbl.form")}}
		for _, mode := range modes {
			form.Head = append(form.Head, names[mode])
		}
		for _, f := range forms {
			row := rowView{Cells: []cell{keyCell("form." + f)}}
			for _, mode := range modes {
				id := "arabic.form." + f + "." + mode
				if err := need(id); err != nil {
					return rv, err
				}
				row.Cells = append(row.Cells, metricCell(id))
			}
			form.Rows = append(form.Rows, row)
		}
		b.Tables = []tableView{score, form}
		panels = append(panels, panelView{ID: "arabic", Blocks: []blockView{b}})
	}
	// breaks
	{
		cols := []string{"runs", "caught", "false-pass", "false-alarm", "ok-pass", "n/a-resource-bound", "ttr_total_s_med", "recovery passes"}
		b := blockView{}
		for _, cs := range []struct {
			series, better string
		}{
			{"caught", "higher"},
			{"false-alarm", "lower"},
			{"false-pass", "lower"},
		} {
			cv, err := chart(cs.series, "tbl."+cs.series, cs.better, "", "", func(tool string) (string, string) {
				return "breaks." + tool + "." + cs.series, "breaks." + tool + ".runs"
			}, r.Tools...)
			if err != nil {
				return rv, err
			}
			b.Charts = append(b.Charts, cv)
		}
		tbl, err := perToolTable("res.breaks.title", cols, func(tool, col string) string { return "breaks." + tool + "." + col })
		if err != nil {
			return rv, err
		}
		matrix := tableView{CaptionKey: "res.breaks.matrix", Head: []cell{keyCell("tbl.break")}}
		for _, t := range r.Tools {
			matrix.Head = append(matrix.Head, textCell(t.Name))
		}
		for _, br := range breakIDs(m, r.Tools) {
			row := rowView{Cells: []cell{textCell(br)}}
			for _, t := range r.Tools {
				id := "breaks." + br + "." + t.ID
				v, err := m.Lookup(id)
				if err != nil {
					return rv, err
				}
				row.Cells = append(row.Cells, cell{Kind: "verdicts", ID: id, Words: strings.Split(v, ", ")})
			}
			matrix.Rows = append(matrix.Rows, row)
		}
		b.Tables = []tableView{tbl, matrix}
		panels = append(panels, panelView{ID: "breaks", Blocks: []blockView{b}})
	}
	// authoring: only tools that have authoring numbers
	{
		b := blockView{}
		var tools []RoundTool
		for _, t := range r.Tools {
			if m.has("authoring." + t.ID + ".wall") {
				tools = append(tools, t)
			}
		}
		cv, err := chart("", "", "lower", "unit.min", "", func(tool string) (string, string) {
			return "authoring." + tool + ".wall", ""
		}, tools...)
		if err != nil {
			return rv, err
		}
		b.Charts = []chartView{cv}
		tbl := tableView{CaptionKey: "res.authoring.title", Head: []cell{keyCell("tbl.tool"), keyCell("tbl.runs"), keyCell("tbl.minutes")}}
		for _, t := range tools {
			wall := "authoring." + t.ID + ".wall"
			runs := "authoring." + t.ID + ".runs"
			if err := need(runs); err != nil {
				return rv, err
			}
			tbl.Rows = append(tbl.Rows, rowView{Tool: t.ID, Cells: []cell{textCell(t.Name), metricCell(runs), metricCell(wall)}})
		}
		b.Tables = []tableView{tbl}
		panels = append(panels, panelView{ID: "authoring", Blocks: []blockView{b}})
	}
	// errors
	{
		b := blockView{}
		cv, err := chart("", "", "higher", "", "", func(tool string) (string, string) {
			return "negative." + tool + ".pass", "negative." + tool + ".n"
		}, r.Tools...)
		if err != nil {
			return rv, err
		}
		b.Charts = []chartView{cv}
		tbl, err := perToolTable("res.errors.title", []string{"n", "pass"}, func(tool, col string) string { return "negative." + tool + "." + col })
		if err != nil {
			return rv, err
		}
		b.Tables = []tableView{tbl}
		panels = append(panels, panelView{ID: "errors", Blocks: []blockView{b}})
	}
	rv.Panels = orderPanels(panels)
	return rv, nil
}

// builder holds what the panel builders of one round share.
type builder struct {
	r Round
	m *Metrics
}

func (b builder) need(ids ...string) error {
	for _, id := range ids {
		if !b.m.has(id) {
			return fmt.Errorf("benchsite: round %s: metric %s is missing", b.r.ID, id)
		}
	}
	return nil
}

func (b builder) chart(series, label, better, unit, note string, ids func(tool string) (id, of string), tools ...RoundTool) (chartView, error) {
	cv := chartView{Series: series, LabelKey: label, Better: better, NoteKey: note}
	var peers []string
	for _, t := range tools {
		id, _ := ids(t.ID)
		peers = append(peers, id)
	}
	for _, t := range tools {
		id, of := ids(t.ID)
		if err := b.need(id); err != nil {
			return cv, err
		}
		name, key := toolLabel(t)
		cv.Bars = append(cv.Bars, barView{Tool: t.ID, Name: name, NameKey: key, ID: id, Of: of, Peers: peers, Unit: unit})
	}
	return cv, nil
}

func (b builder) perToolTable(captionKey string, cols []string, idf func(tool, col string) string) (tableView, error) {
	tbl := tableView{CaptionKey: captionKey, Head: []cell{keyCell("tbl.tool")}}
	for _, col := range cols {
		tbl.Head = append(tbl.Head, keyCell("tbl."+strings.ReplaceAll(col, " ", "_")))
	}
	for _, t := range b.r.Tools {
		row := rowView{Tool: t.ID, Cells: []cell{textCell(t.Name)}}
		for _, col := range cols {
			cid := idf(t.ID, col)
			if err := b.need(cid); err != nil {
				return tbl, err
			}
			row.Cells = append(row.Cells, metricCell(cid))
		}
		tbl.Rows = append(tbl.Rows, row)
	}
	return tbl, nil
}

func markNA(cv *chartView, toolID string) {
	for i := range cv.Bars {
		if cv.Bars[i].Tool == toolID {
			cv.Bars[i].NA = true
		}
	}
}

// orderPanels puts the panels in the page's order.
func orderPanels(ps []panelView) []panelView {
	order := []string{"reliability", "focus", "arabic", "breaks", "time", "resources", "authoring", "errors"}
	slices.SortStableFunc(ps, func(a, b panelView) int { return slices.Index(order, a.ID) - slices.Index(order, b.ID) })
	return ps
}

// arabicModes lists the modes that have an arabic.<mode>.total metric: the round's tools first, then the others.
func arabicModes(m *Metrics, tools []RoundTool) []string {
	found := map[string]bool{}
	for _, id := range m.IDs() {
		rest, ok := strings.CutPrefix(id, "arabic.")
		if !ok {
			continue
		}
		if mode, ok := strings.CutSuffix(rest, ".total"); ok && !strings.Contains(mode, ".") {
			found[mode] = true
		}
	}
	var modes []string
	for _, t := range tools {
		if found[t.ID] {
			modes = append(modes, t.ID)
			delete(found, t.ID)
		}
	}
	rest := make([]string, 0, len(found))
	for mode := range found {
		rest = append(rest, mode)
	}
	slices.Sort(rest)
	return append(modes, rest...)
}

// arabicForms lists the forms that have arabic.form.<form>.<mode> metrics.
func arabicForms(m *Metrics) []string {
	var forms []string
	for _, id := range m.IDs() {
		rest, ok := strings.CutPrefix(id, "arabic.form.")
		if !ok {
			continue
		}
		i := strings.LastIndex(rest, ".")
		if i < 0 {
			continue
		}
		if f := rest[:i]; !slices.Contains(forms, f) {
			forms = append(forms, f)
		}
	}
	return forms
}

// breakIDs lists the break ids that have breaks.<break>.<tool> metrics, in natural order (B2 before B10).
func breakIDs(m *Metrics, tools []RoundTool) []string {
	isTool := func(s string) bool { return slices.ContainsFunc(tools, func(t RoundTool) bool { return t.ID == s }) }
	var ids []string
	for _, id := range m.IDs() {
		parts := strings.Split(strings.TrimPrefix(id, "breaks."), ".")
		if !strings.HasPrefix(id, "breaks.") || len(parts) != 2 || !isTool(parts[1]) || isTool(parts[0]) {
			continue
		}
		if !slices.Contains(ids, parts[0]) {
			ids = append(ids, parts[0])
		}
	}
	slices.SortFunc(ids, naturalCompare)
	return ids
}

func naturalCompare(a, b string) int {
	split := func(s string) (string, int) {
		i := len(s)
		for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
			i--
		}
		n, _ := strconv.Atoi(s[i:])
		return s[:i], n
	}
	pa, na := split(a)
	pb, nb := split(b)
	if c := strings.Compare(pa, pb); c != 0 {
		return c
	}
	return na - nb
}

// ---- coverage ----

var needNames = []string{"no_source", "smart_tv", "ai_mcp", "arabic_rtl", "ios"}

type coverageView struct {
	Needs   []string
	Head    []string // attribute copy keys
	Entries []covEntryView
}

type covEntryView struct {
	ID, Name, URL, Needs string
	NameKey              string
	Cells                []covCellView
}

type covCellView struct {
	Attr                                                string // attribute id, for the popover's element id
	DataValue, ValueKey, ValueText, Note, Level, Source string
}

// levelKey maps one support-matrix level ("qualified (emulator/simulator)") to its copy key.
func levelKey(level string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(level) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return "cov.level." + strings.TrimSuffix(b.String(), "-")
}

func buildCoverage(c Coverage, lang string, copy map[string]string) (coverageView, error) {
	v := coverageView{Needs: needNames}
	for _, a := range c.Attributes {
		v.Head = append(v.Head, "cov.attr."+a.ID)
		if _, ok := copy["cov.attr."+a.ID]; !ok {
			return v, fmt.Errorf("benchsite: no copy for coverage attribute %s (cov.attr.%s)", a.ID, a.ID)
		}
	}
	for _, n := range needNames {
		if _, ok := copy["cov.need."+n]; !ok {
			return v, fmt.Errorf("benchsite: no copy cov.need.%s", n)
		}
	}
	bools := []string{"yes", "no", "partial", "unknown"}
	for _, e := range c.Entries {
		if !e.Measured {
			continue
		}
		ev := covEntryView{ID: e.ID, Name: e.Name, URL: e.URL}
		if _, ok := copy["cov.entry."+e.ID]; ok {
			ev.NameKey = "cov.entry." + e.ID
		}
		var needs []string
		for _, a := range c.Attributes {
			cl := e.Cells[a.ID]
			cv := covCellView{Attr: a.ID, Source: cl.Source}
			if cl.Level != "" {
				var parts []string
				for _, part := range strings.Split(cl.Level, " / ") {
					word, ok := copy[levelKey(part)]
					if !ok {
						return v, fmt.Errorf("benchsite: no copy key %s for level %q", levelKey(part), part)
					}
					parts = append(parts, word)
				}
				cv.Level = strings.Join(parts, " / ")
			}
			cv.Note = cl.TextEN
			if lang == "ar" && cl.TextAR != "" {
				cv.Note = cl.TextAR
			}
			switch a.Kind {
			case "bool":
				if !slices.Contains(bools, cl.Value) {
					return v, fmt.Errorf("benchsite: entry %s, attribute %s: value %q is not yes, no, partial or unknown", e.ID, a.ID, cl.Value)
				}
				cv.DataValue = cl.Value
				cv.ValueKey = "cov.value." + cl.Value
			case "text":
				if cl.Value == "unknown" {
					cv.DataValue = "unknown"
					cv.ValueKey = "cov.value.unknown"
				} else {
					cv.ValueText = cl.Value
					if lang == "ar" && cl.ValueAR != "" {
						cv.ValueText = cl.ValueAR
					}
				}
			default:
				return v, fmt.Errorf("benchsite: attribute %s: kind %q is not bool or text", a.ID, a.Kind)
			}
			ev.Cells = append(ev.Cells, cv)
			switch a.ID {
			case "needs_source":
				if cl.Value == "no" {
					needs = append(needs, "no_source")
				}
			case "smart_tv", "ai_mcp", "arabic_rtl", "ios":
				if cl.Value == "yes" || cl.Value == "partial" {
					needs = append(needs, a.ID)
				}
			}
		}
		slices.SortFunc(needs, func(a, b string) int { return slices.Index(needNames, a) - slices.Index(needNames, b) })
		ev.Needs = strings.Join(needs, " ")
		v.Entries = append(v.Entries, ev)
	}
	return v, nil
}

// buildAuthoringPanel builds the one panel of an authoring round and its sample files.
func buildAuthoringPanel(r Round, chart func(series, label, better, unit, note string, ids func(tool string) (id, of string), tools ...RoundTool) (chartView, error), need func(ids ...string) error) (panelView, []sampleView, error) {
	b := blockView{}
	for _, cs := range []struct{ col, label, better, unit, note, of string }{
		{"tokens_total", "ai.m.tokens_total", "lower", "", "chart.note.ai_tokens", ""},
		{"tokens_uncached", "ai.m.tokens_uncached", "lower", "", "", ""},
		{"tokens_cache", "ai.m.tokens_cache", "lower", "", "", ""},
		{"wall_min", "ai.m.wall", "lower", "unit.min", "", ""},
		{"attempts", "ai.m.attempts", "lower", "", "", ""},
		{"fix_iterations", "ai.m.fix", "lower", "", "", ""},
		{"first_pass", "ai.m.first_pass", "higher", "", "", "scenarios"},
		{"en_pass", "ai.m.en_pass", "higher", "", "", "scenarios"},
		{"ar_pass", "ai.m.ar_pass", "higher", "", "", "scenarios"},
		{"code_lines", "ai.m.code_lines", "lower", "", "", ""},
	} {
		cv, err := chart(cs.col, cs.label, cs.better, cs.unit, cs.note, func(tool string) (string, string) {
			if cs.of == "" {
				return "ai." + tool + "." + cs.col, ""
			}
			return "ai." + tool + "." + cs.col, "ai." + tool + "." + cs.of
		}, r.Tools...)
		if err != nil {
			return panelView{}, nil, err
		}
		b.Charts = append(b.Charts, cv)
	}
	cols := []string{"wall_min", "tokens_uncached", "tokens_cache", "turns", "attempts", "fix_iterations", "first_pass", "en_pass", "ar_pass", "workarounds", "files", "code_lines"}
	heads := []string{"ai.col.mcp", "ai.col.wall", "ai.col.tokens_uncached", "ai.col.tokens_cache", "ai.col.turns", "ai.col.attempts", "ai.col.fix", "ai.col.first_pass", "ai.col.en_pass", "ai.col.ar_pass", "ai.col.workarounds", "ai.col.files", "ai.col.code_lines"}
	tbl := tableView{CaptionKey: "res.authoring.title", Head: []cell{keyCell("tbl.tool")}}
	for _, h := range heads {
		tbl.Head = append(tbl.Head, keyCell(h))
	}
	for _, t := range r.Tools {
		mcp := "ai." + t.ID + ".mcp"
		if err := need(mcp); err != nil {
			return panelView{}, nil, err
		}
		name, key := toolLabel(t)
		first := textCell(name)
		if key != "" {
			first = keyCell(key)
		}
		row := rowView{Tool: t.ID, Cells: []cell{first, metricCell(mcp)}}
		for _, c := range cols {
			id := "ai." + t.ID + "." + c
			if err := need(id); err != nil {
				return panelView{}, nil, err
			}
			row.Cells = append(row.Cells, metricCell(id))
		}
		tbl.Rows = append(tbl.Rows, row)
	}
	b.Tables = []tableView{tbl}

	var samples []sampleView
	for _, t := range r.Tools {
		dir := filepath.Join(r.Dir, "data", "ai", "sample", t.ID)
		entries, err := os.ReadDir(dir)
		if err != nil {
			return panelView{}, nil, fmt.Errorf("benchsite: round %s: sample folder of %s: %w", r.ID, t.ID, err)
		}
		n := 0
		for _, e := range entries { // os.ReadDir sorts by name
			if e.IsDir() {
				continue
			}
			code, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				return panelView{}, nil, fmt.Errorf("benchsite: round %s: %w", r.ID, err)
			}
			name, key := toolLabel(t)
			samples = append(samples, sampleView{
				Tool: t.ID, Name: name, NameKey: key, Lang: sampleLang(e.Name()), File: e.Name(),
				URL: treeBase + r.ID + "/data/ai/sample/" + t.ID + "/" + e.Name(), Code: string(code),
				CodeHTML: sampleCodeHTML(string(code)),
			})
			n++
		}
		if n == 0 {
			return panelView{}, nil, fmt.Errorf("benchsite: round %s: sample folder of %s has no file", r.ID, t.ID)
		}
	}
	return panelView{ID: "authoring", Blocks: []blockView{b}}, samples, nil
}

func sampleLang(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".yaml", ".yml":
		return "yaml"
	case ".py":
		return "python"
	case ".java":
		return "java"
	case ".kt":
		return "kotlin"
	}
	return "text"
}
