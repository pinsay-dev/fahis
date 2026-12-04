package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func TestPrintRunShowsEvidence(t *testing.T) {
	res := &runner.RunResult{RunID: "run_x", Tests: []runner.TestResult{{
		Path: "a.fahis.yaml", Name: "a", Result: runner.Failed,
		Attempts: []runner.Attempt{{Number: 1, Result: runner.Failed, Steps: []runner.StepResult{{
			ID: "login-error", Op: "assert", Status: runner.StepFailed, ErrorCode: "ASSERTION_FAILED", Message: "assertion not satisfied",
			Expected: `text resourceId="err" expected "x" (match ar)`, Actual: "y", Detail: "nearest: a\nnearest: b",
		}}}},
		Artifacts: []runner.Artifact{{Kind: "failure_screenshot", StepID: "login-error", Path: "failures/art_1.png"}},
	}}}
	var out bytes.Buffer
	(&app{stdout: &out}).printRun(reporter.BuildRecord(res), filepath.Join("runs", "run_x", "run.json"))
	want := filepath.Join("runs", "run_x", "failures", "art_1.png")
	for _, w := range []string{
		"    expected: text resourceId=\"err\" expected \"x\" (match ar)\n", "    actual: y\n", "    nearest: a\n", "    nearest: b\n",
		"    screenshot: " + want + "\n",
	} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("missing %q in:\n%s", w, out.String())
		}
	}
}
