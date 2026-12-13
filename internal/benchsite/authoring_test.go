package benchsite

import (
	"fmt"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const authoringFixture = "2099-01-01-test-ai-authoring"

var authoringTools = []string{"appium", "maestro", "espresso", "fahis", "fahis-src"}

// authoringCopy copies the authoring fixture into a temp folder and returns its round.
func authoringCopy(t *testing.T) Round {
	t.Helper()
	src := filepath.Join(repoRoot(t), "internal", "benchsite", "testdata", "rounds", authoringFixture)
	dst := filepath.Join(t.TempDir(), authoringFixture)
	if err := copyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	r, err := loadRound(filepath.Join(dst, "round.json"))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func authoringFixtureRound(t *testing.T) Round {
	t.Helper()
	r, err := loadRound(filepath.Join(repoRoot(t), "internal", "benchsite", "testdata", "rounds", authoringFixture, "round.json"))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAuthoringRoundLoads(t *testing.T) {
	r := authoringFixtureRound(t)
	if r.Kind != "authoring" || r.Agent == nil || r.Agent.Model != "claude-sonnet-5-5" || r.Sample != "S03" {
		t.Fatalf("round fields: kind %q agent %+v sample %q", r.Kind, r.Agent, r.Sample)
	}
	m, err := LoadMetrics(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range authoringTools {
		for _, c := range append([]string{"mcp"}, aiNumericCols...) {
			if _, err := m.Lookup("ai." + tool + "." + c); err != nil {
				t.Error(err)
			}
		}
	}
	if got, _ := m.Lookup("ai.appium.mcp"); got != "appium-mcp 2.1.5" {
		t.Errorf("ai.appium.mcp = %q", got)
	}
	for id, want := range map[string]string{
		"ai.agent.name": "Claude Code", "ai.agent.version": "2.1.337", "ai.agent.model": "claude-sonnet-5-5",
		"ai.sample": "S03", "ai.app.name": "AntennaPod", "ai.app.version": "3.13.0-beta1", "ai.date": "2099-01-01", "ai.tool.appium.version": "3.9.1", "ai.tool.fahis.version": "0.1.7",
	} {
		if got, err := m.Lookup(id); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", id, got, err, want)
		}
	}
	for _, id := range []string{"ai.tool.espresso.version", "ai.tool.fahis-src.version"} {
		if _, err := m.Lookup(id); err == nil {
			t.Errorf("%s exists but the tool has no version", id)
		}
	}
	if got, _ := m.Lookup("ai.fahis.wall_min"); got != "61" {
		t.Errorf("ai.fahis.wall_min = %q", got)
	}

	// a tool of round.json without a row
	r2 := authoringCopy(t)
	arms := filepath.Join(r2.Dir, "data", "ai", "arms.tsv")
	b, _ := os.ReadFile(arms)
	var kept []string
	for _, l := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(l, "maestro\t") {
			kept = append(kept, l)
		}
	}
	if err := os.WriteFile(arms, []byte(strings.Join(kept, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMetrics(r2); err == nil || !strings.Contains(err.Error(), "maestro") {
		t.Errorf("missing tool row: want an error naming maestro, got %v", err)
	}

	// a header that is not the data contract's
	r4 := authoringCopy(t)
	arms4 := filepath.Join(r4.Dir, "data", "ai", "arms.tsv")
	b4, _ := os.ReadFile(arms4)
	lines := strings.SplitN(string(b4), "\n", 2)
	lines[0] = strings.NewReplacer("wall_min", "end_reason", "end_reason", "wall_min").Replace(lines[0])
	if err := os.WriteFile(arms4, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMetrics(r4); err == nil || !strings.Contains(err.Error(), "header is not the data contract's") {
		t.Errorf("swapped header columns: want the header error, got %v", err)
	}

	// an unknown kind
	r3 := authoringFixtureRound(t)
	r3.Kind = "bogus"
	if _, err := LoadMetrics(r3); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Errorf("unknown kind: want an error, got %v", err)
	}
}

func TestAuthoringRoundPanel(t *testing.T) {
	r := authoringFixtureRound(t)
	m, err := LoadMetrics(r)
	if err != nil {
		t.Fatal(err)
	}
	rv, err := buildRound(r, m)
	if err != nil {
		t.Fatal(err)
	}
	if rv.Kind != "authoring" || rv.Agent == nil {
		t.Errorf("roundView kind %q agent %v", rv.Kind, rv.Agent)
	}
	if len(rv.Panels) != 1 || rv.Panels[0].ID != "authoring" || len(rv.Panels[0].Blocks) != 1 {
		t.Fatalf("panels: %+v", rv.Panels)
	}
	b := rv.Panels[0].Blocks[0]
	want := []struct{ series, better, of string }{
		{"tokens_total", "lower", ""}, {"tokens_uncached", "lower", ""}, {"tokens_cache", "lower", ""},
		{"wall_min", "lower", ""}, {"attempts", "lower", ""}, {"fix_iterations", "lower", ""},
		{"first_pass", "higher", "scenarios"}, {"en_pass", "higher", "scenarios"}, {"ar_pass", "higher", "scenarios"},
		{"code_lines", "lower", ""},
	}
	if len(b.Charts) != len(want) {
		t.Fatalf("%d charts, want %d", len(b.Charts), len(want))
	}
	for i, w := range want {
		c := b.Charts[i]
		if c.Series != w.series || c.Better != w.better || len(c.Bars) != 5 {
			t.Errorf("chart %d: %s/%s with %d bars, want %s/%s with 5", i, c.Series, c.Better, len(c.Bars), w.series, w.better)
		}
		for j, bar := range c.Bars {
			wantOf := ""
			if w.of != "" {
				wantOf = "ai." + authoringTools[j] + "." + w.of
			}
			if bar.Tool != authoringTools[j] || bar.ID != "ai."+authoringTools[j]+"."+w.series || bar.Of != wantOf {
				t.Errorf("chart %s bar %d: %+v", w.series, j, bar)
			}
		}
	}
	last := b.Charts[0].Bars[4]
	if last.Name != "" || last.NameKey != "ai.tool.fahis-src.name" || b.Charts[0].Bars[3].Name != "Fahis" || b.Charts[0].Bars[3].NameKey != "" {
		t.Errorf("bar labels: %+v / %+v", b.Charts[0].Bars[3], last)
	}
	if b.Charts[0].NoteKey != "chart.note.ai_tokens" || b.Charts[3].Bars[0].Unit != "unit.min" {
		t.Errorf("note %q, wall unit %q", b.Charts[0].NoteKey, b.Charts[3].Bars[0].Unit)
	}
	if len(b.Tables) != 1 {
		t.Fatalf("%d tables", len(b.Tables))
	}
	tbl := b.Tables[0]
	if tbl.CaptionKey != "res.authoring.title" || len(tbl.Head) != 14 || len(tbl.Rows) != 5 {
		t.Fatalf("table: caption %q, %d columns, %d rows", tbl.CaptionKey, len(tbl.Head), len(tbl.Rows))
	}
	for i, row := range tbl.Rows {
		if row.Tool != authoringTools[i] || len(row.Cells) != 14 || row.Cells[1].Kind != "metric" || row.Cells[1].ID != "ai."+row.Tool+".mcp" {
			t.Errorf("row %d: %+v", i, row)
		}
	}
	if row := tbl.Rows[4]; row.Cells[0].Kind != "key" || row.Cells[0].Key != "ai.tool.fahis-src.name" || row.Cells[0].Text != "" {
		t.Errorf("fahis-src row first cell: %+v", row.Cells[0])
	}
	if len(rv.AIVersions) != 3 || len(rv.Versions) != 0 || len(rv.SampleTools) != 5 {
		t.Errorf("AIVersions %d, Versions %d, SampleTools %d", len(rv.AIVersions), len(rv.Versions), len(rv.SampleTools))
	}
	for i, st := range rv.SampleTools {
		if st.Tool != authoringTools[i] || len(st.Files) != 1 || st.TestsURL != treeBase+authoringFixture+"/data/ai/tests/"+st.Tool {
			t.Errorf("sample tool %d: %+v", i, st)
		}
	}
	if st := rv.SampleTools[4]; st.Name != "" || st.NameKey != "ai.tool.fahis-src.name" || st.Files[0].NameKey != st.NameKey {
		t.Errorf("fahis-src sample tool: %+v", st)
	}
	if len(rv.Samples) != 5 {
		t.Fatalf("%d samples", len(rv.Samples))
	}
	langs := map[string]string{"appium": "python", "maestro": "yaml", "espresso": "java", "fahis": "yaml", "fahis-src": "yaml"}
	for i, s := range rv.Samples {
		if s.Tool != authoringTools[i] || s.Lang != langs[s.Tool] || !strings.Contains(s.Code, s.Tool) ||
			!strings.HasPrefix(s.URL, treeBase+authoringFixture+"/data/ai/sample/"+s.Tool+"/") || !strings.HasSuffix(s.URL, s.File) {
			t.Errorf("sample %d: %+v", i, s)
		}
	}

	// a missing sample folder
	r2 := authoringCopy(t)
	if err := os.RemoveAll(filepath.Join(r2.Dir, "data", "ai", "sample", "fahis")); err != nil {
		t.Fatal(err)
	}
	m2, err := LoadMetrics(r2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := buildRound(r2, m2); err == nil || !strings.Contains(err.Error(), "fahis") {
		t.Errorf("missing sample folder: want an error naming fahis, got %v", err)
	}
}

func TestMetricsMerge(t *testing.T) {
	a := &Metrics{values: map[string]string{"x": "1", "y": "2"}}
	b := &Metrics{values: map[string]string{"y": "2", "z": "3"}}
	got, err := a.Merge(b)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.IDs(), []string{"x", "y", "z"}) {
		t.Errorf("merged ids %v", got.IDs())
	}
	if len(a.values) != 2 || len(b.values) != 2 {
		t.Errorf("Merge changed an input")
	}
	c := &Metrics{values: map[string]string{"y": "9"}}
	if _, err := a.Merge(c); err == nil || !strings.Contains(err.Error(), "y") {
		t.Errorf("unequal duplicate: want an error naming y, got %v", err)
	}
}

func TestExistingRoundsUnchanged(t *testing.T) {
	type panel struct {
		id     string
		series []string
	}
	same := []panel{
		{"reliability", []string{"en:", "ar:"}},
		{"arabic", []string{":total,form-alef,form-diacritics,form-digits,form-exact,form-reject-letter,form-reject-number,form-reject-word,form-tatweel,form-teh-heh"}},
		{"breaks", []string{":caught,false-alarm,false-pass"}},
		{"time", []string{"en:total_med,tool_med", "ar:total_med,tool_med"}},
		{"resources", []string{"en:dev_cpu_s_med,rss_mb_med,host_cpu_s_med", "ar:dev_cpu_s_med,rss_mb_med,host_cpu_s_med"}},
		{"authoring", []string{":"}},
		{"errors", []string{":"}},
	}
	want := map[string][]panel{"2026-12-04-antennapod": same, "2026-12-07-antennapod-appium": same}
	rounds, err := LoadRounds(filepath.Join(repoRoot(t), "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, r := range rounds {
		w, ok := want[r.ID]
		if !ok {
			continue
		}
		seen++
		m, err := LoadMetrics(r)
		if err != nil {
			t.Fatal(err)
		}
		rv, err := buildRound(r, m)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, p := range rv.Panels {
			var blocks []string
			for _, b := range p.Blocks {
				var s []string
				for _, c := range b.Charts {
					s = append(s, c.Series)
				}
				blocks = append(blocks, b.Runs+":"+strings.Join(s, ","))
			}
			got = append(got, fmt.Sprintf("%s=%q", p.ID, blocks))
		}
		var exp []string
		for _, p := range w {
			exp = append(exp, fmt.Sprintf("%s=%q", p.id, p.series))
		}
		if !slices.Equal(got, exp) {
			t.Errorf("round %s panels changed:\n got %v\nwant %v", r.ID, got, exp)
		}
		if rv.Kind != "" || rv.Samples != nil {
			t.Errorf("round %s: kind %q, samples %v", r.ID, rv.Kind, rv.Samples)
		}
	}
	if seen != len(want) {
		t.Errorf("found %d of %d rounds", seen, len(want))
	}
}

// renderWithAuthoring renders a temp copy of docs/ that also holds the authoring fixture as a round.
// Render reads nothing but docs/ of the root.
func renderWithAuthoring(t *testing.T) map[string][]byte {
	t.Helper()
	pages, err := Render(authoringRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

// authoringRoot builds the temp root of renderWithAuthoring.
func authoringRoot(t *testing.T) string {
	t.Helper()
	root := repoRoot(t)
	tmp := t.TempDir()
	docs := filepath.Join(root, "docs")
	err := filepath.WalkDir(docs, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		return copyTree(path, filepath.Join(tmp, rel))
	})
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "internal", "benchsite", "testdata", "rounds", authoringFixture)
	if err := copyTree(src, filepath.Join(tmp, "docs", "benchmark", "rounds", authoringFixture)); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(filepath.Join(root, "CHANGELOG.en.md"), filepath.Join(tmp, "CHANGELOG.en.md")); err != nil {
		t.Fatal(err)
	}
	return tmp
}

var (
	authoringArticleRe = regexp.MustCompile(`(?s)<article class="round" id="round-` + authoringFixture + `"[^>]*>.*?</article>`)
	aiSetupRe          = regexp.MustCompile(`(?s)<p class="ai-setup">.*?</p>`)
	versionsRe         = regexp.MustCompile(`(?s)<p class="versions">.*?</p>`)
	chartTitleRe       = regexp.MustCompile(`<figcaption class="chart-title">(.*?)</figcaption>`)
	sampleToolRe       = regexp.MustCompile(`(?s)<details class="sample-tool" open data-tool="([^"]+)">(.*?)</details>`)
	summaryRe          = regexp.MustCompile(`(?s)<summary>(.*?)</summary>`)
	preSampleRe        = regexp.MustCompile(`(?s)<pre class="sample" dir="ltr" tabindex="0"><code class="lang-[a-z]+" lang="en">(.*?)</code></pre>`)
	hiddenAttrRe       = regexp.MustCompile(`<[^>]*\shidden[\s>=/]`)
	hrefRe             = regexp.MustCompile(`href="([^"]*)"`)
)

func authoringArticle(t *testing.T, pages map[string][]byte, name string) string {
	t.Helper()
	page, ok := pages[name]
	if !ok {
		t.Fatalf("no page %s", name)
	}
	all := authoringArticleRe.FindAllString(string(page), -1)
	if len(all) != 1 {
		t.Fatalf("%s: %d authoring articles, want 1", name, len(all))
	}
	return all[0]
}

func dataIDs(s string) map[string]string {
	out := map[string]string{}
	for _, m := range dataMetricRe.FindAllStringSubmatch(s, -1) {
		out[m[2]] = html.UnescapeString(m[1])
	}
	return out
}

func methodAI(t *testing.T, page string) string {
	t.Helper()
	i := strings.Index(page, `<section id="m-ai"`)
	if i < 0 || strings.Count(page, `id="m-ai"`) != 1 {
		t.Fatalf("want one #m-ai, found %d", strings.Count(page, `id="m-ai"`))
	}
	if m := strings.Index(page[:i], `id="method"`); m < 0 {
		t.Error("#m-ai is not after #method")
	}
	sec := page[i:]
	if j := strings.Index(sec, "</section>"); j >= 0 {
		sec = sec[:j]
	}
	return sec
}

func TestAuthoringOnV2Results(t *testing.T) {
	pages := renderWithAuthoring(t)
	fixture := authoringFixtureRound(t)
	for _, c := range []struct{ page, lang, summary string }{
		{"docs/results/index.html", "en", "Fahis + source code"},
		{"docs/ar/results/index.html", "ar", "Fahis + الشيفرة المصدرية"},
	} {
		t.Run(c.lang, func(t *testing.T) {
			copy, err := loadCopy(filepath.Join(repoRoot(t), "docs", "benchmark", "copy."+c.lang+".json"))
			if err != nil {
				t.Fatal(err)
			}
			page := string(pages[c.page])
			art := authoringArticle(t, pages, c.page)

			h3 := regexp.MustCompile(`(?s)<h3>(.*?)</h3>`).FindStringSubmatch(art)
			if h3 == nil {
				t.Fatal("no h3")
			}
			hids := dataIDs(h3[1])
			if hids["ai.app.name"] != fixture.App.Name || hids["ai.app.version"] != fixture.App.Version || hids["ai.date"] != fixture.Date {
				t.Errorf("heading data: %v", hids)
			}

			setups := aiSetupRe.FindAllString(art, -1)
			if len(setups) != 1 {
				t.Fatalf("%d p.ai-setup", len(setups))
			}
			ids := dataIDs(setups[0])
			if ids["ai.agent.name"] != fixture.Agent.Name || ids["ai.agent.version"] != fixture.Agent.Version || ids["ai.agent.model"] != fixture.Agent.Model || len(ids) != 3 {
				t.Errorf("setup data: %v", ids)
			}

			vers := versionsRe.FindAllString(art, -1)
			if len(vers) != 1 {
				t.Fatalf("%d versions lines", len(vers))
			}
			vids := dataIDs(vers[0])
			for _, tool := range []string{"appium", "maestro", "fahis"} {
				want := ""
				for _, ft := range fixture.Tools {
					if ft.ID == tool {
						want = ft.Version
					}
				}
				if vids["ai.tool."+tool+".version"] != want || want == "" {
					t.Errorf("version of %s: %q, want %q", tool, vids["ai.tool."+tool+".version"], want)
				}
			}
			for _, tool := range []string{"espresso", "fahis-src"} {
				if _, ok := vids["ai.tool."+tool+".version"]; ok {
					t.Errorf("the versions line has data for %s", tool)
				}
			}

			if n := strings.Count(art, `id="r-`+authoringFixture+`-authoring"`); n != 1 {
				t.Errorf("%d authoring panels", n)
			}
			if n := strings.Count(art, `<figure class="chart">`); n != 10 {
				t.Errorf("%d charts, want 10", n)
			}
			var titles []string
			for _, m := range chartTitleRe.FindAllStringSubmatch(art, -1) {
				titles = append(titles, html.UnescapeString(m[1]))
			}
			var wantTitles []string
			for _, k := range []string{"tokens_total", "tokens_uncached", "tokens_cache", "wall", "attempts", "fix", "first_pass", "en_pass", "ar_pass", "code_lines"} {
				wantTitles = append(wantTitles, copy["ai.m."+k])
			}
			if !slices.Equal(titles, wantTitles) {
				t.Errorf("chart titles %q, want %q", titles, wantTitles)
			}
			if n := strings.Count(art, "<table>"); n != 1 {
				t.Errorf("%d tables", n)
			}
			head := art[strings.Index(art, "<thead>"):strings.Index(art, "</thead>")]
			if n := strings.Count(head, "<th "); n != 14 {
				t.Errorf("%d head cells, want 14", n)
			}
			if n := strings.Count(art, `data-tool="fahis-src"><th scope="row">`+copy["ai.tool.fahis-src.name"]); n != 1 {
				t.Errorf("fahis-src table row label: %d", n)
			}
			if n := strings.Count(art, `<li class="bar bar-fahis">`); n != 10 {
				t.Errorf("%d bar-fahis bars, want 10 (one per chart)", n)
			}

			if n := strings.Count(art, `<section class="ai-sample"`); n != 1 {
				t.Fatalf("%d ai-sample sections", n)
			}
			tools := sampleToolRe.FindAllStringSubmatch(art, -1)
			if len(tools) != 5 || strings.Count(art, `<details class="sample-tool" open`) != 5 {
				t.Fatalf("%d sample tools, want 5", len(tools))
			}
			for i, tl := range tools {
				id := authoringTools[i]
				if tl[1] != id {
					t.Errorf("sample tool %d is %s, want %s", i, tl[1], id)
				}
				dir := filepath.Join(fixture.Dir, "data", "ai", "sample", id)
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				pres := preSampleRe.FindAllStringSubmatch(tl[2], -1)
				if len(pres) != len(entries) {
					t.Fatalf("%s: %d pre.sample, want %d", id, len(pres), len(entries))
				}
				for j, e := range entries {
					want, _ := os.ReadFile(filepath.Join(dir, e.Name()))
					shown := strings.NewReplacer(`<span lang="ar">`, "", `</span>`, "").Replace(pres[j][1])
					if html.UnescapeString(shown) != string(want) {
						t.Errorf("%s/%s: the shown code differs from the file", id, e.Name())
					}
					if !strings.Contains(tl[2], `<code class="sample-file">`+e.Name()+`</code>`) {
						t.Errorf("%s: no file name %s", id, e.Name())
					}
				}
				links := hrefRe.FindAllStringSubmatch(tl[2], -1)
				if len(links) != 1 || !strings.HasSuffix(links[0][1], "/data/ai/tests/"+id) {
					t.Errorf("%s: links %v", id, links)
				}
			}
			if got := html.UnescapeString(summaryRe.FindStringSubmatch(tools[4][2])[1]); got != c.summary {
				t.Errorf("fifth summary %q, want %q", got, c.summary)
			}
			if hiddenAttrRe.MatchString(page) || strings.Contains(stripOneLDJSON(t, c.page, page), "<script") {
				t.Errorf("the page has hidden or <script")
			}

			sec := methodAI(t, page)
			links := hrefRe.FindAllStringSubmatch(sec, -1)
			var okReport, okRaw bool
			for _, l := range links {
				okReport = okReport || strings.HasSuffix(l[1], authoringFixture+"/REPORT.md#setup")
				okRaw = okRaw || strings.HasSuffix(l[1], authoringFixture+"/data/ai")
			}
			if !okReport || !okRaw {
				t.Errorf("#m-ai links %v", links)
			}
		})
	}
}

func TestAuthoringOnV1(t *testing.T) {
	pages := renderWithAuthoring(t)
	for _, name := range v1Files {
		art := authoringArticle(t, pages, name)
		if !strings.Contains(art, `id="panel-`+authoringFixture+`-authoring"`) {
			t.Errorf("%s: no authoring panel", name)
		}
		if strings.Contains(string(pages[name]), "ai-sample") {
			t.Errorf("%s: has an ai-sample section", name)
		}
		methodAI(t, string(pages[name]))
	}
}

func TestAuthoringPagesDigitsAreData(t *testing.T) {
	root := authoringRoot(t)
	pages, err := Render(root)
	if err != nil {
		t.Fatal(err)
	}
	four := map[string][]byte{}
	for _, name := range append([]string{"docs/results/index.html", "docs/ar/results/index.html"}, v1Files...) {
		four[name] = pages[name]
	}
	digitsOutsideData(t, four, dataStringsAt(t, root))
}

func TestNoAIMethodWithoutAuthoringRound(t *testing.T) {
	for _, rr := range measuredRounds(t) {
		if rr.r.Kind == "authoring" {
			t.Skipf("docs/ has the measured authoring round %s", rr.r.ID)
		}
	}
	for name, page := range rendered(t) {
		if strings.Contains(string(page), `id="m-ai"`) {
			t.Errorf("%s: has #m-ai but docs/ has no authoring round", name)
		}
	}
}

func TestAuthoringRoundHonesty(t *testing.T) {
	const id = "2026-12-13-antennapod-ai-authoring"
	artRe := regexp.MustCompile(`(?s)<article class="round" id="round-` + id + `"[^>]*>.*?</article>`)
	pages := rendered(t)
	for _, name := range []string{"docs/results/index.html", "docs/ar/results/index.html"} {
		page, ok := pages[name]
		if !ok {
			t.Fatalf("no page %s", name)
		}
		all := artRe.FindAllString(string(page), -1)
		if len(all) != 1 {
			t.Fatalf("%s: %d %s articles, want 1", name, len(all), id)
		}
		art := all[0]
		if n := strings.Count(art, `class="round-note"`); n != 1 {
			t.Errorf("%s: %d .round-note, want 1", name, n)
		}
		lim := strings.Index(art, `class="round-limits"`)
		if lim < 0 {
			t.Errorf("%s: no .round-limits in %s article", name, id)
			continue
		}
		if n := strings.Count(art, `class="round-limits"`); n != 1 {
			t.Errorf("%s: %d .round-limits, want 1", name, n)
		}
		limEnd := lim + strings.Index(art[lim:], "</section>")
		if n := strings.Count(art[lim:limEnd], "<li>"); n < 7 {
			t.Errorf("%s: %d <li> in .round-limits, want at least 7", name, n)
		}
	}
}

func TestSampleCodeHTML(t *testing.T) {
	got := string(sampleCodeHTML("text: \"بُودكاست الأخبار\"\n"))
	want := "text: &#34;<span lang=\"ar\">بُودكاست الأخبار</span>&#34;\n"
	if got != want {
		t.Errorf("sampleCodeHTML =\n%q\nwant:\n%q", got, want)
	}
}

func TestSampleCodeLang(t *testing.T) {
	pages := rendered(t)
	arSpanRe := regexp.MustCompile(`(?s)<span lang="ar">[^<]*</span>`)
	arCharRe := regexp.MustCompile(`\p{Arabic}`)
	sampleLinkRe := regexp.MustCompile(`<p class="sample-link"><a href="[^"]+">([^<]+)</a></p>`)
	for _, name := range []string{"docs/results/index.html", "docs/ar/results/index.html"} {
		page, ok := pages[name]
		if !ok {
			t.Fatalf("no page %s", name)
		}
		htmlStr := string(page)
		preCount := strings.Count(htmlStr, `<pre class="sample"`)
		pres := preSampleRe.FindAllStringSubmatch(htmlStr, -1)
		if preCount == 0 || len(pres) != preCount {
			t.Fatalf("%s: %d pre.sample, %d with code lang=\"en\"", name, preCount, len(pres))
		}
		for i, m := range pres {
			outside := arSpanRe.ReplaceAllString(m[1], "")
			if arCharRe.MatchString(outside) {
				t.Errorf("%s: pre.sample[%d] has Arabic text outside <span lang=\"ar\">", name, i)
			}
		}
		links := sampleLinkRe.FindAllStringSubmatch(htmlStr, -1)
		if len(links) != 5 {
			t.Fatalf("%s: %d sample-link anchors, want 5", name, len(links))
		}
		seen := map[string]bool{}
		for _, l := range links {
			text := html.UnescapeString(l[1])
			if seen[text] {
				t.Errorf("%s: duplicate sample-link text %q", name, text)
			}
			seen[text] = true
		}
	}
}
