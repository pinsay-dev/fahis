package parity

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/runner"
)

// errorScreen is a login screen that shows an Arabic error message (with tashkeel and hamza forms).
func errorScreen() func(state) []el {
	return screen(
		el{id: "user", editable: true, bounds: [4]int{40, 200, 1040, 320}},
		row(2, "login", "دخول"),
		row(3, "login-error", "اسمُ المستخدمِ مطلوبٌ لإكمال الدخول"),
	)
}

const tapLogin = "  - id: tap-login\n    tap: {target: {selector: {resourceId: login}}}\n"

// errorShown asserts the error text (expected value and extra predicate lines).
func errorShown(id, expected, extra string) string {
	s := "  - id: " + id + "\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: login-error}\n        expected: \"" + expected + "\"\n"
	if extra != "" {
		s += "        " + extra + "\n"
	}
	return s
}

// expectation reads TestResult.expectation (T312) through JSON.
func expectation(t *testing.T, tr *runner.TestResult) map[string]any {
	t.Helper()
	var m map[string]any
	if err := jsonRoundTrip(tr, &m); err != nil {
		t.Fatal(err)
	}
	x, _ := m["expectation"].(map[string]any)
	return x
}

// TestQAParityNegative — REQUEST item 5: a way to write a negative test (`expect`, PLAN § F.1, T312), error
// message checks (exact and Arabic-normalized), failure evidence (§ F.2, T313), keep going after failures and
// hangs, and the foreground guard (§ F.3).
func TestQAParityNegative(t *testing.T) {
	t.Run("parity item5 — expect: a seeded break fails where declared, so the test passes", func(t *testing.T) {
		tr := runSteps(t, options(t, newOpener(errorScreen())),
			"expect:\n  result: failed\n  step: wrong-error\n  errorCode: ASSERTION_FAILED\n  messageContains: \"اسم المستخدم مطلوب\"\n",
			tapLogin+errorShown("wrong-error", "كلمة المرور مطلوبة", "match: exact"))
		if tr.Result != runner.Passed || tr.ExitCode != 0 {
			t.Fatalf("expected failure was not a pass: %s exit %d\n%s", tr.Result, tr.ExitCode, dump(tr))
		}
		x := expectation(t, tr)
		if x["matched"] != true || x["actualStep"] != "wrong-error" || x["actualCode"] != "ASSERTION_FAILED" {
			t.Errorf("expectation = %v", x)
		}
	})

	t.Run("parity item5 — expect: messageContains compares ar-normalized", func(t *testing.T) {
		// the failed step's message carries the observed text "اسمُ المستخدمِ مطلوبٌ…"; the expectation has no tashkeel
		// and a different alef form.
		tr := runSteps(t, options(t, newOpener(errorScreen())),
			"expect:\n  result: failed\n  step: wrong-error\n  messageContains: \"لاكمال الدخول\"\n",
			tapLogin+errorShown("wrong-error", "خطأ آخر", "match: exact"))
		if tr.Result != runner.Passed {
			t.Errorf("ar-normalized messageContains did not match:\n%s", dump(tr))
		}
	})

	t.Run("parity item5 — expect: false-pass guard when every step passes", func(t *testing.T) {
		tr := runSteps(t, options(t, newOpener(errorScreen())),
			"expect:\n  result: failed\n  step: right-error\n",
			tapLogin+errorShown("right-error", "اسم المستخدم مطلوب لاكمال الدخول", ""))
		sr := mustFailAt(t, tr, "expect", string(errcode.AssertionFailed))
		if !strings.Contains(sr.Message, "false-pass guard") || !strings.Contains(sr.Message, "right-error") {
			t.Errorf("message %q", sr.Message)
		}
		if tr.ExitCode == 0 {
			t.Errorf("exit 0 for a false pass")
		}
	})

	t.Run("parity item5 — expect: failing elsewhere or with another code is not the expected failure", func(t *testing.T) {
		tr := runSteps(t, options(t, newOpener(errorScreen())),
			"expect:\n  result: failed\n  step: wrong-error\n",
			"  - id: tap-missing\n    tap: {target: {selector: {resourceId: nope}}}\n"+errorShown("wrong-error", "x", ""))
		sr := mustFailAt(t, tr, "expect", string(errcode.AssertionFailed))
		for _, want := range []string{"wrong-error", "tap-missing", "ELEMENT_NOT_FOUND"} {
			if !strings.Contains(sr.Message, want) {
				t.Errorf("message %q lacks %q", sr.Message, want)
			}
		}
		tr = runSteps(t, options(t, newOpener(errorScreen())),
			"expect:\n  result: failed\n  step: tap-missing\n  errorCode: ASSERTION_FAILED\n",
			"  - id: tap-missing\n    tap: {target: {selector: {resourceId: nope}}}\n"+errorShown("e", "x", ""))
		if tr.Result != runner.Failed {
			t.Errorf("right step, wrong code passed:\n%s", dump(tr))
		}
		tr = runSteps(t, options(t, newOpener(errorScreen())),
			"expect:\n  result: failed\n  messageContains: \"شيء لا يظهر\"\n",
			tapLogin+errorShown("wrong-error", "x", "match: exact"))
		if tr.Result != runner.Failed {
			t.Errorf("wrong messageContains passed:\n%s", dump(tr))
		}
	})

	t.Run("parity item5 — expect is never satisfied by invalid input, policy, capability or infrastructure", func(t *testing.T) {
		// capability missing on the target
		op := &opener{newDev: func(int) *device {
			c := allCaps()
			c[driver.CapabilityName("deep_link")] = driver.Unsupported("qa")
			return &device{scene: errorScreen(), caps: c}
		}}
		tr := runSteps(t, options(t, op), "expect:\n  result: failed\n",
			"  - id: link\n    open_link: {url: \"x://y\"}\n"+errorShown("e", "x", ""))
		if tr.Result == runner.Passed {
			t.Errorf("UNSUPPORTED_CAPABILITY satisfied expect:\n%s", dump(tr))
		}
		// a capture used before it is set (INVALID_INPUT at run time)
		tr = runSteps(t, options(t, newOpener(errorScreen())), "captures: [c]\nexpect:\n  result: failed\n",
			errorShown("early", "${c}", "")+"  - id: copy\n    copy_text: {target: {selector: {resourceId: login}}, from: text, into: c}\n")
		if tr.Result == runner.Passed {
			t.Errorf("INVALID_INPUT satisfied expect:\n%s", dump(tr))
		}
		// infrastructure: the driver errors on every dispatch
		op = &opener{newDev: func(int) *device {
			return &device{scene: errorScreen(), hook: func(context.Context, int, driver.ResolvedAction) (driver.ActionResult, error) {
				return driver.ActionResult{}, errcode.New(errcode.DriverError, "qa: device went away")
			}}
		}}
		tr = runSteps(t, options(t, op), "expect:\n  result: failed\n", tapLogin+errorShown("e", "x", ""))
		if tr.Result == runner.Passed {
			t.Errorf("DRIVER_ERROR satisfied expect:\n%s", dump(tr))
		}
	})

	t.Run("parity item5 — expect runs once, never retried", func(t *testing.T) {
		op := newOpener(errorScreen())
		o := options(t, op)
		o.Retries = 2
		tr := runSteps(t, o, "expect:\n  result: failed\n  step: wrong-error\n", tapLogin+errorShown("wrong-error", "x", "match: exact"))
		if len(tr.Attempts) != 1 || len(op.devices) != 1 {
			t.Errorf("attempts = %d, opens = %d, want 1", len(tr.Attempts), len(op.devices))
		}
	})

	t.Run("parity item5 — invalid expect blocks are refused", func(t *testing.T) {
		steps := tapLogin + errorShown("e", "x", "")
		mustBeInvalid(t, "expect:\n  step: e\n", steps, "expect.result")
		mustBeInvalid(t, "expect:\n  result: passed\n", steps, "expect.result")
		mustBeInvalid(t, "expect:\n  result: failed\n  errorCode: NOT_A_CODE\n", steps, "expect.errorCode")
		mustBeInvalid(t, "expect:\n  result: failed\n  errorCode: INVALID_INPUT\n", steps, "expect.errorCode")
		mustBeInvalid(t, "expect:\n  result: failed\n  step: nope\n", steps, "expect.step")
		mustBeInvalid(t, "expect:\n  result: failed\n  messageContains: \"\"\n", steps, "expect.messageContains")
		// an unknown member inside expect is refused as exactly that (the one case where "unknown member" is right)
		if msg := refusal(t, "expect:\n  result: failed\n  colour: red\n", steps); !strings.Contains(msg, `unknown member "colour" at $.expect`) {
			t.Errorf("expect with an unknown member: refusal %q", msg)
		}
	})

	t.Run("parity item5 — an error message is shown: exact and ar-normalized", func(t *testing.T) {
		mustPass(t, runSteps(t, options(t, newOpener(errorScreen())), "", tapLogin+errorShown("e", "اسمُ المستخدمِ مطلوبٌ لإكمال الدخول", "match: exact")))
		mustPass(t, runSteps(t, options(t, newOpener(errorScreen())), "", tapLogin+errorShown("e", "اسم المستخدم مطلوب لاكمال الدخول", "")))
		mustPass(t, runSteps(t, options(t, newOpener(errorScreen())), "", tapLogin+
			"  - id: e\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: login-error}\n        contains: \"مطلوب\"\n"))
		tr := runSteps(t, options(t, newOpener(errorScreen())), "", tapLogin+errorShown("e", "اسم المستخدم مطلوب لاكمال الدخول", "match: exact"))
		mustFailAt(t, tr, "e", string(errcode.AssertionFailed))
	})

	t.Run("parity item5 — the failure report names the step, expected vs actual, and a screenshot", func(t *testing.T) {
		// masked (the default): the fake's two observations agree and nothing is sensitive, so the shot is stored as it is; fail-closed masking is unit-tested in internal/shotmask and live in TestQAParityLive
		tr := runSteps(t, options(t, newOpener(errorScreen())), "", tapLogin+errorShown("e", "x", ""))
		if failureShot(t, tr, "e") == "" {
			t.Errorf("masked failure screenshot on the fake: no artifact for step e:\n%s", dump(tr.Artifacts))
		}
		if step(tr, "failure-screenshot") != nil {
			t.Errorf("masked failure screenshot on the fake: unexpected step failure-screenshot:\n%s", dump(tr))
		}
		o := options(t, newOpener(errorScreen()))
		o.Config.Privacy.Screenshots, o.Config.Privacy.FailureScreenshots = "explicit", "explicit"
		tr = runSteps(t, o, "", tapLogin+errorShown("e", "كلمة المرور مطلوبة", ""))
		mustFailAt(t, tr, "e", string(errcode.AssertionFailed))
		m := stepJSON(t, tr, "e")
		exp, act := stepStr(m, "expected"), stepStr(m, "actual")
		if !strings.Contains(exp, "كلمة المرور مطلوبة") || !strings.Contains(exp, "ar") {
			t.Errorf("expected = %q (want the value and its profile)", exp)
		}
		if !strings.Contains(act, "اسمُ المستخدمِ مطلوبٌ") {
			t.Errorf("actual = %q (want the observed text)", act)
		}
		shot := failureShot(t, tr, "e")
		if shot == "" {
			t.Fatalf("no failure_screenshot artifact for step e:\n%s", dump(tr.Artifacts))
		}
		if !fileUnder(t, o.RunsDir, shot) {
			t.Errorf("failure screenshot %s not found under %s", shot, o.RunsDir)
		}
		// not found: actual says so
		tr = runSteps(t, options(t, newOpener(errorScreen())), "", "  - id: t\n    tap: {target: {selector: {resourceId: nope}}}\n"+errorShown("e", "x", ""))
		mustFailAt(t, tr, "t", string(errcode.ElementNotFound))
		if act := stepStr(stepJSON(t, tr, "t"), "actual"); !strings.Contains(strings.ToLower(act), "not found") && !strings.Contains(act, "matched 0 elements") {
			t.Errorf("actual for a missing element = %q", act)
		}
		// privacy.failureScreenshots off → no screenshot, same result
		o = options(t, newOpener(errorScreen()))
		o.Config = withPrivacy(t, o.Config, "failureScreenshots", "off")
		tr = runSteps(t, o, "", tapLogin+errorShown("e", "كلمة المرور مطلوبة", ""))
		mustFailAt(t, tr, "e", string(errcode.AssertionFailed))
		if failureShot(t, tr, "e") != "" {
			t.Errorf("a failure screenshot was taken with failureScreenshots off")
		}
	})

	t.Run("parity item5 — a failed or hung test never stops the run", func(t *testing.T) {
		dir := t.TempDir()
		fail := write(t, dir, "1-fail.fahis.yaml", head("")+tapLogin+errorShown("e", "خطأ", "match: exact"))
		exact := errorShown("e", "اسمُ المستخدمِ مطلوبٌ لإكمال الدخول", "match: exact")
		hang := write(t, dir, "2-hang.fahis.yaml", head("")+tapLogin+exact)
		pass := write(t, dir, "3-pass.fahis.yaml", head("")+tapLogin+exact)
		op := &opener{newDev: func(n int) *device {
			d := &device{scene: errorScreen()}
			if n == 2 { // the second test's tap never returns until its context ends
				d.hook = func(ctx context.Context, _ int, _ driver.ResolvedAction) (driver.ActionResult, error) {
					<-ctx.Done()
					return driver.ActionResult{}, ctx.Err()
				}
			}
			return d
		}}
		o := options(t, op)
		o.Workers = "1"
		// A driver call that never returns is bounded by the attempt deadline (Options.Timeout, `--timeout`), not by
		// actionTimeoutMs (seen 2026-12-04 on main 9931f8d: the hung tap took the whole 30 s attempt; reported to the lead).
		o.Timeout = 5 * time.Second
		start := time.Now()
		res := runFiles(t, o, fail, hang, pass)
		el := time.Since(start)
		if len(res.Tests) != 3 {
			t.Fatalf("%d results", len(res.Tests))
		}
		if res.Tests[0].Result != runner.Failed || res.Tests[1].Result == runner.Passed || res.Tests[2].Result != runner.Passed {
			t.Errorf("results %s / %s / %s, want failed / not passed / passed", res.Tests[0].Result, res.Tests[1].Result, res.Tests[2].Result)
		}
		if res.ExitCode == 0 {
			t.Errorf("run exit 0 with failures")
		}
		if code := last(&res.Tests[1]).ErrorCode; code == "" {
			t.Errorf("hung test has no error code:\n%s", dump(res.Tests[1]))
		}
		if el > o.Timeout+10*time.Second {
			t.Errorf("run took %s: the hung action outlived the %s attempt deadline", el, o.Timeout)
		}
		for i := range op.devices {
			if op.device(i).closed != 1 {
				t.Errorf("session %d closed %d times, want 1", i+1, op.device(i).closed)
			}
		}
	})

	t.Run("parity item5 — foreground guard: a crash fails fast, not at the timeout", func(t *testing.T) {
		crashed := func(st state) string {
			if st.taps("login") > 0 {
				return "com.google.android.apps.nexuslauncher"
			}
			return ""
		}
		wait := "  - id: w\n    wait:\n      timeoutMs: 20000\n      predicate:\n        kind: visible\n        selector: {resourceId: welcome}\n"
		op := &opener{newDev: func(int) *device { return &device{scene: errorScreen(), front: crashed} }}
		start := time.Now()
		tr := runSteps(t, options(t, op), "", tapLogin+wait+errorShown("e", "x", ""))
		el := time.Since(start)
		sr := mustFailAt(t, tr, "w", string(errcode.PreconditionFailed))
		for _, want := range []string{"not in front", "com.google.android.apps.nexuslauncher", "foregroundGuardMs"} {
			if !strings.Contains(sr.Message, want) {
				t.Errorf("message %q lacks %q", sr.Message, want)
			}
		}
		if el > 8*time.Second {
			t.Errorf("crash detected after %s; the guard is 3 s", el)
		}
		// guard off → the wait runs to its own (short) timeout
		p := write(t, t.TempDir(), "qa.fahis.yaml", strings.Replace(head(""), "  pollMs: 50\n", "  pollMs: 50\n  foregroundGuardMs: 0\n", 1)+tapLogin+strings.Replace(wait, "20000", "1500", 1)+errorShown("e", "x", ""))
		res := runFiles(t, options(t, &opener{newDev: func(int) *device { return &device{scene: errorScreen(), front: crashed} }}), p)
		if code := last(&res.Tests[0]).ErrorCode; code != string(errcode.WaitTimeout) {
			t.Errorf("guard off: code %q, want WAIT_TIMEOUT", code)
		}
		// an allowed app in front (e.g. a system picker the test expects) is never guarded
		o := options(t, &opener{newDev: func(int) *device { return &device{scene: errorScreen(), front: crashed} }})
		o.Config.AllowedApps = append(o.Config.AllowedApps, "com.google.android.apps.nexuslauncher")
		tr = runSteps(t, o, "", tapLogin+strings.Replace(wait, "20000", "1500", 1)+errorShown("e", "x", ""))
		if code := last(tr).ErrorCode; code != string(errcode.WaitTimeout) {
			t.Errorf("allowed app in front: code %q, want WAIT_TIMEOUT", code)
		}
		for _, v := range []string{"500", "60001", "-1"} {
			body := strings.Replace(head(""), "  pollMs: 50\n", "  pollMs: 50\n  foregroundGuardMs: "+v+"\n", 1) + errorShown("e", "x", "")
			if msg := refusalOf(t, body); !strings.Contains(msg, "foregroundGuardMs") {
				t.Errorf("foregroundGuardMs %s: refusal %q", v, msg)
			}
		}
	})
}

// failureShot returns the path of the failure_screenshot artifact of step id, or "".
func failureShot(t *testing.T, tr *runner.TestResult, id string) string {
	t.Helper()
	for _, a := range tr.Artifacts {
		if a.Kind == "failure_screenshot" && a.StepID == id {
			return a.Path
		}
	}
	return ""
}

// fileUnder reports whether slash path rel exists in some run directory under runsDir.
func fileUnder(t *testing.T, runsDir, rel string) bool {
	t.Helper()
	runs, _ := os.ReadDir(runsDir)
	for _, r := range runs {
		if st, err := os.Stat(filepath.Join(runsDir, r.Name(), filepath.FromSlash(rel))); err == nil && st.Size() > 0 {
			return true
		}
	}
	return false
}
