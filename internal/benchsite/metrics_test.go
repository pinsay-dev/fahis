package benchsite

import (
	"io/fs"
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

// measuredRounds returns every measured round with its metrics, in LoadRounds order.
func measuredRounds(t *testing.T) []struct {
	r Round
	m *Metrics
} {
	t.Helper()
	rounds, err := LoadRounds(filepath.Join(repoRoot(t), "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	var out []struct {
		r Round
		m *Metrics
	}
	for _, r := range rounds {
		if r.Status != "measured" {
			continue
		}
		m, err := LoadMetrics(r)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, struct {
			r Round
			m *Metrics
		}{r, m})
	}
	if len(out) < 2 {
		t.Fatalf("%d measured rounds, want at least 2", len(out))
	}
	return out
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
	for _, rr := range measuredRounds(t) {
		if rr.r.Kind == "authoring" {
			continue // the authoring round has no clean/runs.tsv; authoring_test.go covers its data
		}
		if rr.r.Kind == "tv" {
			continue // TestTVPassCountsMatchRuns covers the TV round's runs
		}
		t.Run(rr.r.ID, func(t *testing.T) {
			r, m := rr.r, rr.m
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
				res           map[string][]float64
				load1         []float64
			}
			resCols := map[string]string{
				"rss_mb_med": "host_rss_peak_mb", "host_cpu_s_med": "host_cpu_s", "adb_cpu_s_med": "adb_server_cpu_s",
				"dev_cpu_s_med": "device_cpu_s",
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
					a = &agg{res: map[string][]float64{}}
					aggs[k] = a
				}
				a.n++
				load1, err := strconv.ParseFloat(cells[col["load1"]], 64)
				if err != nil {
					t.Fatalf("clean/runs.tsv:%d: load1: %v", n+2, err)
				}
				a.load1 = append(a.load1, load1)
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
				for id, name := range resCols {
					v, err := strconv.ParseFloat(cells[col[name]], 64)
					if err != nil {
						t.Fatalf("clean/runs.tsv:%d: %s: %v", n+2, name, err)
					}
					a.res[id] = append(a.res[id], v)
				}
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
					resWant := map[string][]float64{"load1_med": a.load1}
					for c := range resCols {
						resWant[c] = a.res[c]
					}
					for c, vals := range resWant {
						id := "clean." + loc + "." + tool.ID + "." + c
						got, err := m.Lookup(id)
						if err != nil {
							t.Errorf("%s: %v", id, err)
							continue
						}
						_, frac, _ := strings.Cut(got, ".")
						if want := strconv.FormatFloat(median(vals), 'f', len(frac), 64); got != want {
							t.Errorf("%s = %q, clean/runs.tsv gives %q", id, got, want)
						}
					}
				}
			}
		})
	}
}

