package runner

import (
	"context"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// ASR-02: an absence check (absent, count 0) passed on another app's screen: the launcher after the app under
// test crashed at start, or SpringBoard after an iOS crash. The foreground guard now makes such a check fail, and a
// launch step confirms the app came to the front.

func absentAssert(kind string) string {
	if kind == "count" {
		return "  - id: w\n    assert:\n      predicate: {kind: count, expected: 0, selector: {accessibilityId: nothing}}\n"
	}
	return "  - id: w\n    assert:\n      predicate: {kind: absent, selector: {accessibilityId: nothing}}\n"
}

func TestAbsentAssertFailsOnForeignApp(t *testing.T) {
	for _, kind := range []string{"absent", "count"} {
		t.Run(kind, func(t *testing.T) {
			tr := guardRun(t, guardOptions(appSwitch(0, launcher)), "1000", absentAssert(kind), "")
			s := stepByID(lastAttempt(tr), "w")
			if tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) ||
				!strings.Contains(s.Message, "not in front") || !strings.Contains(s.Message, launcher) {
				t.Fatalf("result=%s step=%+v", tr.Result, s)
			}
		})
	}
}

// Controls: the app in front, an allowed app, an unknown app id and the guard turned off keep today's pass.
func TestAbsentAssertControls(t *testing.T) {
	cases := map[string]struct {
		o       Options
		guardMs string
	}{
		"app in front": {guardOptions(appSwitch(0, testApp)), "1000"},
		"guard off":    {guardOptions(appSwitch(0, launcher)), "0"},
		"empty app id": {guardOptions(appSwitch(0, "")), "1000"},
	}
	allowed := guardOptions(appSwitch(0, launcher))
	allowed.Config.AllowedApps = append(allowed.Config.AllowedApps, launcher)
	cases["allowed app"] = struct {
		o       Options
		guardMs string
	}{allowed, "1000"}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tr := guardRun(t, c.o, c.guardMs, absentAssert("absent"), "")
			if s := stepByID(lastAttempt(tr), "w"); tr.Result != Passed || s.Status != StepPassed {
				t.Fatalf("result=%s step=%+v", tr.Result, s)
			}
		})
	}
}

// A present element is still judged on whatever is in front (presence predicates keep today's rule).
func TestPresenceAssertOnForeignAppUnchanged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		body := "  - id: w\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: title}}\n"
		tr := guardRun(t, guardOptions(appSwitch(0, launcher)), "1000", body, "")
		if s := stepByID(lastAttempt(tr), "w"); tr.Result != Passed {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}

func TestAbsentWaitFailsOnForeignApp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// The guard's grace (1 s) ends before the wait's timeout.
		start := time.Now()
		tr := guardRun(t, guardOptions(appSwitch(0, launcher)), "1000", waitStep(30000, "absent", "nothing")+assertTitle, "")
		s := stepByID(lastAttempt(tr), "w")
		if d := time.Since(start); d > 5*time.Second || tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) ||
			!strings.Contains(s.Message, launcher) {
			t.Fatalf("took %v, result=%s step=%+v", d, tr.Result, s)
		}
		// The wait's timeout ends before the guard's grace (3 s): the step still fails, never passes.
		tr = guardRun(t, guardOptions(appSwitch(0, launcher)), "3000", waitStep(400, "absent", "nothing")+assertTitle, "")
		s = stepByID(lastAttempt(tr), "w")
		if tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) || !strings.Contains(s.Message, launcher) {
			t.Fatalf("short wait: result=%s step=%+v", tr.Result, s)
		}
	})
}

// The app comes back to the front within the wait: the absence is judged on its screen and passes.
func TestAbsentWaitAppComesBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		back := func(int) *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), appAt: func(n int) string {
				if n <= 2 {
					return launcher
				}
				return testApp
			}}
		}
		tr := guardRun(t, guardOptions(back), "1000", waitStep(3000, "absent", "nothing")+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "w"); tr.Result != Passed || s.Status != StepPassed {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
		tr = guardRun(t, guardOptions(appSwitch(0, launcher)), "0", waitStep(400, "absent", "nothing")+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "w"); s.Status != StepPassed {
			t.Fatalf("guard off: step=%+v", s)
		}
	})
}

