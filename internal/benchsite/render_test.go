package benchsite

import (
	"bytes"
	"encoding/json"
	"html"
	"html/template"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"unicode"
)

var v1Files = []string{"docs/v1/index.html", "docs/ar/v1/index.html"}

var (
	renderOnce  sync.Once
	renderPages map[string][]byte
	renderErr   error
)

func rendered(t *testing.T) map[string][]byte {
	t.Helper()
	renderOnce.Do(func() { renderPages, renderErr = Render(repoRoot(t)) })
	if renderErr != nil {
		t.Fatal(renderErr)
	}
	return renderPages
}

func TestSiteUpToDate(t *testing.T) {
	pages := rendered(t)
	root := repoRoot(t)
	for _, name := range slices.Sorted(maps.Keys(pages)) {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Errorf("%s is stale: run go run ./internal/benchsite/gen (%v)", name, err)
			continue
		}
		if strings.ReplaceAll(string(got), "\r\n", "\n") != string(pages[name]) {
			t.Errorf("%s is stale: run go run ./internal/benchsite/gen", name)
		}
	}
}

var (
	dataElementRe = regexp.MustCompile(`(?s)<data\b[^>]*>.*?</data>`)
	scriptRe      = regexp.MustCompile(`(?s)<script\b.*?</script>`)
	tagRe         = regexp.MustCompile(`<[^>]*>`)
	entityRe      = regexp.MustCompile(`&#?\w+;`)
	allowlist     = []*regexp.Regexp{
		regexp.MustCompile(`\bF\d{1,2}\b`),
		regexp.MustCompile(`\b[BN]\d\b`),
		regexp.MustCompile(`Appium 3`),
		regexp.MustCompile(`UiAutomator2`),
		regexp.MustCompile(`Fahis 0\.1\.5`),
	}
)

func removeAllowlist(s string) string {
	for _, re := range allowlist {
		s = re.ReplaceAllString(s, " ")
	}
	return s
}

func isDigit(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= '٠' && r <= '٩') || (r >= '۰' && r <= '۹')
}

func firstDigit(s string) (int, bool) {
	for i, r := range s {
		if isDigit(r) {
			return i, true
		}
	}
	return 0, false
}

func hasDigit(s string) bool {
	_, ok := firstDigit(s)
	return ok
}

func context(s string, at int) string {
	runes := []rune(s[:at])
	start := max(0, len(runes)-20)
	rest := []rune(s[at:])
	end := min(len(rest), 20)
	return string(runes[start:]) + string(rest[:end])
}

// dataStrings lists the strings that come from the data files and contain a digit, HTML-escaped as the template
// writes them: coverage cell values and notes, and the round.json strings the page shows.
func dataStrings(t *testing.T) []string {
	t.Helper()
	return dataStringsAt(t, repoRoot(t))
}

