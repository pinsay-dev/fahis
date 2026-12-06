package benchsite

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the working directory")
		}
		dir = parent
	}
}

func realRound(t *testing.T) (Round, *Metrics) {
	t.Helper()
	rounds, err := LoadRounds(filepath.Join(repoRoot(t), "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	var r Round
	found := false
	for _, c := range rounds {
		if c.ID == "2026-12-04-antennapod" {
			r, found = c, true
			break
		}
	}
	if !found {
		t.Fatal("round 2026-12-04-antennapod not found")
	}
	m, err := LoadMetrics(r)
	if err != nil {
		t.Fatal(err)
	}
	return r, m
}

func TestLoadMetricsRealRound(t *testing.T) {
	_, m := realRound(t)
	want := []struct{ id, want string }{
		{"clean.en.espresso.pass", "220"},
		{"clean.en.maestro.pass", "218"},
		{"clean.ar.espresso.pass", "170"},
		{"clean.ar.maestro.pass", "210"},
		{"clean.en.espresso.total_med", "2.4"},
		{"clean.en.fahis.total_med", "6.7"},
		{"clean.en.maestro.total_med", "14.6"},
		{"arabic.espresso.total", "20/39"},
		{"arabic.fahis.total", "39/39"},
		{"arabic.maestro.total", "19/39"},
		{"arabic.maestro-regex.total", "39/39"},
		{"breaks.espresso.caught", "15"},
		{"breaks.espresso.n/a-resource-bound", "9"},
		{"breaks.fahis.caught", "21"},
		{"breaks.fahis.ok-pass", "3"},
		{"breaks.maestro.caught", "19"},
		{"breaks.maestro.false-alarm", "3"},
		{"authoring.fahis.wall", "108.7"},
		{"authoring.fahis.runs", "3"},
		{"authoring.maestro.wall", "101.1"},
		{"authoring.maestro.runs", "2"},
		{"authoring.regex.wall", "45"},
		{"methods", "22"},
		{"iterations", "10"},
		{"breaks.count", "8"},
		{"breaks.reps", "3"},
		{"arabic.cases", "39"},
		{"ratio.en.fahis_per_espresso", "2.79"},
		{"ratio.en.maestro_per_fahis", "2.18"},
		{"negative.maestro.n", "79"},
		{"round.device.abi", "arm64-v8a"},
	}
	for _, w := range want {
		got, err := m.Lookup(w.id)
		if err != nil {
			t.Errorf("%s: %v", w.id, err)
			continue
		}
		if got != w.want {
			t.Errorf("%s = %q, want %q", w.id, got, w.want)
		}
	}
}

func median(v []float64) float64 {
	sort.Float64s(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}

func TestReportMatchesRawRuns(t *testing.T) {
	r, m := realRound(t)
	data, err := os.ReadFile(filepath.Join(r.Dir, "data", "clean", "runs.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	header := strings.Split(lines[0], "\t")
	col := map[string]int{}
	for i, h := range header {
		col[h] = i
	}
	type key struct{ locale, tool string }
	type agg struct {
		n, pass, fail int
		total, tool   []float64
	}
	aggs := map[key]*agg{}
	for n, line := range lines[1:] {
		if line == "" {
			continue
		}
		cells := strings.Split(line, "\t")
		if len(cells) != len(header) {
			t.Fatalf("clean/runs.tsv:%d: %d cells, the header has %d", n+2, len(cells), len(header))
		}
		k := key{cells[col["locale"]], cells[col["tool"]]}
		a := aggs[k]
		if a == nil {
			a = &agg{}
			aggs[k] = a
		}
		a.n++
		switch cells[col["result"]] {
		case "PASS":
			a.pass++
		case "FAIL":
			a.fail++
		}
		if cells[col["result"]] != "PASS" {
			continue
		}
		total, err := strconv.ParseFloat(cells[col["total_s"]], 64)
		if err != nil {
			t.Fatalf("clean/runs.tsv:%d: total_s: %v", n+2, err)
		}
		tool, err := strconv.ParseFloat(cells[col["tool_s"]], 64)
		if err != nil {
			t.Fatalf("clean/runs.tsv:%d: tool_s: %v", n+2, err)
		}
		a.total = append(a.total, total)
		a.tool = append(a.tool, tool)
	}
	for _, loc := range []string{"en", "ar"} {
		for _, tool := range r.Tools {
			a := aggs[key{loc, tool.ID}]
			if a == nil {
				t.Fatalf("clean/runs.tsv has no %s row for %s", loc, tool.ID)
			}
			want := map[string]string{
				"n":         strconv.Itoa(a.n),
				"pass":      strconv.Itoa(a.pass),
				"fail":      strconv.Itoa(a.fail),
				"total_med": strconv.FormatFloat(median(a.total), 'f', 1, 64),
				"tool_med":  strconv.FormatFloat(median(a.tool), 'f', 1, 64),
			}
			for _, c := range []string{"n", "pass", "fail", "total_med", "tool_med"} {
				id := "clean." + loc + "." + tool.ID + "." + c
				got, err := m.Lookup(id)
				if err != nil {
					t.Errorf("%s: %v", id, err)
					continue
				}
				if got != want[c] {
					t.Errorf("%s = %q, clean/runs.tsv gives %q", id, got, want[c])
				}
			}
		}
	}
}

func TestArabicScoreMatchesTable(t *testing.T) {
	r, m := realRound(t)
	data, err := os.ReadFile(filepath.Join(r.Dir, "data", "arabic", "score.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for n, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		mode, rest, ok := strings.Cut(line, ": ")
		if !ok {
			t.Errorf("arabic/score.txt:%d: no \": \" in %q", n+1, line)
			continue
		}
		for i, label := range []string{"correct accepts ", "correct rejects ", "total "} {
			if !strings.HasPrefix(rest, label) {
				t.Errorf("arabic/score.txt:%d: %s: expected %q before %q", n+1, mode, label, rest)
				break
			}
			v, after, _ := strings.Cut(strings.TrimPrefix(rest, label), ", ")
			want, err := m.Lookup("arabic." + mode + "." + scoreCols[i])
			if err != nil || v != want {
				t.Errorf("arabic/score.txt:%d: %s: %s= %q, the table gives %q (%v)", n+1, mode, scoreCols[i], v, want, err)
			}
			rest = after
		}
	}
}

func TestFourToolRound(t *testing.T) {
	rounds, err := LoadRounds(filepath.Join(repoRoot(t), "internal", "benchsite", "testdata", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	var four, planned *Round
	for i := range rounds {
		switch rounds[i].ID {
		case "fixture-four":
			four = &rounds[i]
		case "fixture-planned":
			planned = &rounds[i]
		}
	}
	if four == nil || planned == nil {
		t.Fatalf("LoadRounds returned %d rounds; want fixture-four and fixture-planned", len(rounds))
	}
	m, err := LoadMetrics(*four)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct{ id, want string }{{"clean.en.appium.pass", "219"}, {"breaks.appium.caught", "20"}} {
		got, err := m.Lookup(w.id)
		if err != nil {
			t.Errorf("%s: %v", w.id, err)
			continue
		}
		if got != w.want {
			t.Errorf("%s = %q, want %q", w.id, got, w.want)
		}
	}
	if planned.Status != "planned" {
		t.Errorf("fixture-planned has status %q", planned.Status)
	}
	if _, err := LoadMetrics(*planned); err == nil {
		t.Errorf("LoadMetrics of the planned round returned no error")
	}
}

func TestParseTablesEscapes(t *testing.T) {
	md := "## Escapes\n\n| tool | note |\n|---|---|\n| x | a \\| b |\n\nafter\n\n| a | b |\n|---|---|\nafter\n"
	ts := ParseTables(md)
	if len(ts) != 2 {
		t.Fatalf("ParseTables returned %d tables, want 2", len(ts))
	}
	got, err := ts[0].Cell("x", "note")
	if err != nil {
		t.Fatal(err)
	}
	if got != "a | b" {
		t.Errorf("cell = %q, want %q", got, "a | b")
	}
	if len(ts[1].Rows) != 0 {
		t.Errorf("header-only table has %d rows, want 0", len(ts[1].Rows))
	}
}
