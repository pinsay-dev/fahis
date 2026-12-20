package runner

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Follow-up I of ASR-02: the absence paths outside assert/wait (a when: or repeat while condition, skipIfAbsent)
// still judged another app's screen as "the element is absent": the flow ran, the loop went on, the step was skipped,
// and the test passed on the launcher. Fix 2's rule applies to them too: an absence is only judged on the app's screen.

const nothingAbsent = "{kind: absent, selector: {accessibilityId: nothing}}"

func whenAbsentFlow() string {
	return "  - id: f\n    run_flow:\n      when: {absent: {accessibilityId: nothing}}\n      steps:\n" +
		"        - id: x\n          assert:\n            predicate: {kind: exists, selector: {accessibilityId: title}}\n"
}

func repeatWhile(pred string) string {
	return "  - id: loop\n    repeat:\n      times: 2\n      while: " + pred + "\n      steps:\n" +
		"        - id: x\n          assert:\n            predicate: {kind: exists, selector: {accessibilityId: title}}\n"
}

const skipTap = "  - id: maybe\n    tap:\n      target: {selector: {accessibilityId: nothing}}\n    skipIfAbsent: true\n    absentTimeoutMs: 200\n"

const skipWait = "  - id: maybe\n    wait:\n      predicate: {kind: exists, selector: {accessibilityId: nothing}}\n      timeoutMs: 200\n    skipIfAbsent: true\n"

const skipCopy = "  - id: maybe\n    copy_text:\n      target: {selector: {accessibilityId: nothing}}\n      into: v\n      from: text\n    skipIfAbsent: true\n    absentTimeoutMs: 200\n"

func wantNotInFront(t *testing.T, tr *TestResult, id string) {
	t.Helper()
	s := stepByID(lastAttempt(tr), id)
	if tr.Result != Failed || s == nil || s.Status != StepFailed || s.ErrorCode != string(errcode.PreconditionFailed) ||
		!strings.Contains(s.Message, "not in front") || !strings.Contains(s.Message, launcher) {
		t.Fatalf("result=%s step=%+v", tr.Result, s)
	}
}

func TestAbsencePathsFailOnForeignApp(t *testing.T) {
	cases := map[string]struct{ body, id string }{
		"when absent":         {whenAbsentFlow(), "f"},
		"repeat while absent": {repeatWhile(nothingAbsent), "loop"},
		"repeat while count0": {repeatWhile("{kind: count, expected: 0, selector: {accessibilityId: nothing}}"), "loop"},
		"skipIfAbsent tap":    {skipTap, "maybe"},
		"skipIfAbsent copy":   {skipCopy, "maybe"},
		"skipIfAbsent wait":   {skipWait, "maybe"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				// The guard's grace (3 s) is longer than the 200 ms skip window: the old rule skipped before it tripped.
				tr := guardRun(t, guardOptions(appSwitch(0, launcher)), "3000", c.body+assertTitle, "captures: [v]\n")
				wantNotInFront(t, tr, c.id)
			})
		})
	}
}

// Controls: the app in front, an allowed app and the guard off keep today's results (the flow runs, the loop stops
// at times, the step is skipped).
func TestAbsencePathsControls(t *testing.T) {
	type want struct {
		id, status, reason string
	}
	bodies := map[string]struct {
		body string
		want want
	}{
		"when absent":         {whenAbsentFlow(), want{"f", StepPassed, ""}},
		"repeat while absent": {repeatWhile(nothingAbsent), want{"loop", StepPassed, ""}},
		"skipIfAbsent tap":    {skipTap, want{"maybe", StepSkipped, reasonAbsent}},
		"skipIfAbsent copy":   {skipCopy, want{"maybe", StepSkipped, reasonAbsent}},
		"skipIfAbsent wait":   {skipWait, want{"maybe", StepSkipped, reasonAbsent}},
	}
	allowed := guardOptions(appSwitch(0, launcher))
	allowed.Config.AllowedApps = append(allowed.Config.AllowedApps, launcher)
	setups := map[string]struct {
		o       Options
		guardMs string
	}{
		"app in front": {guardOptions(appSwitch(0, testApp)), "3000"},
		"guard off":    {guardOptions(appSwitch(0, launcher)), "0"},
		"allowed app":  {allowed, "3000"},
		"empty app id": {guardOptions(appSwitch(0, "")), "3000"},
	}
	for sn, su := range setups {
		for bn, b := range bodies {
			t.Run(sn+"/"+bn, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					tr := guardRun(t, su.o, su.guardMs, b.body+assertTitle, "captures: [v]\n")
					s := stepByID(lastAttempt(tr), b.want.id)
					if tr.Result != Passed || s == nil || s.Status != b.want.status || s.Reason != b.want.reason {
						t.Fatalf("result=%s step=%+v", tr.Result, s)
					}
				})
			})
		}
	}
}