func dataStringsAt(t *testing.T, root string) []string {
	t.Helper()
	var raw []string
	cov, err := LoadCoverage(filepath.Join(root, "docs", "benchmark", "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range cov.Entries {
		for _, c := range e.Cells {
			raw = append(raw, c.Value, c.ValueAR)
		}
	}
	rounds, err := LoadRounds(filepath.Join(root, "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rounds {
		raw = append(raw, r.Date, r.App.Version, r.App.Commit, r.Device.API, r.Device.ABI)
		for _, tool := range r.Tools {
			raw = append(raw, tool.Version)
		}
	}
	var out []string
	for _, s := range raw {
		if s == "" || !hasDigit(s) {
			continue
		}
		out = append(out, template.HTMLEscapeString(s), template.HTMLEscaper(s))
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

func TestCoverageNotesHaveNoDigits(t *testing.T) {
	cov, err := LoadCoverage(filepath.Join(repoRoot(t), "docs", "benchmark", "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range cov.Entries {
		for id, c := range e.Cells {
			if hasDigit(c.TextEN) {
				t.Errorf("coverage.json: %s/%s: text_en holds a digit: %q", e.ID, id, c.TextEN)
			}
			if hasDigit(c.TextAR) {
				t.Errorf("coverage.json: %s/%s: text_ar holds a digit: %q", e.ID, id, c.TextAR)
			}
		}
	}
}

// Every cell that stays unknown says why, in both languages (no silent unknowns).
func TestCoverageUnknownCellsSayWhy(t *testing.T) {
	cov, err := LoadCoverage(filepath.Join(repoRoot(t), "docs", "benchmark", "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range cov.Entries {
		for id, c := range e.Cells {
			if c.Value != "unknown" {
				continue
			}
			if strings.TrimSpace(c.TextEN) == "" || strings.TrimSpace(c.TextAR) == "" {
				t.Errorf("coverage.json: %s/%s is unknown without a note in both languages", e.ID, id)
			}
		}
	}
}

var (
	sampleRe     = regexp.MustCompile(`(?s)<pre class="sample".*?</pre>`)
	sampleFileRe = regexp.MustCompile(`(?s)<code class="sample-file">.*?</code>`)
)

func TestRenderedDigitsAreData(t *testing.T) {
	digitsOutsideData(t, rendered(t), dataStrings(t))
}

// digitsOutsideData fails for every page that shows a digit outside <data>, a sample, a sample file name or the given
// data strings.
func digitsOutsideData(t *testing.T, pages map[string][]byte, fromData []string) {
	t.Helper()
	for _, name := range slices.Sorted(maps.Keys(pages)) {
		s := string(pages[name])
		s = sampleRe.ReplaceAllString(s, " ")
		s = sampleFileRe.ReplaceAllString(s, " ")
		s = dataElementRe.ReplaceAllString(s, " ")
		s = scriptRe.ReplaceAllString(s, " ")
		s = tagRe.ReplaceAllString(s, " ")
		for _, d := range fromData {
			s = strings.ReplaceAll(s, d, " ")
		}
		s = entityRe.ReplaceAllString(s, " ")
		s = removeAllowlist(s)
		if i, ok := firstDigit(s); ok {
			t.Errorf("%s: a digit outside the data: ...%s...", name, context(s, i))
		}
	}
}

var (
	dataMetricRe = regexp.MustCompile(`<data value="([^"]*)" data-metric="([^"]*)">([^<]*)</data>`)
	articleRe    = regexp.MustCompile(`(?s)<article class="round" id="round-([^"]+)"[^>]*>.*?</article>`)
	jumpItemRe   = regexp.MustCompile(`(?s)<li><a href="#round-([^"]+)">.*?</a></li>`)
)

func TestDataMetricsMatch(t *testing.T) {
	pages := rendered(t)
	root := repoRoot(t)
	rounds, err := LoadRounds(filepath.Join(root, "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	metrics := map[string]*Metrics{}
	var measured []Round
	var headline, newestAuthoring string
	for _, r := range rounds {
		if r.Status != "measured" {
			continue
		}
		measured = append(measured, r)
		m, err := LoadMetrics(r)
		if err != nil {
			t.Fatal(err)
		}
		metrics[r.ID] = m
		if r.Headline {
			headline = r.ID
		}
		if r.Kind == "authoring" && r.ID > newestAuthoring {
			newestAuthoring = r.ID
		}
	}
	// the page's own items see the headline metrics merged with the newest authoring round's
	pageMetrics := metrics[headline]
	if newestAuthoring != "" {
		merged, err := pageMetrics.Merge(metrics[newestAuthoring])
		if err != nil {
			t.Fatal(err)
		}
		pageMetrics = merged
	}
	release, err := currentRelease(root)
	if err != nil {
		t.Fatal(err)
	}
	v2Metrics, _, err := v2PageMetrics(measured, metrics, release)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range slices.Sorted(maps.Keys(pages)) {
		s := string(pages[name])
		articles := articleRe.FindAllStringSubmatchIndex(s, -1) // once per page: the loop below asks per <data>
		jumps := jumpItemRe.FindAllStringSubmatchIndex(s, -1)
		roundAt := func(pos int) string {
			for _, loc := range articles {
				if pos >= loc[0] && pos < loc[1] {
					return s[loc[2]:loc[3]]
				}
			}
			for _, loc := range jumps {
				if pos >= loc[0] && pos < loc[1] {
					return s[loc[2]:loc[3]]
				}
			}
			return ""
		}
		all := dataMetricRe.FindAllStringSubmatchIndex(s, -1)
		for _, loc := range all {
			v := html.UnescapeString(s[loc[2]:loc[3]])
			id := html.UnescapeString(s[loc[4]:loc[5]])
			text := html.UnescapeString(s[loc[6]:loc[7]])
			src := pageMetrics
			if name != "docs/v1/index.html" && name != "docs/ar/v1/index.html" {
				src = v2Metrics
			}
			if rid := roundAt(loc[0]); rid != "" {
				src = metrics[rid]
			}
			want, err := src.Lookup(id)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if v != want || text != want {
				t.Errorf("%s: %s: value %q, text %q, data says %q", name, id, v, text, want)
			}
		}
		if name == "docs/v1/index.html" && len(all) < 60 {
			t.Errorf("%s: %d data elements, want at least 60", name, len(all))
		}
		if got := strings.Count(s, "<data "); got != len(all) {
			t.Errorf("%s: %d <data> elements, %d of the expected form", name, got, len(all))
		}
	}
}

func TestCopyHasNoTypedNumbers(t *testing.T) {
	type bound struct {
		id string
		m  *Metrics
	}
	rounds := measuredRounds(t)
	headline := bound{}
	var newestAuthoring *bound
	for _, rr := range rounds {
		if rr.r.Headline {
			headline = bound{rr.r.ID, rr.m}
		}
		if rr.r.Kind == "authoring" && (newestAuthoring == nil || rr.r.ID > newestAuthoring.id) {
			newestAuthoring = &bound{rr.r.ID, rr.m}
		}
	}
	// the verdict keys are rendered against the merged page metrics, as Render merges them
	page := headline
	if newestAuthoring != nil {
		merged, err := headline.m.Merge(newestAuthoring.m)
		if err != nil {
			t.Fatal(err)
		}
		page = bound{headline.id + "+" + newestAuthoring.id, merged}
	}
	root := repoRoot(t)
	measured := make([]Round, len(rounds))
	byID := make(map[string]*Metrics, len(rounds))
	for i, rr := range rounds {
		measured[i] = rr.r
		byID[rr.r.ID] = rr.m
	}
	release, err := currentRelease(root)
	if err != nil {
		t.Fatal(err)
	}
	v2m, _, err := v2PageMetrics(measured, byID, release)
	if err != nil {
		t.Fatal(err)
	}
	v2Bound := bound{"v2", v2m}
	placeholder := regexp.MustCompile(`\{\{([^{}]+)\}\}`)
	for _, file := range []string{"copy.en.json", "copy.ar.json"} {
		c, err := loadCopy(filepath.Join(root, "docs", "benchmark", file))
		if err != nil {
			t.Fatal(err)
		}
		keys := make([]string, 0, len(c))
		for k := range c {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			against := []bound{headline}
			if strings.HasPrefix(k, "v2.") {
				against = []bound{v2Bound}
			} else if strings.HasPrefix(k, "limits.") || strings.HasPrefix(k, "strengths.") || strings.HasPrefix(k, "card.") || strings.HasPrefix(k, "hero.") {
				against = []bound{page}
			} else if strings.HasPrefix(k, "ai.") && k != "ai.round" {
				against = nil
				for _, rr := range rounds {
					if rr.r.Kind == "authoring" {
						against = append(against, bound{rr.r.ID, rr.m})
					}
				}
			} else if rest, ok := strings.CutPrefix(k, "round."); ok {
				for _, rr := range rounds {
					if strings.HasPrefix(rest, rr.r.ID+".") {
						against = []bound{{rr.r.ID, rr.m}}
					}
				}
			} else if k == "ai.round" {
				against = nil
				for _, rr := range rounds {
					if rr.r.Kind == "authoring" {
						against = append(against, bound{rr.r.ID, rr.m})
					}
				}
			} else if rest, ok := strings.CutPrefix(k, "res."); ok {
				if panel, ok := strings.CutSuffix(rest, ".caption"); ok {
					for _, rr := range rounds {
						_, override := c["round."+rr.r.ID+"."+panel+".caption"]
						// the TV round overrides every caption of its own panels (TestTVRoundSeparate renders them)
						if !rr.r.Headline && !override && rr.r.Kind != "tv" && rr.r.Kind != "authoring" {
							against = append(against, bound{rr.r.ID, rr.m})
						}
					}
				}
			}
			for _, p := range placeholder.FindAllStringSubmatch(c[k], -1) {
				for _, a := range against {
					if _, err := a.m.Lookup(strings.TrimSpace(p[1])); err != nil {
						t.Errorf("%s: %s (round %s): %v", file, k, a.id, err)
					}
				}
			}
			s := removeAllowlist(placeholder.ReplaceAllString(c[k], " "))
			if i, ok := firstDigit(s); ok {
				t.Errorf("%s: %s: a typed digit: ...%s...", file, k, context(s, i))
			}
		}
	}
}

func firstSentence(s string) string {
	s, _, _ = strings.Cut(s, ".")
	return template.HTMLEscapeString(s)
}

func roundArticle(s, id string) string {
	for _, m := range articleRe.FindAllStringSubmatch(s, -1) {
		if m[1] == id {
			return m[0]
		}
	}
	return ""
}

func TestRoundNotesCaptionsReports(t *testing.T) {
	pages := rendered(t)
	root := repoRoot(t)
	rounds, err := LoadRounds(filepath.Join(root, "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range v1Files {
		file := "copy.en.json"
		if name == "docs/ar/v1/index.html" {
			file = "copy.ar.json"
		}
		c, err := loadCopy(filepath.Join(root, "docs", "benchmark", file))
		if err != nil {
			t.Fatal(err)
		}
		s := string(pages[name])
		if strings.Contains(s, `id="next"`) {
			t.Errorf("%s: has a #next section, but no round is planned", name)
		}
		marker := template.HTMLEscapeString("The Appium server runs for the whole batch, outside both times.")
		for _, r := range rounds {
			if r.Status != "measured" {
				continue
			}
			article := roundArticle(s, r.ID)
			if article == "" {
				t.Errorf("%s: no article for round %s", name, r.ID)
				continue
			}
			wantNote := 0
			if strings.TrimSpace(c["round."+r.ID+".note"]) != "" {
				wantNote = 1
			}
			if got := strings.Count(article, `<p class="round-note">`); got != wantNote {
				t.Errorf("%s: round %s: %d round-note paragraphs, want %d", name, r.ID, got, wantNote)
			}
			switch r.ID {
			case "2026-12-07-antennapod-appium":
				if got := strings.Count(article, `<p class="round-note">`); got != 1 {
					t.Errorf("%s: round %s: %d round-note paragraphs, want 1", name, r.ID, got)
				}
			case "2026-12-04-antennapod":
				if got := strings.Count(article, `<p class="round-note">`); got != 0 {
					t.Errorf("%s: round %s: %d round-note paragraphs, want 0", name, r.ID, got)
				}
			}
			reportRe := regexp.MustCompile(`<p class="round-report"><a href="[^"]*/` + regexp.QuoteMeta(r.ID+"/"+r.Report) + `"`)
			if got := len(reportRe.FindAllString(article, -1)); got != 1 {
				t.Errorf("%s: round %s: %d report paragraphs linking to .../%s/%s, want 1", name, r.ID, got, r.ID, r.Report)
			}
			for _, empty := range []string{`<p class="caption"></p>`, `<p class="round-note"></p>`} {
				if strings.Contains(article, empty) {
					t.Errorf("%s: round %s: an empty paragraph %s", name, r.ID, empty)
				}
			}
			if name != "docs/v1/index.html" {
				continue
			}
			switch r.ID {
			case "2026-12-07-antennapod-appium":
				if !strings.Contains(article, marker) {
					t.Errorf("%s: round %s: the article lacks the last sentence of the round's own time caption: %q", name, r.ID, marker)
				}
			case "2026-12-04-antennapod":
				if strings.Contains(article, marker) {
					t.Errorf("%s: round %s: the article has the Appium time caption's last sentence, but this round renders res.time.caption: %q", name, r.ID, marker)
				}
			}
		}
	}
}

func copyTree(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		b, err := os.ReadFile(src)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

func TestBlankCopyFallsBack(t *testing.T) {
	root := repoRoot(t)
	tmp := t.TempDir()
	for _, rel := range []string{filepath.Join("docs", "benchmark"), filepath.Join("docs", "brand", "fahis-logo-gold-transparent.svg"), "CHANGELOG.en.md"} {
		if err := copyTree(filepath.Join(root, rel), filepath.Join(tmp, rel)); err != nil {
			t.Fatal(err)
		}
	}
	cp := filepath.Join(tmp, "docs", "benchmark", "copy.en.json")
	c, err := loadCopy(cp)
	if err != nil {
		t.Fatal(err)
	}
	c["round.2026-12-07-antennapod-appium.note"] = "  "
	c["round.2026-12-07-antennapod-appium.time.caption"] = "  "
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cp, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	pages, err := Render(tmp)
	if err != nil {
		t.Fatal(err)
	}
	article := roundArticle(string(pages["docs/v1/index.html"]), "2026-12-07-antennapod-appium")
	if article == "" {
		t.Fatal("docs/v1/index.html: no article for round 2026-12-07-antennapod-appium")
	}
	if strings.Contains(article, `class="round-note"`) {
		t.Error("docs/v1/index.html: the Appium round has a round-note paragraph although its note is blank")
	}
	marker := template.HTMLEscapeString("The Appium server runs for the whole batch, outside both times.")
	if strings.Contains(article, marker) {
		t.Error("docs/v1/index.html: the Appium round's time caption uses the blanked override, want the res.time.caption fallback")
	}
	if want := firstSentence(c["res.time.caption"]); !strings.Contains(article, `<p class="caption">`+want) {
		t.Errorf("docs/v1/index.html: the Appium round's time caption does not start with res.time.caption: %q", want)
	}
}

func TestFahisCellsMatchSupportMatrix(t *testing.T) {
	root := repoRoot(t)
	md, err := os.ReadFile(filepath.Join(root, "docs", "en", "support-matrix.md"))
	if err != nil {
		t.Fatal(err)
	}
	table, err := FindTable(ParseTables(string(md)), "", "Platform")
	if err != nil {
		t.Fatal(err)
	}
	levelCol := slices.Index(table.Cols, "Level")
	if levelCol < 0 || len(table.Cols) < 3 || table.Cols[1] != "Surface" {
		t.Fatalf("support matrix columns: %v", table.Cols)
	}
	cov, err := LoadCoverage(filepath.Join(root, "docs", "benchmark", "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fahis *CovEntry
	for i := range cov.Entries {
		if cov.Entries[i].ID == "fahis" {
			fahis = &cov.Entries[i]
		}
	}
	if fahis == nil {
		t.Fatal("no fahis entry")
	}
	page := string(rendered(t)["docs/v1/index.html"])
	checked := 0
	for attr, cell := range fahis.Cells {
		if len(cell.Matrix) == 0 {
			continue
		}
		checked++
		var levels []string
		for _, pair := range cell.Matrix {
			if len(pair) != 2 {
				t.Errorf("%s: matrix pair %v is not [platform, surface]", attr, pair)
				continue
			}
			found := false
			for _, row := range table.Rows {
				if len(row) == len(table.Cols) && row[0] == pair[0] && row[1] == pair[1] {
					found = true
					if !slices.Contains(levels, row[levelCol]) {
						levels = append(levels, row[levelCol])
					}
				}
			}
			if !found {
				t.Errorf("%s: no support-matrix row %q / %q", attr, pair[0], pair[1])
			}
		}
		if want := strings.Join(levels, " / "); cell.Level != want {
			t.Errorf("%s: level %q, the support matrix says %q", attr, cell.Level, want)
		}
		if !strings.Contains(page, template.HTMLEscaper(cell.Level)) {
			t.Errorf("%s: the English page does not show the level %q", attr, cell.Level)
		}
	}
	if checked == 0 {
		t.Error("no Fahis cell has a matrix")
	}
}

func TestCoverageEntries(t *testing.T) {
	root := repoRoot(t)
	cov, err := LoadCoverage(filepath.Join(root, "docs", "benchmark", "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range cov.Entries {
		ids = append(ids, e.ID)
	}
	want := []string{"fahis", "espresso", "maestro", "appium", "xcuitest", "katalon", "wdio", "smarttv"}
	if !slices.Equal(ids, want) {
		t.Fatalf("coverage entries %v, want %v", ids, want)
	}
	pages := rendered(t)
	for _, name := range v1Files {
		s := string(pages[name])
		for _, e := range cov.Entries {
			re := regexp.MustCompile(`(?s)<tr data-entry="` + e.ID + `"[^>]*>(.*?)</tr>`)
			m := re.FindStringSubmatch(s)
			if !e.Measured {
				if m != nil {
					t.Errorf("%s: unmeasured %s should not have a row", name, e.ID)
				}
				continue
			}
			if m == nil {
				t.Errorf("%s: no row for %s", name, e.ID)
				continue
			}
			head := m[1][:strings.Index(m[1], "</th>")]
			if strings.Contains(head, `class="badge"`) {
				t.Errorf("%s: entry %s header has a badge", name, e.ID)
			}
		}
	}
}

// TestCoverageMeasuredOnly: AC2: nothing inside #coverage says "not measured", in either language.
func TestCoverageMeasuredOnly(t *testing.T) {
	sec := regexp.MustCompile(`(?s)<section id="coverage">.*?</section>`)
	pages := rendered(t)
	for _, name := range v1Files {
		s := sec.FindString(string(pages[name]))
		if s == "" {
			t.Fatalf("%s: no #coverage section", name)
		}
		if strings.Contains(strings.ToLower(s), "not measured") || strings.Contains(s, "لم يُقَس") {
			t.Errorf("%s: #coverage says not measured", name)
		}
		if strings.Contains(s, `class="badge"`) {
			t.Errorf("%s: #coverage has a badge", name)
		}
	}
}

func TestV1Head(t *testing.T) {
	pages := rendered(t)
	want := map[string][]string{
		"docs/v1/index.html": {
			`<link rel="canonical" href="https://pinsay-dev.github.io/fahis/v1/">`,
			`id="lang-switch" href="../ar/v1/"`,
		},
		"docs/ar/v1/index.html": {
			`<link rel="canonical" href="https://pinsay-dev.github.io/fahis/ar/v1/">`,
			`id="lang-switch" href="../../v1/?lang=en"`,
		},
	}
	for _, name := range v1Files {
		s := string(pages[name])
		for _, w := range append([]string{`<meta name="robots" content="noindex">`}, want[name]...) {
			if !strings.Contains(s, w) {
				t.Errorf("%s: missing %s", name, w)
			}
		}
	}
}

func TestOnlyOwnScript(t *testing.T) {
	srcHTTP := regexp.MustCompile(`\bsrc="https?:`)
	cssHTTP := regexp.MustCompile(`<link[^>]*rel="stylesheet"[^>]*href="https?:`)
	scriptSrc := regexp.MustCompile(`<script[^>]*\bsrc="([^"]*)"`)
	preloadHTTP := regexp.MustCompile(`<link rel="preload" href="(https?:[^"]*)"`)
	for name, page := range rendered(t) {
		s := string(page)
		if slices.Contains(v1Files, name) {
			if n := strings.Count(s, "<script"); n != 1 {
				t.Errorf("%s: %d <script elements, want 1", name, n)
			}
			m := scriptSrc.FindStringSubmatch(s)
			if m == nil || !strings.HasSuffix(m[1], "site/site.js") {
				t.Errorf("%s: the script is not site/site.js: %v", name, m)
			}
		} else if strings.HasSuffix(name, ".html") {
			if strings.Contains(stripOneLDJSON(t, name, s), "<script") {
				t.Errorf("%s: a v2 page has a <script element other than application/ld+json", name)
			}
		} else if strings.Contains(s, "<script") {
			t.Errorf("%s: has a <script element", name)
		}
		if strings.Contains(s, "<style") {
			t.Errorf("%s: has a <style element", name)
		}
		if srcHTTP.MatchString(s) {
			t.Errorf("%s: a src attribute loads an http URL", name)
		}
		if cssHTTP.MatchString(s) {
			t.Errorf("%s: a stylesheet loads an http URL", name)
		}
		for _, m := range preloadHTTP.FindAllStringSubmatch(s, -1) {
			if !strings.HasPrefix(m[1], fontBase) {
				t.Errorf("%s: preload %s: the only external origin allowed is %s", name, m[1], fontBase)
			}
		}
	}
}

func hasArabicRune(s string) bool {
	for _, r := range s {
		if r >= 0x0600 && r <= 0x06FF {
			return true
		}
	}
	return false
}

func TestArabicCopyComplete(t *testing.T) {
	root := repoRoot(t)
	en, err := loadCopy(filepath.Join(root, "docs", "benchmark", "copy.en.json"))
	if err != nil {
		t.Fatal(err)
	}
	ar, err := loadCopy(filepath.Join(root, "docs", "benchmark", "copy.ar.json"))
	if err != nil {
		t.Fatal(err)
	}
	placeholder := regexp.MustCompile(`\{\{([^{}]+)\}\}`)
	for k, e := range en {
		a, ok := ar[k]
		if !ok {
			t.Errorf("copy.ar.json: missing key %s", k)
			continue
		}
		if k == "lang.switch" {
			continue
		}
		if strings.IndexFunc(placeholder.ReplaceAllString(e, ""), unicode.IsLetter) < 0 && a == e {
			continue // placeholders only (a bare figure): nothing to translate
		}
		if !hasArabicRune(a) {
			t.Errorf("copy.ar.json: %s has no Arabic letter: %q", k, a)
		}
		if a == e && strings.IndexFunc(placeholder.ReplaceAllString(e, ""), unicode.IsLetter) >= 0 {
			t.Errorf("copy.ar.json: %s equals its English value: %q", k, a)
		}
	}
	for k := range ar {
		if _, ok := en[k]; !ok {
			t.Errorf("copy.ar.json: extra key %s", k)
		}
	}
}

func TestCopyLanguagesMatch(t *testing.T) {
	root := repoRoot(t)
	en, err := loadCopy(filepath.Join(root, "docs", "benchmark", "copy.en.json"))
	if err != nil {
		t.Fatal(err)
	}
	ar, err := loadCopy(filepath.Join(root, "docs", "benchmark", "copy.ar.json"))
	if err != nil {
		t.Fatal(err)
	}
	if diff := keyDiff(en, ar); diff != "" {
		t.Fatalf("copy files differ in keys: %s", diff)
	}
	placeholders := func(s string) []string {
		var ids []string
		for _, m := range regexp.MustCompile(`\{\{([^}]*)\}\}`).FindAllStringSubmatch(s, -1) {
			ids = append(ids, m[1])
		}
		sort.Strings(ids)
		return ids
	}
	for k, e := range en {
		a := ar[k]
		if pe, pa := placeholders(e), placeholders(a); !slices.Equal(pe, pa) {
			t.Errorf("%s: placeholders differ: en %v, ar %v", k, pe, pa)
		}
		for _, mark := range []string{"**", "]("} {
			if ce, ca := strings.Count(e, mark), strings.Count(a, mark); ce != ca {
				t.Errorf("%s: %q appears %d times in en, %d in ar", k, mark, ce, ca)
			}
		}
	}
}

func TestCoverageArabicNotes(t *testing.T) {
	cov, err := LoadCoverage(filepath.Join(repoRoot(t), "docs", "benchmark", "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range cov.Entries {
		for id, c := range e.Cells {
			if c.TextEN == "" {
				continue
			}
			if c.TextAR == "" || !hasArabicRune(c.TextAR) {
				t.Errorf("coverage.json: %s/%s: text_en has no Arabic text_ar (%q)", e.ID, id, c.TextAR)
			}
		}
	}
}

func TestArabicPageShell(t *testing.T) {
	s := string(rendered(t)["docs/ar/v1/index.html"])
	if !strings.HasPrefix(s, "<!doctype html>") {
		t.Errorf("docs/ar/v1/index.html does not start with <!doctype html>")
	}
	if !strings.Contains(s, `<html lang="ar" dir="rtl"`) {
		t.Errorf("docs/ar/v1/index.html has no <html lang=\"ar\" dir=\"rtl\"")
	}
}

func TestArabicCoverageLabels(t *testing.T) {
	cov, err := LoadCoverage(filepath.Join(repoRoot(t), "docs", "benchmark", "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, a := range cov.Attributes {
		kinds[a.ID] = a.Kind
	}
	page := string(rendered(t)["docs/ar/v1/index.html"])
	for _, e := range cov.Entries {
		for id, c := range e.Cells {
			if kinds[id] != "text" || slices.Contains([]string{"unknown", "YAML", "Apache-2.0", "MIT"}, c.Value) {
				continue
			}
			if !hasArabicRune(c.ValueAR) {
				t.Errorf("coverage.json: %s/%s: value %q has no Arabic value_ar (%q)", e.ID, id, c.Value, c.ValueAR)
				continue
			}
			if e.Measured && !strings.Contains(page, html.EscapeString(c.ValueAR)) {
				t.Errorf("docs/ar/v1/index.html: missing value_ar %q", c.ValueAR)
			}
		}
	}
	if regexp.MustCompile(`class="level">[A-Za-z]`).MatchString(page) {
		t.Errorf("docs/ar/v1/index.html: a coverage level is still in English")
	}
}

// Coverage notes and levels sit in a popover behind a labelled ⓘ button; the cell itself shows no note.
func TestCoverageNotesBehindInfoButton(t *testing.T) {
	root := repoRoot(t)
	cov, err := LoadCoverage(filepath.Join(root, "docs", "benchmark", "coverage.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := 0
	for _, e := range cov.Entries {
		if !e.Measured {
			continue
		}
		for _, c := range e.Cells {
			if c.TextEN != "" || c.Level != "" {
				want++
			}
		}
	}
	btnRe := regexp.MustCompile(`<button type="button" class="info-btn" popovertarget="([^"]+)" aria-describedby="([^"]+)" aria-label="([^"]+)"></button><span class="tip" id="([^"]+)" popover(?:="auto")?>`)
	labelPrefix := map[string]string{"docs/v1/index.html": "Details: ", "docs/ar/v1/index.html": "تفاصيل: "}
	for _, page := range []string{"docs/v1/index.html", "docs/ar/v1/index.html"} {
		b, err := os.ReadFile(filepath.Join(root, page))
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		ms := btnRe.FindAllStringSubmatch(src, -1)
		if len(ms) != want {
			t.Errorf("%s: %d info buttons, want %d (one per cell with a note or level)", page, len(ms), want)
		}
		seen := map[string]bool{}
		for _, m := range ms {
			if m[1] != m[2] || m[1] != m[4] {
				t.Errorf("%s: info button targets %q, describedby %q, popover id %q: must be the same", page, m[1], m[2], m[4])
			}
			if seen[m[1]] {
				t.Errorf("%s: popover id %q used twice", page, m[1])
			}
			seen[m[1]] = true
			if !strings.HasPrefix(m[3], labelPrefix[page]) || len(m[3]) <= len(labelPrefix[page]) {
				t.Errorf("%s: info button label %q does not start with %q and name the tool and column", page, m[3], labelPrefix[page])
			}
		}
		notes := strings.Count(src, `<span class="note">`) + strings.Count(src, `<span class="level">`)
		inside := len(regexp.MustCompile(`popover(?:="auto")?><span class="note">`).FindAllString(src, -1)) +
			len(regexp.MustCompile(`(?:popover(?:="auto")?>|</span>)<span class="level">`).FindAllString(src, -1))
		if inside != notes {
			t.Errorf("%s: %d note/level spans, only %d inside a popover: a note still sits inline in a cell", page, notes, inside)
		}
	}
}

// "Where Fahis is ahead" follows "Where Fahis is not ahead" and every point carries a measured number and a method link.
func TestStrengthsSection(t *testing.T) {
	root := repoRoot(t)
	methodLink := regexp.MustCompile(`<a href="#m-[a-z]+">`)
	for _, page := range []string{"docs/v1/index.html", "docs/ar/v1/index.html"} {
		b, err := os.ReadFile(filepath.Join(root, page))
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		lim, str, cov := strings.Index(src, `<section id="limits"`), strings.Index(src, `<section id="strengths"`), strings.Index(src, `<section id="coverage">`)
		if lim < 0 || str < 0 || cov < 0 || !(lim < str && str < cov) {
			t.Fatalf("%s: want #limits < #strengths < #coverage, got offsets %d %d %d", page, lim, str, cov)
		}
		if !strings.Contains(src, `<a href="#strengths">`) {
			t.Errorf("%s: nav has no link to #strengths", page)
		}
		for _, id := range []string{"limits", "strengths"} {
			sec := src[strings.Index(src, `<section id="`+id+`"`):]
			sec = sec[:strings.Index(sec, "</section>")]
			items := strings.Split(sec, `<li class="point">`)[1:]
			want := 4
			if id == "strengths" {
				want = len(strengthsList)
			}
			if len(items) != want {
				t.Errorf("%s: #%s has %d items, want %d", page, id, len(items), want)
			}
			for i, it := range items {
				if id == "strengths" && !strings.Contains(it, "data-metric=") {
					t.Errorf("%s: #strengths item %d shows no measured number", page, i+1)
				}
				if !methodLink.MatchString(it) && !strings.Contains(it, "support-matrix.md") {
					t.Errorf("%s: #%s item %d links no method section or support matrix", page, id, i+1)
				}
			}
		}
	}
}

func TestGlanceSections(t *testing.T) {
	root := repoRoot(t)
	sprite, err := os.ReadFile(filepath.Join(root, "docs", "site", "icons.svg"))
	if err != nil {
		t.Fatal(err)
	}
	figureRe := regexp.MustCompile(`<p class="figure">(.*?)</p>`)
	dataRe := regexp.MustCompile(`<data [^>]*>[^<]*</data>`)
	useRe := regexp.MustCompile(`<use href="([^"]*)"`)
	for _, c := range []struct{ page, prefix, words string }{
		{"docs/v1/index.html", "../site/icons.svg#i-", "vs of s min MB"},
		{"docs/ar/v1/index.html", "../../site/icons.svg#i-", "مقابل من ثانية دقيقة ميغابايت"},
	} {
		b, err := os.ReadFile(filepath.Join(root, c.page))
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		verdict := strings.Index(src, `<div class="verdict">`)
		lim, str := strings.Index(src, `<section id="limits"`), strings.Index(src, `<section id="strengths"`)
		what, how := strings.Index(src, `<section id="what">`), strings.Index(src, `<section id="how"`)
		if verdict < 0 || !(verdict < lim && lim < str) {
			t.Fatalf("%s: want .verdict < #limits < #strengths, got %d %d %d", c.page, verdict, lim, str)
		}
		if end := strings.Index(src[verdict:], "</div>"); end < 0 || str > verdict+end {
			t.Errorf("%s: #limits and #strengths are not both inside .verdict", c.page)
		}
		if !(what >= 0 && what < how && how < verdict) {
			t.Fatalf("%s: want #what < #how < .verdict, got %d %d %d", c.page, what, how, verdict)
		}
		howSec := src[how:]
		howSec = howSec[:strings.Index(howSec, "</section>")]
		if n := strings.Count(howSec, `<li class="how-step"`); n != 4 {
			t.Errorf("%s: %d li.how-step, want 4", c.page, n)
		}
		if n := strings.Count(howSec, `<button type="button" class="how-go"`); n != 4 {
			t.Errorf("%s: %d button.how-go, want 4", c.page, n)
		}
		whatSec := src[what:how]
		if n := strings.Count(whatSec, `<li class="cap">`); n != 4 {
			t.Errorf("%s: %d li.cap, want 4", c.page, n)
		}
		if n := strings.Count(whatSec, `<li class="headline">`); n != 4 {
			t.Errorf("%s: %d li.headline, want 4", c.page, n)
		}
		for i, card := range strings.Split(whatSec, `<li class="headline">`)[1:] {
			m := figureRe.FindStringSubmatch(card)
			if m == nil {
				t.Errorf("%s: headline card %d has no p.figure", c.page, i+1)
				continue
			}
			rest := strings.TrimSpace(dataRe.ReplaceAllString(m[1], " "))
			for _, w := range strings.Fields(rest) {
				if !strings.Contains(" "+c.words+" ", " "+w+" ") {
					t.Errorf("%s: headline card %d figure has %q besides numbers: %q", c.page, i+1, w, m[1])
				}
			}
		}
		for _, id := range []string{"limits", "strengths"} {
			sec := src[strings.Index(src, `<section id="`+id+`"`):]
			sec = sec[:strings.Index(sec, "</section>")]
			items := strings.Split(sec, `<li class="point">`)[1:]
			for i, it := range items {
				if !strings.Contains(it, `<svg class="icon"`) || !strings.Contains(it, "<h3>") {
					t.Errorf("%s: #%s item %d lacks an icon or an h3", c.page, id, i+1)
				}
				m := figureRe.FindStringSubmatch(it)
				if m == nil {
					if !(id == "limits" && i == 3) {
						t.Errorf("%s: #%s item %d has no p.figure", c.page, id, i+1)
					}
					continue
				}
				rest := strings.TrimSpace(dataRe.ReplaceAllString(m[1], " "))
				for _, w := range strings.Fields(rest) {
					if !strings.Contains(" "+c.words+" ", " "+w+" ") {
						t.Errorf("%s: #%s item %d figure has %q besides numbers: %q", c.page, id, i+1, w, m[1])
					}
				}
			}
		}
		uses := useRe.FindAllStringSubmatch(src, -1)
		if len(uses) == 0 {
			t.Errorf("%s: no icons", c.page)
		}
		for _, u := range uses {
			id, ok := strings.CutPrefix(u[1], c.prefix)
			if !ok {
				t.Errorf("%s: <use href=%q> does not start with %q", c.page, u[1], c.prefix)
				continue
			}
			if !strings.Contains(string(sprite), `<symbol id="i-`+id+`"`) {
				t.Errorf("%s: icon i-%s is not in docs/site/icons.svg", c.page, id)
			}
		}
	}
}

func TestChartsAccessible(t *testing.T) {
	pages := rendered(t)
	root := repoRoot(t)
	rounds, err := LoadRounds(filepath.Join(root, "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	var measured []Round
	metricsByRound := map[string]*Metrics{}
	for _, r := range rounds {
		if r.Status != "measured" {
			continue
		}
		m, err := LoadMetrics(r)
		if err != nil {
			t.Fatal(err)
		}
		measured = append(measured, r)
		metricsByRound[r.ID] = m
	}
	barBtnRe := regexp.MustCompile(`<button type="button" class="bar"([^>]*)>`)
	dataToolRe := regexp.MustCompile(`data-tool="([^"]*)"`)
	pickRe := regexp.MustCompile(`data-pick="([^"]*)"`)
	hiddenAttrRe := regexp.MustCompile(`\shidden(?:=|\s|>)`)
	chartOpenRe := regexp.MustCompile(`<div class="chart"[^>]*>`)
	rowRe := regexp.MustCompile(`(?s)<tbody>\s*(.*?)\s*</tbody>`)
	trRe := regexp.MustCompile(`<tr([^>]*)>`)

	sectionSlice := func(src, openTag, closeTag string) string {
		i := strings.Index(src, openTag)
		if i < 0 {
			return ""
		}
		rest := src[i:]
		j := strings.Index(rest, closeTag)
		if j < 0 {
			return rest
		}
		return rest[:j+len(closeTag)]
	}

	for _, name := range v1Files {
		s := string(pages[name])
		if strings.Contains(s, `class="chart" aria-hidden`) {
			t.Errorf("%s: still contains class=\"chart\" aria-hidden", name)
		}
		barMatches := barBtnRe.FindAllStringSubmatch(s, -1)
		if len(barMatches) == 0 {
			t.Errorf("%s: no <button type=\"button\" class=\"bar\" found", name)
		}
		for _, bm := range barMatches {
			tm := dataToolRe.FindStringSubmatch(bm[1])
			if tm == nil || tm[1] == "" {
				t.Errorf("%s: bar button missing non-empty data-tool: %q", name, bm[0])
			}
		}

		resStart := strings.Index(s, `<section id="results"`)
		if resStart < 0 {
			t.Fatalf("%s: missing #results section", name)
		}
		resSec := s[resStart:]
		if end := strings.Index(resSec, "\n</section>"); end >= 0 {
			resSec = resSec[:end]
		}
		if hiddenAttrRe.MatchString(resSec) {
			t.Errorf("%s: element in #results carries a hidden attribute", name)
		}

		for _, r := range measured {
			art := sectionSlice(s, `<article class="round" id="round-`+r.ID+`"`, `</article>`)
			if art == "" {
				t.Errorf("%s: missing article for round %s", name, r.ID)
				continue
			}
			tp := sectionSlice(art, `<div class="tool-pick"`, `</div>`)
			if tp == "" {
				t.Errorf("%s: round %s missing .tool-pick", name, r.ID)
			} else {
				picks := pickRe.FindAllStringSubmatch(tp, -1)
				if len(picks) != len(r.Tools) {
					t.Errorf("%s: round %s has %d data-pick buttons, want %d", name, r.ID, len(picks), len(r.Tools))
				}
				for i, tool := range r.Tools {
					if i < len(picks) && picks[i][1] != tool.ID {
						t.Errorf("%s: round %s pick[%d] = %q, want %q", name, r.ID, i, picks[i][1], tool.ID)
					}
				}
			}

			checkPanelSeries := func(panelID string, wantSeries []string) {
				p := sectionSlice(art, `id="panel-`+r.ID+`-`+panelID+`"`, `</section>`)
				if p == "" {
					t.Errorf("%s: round %s missing panel %s", name, r.ID, panelID)
					return
				}
				for _, ser := range wantSeries {
					needle := `data-series="` + ser + `"`
					if !strings.Contains(p, needle) {
						t.Errorf("%s: round %s panel %s missing %s", name, r.ID, panelID, needle)
					}
				}
				if len(wantSeries) > 1 {
					locs := chartOpenRe.FindAllStringIndex(p, -1)
					for _, loc := range locs {
						after := p[loc[1]:]
						after = strings.TrimLeft(after, "\r\n")
						if !strings.HasPrefix(after, `<p class="chart-cap">`) {
							t.Errorf("%s: round %s panel %s multi-chart block chart does not start with <p class=\"chart-cap\">", name, r.ID, panelID)
						}
					}
				}
			}

			if r.Kind == "authoring" {
				// an authoring round has only its authoring panel (TestAuthoringOnV1 and the authoring tests check it)
				continue
			}
			checkPanelSeries("time", []string{"total_med", "tool_med"})
			checkPanelSeries("resources", []string{"dev_cpu_s_med", "rss_mb_med", "host_cpu_s_med"})
			checkPanelSeries("breaks", []string{"caught", "false-alarm", "false-pass"})

			arabicWant := []string{"total"}
			for _, f := range arabicForms(metricsByRound[r.ID]) {
				arabicWant = append(arabicWant, "form-"+f)
			}
			tablePanels := []string{"arabic", "breaks"}
			if r.Kind == "tv" {
				// the TV round has no Arabic panel; its own panels are checked by TestTVRoundSeparate
				checkPanelSeries("focus", []string{"can", "native", "caught"})
				tablePanels = []string{"breaks", "focus"}
			} else {
				checkPanelSeries("arabic", arabicWant)
			}

			// Check every per-tool table row has data-tool.
			for _, pid := range []string{"reliability", "time", "resources", "authoring", "errors"} {
				p := sectionSlice(art, `id="panel-`+r.ID+`-`+pid+`"`, `</section>`)
				for _, bm := range rowRe.FindAllStringSubmatch(p, -1) {
					for _, tm := range trRe.FindAllStringSubmatch(bm[1], -1) {
						if !strings.Contains(tm[1], `data-tool="`) {
							t.Errorf("%s: round %s panel %s table row missing data-tool: %s", name, r.ID, pid, tm[0])
						}
					}
				}
			}
			// Arabic first table (score) and breaks first table (per-tool) have data-tool on rows.
			for _, pid := range tablePanels {
				p := sectionSlice(art, `id="panel-`+r.ID+`-`+pid+`"`, `</section>`)
				bm := rowRe.FindStringSubmatch(p)
				if bm == nil {
					t.Errorf("%s: round %s panel %s missing tbody", name, r.ID, pid)
					continue
				}
				for _, tm := range trRe.FindAllStringSubmatch(bm[1], -1) {
					if !strings.Contains(tm[1], `data-tool="`) {
						t.Errorf("%s: round %s panel %s first table row missing data-tool: %s", name, r.ID, pid, tm[0])
					}
				}
			}
		}
	}
}

func TestTidyKeepsPre(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"pre", "<p>a</p>  \n\n<pre><code>x  \n\n  y</code></pre>  \n\n<p>b</p>\n",
			"<p>a</p>\n<pre><code>x  \n\n  y</code></pre>  \n<p>b</p>\n"},
		{"no pre", "<p>a</p>  \n\n\n<p>b</p>\t\n\n",
			"<p>a</p>\n<p>b</p>\n"},
	} {
		if got := string(tidy(c.in)); got != c.want {
			t.Errorf("%s: tidy(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
	}
}