func TestArabicScoreMatchesTable(t *testing.T) {
	for _, rr := range measuredRounds(t) {
		if rr.r.Kind == "authoring" {
			continue // the authoring round has no Arabic text-matching cases
		}
		if rr.r.Kind == "tv" {
			continue // the TV round has no Arabic text-matching cases (its copy says so); TestTVRoundLoads covers its metrics
		}
		t.Run(rr.r.ID, func(t *testing.T) {
			r, m := rr.r, rr.m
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
		})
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

// fixtureCopy copies testdata/rounds/fixture-four into a temp rounds dir and returns that dir.
func fixtureCopy(t *testing.T) string {
	t.Helper()
	src := filepath.Join(repoRoot(t), "internal", "benchsite", "testdata", "rounds", "fixture-four")
	dst := filepath.Join(t.TempDir(), "fixture-four")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(dst)
}

func editFile(t *testing.T, path string, f func(string) string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := f(string(b))
	if out == string(b) {
		t.Fatalf("%s: the edit changed nothing", path)
	}
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
}

func loadFixtureMetrics(t *testing.T, dir string) error {
	t.Helper()
	rounds, err := LoadRounds(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = LoadMetrics(rounds[0])
	return err
}

func wantErr(t *testing.T, err error, sub string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), sub) {
		t.Errorf("error = %v, want one containing %q", err, sub)
	}
}

func TestFixtureCopyLoads(t *testing.T) {
	if err := loadFixtureMetrics(t, fixtureCopy(t)); err != nil {
		t.Fatal(err)
	}
}

func TestIterationsEveryTestEveryTool(t *testing.T) {
	dir := fixtureCopy(t)
	editFile(t, filepath.Join(dir, "fixture-four", "data", "clean", "runs.tsv"), func(s string) string {
		lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
		return strings.Join(lines[:len(lines)-1], "\n") + "\n"
	})
	wantErr(t, loadFixtureMetrics(t, dir), "clean-ar: 0 rows, expected 1")
}

func TestRepsEveryCell(t *testing.T) {
	dir := fixtureCopy(t)
	editFile(t, filepath.Join(dir, "fixture-four", "data", "report", "04-breaks.md"), func(s string) string {
		return strings.Replace(s, "| caught, caught, caught |", "| caught, caught, |", 1)
	})
	wantErr(t, loadFixtureMetrics(t, dir), "3 repetitions, other cells have 2")
}

func TestCasesEveryRow(t *testing.T) {
	dir := fixtureCopy(t)
	editFile(t, filepath.Join(dir, "fixture-four", "data", "report", "06-arabic.md"), func(s string) string {
		return strings.Replace(s, "| 20/39 |", "| 20/40 |", 1)
	})
	wantErr(t, loadFixtureMetrics(t, dir), "has 39 cases, the first row has 40")
}

func TestRunsSameForEveryTool(t *testing.T) {
	dir := fixtureCopy(t)
	editFile(t, filepath.Join(dir, "fixture-four", "data", "report", "04-breaks.md"), func(s string) string {
		return strings.Replace(s, "| Maestro | 24 |", "| Maestro | 23 |", 1)
	})
	wantErr(t, loadFixtureMetrics(t, dir), "runs is")
}

func TestHeadlineExactlyOne(t *testing.T) {
	round := func(t *testing.T, dir, id, status string, headline bool) {
		t.Helper()
		h := ""
		if headline {
			h = `"headline": true,`
		}
		if err := os.MkdirAll(filepath.Join(dir, id), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id, "report.md"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		body := `{"id": "` + id + `", "status": "` + status + `", ` + h + ` "report": "report.md", "tools": [{"id": "fahis", "name": "Fahis", "version": "1"}]}`
		if err := os.WriteFile(filepath.Join(dir, id, "round.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("two measured headlines", func(t *testing.T) {
		dir := t.TempDir()
		round(t, dir, "a", "measured", true)
		round(t, dir, "b", "measured", true)
		_, err := LoadRounds(dir)
		wantErr(t, err, "exactly one measured round must have \"headline\": true, found 2")
	})
	t.Run("no headline", func(t *testing.T) {
		dir := t.TempDir()
		round(t, dir, "a", "measured", false)
		_, err := LoadRounds(dir)
		wantErr(t, err, "exactly one measured round must have \"headline\": true, found 0")
	})
	t.Run("planned headline", func(t *testing.T) {
		dir := t.TempDir()
		round(t, dir, "a", "measured", true)
		round(t, dir, "b", "planned", true)
		_, err := LoadRounds(dir)
		wantErr(t, err, "round b: a planned round cannot be the headline")
	})
	t.Run("one headline", func(t *testing.T) {
		dir := t.TempDir()
		round(t, dir, "a", "measured", false)
		round(t, dir, "b", "measured", true)
		rounds, err := LoadRounds(dir)
		if err != nil || len(rounds) != 2 {
			t.Fatalf("rounds %d, err %v", len(rounds), err)
		}
	})
}

func TestLoadersRejectMoreThanOneJSONValue(t *testing.T) {
	dir := fixtureCopy(t)
	editFile(t, filepath.Join(dir, "fixture-four", "round.json"), func(s string) string { return s + "\n{}\n" })
	_, err := LoadRounds(dir)
	wantErr(t, err, "more than one JSON value")
	cov := filepath.Join(t.TempDir(), "coverage.json")
	if err := os.WriteFile(cov, []byte(`{"attributes": [], "entries": []} {}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = LoadCoverage(cov)
	wantErr(t, err, "more than one JSON value")
	cp := filepath.Join(t.TempDir(), "copy.json")
	if err := os.WriteFile(cp, []byte(`{"a": "b"} {}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = loadCopy(cp)
	wantErr(t, err, "more than one JSON value")
}

func TestCRLFTables(t *testing.T) {
	ts := ParseTables("## H\r\n\r\n| a | b |\r\n|---|---|\r\n| 1 | 2 |\r\n")
	if len(ts) != 1 || ts[0].Cols[1] != "b" || ts[0].Rows[0][1] != "2" {
		t.Errorf("tables = %+v", ts)
	}
}

func TestMissingToolColumnInBreakMatrix(t *testing.T) {
	dir := fixtureCopy(t)
	editFile(t, filepath.Join(dir, "fixture-four", "data", "report", "04-breaks.md"), func(s string) string {
		return strings.Replace(s, "| Maestro | Appium |\n", "| Maestro | Selenium |\n", 1)
	})
	wantErr(t, loadFixtureMetrics(t, dir), "no column")
}
