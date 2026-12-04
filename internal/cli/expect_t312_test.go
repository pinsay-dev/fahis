package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func TestPrintRunMatchedExpectation(t *testing.T) {
	res := &runner.RunResult{RunID: "run_x", Tests: []runner.TestResult{{
		Path: "neg.fahis.yaml", Name: "neg", Result: runner.Passed,
		Expectation: &runner.Expectation{Result: "failed", Matched: true, ActualStep: "login-error", ActualCode: "ASSERTION_FAILED"},
	}}}
	var out bytes.Buffer
	(&app{stdout: &out}).printRun(reporter.BuildRecord(res), "run.json")
	if !strings.Contains(out.String(), "passed (expected failure at login-error: ASSERTION_FAILED)") {
		t.Fatalf("output:\n%s", out.String())
	}
}