// launchDriver serves the launcher until the first Execute (the launch: a test that starts from the home screen),
// then front(k) for the k-th observation after it.
type launchDriver struct {
	*fakeDriver
	mu     sync.Mutex
	k      int
	front  func(k int) (app, crash string)
	behind bool // AppUnderTestInFront: the app runs in front behind the observed app (an iOS system alert)
	pre    int  // reads before the launch
	// hangPre, when set, makes every read before the launch hang until its context ends.
	hangPre bool
	// failFrom, when > 0, makes the failFrom-th read after the launch and every later one fail with DRIVER_ERROR.
	failFrom int
}

func (l *launchDriver) AppUnderTestInFront(context.Context) (bool, error) { return l.behind, nil }

func (l *launchDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	obs, err := l.fakeDriver.Observe(ctx, o)
	if l.executeCount() == 0 {
		l.mu.Lock()
		l.pre++
		hang := l.hangPre
		l.mu.Unlock()
		if hang {
			<-ctx.Done()
			return driver.RawObservation{}, ctx.Err()
		}
		obs.AppID = launcher
		return obs, err
	}
	l.mu.Lock()
	l.k++
	k := l.k
	l.mu.Unlock()
	if l.failFrom > 0 && k >= l.failFrom {
		return driver.RawObservation{}, errcode.New(errcode.DriverError, "hierarchy read failed")
	}
	obs.AppID, obs.AppCrash = l.front(k)
	return obs, err
}

type launchOpener struct {
	front    func(k int) (string, string)
	behind   bool
	hangPre  bool
	failFrom int
}

func (o launchOpener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	op, err := (&fakeOpener{newDrv: func(int) *fakeDriver { return &fakeDriver{scene: staticScene(titleNode, goNode)} }}).Open(ctx, opt)
	if err != nil {
		return nil, err
	}
	f := op.Session.Driver.(*fakeDriver)
	op.Session = session.New(opt.SessionID, &launchDriver{fakeDriver: f, front: o.front, behind: o.behind, hangPre: o.hangPre, failFrom: o.failFrom}, target.RedactPolicy(opt.Config.Privacy), 0)
	return op, nil
}

const launchStep = "  - id: open\n    launch:\n      appId: \"$app\"\n"

func TestLaunchConfirmsAppInFront(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		never := func(int) (string, string) { return launcher, "" }
		start := time.Now()
		tr := guardRun(t, guardOptions(nil).withOpener(launchOpener{front: never}), "1000", launchStep+assertTitle, "")
		s := stepByID(lastAttempt(tr), "open")
		if d := time.Since(start); d > 5*time.Second || tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) ||
			!strings.Contains(s.Message, launcher) || s.Outcome != "confirmed" {
			t.Fatalf("took %v, result=%s step=%+v", d, tr.Result, s)
		}

		crash := func(int) (string, string) { return launcher, "process 7 ended" }
		tr = guardRun(t, guardOptions(nil).withOpener(launchOpener{front: crash}), "1000", launchStep+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "open"); tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) ||
			!strings.Contains(s.Message, "crashed") {
			t.Fatalf("crash: result=%s step=%+v", tr.Result, s)
		}

		// The launcher is still in front for the post-launch read, then the app: passes.
		late := func(k int) (string, string) {
			if k <= 2 {
				return launcher, ""
			}
			return testApp, ""
		}
		tr = guardRun(t, guardOptions(nil).withOpener(launchOpener{front: late}), "1000", launchStep+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "open"); tr.Result != Passed || s.Status != StepPassed {
			t.Fatalf("late: result=%s step=%+v", tr.Result, s)
		}

		// The app asks for a permission at start: the system dialog is in front, not the screen from before the launch.
		dialog := func(int) (string, string) { return "com.google.android.permissioncontroller", "" }
		tr = guardRun(t, guardOptions(nil).withOpener(launchOpener{front: dialog}), "1000", launchStep+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "open"); tr.Result != Passed || s.Status != StepPassed {
			t.Fatalf("permission dialog: result=%s step=%+v", tr.Result, s)
		}

		// The front app is never known: the launch is not refused for it.
		unknown := func(int) (string, string) { return "", "" }
		tr = guardRun(t, guardOptions(nil).withOpener(launchOpener{front: unknown}), "1000", launchStep+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "open"); s.Status != StepPassed {
			t.Fatalf("unknown front app: step=%+v", s)
		}

		// iOS: a system alert over the app is named like the home screen (SpringBoard); the driver says the app is in front.
		tr = guardRun(t, guardOptions(nil).withOpener(launchOpener{front: never, behind: true}), "1000", launchStep+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "open"); tr.Result != Passed || s.Status != StepPassed {
			t.Fatalf("alert over the app: result=%s step=%+v", tr.Result, s)
		}

		// The launcher, then an unknown front app until the grace ends: unknown, not refused.
		thenUnknown := func(k int) (string, string) {
			if k == 1 {
				return launcher, ""
			}
			return "", ""
		}
		tr = guardRun(t, guardOptions(nil).withOpener(launchOpener{front: thenUnknown}), "1000", launchStep+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "open"); s.Status != StepPassed {
			t.Fatalf("then unknown: step=%+v", s)
		}

		// The launcher after the launch, then every read fails until the grace ends: the screen could not be read at
		// the end, so the step fails with that DRIVER_ERROR, not a claim about what is in front.
		tr = guardRun(t, guardOptions(nil).withOpener(launchOpener{front: never, failFrom: 2}), "1000", launchStep+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "open"); tr.Result != InfrastructureError || s.ErrorCode != string(errcode.DriverError) {
			t.Fatalf("reads fail: result=%s step=%+v", tr.Result, s)
		}

		// Guard off: a launch is not checked (today's behaviour).
		tr = guardRun(t, guardOptions(nil).withOpener(launchOpener{front: never}), "0", launchStep+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "open"); s.Status != StepPassed {
			t.Fatalf("guard off: step=%+v", s)
		}
	})
}

