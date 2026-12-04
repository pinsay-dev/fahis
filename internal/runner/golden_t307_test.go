package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// goldenSteps runs tests that use no control flow and renders their step results (durations zeroed): the
// result of T307 for such tests must equal what the runner produced before it.
func goldenSteps(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cases := map[string]string{
		"pass.fahis.yaml": assertTitle + tapGo + "  - id: w\n    wait:\n      predicate: {kind: exists, selector: {accessibilityId: go}}\n" +
			"  - id: opt\n    optional: true\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: nothing}}\n" + stopApp,
		"fail.fahis.yaml": tapGo + "  - id: bad\n    assert:\n      predicate: {kind: text, selector: {accessibilityId: title}, expected: Nope, match: exact}\n" +
			assertTitle + "  - id: after\n    tap:\n      target: {selector: {accessibilityId: go}}\n" + stopApp,
	}
	var out []any
	for _, name := range []string{"fail.fahis.yaml", "pass.fahis.yaml"} {
		body := cases[name]
		// stopApp is a top-level key: split it from the steps.
		steps, fin := body, ""
		if i := indexOf(body, "finally:"); i >= 0 {
			steps, fin = body[:i], body[i:]
		}
		p := writeTest(t, dir, name, "", steps)
		if fin != "" {
			f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
			f.WriteString(fin)
			f.Close()
		}
		op := newOpener(staticScene(titleNode, goNode))
		tr := runOne(t, testOptions(op), p)
		for i := range tr.Attempts {
			tr.Attempts[i].DurationMs = 0
			tr.Attempts[i].Started = time.Time{}
			for j := range tr.Attempts[i].Steps {
				tr.Attempts[i].Steps[j].DurationMs = 0
			}
		}
		out = append(out, map[string]any{"name": name, "result": tr.Result, "exit": tr.ExitCode, "required": tr.RequiredAssertionsExecuted,
			"attempts": tr.Attempts})
	}
	b, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestNoBlockResultsMatchGolden(t *testing.T) {
	got := goldenSteps(t)
	path := filepath.Join("testdata", "noblocks_t307.golden.json")
	if os.Getenv("FAHIS_UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Fatalf("step results changed:\n%s\nwant:\n%s", got, want)
	}
}
