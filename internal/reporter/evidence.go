package reporter

import (
	"strings"

	"github.com/pinsay-dev/fahis/internal/runner"
)

// EvidenceLines are the failure-evidence lines of a step: "expected: …", "actual: …" and the detail lines (only
// the non-empty ones), without indentation.
func EvidenceLines(s Step) []string {
	var out []string
	if s.Expected != "" {
		out = append(out, "expected: "+s.Expected)
	}
	if s.Actual != "" {
		out = append(out, "actual: "+s.Actual)
	}
	if s.Detail != "" {
		out = append(out, strings.Split(s.Detail, "\n")...)
	}
	return out
}

// FailureShot returns the failure screenshot artifact of a step of t, if one was stored.
func FailureShot(t Test, stepID string) (runner.Artifact, bool) {
	for _, a := range t.Artifacts {
		if a.Kind == "failure_screenshot" && a.StepID == stepID {
			return a, true
		}
	}
	return runner.Artifact{}, false
}
