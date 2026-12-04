package runner

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// T327 N1: a captured text that makes a capture-bearing regex invalid fails the step INVALID_INPUT at dispatch.
func TestCapturedTextMakingRegexInvalidFailsStep(t *testing.T) {
	bad := node{id: "title", text: "[${x}", bounds: driver.Bounds{80, 200, 1000, 300}}
	steps := "  - id: remember\n    copy_text: {target: {selector: {accessibilityId: title}}, from: text, into: c}\n" +
		"  - id: use\n    tap: {target: {selector: {text: {regex: \"${c}\"}}}}\n" + assertExists("check", "title")
	tr := expectRun(t, testOptions(newOpener(staticScene(bad, goNode))), "captures: [c]\n", steps)
	s := stepByID(lastAttempt(tr), "use")
	if tr.Result != Failed || s.Status != StepFailed || s.ErrorCode != string(errcode.InvalidInput) || !strings.Contains(s.Message, "invalid regex") {
		t.Fatalf("result=%s step=%+v", tr.Result, s)
	}
}

// T327 N2: a repeat condition without captures is evaluated as written, with literal ${...} text kept literal.
func TestRepeatWhileWithoutCapturesKeepsLiteral(t *testing.T) {
	steps := "  - id: loop\n    repeat:\n      times: 2\n      while: {kind: text, selector: {accessibilityId: title}, expected: \"$${literal}\", match: exact}\n      steps:\n" +
		"        - id: again\n          tap: {target: {selector: {accessibilityId: go}}}\n" + assertExists("check", "title")
	tr := expectRun(t, testOptions(newOpener(staticScene(titleNode, goNode))), "", steps)
	a := lastAttempt(tr)
	if b := stepByID(a, "loop"); tr.Result != Passed || b.Iterations != 0 || b.StopReason != stopWhileFalse {
		t.Fatalf("%s block=%+v steps %v", tr.Result, b, stepIDs(a))
	}
}
