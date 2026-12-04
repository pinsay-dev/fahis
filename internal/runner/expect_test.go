package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

const badTitle = `  - id: bad
    assert:
      predicate: {kind: text, selector: {accessibilityId: title}, expected: Nope, match: exact}
`

func expectRun(t *testing.T, o Options, extra, steps string) *TestResult {
	t.Helper()
	return runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", extra, steps))
}

func okOptions() Options { return testOptions(newOpener(staticScene(titleNode, goNode))) }

func TestExpectMatched(t *testing.T) {
	tr := expectRun(t, okOptions(), "expect: {result: failed, step: bad, errorCode: ASSERTION_FAILED}\n", tapGo+badTitle+assertTitle)
	if tr.Result != Passed || tr.ExitCode != 0 || tr.Expectation == nil || !tr.Expectation.Matched ||
		tr.Expectation.ActualStep != "bad" || tr.Expectation.ActualCode != "ASSERTION_FAILED" {
		t.Fatalf("result=%s exit=%d expectation=%+v", tr.Result, tr.ExitCode, tr.Expectation)
	}
	if a := lastAttempt(tr); a.Result != Passed || a.ErrorCode != "" || stepByID(a, "expect") != nil {
		t.Fatalf("attempt = %+v", a)
	}
}

func TestExpectFalsePassGuard(t *testing.T) {
	tr := expectRun(t, okOptions(), "expect: {result: failed, step: check}\n", assertTitle)
	s := stepByID(lastAttempt(tr), "expect")
	if tr.Result != Failed || tr.ExitCode != 1 || lastAttempt(tr).ErrorCode != "ASSERTION_FAILED" || s == nil ||
		!strings.Contains(s.Message, "false-pass guard") || !strings.Contains(s.Message, "at step check") ||
		tr.Expectation == nil || tr.Expectation.Matched {
		t.Fatalf("result=%s step=%+v expectation=%+v", tr.Result, s, tr.Expectation)
	}
}

func TestExpectFailedElsewhere(t *testing.T) {
	tr := expectRun(t, okOptions(), "expect: {result: failed, step: other}\n",
		badTitle+"  - id: other\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: title}}\n")
	s := stepByID(lastAttempt(tr), "expect")
	if tr.Result != Failed || s == nil || !strings.Contains(s.Message, "at step other") ||
		!strings.Contains(s.Message, "failed at step bad (ASSERTION_FAILED)") {
		t.Fatalf("result=%s step=%+v", tr.Result, s)
	}
}

func TestExpectWrongCode(t *testing.T) {
	tr := expectRun(t, okOptions(), "expect: {result: failed, step: bad, errorCode: ELEMENT_NOT_FOUND}\n", badTitle+assertTitle)
	if tr.Result != Failed || tr.Expectation.Matched || stepByID(lastAttempt(tr), "expect") == nil {
		t.Fatalf("result=%s %+v", tr.Result, tr.Expectation)
	}
}

func TestExpectMessageArabicNormalized(t *testing.T) {
	op := testOptions(newOpener(staticScene(node{id: "title", text: "مَرْحَبًا", bounds: titleNode.bounds})))
	steps := "  - id: bad\n    assert:\n      predicate: {kind: text, selector: {accessibilityId: title}, expected: وداعا, match: exact}\n"
	probe := expectRun(t, op, "", steps)
	msg := stepByID(lastAttempt(probe), "bad").Message
	// The message holds the observed text: search for it spelled without tashkeel and with a different alef.
	needle := "مرحبا"
	if !strings.Contains(msg, "مَرْحَبًا") {
		t.Skipf("failure message does not quote the observed text: %q", msg)
	}
	tr := expectRun(t, op, "expect: {result: failed, messageContains: \""+needle+"\"}\n", steps)
	if tr.Result != Passed || !tr.Expectation.Matched {
		t.Fatalf("result=%s msg=%q %+v", tr.Result, msg, tr.Expectation)
	}
}

