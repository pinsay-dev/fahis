package ecr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/runner"
)

func oneTasksMap(t *testing.T) *Map {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "golden", "mat-tiny-todo-one-tasks.fahis.map.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m Map
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

func attempt(result runner.Result, code string, steps ...runner.StepResult) *runner.TestResult {
	return &runner.TestResult{Result: result, Attempts: []runner.Attempt{{Number: 1, Result: result, ErrorCode: code, DurationMs: 1234, Steps: steps}}}
}

func failed(id, code string) runner.StepResult {
	return runner.StepResult{ID: id, Status: runner.StepFailed, ErrorCode: code, Message: "app text that must not be echoed"}
}

func TestOutcome(t *testing.T) {
	m := oneTasksMap(t)
	passedStep := runner.StepResult{ID: "s01", Status: runner.StepPassed}
	tests := []struct {
		name    string
		test    *runner.TestResult
		outcome string
		verdict string
		want    []Divergence
	}{
		{"passed with a recorded bug is fixed", attempt(runner.Passed, "", passedStep), OutcomeFixed, "pass", nil},
		{"failed at the bug's wait", attempt(runner.Failed, "", failed("s11-c2-wait", "WAIT_TIMEOUT")), OutcomeKnownBug, "fail",
			[]Divergence{{Type: "oracle_failed", StepID: "search", OracleID: "counter-singular", Message: "WAIT_TIMEOUT (fahis step s11-c2-wait)"}}},
		{"failed at the bug's assert", attempt(runner.Failed, "", failed("s11-c2", "ASSERTION_FAILED")), OutcomeKnownBug, "fail",
			[]Divergence{{Type: "oracle_failed", StepID: "search", OracleID: "counter-singular", Message: "ASSERTION_FAILED (fahis step s11-c2)"}}},
		{"failed at another oracle", attempt(runner.Failed, "", failed("s09-c1", "ASSERTION_FAILED")), OutcomeFail, "fail",
			[]Divergence{{Type: "oracle_failed", StepID: "continue", OracleID: "four-tasks", Message: "ASSERTION_FAILED (fahis step s09-c1)"}}},
		{"element not found", attempt(runner.Failed, "", failed("s02", "ELEMENT_NOT_FOUND")), OutcomeFail, "fail",
			[]Divergence{{Type: "target_not_found", StepID: "name-field", Message: "ELEMENT_NOT_FOUND (fahis step s02)"}}},
		{"ambiguous selector", attempt(runner.Failed, "", failed("s02", "AMBIGUOUS_SELECTOR")), OutcomeFail, "fail",
			[]Divergence{{Type: "target_not_found", StepID: "name-field", Message: "AMBIGUOUS_SELECTOR (fahis step s02)"}}},
		{"wait timeout on an action", attempt(runner.Failed, "", failed("s02", "WAIT_TIMEOUT")), OutcomeFail, "fail",
			[]Divergence{{Type: "timeout", StepID: "name-field", Message: "WAIT_TIMEOUT (fahis step s02)"}}},
		{"action timeout", attempt(runner.Failed, "", failed("s02", "ACTION_TIMEOUT")), OutcomeFail, "fail",
			[]Divergence{{Type: "timeout", StepID: "name-field", Message: "ACTION_TIMEOUT (fahis step s02)"}}},
		{"precondition failed", attempt(runner.Failed, "", failed("s02", "PRECONDITION_FAILED")), OutcomeFail, "fail",
			[]Divergence{{Type: "unexpected_state", StepID: "name-field", Message: "PRECONDITION_FAILED (fahis step s02)"}}},
		{"driver error", attempt(runner.Failed, "", failed("s02", "DRIVER_ERROR")), OutcomeFail, "fail",
			[]Divergence{{Type: "action_failed", StepID: "name-field", Message: "DRIVER_ERROR (fahis step s02)"}}},
		{"infrastructure", attempt(runner.InfrastructureError, "DRIVER_ERROR"), OutcomeFail, "fail",
			[]Divergence{{Type: "action_failed", StepID: "open", Message: "DRIVER_ERROR"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			outcome, r := Outcome(m, tc.test)
			if outcome != tc.outcome || r.Verdict != tc.verdict {
				t.Fatalf("outcome %s verdict %s, want %s %s", outcome, r.Verdict, tc.outcome, tc.verdict)
			}
			if tc.want == nil {
				tc.want = []Divergence{}
			}
			if !reflect.DeepEqual(r.Divergences, tc.want) {
				t.Fatalf("divergences = %+v, want %+v", r.Divergences, tc.want)
			}
			if tc.name != "infrastructure" && r.DurationMs != 1234 {
				t.Fatalf("durationMs = %d", r.DurationMs)
			}
		})
	}
}

func TestOutcomeKnownBugNeedsAnEvaluatedOracle(t *testing.T) {
	m := oneTasksMap(t)
	outcome, r := Outcome(m, attempt(runner.Failed, "", failed("s11-c2-wait", "DRIVER_ERROR")))
	want := []Divergence{{Type: "action_failed", StepID: "search", OracleID: "counter-singular", Message: "DRIVER_ERROR (fahis step s11-c2-wait)"}}
	if outcome != OutcomeFail || !reflect.DeepEqual(r.Divergences, want) {
		t.Fatalf("outcome %s, divergences %+v", outcome, r.Divergences)
	}
	for _, code := range []string{"ASSERTION_FAILED", "WAIT_TIMEOUT"} {
		if outcome, _ := Outcome(m, attempt(runner.Failed, "", failed("s11-c2-wait", code))); outcome != OutcomeKnownBug {
			t.Fatalf("%s: outcome %s", code, outcome)
		}
	}
}

func TestOutcomeKnownBugNeedsACleanTeardown(t *testing.T) {
	m := oneTasksMap(t)
	tr := attempt(runner.Failed, "", failed("s11-c2-wait", "WAIT_TIMEOUT"))
	tr.CleanupError = "close session: x"
	outcome, r := Outcome(m, tr)
	if outcome != OutcomeFail || len(r.Divergences) != 2 {
		t.Fatalf("outcome %s, divergences %+v", outcome, r.Divergences)
	}
	if got := r.Divergences[1].Message; got != "DRIVER_ERROR (cleanup failed)" {
		t.Fatalf("message %q", got)
	}
	for _, d := range r.Divergences {
		if strings.Contains(d.Message, "x") {
			t.Fatalf("cleanup text leaked: %+v", d)
		}
	}
}

func TestOutcomePassWithoutBug(t *testing.T) {
	m := oneTasksMap(t)
	for i := range m.Steps {
		m.Steps[i].Observed = ""
	}
	if outcome, r := Outcome(m, attempt(runner.Passed, "")); outcome != OutcomePass || r.Verdict != "pass" {
		t.Fatalf("outcome %s verdict %s", outcome, r.Verdict)
	}
	// A failure at the oracle that used to be the bug is a plain fail when the trace records no bug.
	if outcome, _ := Outcome(m, attempt(runner.Failed, "", failed("s11-c2", "ASSERTION_FAILED"))); outcome != OutcomeFail {
		t.Fatalf("outcome %s", outcome)
	}
}

func TestOutcomeUsesTheLastAttempt(t *testing.T) {
	m := oneTasksMap(t)
	tr := attempt(runner.Failed, "", failed("s02", "ELEMENT_NOT_FOUND"))
	tr.Attempts = append(tr.Attempts, runner.Attempt{Number: 2, Result: runner.Passed, DurationMs: 7})
	if outcome, r := Outcome(m, tr); outcome != OutcomeFixed || r.DurationMs != 7 {
		t.Fatalf("outcome %s, %d ms", outcome, r.DurationMs)
	}
}

func TestFirstBug(t *testing.T) {
	m := oneTasksMap(t)
	bug, ok := FirstBug(m)
	if !ok || bug.OracleID != "counter-singular" || bug.ECRStepID != "search" || bug.FahisStepID != "s11-c2-wait" {
		t.Fatalf("FirstBug = %+v, %v", bug, ok)
	}
	if ids := BugIDs(m); !reflect.DeepEqual(ids, []string{"counter-singular"}) {
		t.Fatalf("BugIDs = %v", ids)
	}
	if _, ok := FirstBug(&Map{}); ok {
		t.Fatal("an empty map has no bug")
	}
}

// TestOutcomeKeyboardHint: the runner's fixed keyboard hint (never app text) is carried into the divergence message
// of a target not found after a hide_keyboard that left the keyboard shown (T23).
func TestOutcomeKeyboardHint(t *testing.T) {
	m := oneTasksMap(t)
	s := failed("s02", "ELEMENT_NOT_FOUND")
	s.Message = "selector matched 0 elements; " + runner.KeyboardHint
	_, r := Outcome(m, attempt(runner.Failed, "", s))
	want := []Divergence{{Type: "target_not_found", StepID: "name-field", Message: "ELEMENT_NOT_FOUND (fahis step s02): " + runner.KeyboardHint}}
	if !reflect.DeepEqual(r.Divergences, want) {
		t.Fatalf("divergences = %+v, want %+v", r.Divergences, want)
	}
	s = failed("s02", "WAIT_TIMEOUT")
	s.Message = runner.KeyboardHint
	if _, r := Outcome(m, attempt(runner.Failed, "", s)); r.Divergences[0].Message != "WAIT_TIMEOUT (fahis step s02)" {
		t.Fatalf("hint on a non-ELEMENT_NOT_FOUND divergence: %q", r.Divergences[0].Message)
	}
}

// TestOutcomeShowsTheUncheckedEnd: a passed attempt whose end check could not be done carries a fixed warning; the
// replay shows only the warnings that name that (never an ordinary one), for both `pass` and `fixed` (T56).
func TestOutcomeShowsTheUncheckedEnd(t *testing.T) {
	passedStep := runner.StepResult{ID: "s01", Status: runner.StepPassed}
	other := "replaced the automation helper"
	unchecked := runner.EndUnchecked + " (DRIVER_ERROR): a crash after it would not be seen"

	mPass := oneTasksMap(t)
	for i := range mPass.Steps {
		mPass.Steps[i].Observed = ""
	}

	tr := attempt(runner.Passed, "", passedStep)
	tr.Attempts[0].Warnings = []string{other, unchecked}
	if outcome, r := Outcome(mPass, tr); outcome != OutcomePass || r.Verdict != "pass" || !reflect.DeepEqual(r.Warnings, []string{unchecked}) {
		t.Fatalf("pass with the unchecked end: outcome %s verdict %s warnings %+v", outcome, r.Verdict, r.Warnings)
	}
	tr = attempt(runner.Passed, "", passedStep)
	tr.Attempts[0].Warnings = []string{other}
	if outcome, r := Outcome(mPass, tr); outcome != OutcomePass || r.Verdict != "pass" || r.Warnings != nil {
		t.Fatalf("pass without the unchecked end: outcome %s verdict %s warnings %+v", outcome, r.Verdict, r.Warnings)
	}

	tr = attempt(runner.Passed, "", passedStep)
	tr.Attempts[0].Warnings = []string{other, unchecked}
	if outcome, r := Outcome(oneTasksMap(t), tr); outcome != OutcomeFixed || r.Verdict != "pass" || !reflect.DeepEqual(r.Warnings, []string{unchecked}) {
		t.Fatalf("fixed with the unchecked end: outcome %s verdict %s warnings %+v", outcome, r.Verdict, r.Warnings)
	}
	tr = attempt(runner.Passed, "", passedStep)
	tr.Attempts[0].Warnings = []string{other}
	if outcome, r := Outcome(oneTasksMap(t), tr); outcome != OutcomeFixed || r.Verdict != "pass" || r.Warnings != nil {
		t.Fatalf("fixed without the unchecked end: outcome %s verdict %s warnings %+v", outcome, r.Verdict, r.Warnings)
	}
}

// A crash after the last step fails the synthetic end-check step, which no compiled step has: the divergence is the
// last ECR step's.
func TestOutcomeEndCheckIsTheLastStep(t *testing.T) {
	m := oneTasksMap(t)
	lastID := m.Steps[len(m.Steps)-1].ECRStepID
	for code, typ := range map[string]string{"PRECONDITION_FAILED": "unexpected_state", "ACTION_TIMEOUT": "timeout"} {
		t.Run(code, func(t *testing.T) {
			steps := []runner.StepResult{}
			for _, ref := range m.Steps {
				steps = append(steps, runner.StepResult{ID: ref.FahisStepID, Status: runner.StepPassed})
			}
			steps = append(steps, failed("end-check", code))
			outcome, r := Outcome(m, attempt(runner.Failed, code, steps...))
			want := []Divergence{{Type: typ, StepID: lastID, Message: code + " (after the last step)"}}
			if outcome != OutcomeFail || r.Verdict != "fail" || !reflect.DeepEqual(r.Divergences, want) {
				t.Fatalf("outcome %s verdict %s divergences %+v, want %+v", outcome, r.Verdict, r.Divergences, want)
			}
		})
	}
}