// A presence condition keeps today's rule on another app's screen: when: visible that does not match skips the
// flow, and a skipIfAbsent step whose target is on that screen runs.
func TestPresenceConditionOnForeignAppUnchanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		body := "  - id: f\n    run_flow:\n      when: {visible: {accessibilityId: nothing}}\n      steps:\n" +
			"        - id: x\n          assert:\n            predicate: {kind: exists, selector: {accessibilityId: title}}\n"
		tr := guardRun(t, guardOptions(appSwitch(0, launcher)), "3000", body+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "f"); tr.Result != Passed || s.Status != StepSkipped || s.Reason != reasonWhenFalse {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
		wait := "  - id: maybe\n    wait:\n      predicate: {kind: exists, selector: {accessibilityId: title}}\n      timeoutMs: 200\n    skipIfAbsent: true\n"
		tr = guardRun(t, guardOptions(appSwitch(0, launcher)), "3000", wait+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "maybe"); tr.Result != Passed || s.Status != StepPassed {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}

// The app comes back within the skip window: the absence is judged on its screen and the step is skipped.
func TestSkipIfAbsentAppComesBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		back := func(int) *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), appAt: func(n int) string {
				if n <= 1 {
					return launcher
				}
				return testApp
			}}
		}
		body := "  - id: maybe\n    tap:\n      target: {selector: {accessibilityId: nothing}}\n    skipIfAbsent: true\n    absentTimeoutMs: 1000\n"
		tr := guardRun(t, guardOptions(back), "3000", body+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "maybe"); tr.Result != Passed || s.Status != StepSkipped {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}

// Review 1: a skipIfAbsent wait whose target is on another app's screen but times out for another reason (a text
// mismatch) was never going to be skipped: it keeps its WAIT_TIMEOUT and its check.
func TestSkipIfAbsentWaitMismatchOnForeignAppKeepsTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		body := "  - id: maybe\n    wait:\n      predicate: {kind: text, selector: {accessibilityId: title}, expected: Nope, match: exact}\n      timeoutMs: 200\n    skipIfAbsent: true\n"
		tr := guardRun(t, guardOptions(appSwitch(0, launcher)), "3000", body+assertTitle, "")
		s := stepByID(lastAttempt(tr), "maybe")
		if tr.Result != Failed || s.ErrorCode != string(errcode.WaitTimeout) || s.Check == nil || s.Check.Reason != "mismatch" {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}

// Review 5: a skipIfAbsent wait whose app comes back within the window is skipped on the app's screen.
func TestSkipIfAbsentWaitAppComesBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		back := func(int) *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), appAt: func(n int) string {
				if n <= 1 {
					return launcher
				}
				return testApp
			}}
		}
		body := "  - id: maybe\n    wait:\n      predicate: {kind: exists, selector: {accessibilityId: nothing}}\n      timeoutMs: 1000\n    skipIfAbsent: true\n"
		tr := guardRun(t, guardOptions(back), "3000", body+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "maybe"); tr.Result != Passed || s.Status != StepSkipped || s.Reason != reasonAbsent {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}