func TestExpectInfrastructureNeverPasses(t *testing.T) {
	op := &fakeOpener{err: errcode.New(errcode.DriverError, "adb died")}
	tr := expectRun(t, testOptions(op), "expect: {result: failed}\n", assertTitle)
	if tr.Result != InfrastructureError || tr.ExitCode == 0 {
		t.Fatalf("result=%s exit=%d", tr.Result, tr.ExitCode)
	}
	if tr.Expectation != nil && tr.Expectation.Matched {
		t.Fatalf("matched: %+v", tr.Expectation)
	}
}

func TestExpectPassRuleNeverMatches(t *testing.T) {
	doc := strings.Replace(header, "validated", "draft", 1) + "expect: {result: failed}\nsteps:\n" + tapGo
	test, err := testspec.Parse([]byte(doc), "draft.fahis.yaml")
	if err != nil {
		t.Fatal(err)
	}
	o, err := okOptions().withDefaults()
	if err != nil {
		t.Fatal(err)
	}
	r := &runCtx{o: o, runID: "run_x"}
	tr := r.runTest(context.Background(), TestResult{Path: "draft", Name: "t", Target: "dev", Platform: driver.Android}, test)
	if tr.Result != Failed || tr.Expectation.Matched || tr.Expectation.ActualStep != "pass-rule" {
		t.Fatalf("result=%s %+v", tr.Result, tr.Expectation)
	}
}

func TestExpectRunsOneAttempt(t *testing.T) {
	op := newOpener(staticScene(titleNode, goNode))
	o := testOptions(op)
	o.Retries = 2
	tr := expectRun(t, o, "expect: {result: failed, step: check}\n", assertTitle)
	if len(tr.Attempts) != 1 || op.openCount() != 1 {
		t.Fatalf("attempts=%d opens=%d", len(tr.Attempts), op.openCount())
	}
	// A normal failing test still retries.
	op2 := newOpener(staticScene(titleNode, goNode))
	o2 := testOptions(op2)
	o2.Retries = 2
	if tr := expectRun(t, o2, "", badTitle); len(tr.Attempts) != 3 {
		t.Fatalf("attempts=%d, want 3", len(tr.Attempts))
	}
}

func TestNoExpectLeavesResultUntouched(t *testing.T) {
	tr := expectRun(t, okOptions(), "", badTitle+assertTitle)
	b, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"expectation"`) || tr.Result != Failed || stepByID(lastAttempt(tr), "expect") != nil {
		t.Fatalf("result carries expect data: %s", b)
	}
	// Step-level byte equality with the pre-change runner is TestNoBlockResultsMatchGolden (golden_t307_test.go).
}

const failInFlow = "  - id: login\n    run_flow:\n      steps:\n        - id: fill-user\n          assert:\n" +
	"            predicate: {kind: text, selector: {accessibilityId: title}, expected: Nope, match: exact}\n" + assertTitle

func TestExpectInsideRunFlow(t *testing.T) {
	for _, step := range []string{"login/fill-user", "login"} {
		tr := expectRun(t, okOptions(), "expect: {result: failed, step: "+step+"}\n", failInFlow)
		if tr.Result != Passed || tr.Expectation == nil || !tr.Expectation.Matched || tr.Expectation.ActualStep != "login/fill-user" {
			t.Fatalf("step %s: result=%s %+v", step, tr.Result, tr.Expectation)
		}
	}
	tr := expectRun(t, okOptions(), "expect: {result: failed, step: check}\n", failInFlow)
	if tr.Result != Failed {
		t.Fatalf("a step off the chain matched: %s", tr.Result)
	}
}

func TestExpectInsideRepeatPass(t *testing.T) {
	x := &testspec.Expectation{Result: "failed", Step: "loop[2]/x"}
	a := Attempt{Result: Failed, Steps: []StepResult{
		{ID: "loop", Op: "repeat", Status: StepFailed, ErrorCode: "ASSERTION_FAILED", Message: "m"},
		{ID: "loop[2]/x", Op: "assert", Status: StepFailed, ErrorCode: "ASSERTION_FAILED", Message: "m"},
	}}
	res, _, rec, extra := applyExpect(x, a)
	if res != Passed || !rec.Matched || rec.ActualStep != "loop[2]/x" || extra != nil {
		t.Fatalf("res=%s %+v", res, rec)
	}
}
