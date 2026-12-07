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

func TestPrintRunShowsSetupWarningsOnce(t *testing.T) {
	const note = "replaced the automation helper io.appium.uiautomator2.server 10.7.6 (versionCode 285) with the pinned v10.6.6 (the installed one was another version or signer)"
	res := &runner.RunResult{RunID: "run_x", Tests: []runner.TestResult{{
		Path: "a.fahis.yaml", Name: "a", Result: runner.Flaky,
		Attempts: []runner.Attempt{
			{Number: 1, Result: runner.Failed, Warnings: []string{note}, Steps: []runner.StepResult{{ID: "tap-1", Op: "tap", Status: runner.StepPassed}}},
			{Number: 2, Result: runner.Passed, Warnings: []string{note}, Steps: []runner.StepResult{{ID: "tap-1", Op: "tap", Status: runner.StepPassed}}},
		},
	}}}
	var out bytes.Buffer
	(&app{stdout: &out}).printRun(reporter.BuildRecord(res), "run.json")
	line := "  setup warning: " + note + "\n"
	if n := strings.Count(out.String(), line); n != 1 {
		t.Fatalf("setup warning printed %d times, want 1:\n%s", n, out.String())
	}
}
