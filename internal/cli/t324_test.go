package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func TestPrintRunShowsStepWarnings(t *testing.T) {
	const warn = "permission CAMERA is not requested by the app; skipped"
	res := &runner.RunResult{RunID: "run_x", Tests: []runner.TestResult{{
		Path: "a.fahis.yaml", Name: "a", Result: runner.Passed,
		Attempts: []runner.Attempt{{Number: 1, Result: runner.Passed, Steps: []runner.StepResult{
			{ID: "launch", Op: "launch", Status: runner.StepPassed, Warnings: []string{warn}},
			{ID: "tap-1", Op: "tap", Status: runner.StepPassed},
		}}},
	}}}
	var out bytes.Buffer
	(&app{stdout: &out}).printRun(reporter.BuildRecord(res), "run.json")
	if want := "  step launch (launch):\n    warning: " + warn + "\n"; !strings.Contains(out.String(), want) {
		t.Fatalf("missing %q in:\n%s", want, out.String())
	}
	if strings.Contains(out.String(), "tap-1") {
		t.Fatalf("a step without warnings is listed:\n%s", out.String())
	}
}
