package benchsite

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const authoringFixture = "2099-01-01-test-ai-authoring"

var authoringTools = []string{"appium", "maestro", "espresso", "fahis"}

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
		if c.Series != w.series || c.Better != w.better || len(c.Bars) != 4 {
			t.Errorf("chart %d: %s/%s with %d bars, want %s/%s with 4", i, c.Series, c.Better, len(c.Bars), w.series, w.better)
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
	if b.Charts[0].NoteKey != "chart.note.ai_tokens" || b.Charts[3].Bars[0].Unit != "unit.min" {
		t.Errorf("note %q, wall unit %q", b.Charts[0].NoteKey, b.Charts[3].Bars[0].Unit)
	}
	if len(b.Tables) != 1 {
		t.Fatalf("%d tables", len(b.Tables))
	}
	tbl := b.Tables[0]
	if tbl.CaptionKey != "res.authoring.title" || len(tbl.Head) != 14 || len(tbl.Rows) != 4 {
		t.Fatalf("table: caption %q, %d columns, %d rows", tbl.CaptionKey, len(tbl.Head), len(tbl.Rows))
	}
	for i, row := range tbl.Rows {
		if row.Tool != authoringTools[i] || len(row.Cells) != 14 || row.Cells[1].Kind != "metric" || row.Cells[1].ID != "ai."+row.Tool+".mcp" {
			t.Errorf("row %d: %+v", i, row)
		}
	}
	if len(rv.Samples) != 4 {
		t.Fatalf("%d samples", len(rv.Samples))
	}
	langs := map[string]string{"appium": "python", "maestro": "yaml", "espresso": "java", "fahis": "yaml"}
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
