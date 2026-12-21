package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// On an iPhone behind an Appium hub no screen can be read after a crash: Observe returns driver.ErrAppCrashed. The
// step that hit the crash was dispatched and its outcome is known, so the test fails on the crash (exit 1), never as an
// infrastructure error; no absence passes for want of a screen; and terminate or launch still works.

// noScreenDriver's app crashes on every tap, and at start while crashStarts > 0; terminate and launch end the crash.
type noScreenDriver struct {
	*fakeDriver
	crashed     bool
	crashStarts int
}

func (d *noScreenDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	if d.crashed {
		return driver.RawObservation{}, errcode.Wrap(errcode.PreconditionFailed,
			"the app under test crashed (process 1 ended); its screen cannot be read", driver.ErrAppCrashed)
	}
	return d.fakeDriver.Observe(ctx, o)
}

func (d *noScreenDriver) Execute(ctx context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
	d.crashed = ra.Kind == driver.KindTap
	if ra.Kind == driver.KindLaunch && d.crashStarts > 0 {
		d.crashStarts--
		d.crashed = true
	}
	return d.fakeDriver.Execute(ctx, ra)
}

type noScreenOpener struct{ crashStarts int }

func (o noScreenOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	f := &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps(), platform: driver.IOS}
	return &target.Opened{
		Session:      session.New(opt.SessionID, &noScreenDriver{fakeDriver: f, crashStarts: o.crashStarts}, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: f.caps, Platform: driver.IOS, AppID: testApp,
	}, nil
}

func noScreenRun(t *testing.T, crashStarts int, guardMs, steps string) *TestResult {
	t.Helper()
	fakeTapWait(t, func(context.Context, time.Duration) bool { return true })
	o := testOptions(noScreenOpener{crashStarts})
	o.RunsDir = ""
	return guardRun(t, o, guardMs, steps, "")
}

const (
	crashTap    = "  - id: crash\n    tap:\n      target: {selector: {accessibilityId: go}}\n"
	launchApp   = "  - id: open\n    launch: {appId: \"$app\"}\n"
	terminateIt = "  - id: kill\n    terminate: {appId: \"$app\"}\n"
)

func wantCrashFailure(t *testing.T, tr *TestResult, id string) {
	t.Helper()
	s := stepByID(lastAttempt(tr), id)
	if tr.Result != Failed || tr.ExitCode != errcode.ExitTestFailure || s.Status != StepFailed ||
		s.ErrorCode != string(errcode.PreconditionFailed) || !strings.Contains(s.Message, "the app under test crashed") {
		t.Fatalf("result=%s exit=%d step=%+v", tr.Result, tr.ExitCode, s)
	}
}

func TestCrashWithoutScreenAfterTap(t *testing.T) {
	checks := map[string]string{
		"assert absent":  absentAssert("absent"),
		"wait absent":    waitStep(3000, "absent", "nothing"),
		"wait exists":    waitStep(3000, "exists", "title"),
		"skipIfAbsent":   "  - id: w\n    tap:\n      target: {selector: {accessibilityId: nothing}}\n    skipIfAbsent: true\n    absentTimeoutMs: 500\n",
		"when absent":    "  - id: w\n    run_flow:\n      when: {absent: {accessibilityId: nothing}}\n      steps:\n        - id: x\n          tap:\n            target: {selector: {accessibilityId: go}}\n",
		"tap an element": "  - id: w\n    tap:\n      target: {selector: {accessibilityId: go}}\n",
	}
	for name, check := range checks {
		for _, guardMs := range []string{"1000", "0"} {
			t.Run(name+" guard "+guardMs, func(t *testing.T) {
				tr := noScreenRun(t, 0, guardMs, crashTap+check+assertTitle)
				if s := stepByID(lastAttempt(tr), "crash"); s.Status != StepPassed || len(s.Warnings) != 0 {
					t.Fatalf("the tap was dispatched and confirmed: %+v", s)
				}
				wantCrashFailure(t, tr, "w")
			})
		}
	}
}

func TestCrashWithoutScreenAtLaunch(t *testing.T) {
	wantCrashFailure(t, noScreenRun(t, 1, "1000", launchApp+assertTitle), "open")
	// The guard off: launch is not confirmed (as on any device), and the first step that reads the screen fails.
	wantCrashFailure(t, noScreenRun(t, 1, "0", launchApp+absentAssert("absent")), "w")
}

func TestCrashWithoutScreenThenRestart(t *testing.T) {
	for name, steps := range map[string]string{"terminate, launch": terminateIt + launchApp, "launch": launchApp} {
		t.Run(name, func(t *testing.T) {
			if tr := noScreenRun(t, 0, "1000", crashTap+steps+assertTitle); tr.Result != Passed {
				t.Fatalf("result=%s steps=%+v", tr.Result, lastAttempt(tr).Steps)
			}
		})
	}
}