func (o Options) withOpener(op target.Opener) Options { o.Opener = op; return o }

// A wait with timeoutMs 0 judges one observation: another app's screen fails it.
func TestAbsentWaitZeroTimeoutOnForeignApp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tr := guardRun(t, guardOptions(appSwitch(0, launcher)), "3000", waitStep(0, "absent", "nothing")+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "w"); tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}

// Time on another app's screen never counts toward stableForMs: the app is in front, then another app for ~1.2 s
// (under the guard's grace), then the app again; a 1 s stable window cannot be complete before the 1.5 s timeout.
func TestAbsentWaitStableWindowRestartsAfterForeignApp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var first time.Time
		away := func(int) *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), appAt: func(int) string {
				mu.Lock()
				defer mu.Unlock()
				if first.IsZero() {
					first = time.Now()
				}
				if d := time.Since(first); d >= 50*time.Millisecond && d < 1200*time.Millisecond {
					return launcher
				}
				return testApp
			}}
		}
		body := "  - id: w\n    wait:\n      timeoutMs: 1500\n      stableForMs: 1000\n      predicate: {kind: absent, selector: {accessibilityId: nothing}}\n"
		tr := guardRun(t, guardOptions(away), "3000", body+assertTitle, "")
		if s := stepByID(lastAttempt(tr), "w"); tr.Result != Failed || s.ErrorCode != string(errcode.WaitTimeout) {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}

// A wait that ends on another app's screen reports no check: the last check seen was of an earlier frame.
func TestAbsentWaitEndingOnForeignAppHasNoCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		calls := 0
		away := func(int) *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), appAt: func(int) string {
				mu.Lock()
				defer mu.Unlock()
				calls++
				if calls == 1 {
					return testApp
				}
				return launcher
			}}
		}
		body := "  - id: w\n    wait:\n      timeoutMs: 600\n      stableForMs: 400\n      predicate: {kind: absent, selector: {accessibilityId: nothing}}\n"
		tr := guardRun(t, guardOptions(away), "3000", body+assertTitle, "")
		s := stepByID(lastAttempt(tr), "w")
		if tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) || s.Check != nil {
			t.Fatalf("result=%s step=%+v check=%+v", tr.Result, s, s.Check)
		}
	})
}

// The read of the screen before a launch is bound by the action call's deadline (actionTimeoutMs + 5 s), as the
// read inside Session.Do was: a hung read ends the step there, not at the attempt's timeout.
func TestLaunchPreReadIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		app := func(int) (string, string) { return testApp, "" }
		o := guardOptions(nil).withOpener(launchOpener{front: app, hangPre: true})
		o.Timeout = 60 * time.Second
		start := time.Now()
		tr := guardRun(t, o, "1000", launchStep+assertTitle, "")
		s := stepByID(lastAttempt(tr), "open")
		if d := time.Since(start); d > 10*time.Second || s.ErrorCode != string(errcode.ActionTimeout) ||
			s.Outcome != string(errcode.NotStarted) {
			t.Fatalf("took %v, result=%s step=%+v", d, tr.Result, s)
		}
	})
}
