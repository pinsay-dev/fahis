package ecr

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func lines(outcome string, r ReplayResult, bugs []string) (stdout, stderr string) {
	var o, e bytes.Buffer
	WriteLines(&o, &e, "tiny-todo-one-tasks", outcome, r, bugs)
	return o.String(), e.String()
}

var oracleDivergence = Divergence{Type: "oracle_failed", StepID: "search", OracleID: "counter-singular", Message: "ASSERTION_FAILED (fahis step s11-c2)"}

func TestWriteLinesPass(t *testing.T) {
	o, e := lines(OutcomePass, ReplayResult{Verdict: "pass", DurationMs: 4210}, nil)
	if o != "pass  tiny-todo-one-tasks (fahis, 4210 ms)\n" || e != "" {
		t.Fatalf("stdout %q stderr %q", o, e)
	}
}

func TestWriteLinesKnownBug(t *testing.T) {
	o, e := lines(OutcomeKnownBug, ReplayResult{Verdict: "fail", DurationMs: 9, Divergences: []Divergence{oracleDivergence}}, []string{"counter-singular"})
	want := "bug   tiny-todo-one-tasks (fahis, 9 ms)\n" +
		"      oracle_failed  step search  oracle counter-singular: ASSERTION_FAILED (fahis step s11-c2)\n" +
		"      This oracle was recorded as a bug, and the bug is still there. The steps after it did not run.\n"
	if o != want || e != "" {
		t.Fatalf("stdout %q stderr %q", o, e)
	}
}

func TestWriteLinesFixed(t *testing.T) {
	o, e := lines(OutcomeFixed, ReplayResult{Verdict: "pass", DurationMs: 15}, []string{"a", "b"})
	want := "fixed tiny-todo-one-tasks (fahis, 15 ms)\n" +
		"      Recorded as a bug, and it holds now: a, b. Remove \"observed\": \"failed\" from the trace to keep it as a guard.\n"
	if o != want || e != "" {
		t.Fatalf("stdout %q stderr %q", o, e)
	}
}

func TestWriteLinesPrintsWarnings(t *testing.T) {
	// `pass` and `fixed` print their usual first line, then each warning as a `warning:` line on stdout.
	o, e := lines(OutcomePass, ReplayResult{Verdict: "pass", DurationMs: 4210, Warnings: []string{"w"}}, nil)
	if o != "pass  tiny-todo-one-tasks (fahis, 4210 ms)\n      warning: w\n" || e != "" {
		t.Fatalf("pass with a warning: stdout %q stderr %q", o, e)
	}
	o, e = lines(OutcomeFixed, ReplayResult{Verdict: "pass", DurationMs: 15, Warnings: []string{"w"}}, []string{"a"})
	if o != "fixed tiny-todo-one-tasks (fahis, 15 ms)\n      Recorded as a bug, and it holds now: a. Remove \"observed\": \"failed\" from the trace to keep it as a guard.\n      warning: w\n" || e != "" {
		t.Fatalf("fixed with a warning: stdout %q stderr %q", o, e)
	}
	// Without warnings the output is as before.
	o, e = lines(OutcomePass, ReplayResult{Verdict: "pass", DurationMs: 4210}, nil)
	if o != "pass  tiny-todo-one-tasks (fahis, 4210 ms)\n" || e != "" {
		t.Fatalf("pass without a warning: stdout %q stderr %q", o, e)
	}
}

func TestWriteLinesFail(t *testing.T) {
	o, e := lines(OutcomeFail, ReplayResult{Verdict: "fail", DurationMs: 3, Divergences: []Divergence{{Type: "target_not_found", StepID: "name-field", Message: "ELEMENT_NOT_FOUND (fahis step s02)"}}}, nil)
	want := "FAIL  tiny-todo-one-tasks (fahis, 3 ms)\n      target_not_found  step name-field: ELEMENT_NOT_FOUND (fahis step s02)\n"
	if o != "" || e != want {
		t.Fatalf("stdout %q stderr %q", o, e)
	}
	_, e = lines(OutcomeFail, ReplayResult{Verdict: "fail", DurationMs: 3, Divergences: []Divergence{oracleDivergence}}, nil)
	if !strings.HasSuffix(e, "      A failed oracle is never repaired: it is a regression or an intended change, and a person decides.\n") {
		t.Fatalf("stderr %q", e)
	}
}

// The two regular expressions of mobile-agent-testers' read_result, from scripts/ecr_replay.py @ 9c921cb
// (HEAD and DIVERGENCE), translated to Go regexp: the lines above must give back status, ms, reason, step and oracle.
var (
	matHead       = regexp.MustCompile(`^(pass|bug|fixed|FAIL)\s+\S+ \(\S+, (\d+) ms\)`)
	matDivergence = regexp.MustCompile(`^\s{6}([a-z_]+)(?:  step ([^\s:]+))?(?:  oracle ([^\s:]+))?(?::|$)`)
)

func TestLinesAreReadBackByMobileAgentTesters(t *testing.T) {
	cases := []struct {
		outcome, label, step, oracle, reason string
		r                                    ReplayResult
	}{
		{OutcomeKnownBug, "bug", "search", "counter-singular", "oracle_failed", ReplayResult{DurationMs: 812, Divergences: []Divergence{oracleDivergence}}},
		{OutcomeFail, "FAIL", "name-field", "", "target_not_found", ReplayResult{DurationMs: 55, Divergences: []Divergence{{Type: "target_not_found", StepID: "name-field", Message: "ELEMENT_NOT_FOUND (fahis step s02)"}}}},
		{OutcomeFail, "FAIL", "", "", "action_failed", ReplayResult{DurationMs: 0, Divergences: []Divergence{{Type: "action_failed"}}}},
	}
	for _, tc := range cases {
		o, e := lines(tc.outcome, tc.r, nil)
		all := strings.Split(strings.TrimRight(o+e, "\n"), "\n")
		head := matHead.FindStringSubmatch(all[0])
		if head == nil || head[1] != tc.label || head[2] != strconv.FormatInt(tc.r.DurationMs, 10) {
			t.Fatalf("head %q -> %v", all[0], head)
		}
		div := matDivergence.FindStringSubmatch(all[1])
		if div == nil || div[1] != tc.reason || div[2] != tc.step || div[3] != tc.oracle {
			t.Fatalf("divergence %q -> %q", all[1], div)
		}
	}
	for _, outcome := range []string{OutcomePass, OutcomeFixed} {
		o, _ := lines(outcome, ReplayResult{DurationMs: 8}, []string{"x"})
		head := matHead.FindStringSubmatch(strings.Split(o, "\n")[0])
		if head == nil || head[2] != "8" {
			t.Fatalf("%s head -> %v", outcome, head)
		}
	}
}
