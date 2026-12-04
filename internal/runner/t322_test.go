package runner

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// T322 #3: an expected failure plus a failed cleanup is not a pass.
func TestExpectWithCleanupFailureIsInfrastructureError(t *testing.T) {
	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		return &fakeDriver{scene: staticScene(titleNode, goNode), closeErr: errcode.New(errcode.DriverError, "synthetic teardown failure")}
	}}
	tr := expectRun(t, testOptions(op), "expect: {result: failed, step: bad, errorCode: ASSERTION_FAILED}\n", tapGo+badTitle+assertTitle)
	if tr.Result != InfrastructureError || tr.ExitCode != errcode.ExitInfrastructure || lastAttempt(tr).ErrorCode != string(errcode.DriverError) ||
		!strings.Contains(tr.CleanupError, "synthetic teardown failure") {
		t.Fatalf("result=%s exit=%d attempt=%+v cleanup=%q", tr.Result, tr.ExitCode, lastAttempt(tr), tr.CleanupError)
	}
	if tr.Expectation == nil || !tr.Expectation.Matched || tr.Expectation.ActualStep != "bad" || tr.Expectation.ActualCode != "ASSERTION_FAILED" {
		t.Fatalf("expectation = %+v", tr.Expectation)
	}
}

// T322 #9: a repeat condition sees the captures the previous pass changed.
func TestRepeatWhileSeesUpdatedCapture(t *testing.T) {
	steps := "  - id: remember\n    copy_text: {target: {selector: {accessibilityId: title}}, from: text, into: c}\n" +
		"  - id: loop\n    repeat:\n      times: 3\n      while: {kind: text, selector: {accessibilityId: title}, expected: \"${c}\", match: exact}\n      steps:\n" +
		"        - id: again\n          copy_text: {target: {selector: {accessibilityId: go}}, from: text, into: c}\n" +
		assertExists("check", "title")
	tr := expectRun(t, testOptions(newOpener(staticScene(titleNode, goNode))), "captures: [c]\n", steps)
	a := lastAttempt(tr)
	if b := stepByID(a, "loop"); tr.Result != Passed || b.Iterations != 1 || b.StopReason != stopWhileFalse {
		t.Fatalf("%s block=%+v steps %v", tr.Result, b, stepIDs(a))
	}
}

// T322 #10: skipIfAbsent does not skip while a foreign app is in front.
func TestSkipIfAbsentHonoursForegroundGuard(t *testing.T) {
	maybe := "  - id: maybe\n    tap:\n      target: {selector: {accessibilityId: missing}}\n    skipIfAbsent: true\n    absentTimeoutMs: 3400\n"
	tr := guardRun(t, guardOptions(appSwitch(1, launcher)), "", assertTitle+maybe, "")
	s := stepByID(lastAttempt(tr), "maybe")
	if tr.Result != Failed || s.Status != StepFailed || s.ErrorCode != string(errcode.PreconditionFailed) || !strings.Contains(s.Message, launcher) {
		t.Fatalf("result=%s step=%+v", tr.Result, s)
	}
	// With the app in front the step is skipped as before.
	tr = guardRun(t, guardOptions(appSwitch(1000, launcher)), "1000", assertTitle+strings.Replace(maybe, "3400", "1500", 1), "")
	if s := stepByID(lastAttempt(tr), "maybe"); tr.Result != Passed || s.Status != StepSkipped || s.Reason != reasonAbsent {
		t.Fatalf("result=%s step=%+v", tr.Result, s)
	}
}

// T322 #11: the failure screenshot belongs to the failed leaf, not to the block around it.
func TestFailureScreenshotOfLeafInBlocks(t *testing.T) {
	nested := "  - id: a\n    run_flow:\n      steps:\n        - id: b\n          run_flow:\n            steps:\n" +
		"              - id: c\n                assert:\n                  predicate: {kind: text, selector: {accessibilityId: title}, expected: Nope, match: exact}\n" + assertTitle
	_, tr := runShot(t, shotOptions(t, "masked", shotDriver(t)), "", nested)
	shots := failureShots(tr)
	if tr.Result != Failed || len(shots) != 1 || shots[0].StepID != "a/b/c" {
		t.Fatalf("result=%s shots=%+v", tr.Result, shots)
	}
	if a := lastAttempt(tr); a.ErrorCode != string(errcode.AssertionFailed) || stepByID(a, "a").Status != StepFailed ||
		!strings.HasPrefix(stepByID(a, "a").Message, "a/b: ") {
		t.Fatalf("attempt = %+v", a)
	}

	// A repeat whose second pass fails: the first pass taps, the second asserts a missing element.
	body := "  - id: loop\n    repeat:\n      times: 2\n      steps:\n        - id: x\n          assert:\n            predicate: {kind: exists, selector: {accessibilityId: gone}}\n" + assertTitle
	_, tr = runShot(t, shotOptions(t, "masked", shotDriver(t)), "", body)
	if shots = failureShots(tr); len(shots) != 1 || shots[0].StepID != "loop[1]/x" {
		t.Fatalf("repeat shots = %+v", shots)
	}
	for _, st := range lastAttempt(tr).Steps {
		if st.ID == "failure-screenshot" {
			t.Fatalf("unexpected skipped step: %+v", st)
		}
	}
}

// T322 #11: without a screenshot capability the skipped step sits right after the leaf.
func TestSkippedFailureScreenshotAfterLeaf(t *testing.T) {
	nested := "  - id: a\n    run_flow:\n      steps:\n        - id: b\n          assert:\n            predicate: {kind: text, selector: {accessibilityId: title}, expected: Nope, match: exact}\n" + assertTitle
	o := shotOptions(t, "masked", func(int) *fakeDriver { return &fakeDriver{scene: staticScene(titleNode, goNode)} })
	_, tr := runShot(t, o, "", nested)
	got := strings.Join(stepIDs(lastAttempt(tr)), ",")
	if want := "a:failed,a/b:failed,failure-screenshot:skipped,check:not_run"; got != want {
		t.Fatalf("%s, want %s", got, want)
	}
}
