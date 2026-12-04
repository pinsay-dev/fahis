package main

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/tests/bench/benchdata"
)

var update = flag.Bool("update", false, "rewrite sample.golden.md")

func copyTo(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReportGolden(t *testing.T) {
	dir := t.TempDir()
	copyTo(t, "testdata/sample.jsonl", filepath.Join(dir, "sample.jsonl"))
	copyTo(t, "testdata/sample.tokens.jsonl", filepath.Join(dir, "tokens.jsonl"))
	copyTo(t, "testdata/sample.replays.flutter.json", filepath.Join(dir, "replays", "flutter.json"))
	var out bytes.Buffer
	if err := generate(dir, &out); err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "sample.golden.md")
	if *update {
		if err := os.WriteFile(golden, out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), want) {
		t.Fatalf("report differs from %s (run with -update to rewrite):\n%s", golden, out.String())
	}
}

func TestPercentileNearestRank(t *testing.T) {
	v := []float64{15, 20, 35, 40, 50}
	for p, want := range map[float64]float64{50: 35, 95: 50, 20: 15, 100: 50} {
		if got := percentile(v, p); got != want {
			t.Errorf("p%v = %v, want %v", p, got, want)
		}
	}
	if percentile(nil, 50) != 0 {
		t.Error("empty")
	}
}

func targetsRow(t *testing.T, apps map[string]*appData, tokens map[string]int, reps map[string]*replays) string {
	t.Helper()
	var out bytes.Buffer
	writeTargets(&out, []string{"app"}, apps, tokens, reps)
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(l, "| app |") {
			return l
		}
	}
	t.Fatalf("no targets row in:\n%s", out.String())
	return ""
}

func TestTokenTargetNeedsPairs(t *testing.T) {
	apps := map[string]*appData{"app": {screens: []benchdata.Screen{{RawFile: "a.xml"}, {RawFile: "b.xml"}}}}
	tokens := map[string]int{
		"distilled/app/1.json": 1, "distilled/app/2.json": 2000,
		"raw/app/b.xml": 1000,
	}
	row := targetsRow(t, apps, tokens, nil)
	if !strings.Contains(row, "incomplete: 1 of 2") || strings.Contains(row, "(met)") {
		t.Fatalf("row = %s", row)
	}
}

func TestReplayTargetNeedsHundredRuns(t *testing.T) {
	apps := map[string]*appData{"app": {}}
	for _, c := range []struct {
		passed, total int
		want          string
	}{
		{1, 1, "incomplete: fewer than 100 runs"},
		{100, 100, "(met)"},
		{98, 100, "(not met)"},
	} {
		row := targetsRow(t, apps, nil, map[string]*replays{"app": {Passed: c.passed, Total: c.total}})
		if !strings.Contains(row, c.want) {
			t.Errorf("%d/%d: row = %s, want %q", c.passed, c.total, row, c.want)
		}
	}
}
