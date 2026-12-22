package runner

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// endDriver is the runner's fake driver, applying obs to every observation after the first action ran.
type endDriver struct {
	*fakeDriver
	obs func(o *driver.RawObservation) error
	// hang makes every read later than 40 ms after the last action block until its context ends.
	hang bool

	mu       sync.Mutex
	observes int
	execDone time.Time
}

func (d *endDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	if d.executeCount() >= 1 {
		time.Sleep(3 * time.Millisecond) // a read after an action is stamped later than the action's end, even with a 1 ms window
	}
	if d.hang && d.executeCount() >= 1 && d.sinceExec() >= 40*time.Millisecond {
		<-ctx.Done()
		return driver.RawObservation{}, ctx.Err()
	}
	raw, err := d.fakeDriver.Observe(ctx, o)
	d.mu.Lock()
	d.observes++
	d.mu.Unlock()
	if err != nil || d.obs == nil || d.executeCount() < 1 {
		return raw, err
	}
	if oerr := d.obs(&raw); oerr != nil {
		return driver.RawObservation{}, oerr
	}
	return raw, nil
}

func (d *endDriver) Execute(ctx context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
	res, err := d.fakeDriver.Execute(ctx, ra)
	d.mu.Lock()
	d.execDone = time.Now()
	d.mu.Unlock()
	return res, err
}

func (d *endDriver) sinceExec() time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	return time.Since(d.execDone)
}

func (d *endDriver) observeCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.observes
}

type endOpener struct{ drv *endDriver }

func (o endOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	return &target.Opened{
		Session:      session.New(opt.SessionID, o.drv, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: o.drv.caps, Platform: driver.Android, AppID: testApp,
	}, nil
}

// withEndCheck sets the end check's window for one test.
func withEndCheck(t *testing.T, d time.Duration) {
	t.Helper()
	old := endCrashWindow
	endCrashWindow = d
	t.Cleanup(func() { endCrashWindow = old })
}

// endRun runs steps with the end check window and returns the result and the driver's observation count.
func endRun(t *testing.T, window time.Duration, guardMs, extraTop, steps string, obs func(*endDriver) func(*driver.RawObservation) error) (*TestResult, int) {
	t.Helper()
	withEndCheck(t, window)
	d := &endDriver{fakeDriver: &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}}
	if obs != nil {
		d.obs = obs(d)
	}
	o := testOptions(endOpener{d})
	o.RunsDir = ""
	tr := guardRun(t, o, guardMs, steps, extraTop)
	return tr, d.observeCount()
}

func crashObs(*endDriver) func(*driver.RawObservation) error {
	return func(o *driver.RawObservation) error {
		o.AppCrash = "process 1 ended"
		return nil
	}
}

func endStepOf(t *testing.T, tr *TestResult) *StepResult {
	t.Helper()
	return stepByID(lastAttempt(tr), "end-check")
}

const assertThenTap = assertTitle + tapGo

func TestEndCheck_CrashAfterLastStep(t *testing.T) {
	tr, _ := endRun(t, 50*time.Millisecond, "1000", "", assertThenTap, crashObs)
	s := endStepOf(t, tr)
	if tr.Result != Failed || s == nil || s.Op != "end_check" || s.Status != StepFailed ||
		s.ErrorCode != string(errcode.PreconditionFailed) ||
		!strings.Contains(s.Message, "the app under test crashed (process 1 ended) after the last step") ||
		!strings.Contains(s.Message, "foregroundGuardMs: 0") {
		t.Fatalf("result=%s end-check=%+v", tr.Result, s)
	}
	if g := stepByID(lastAttempt(tr), "go"); g.Status != StepPassed {
		t.Fatalf("tap step = %+v", g)
	}
}

func TestEndCheck_CrashReadError(t *testing.T) {
	tr, _ := endRun(t, 50*time.Millisecond, "1000", "", assertThenTap, func(*endDriver) func(*driver.RawObservation) error {
		return func(*driver.RawObservation) error {
			return errcode.Wrap(errcode.PreconditionFailed, "the app under test crashed (process 7 ended); its screen cannot be read", driver.ErrAppCrashed)
		}
	})
	s := endStepOf(t, tr)
	if tr.Result != Failed || s == nil || s.ErrorCode != string(errcode.PreconditionFailed) ||
		!strings.Contains(s.Message, "crashed (process 7 ended)") || !strings.Contains(s.Message, "after the last step") {
		t.Fatalf("result=%s end-check=%+v", tr.Result, s)
	}
}

func TestEndCheck_ProcessChangedPasses(t *testing.T) {
	tr, _ := endRun(t, 50*time.Millisecond, "1000", "", assertThenTap, func(*endDriver) func(*driver.RawObservation) error {
		return func(o *driver.RawObservation) error {
			o.AppCrash = "process 1 ended; Android restarted the app as process 2; no crash in the device's crash log"
			o.AppProcessChanged = true
			return nil
		}
	})
	if tr.Result != Passed || endStepOf(t, tr) != nil {
		t.Fatalf("result=%s end-check=%+v", tr.Result, endStepOf(t, tr))
	}
}

func TestEndCheck_OtherAppPasses(t *testing.T) {
	tr, _ := endRun(t, 50*time.Millisecond, "1000", "", assertThenTap, func(*endDriver) func(*driver.RawObservation) error {
		return func(o *driver.RawObservation) error {
			o.AppID = "com.android.settings"
			return nil
		}
	})
	if tr.Result != Passed || endStepOf(t, tr) != nil {
		t.Fatalf("result=%s end-check=%+v", tr.Result, endStepOf(t, tr))
	}
}

func TestEndCheck_ReadErrorPasses(t *testing.T) {
	tr, _ := endRun(t, 50*time.Millisecond, "1000", "", assertThenTap, func(d *endDriver) func(*driver.RawObservation) error {
		return func(*driver.RawObservation) error {
			// Only the end check's read fails: the tap's own post-action capture must still work.
			if d.sinceExec() < 40*time.Millisecond {
				return nil
			}
			return errcode.New(errcode.DriverError, "boom")
		}
	})
	if tr.Result != Passed || endStepOf(t, tr) != nil {
		t.Fatalf("result=%s end-check=%+v", tr.Result, endStepOf(t, tr))
	}
}

// noExtraRead runs steps with the end check on and off (the crash obs set) and expects a pass with the same reads.
func noExtraRead(t *testing.T, guardMs, steps string) {
	t.Helper()
	off, offReads := endRun(t, -1, guardMs, "", steps, crashObs)
	on, onReads := endRun(t, 50*time.Millisecond, guardMs, "", steps, crashObs)
	if off.Result != Passed || on.Result != Passed || endStepOf(t, on) != nil || onReads != offReads {
		t.Fatalf("off=%s/%d on=%s/%d end-check=%+v", off.Result, offReads, on.Result, onReads, endStepOf(t, on))
	}
}

func TestEndCheck_GuardOff(t *testing.T) { noExtraRead(t, "0", assertThenTap) }

func TestEndCheck_LastStepTerminate(t *testing.T) {
	noExtraRead(t, "1000", assertTitle+"  - id: bye\n    terminate:\n      appId: \"$app\"\n")
}

func TestEndCheck_NoAction(t *testing.T) {
	const noLaunch = "setup:\n  launch: false\n"
	off, offReads := endRun(t, -1, "1000", noLaunch, assertTitle, nil)
	on, onReads := endRun(t, 50*time.Millisecond, "1000", noLaunch, assertTitle, crashObs)
	if off.Result != Passed || on.Result != Passed || onReads != offReads {
		t.Fatalf("off=%s/%d on=%s/%d", off.Result, offReads, on.Result, onReads)
	}
}

func TestEndCheck_WaitsForTheWindow(t *testing.T) {
	tr, _ := endRun(t, 300*time.Millisecond, "1000", "", assertThenTap, func(d *endDriver) func(*driver.RawObservation) error {
		return func(o *driver.RawObservation) error {
			if d.sinceExec() >= 200*time.Millisecond {
				o.AppCrash = "process 1 ended"
			}
			return nil
		}
	})
	if tr.Result != Failed || endStepOf(t, tr) == nil {
		t.Fatalf("result=%s end-check=%+v", tr.Result, endStepOf(t, tr))
	}
}

func TestEndCheck_FinallyStillRuns(t *testing.T) {
	withEndCheck(t, 50*time.Millisecond)
	d := &endDriver{fakeDriver: &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}}
	d.obs = crashObs(d)
	o := testOptions(endOpener{d})
	o.RunsDir = ""
	tr := guardRun(t, o, "1000", assertThenTap+stopApp, "")
	s := stepByID(lastAttempt(tr), "stop")
	if tr.Result != Failed || s == nil || s.Status != StepPassed || endStepOf(t, tr) == nil ||
		lastAttempt(tr).ErrorCode != string(errcode.PreconditionFailed) {
		t.Fatalf("result=%s code=%q stop=%+v", tr.Result, lastAttempt(tr).ErrorCode, s)
	}
}

func TestEndCheck_FreshScreenIsReused(t *testing.T) {
	steps := tapGo + assertTitle
	off, offReads := endRun(t, -1, "1000", "", steps, nil)
	on, onReads := endRun(t, time.Millisecond, "1000", "", steps, nil)
	if off.Result != Passed || on.Result != Passed || endStepOf(t, on) != nil || onReads != offReads {
		t.Fatalf("off=%s/%d on=%s/%d", off.Result, offReads, on.Result, onReads)
	}
}

const endTimeoutMsg = "the test's time ended before the app could be checked after the last step"

func endTimeoutRun(t *testing.T, window, timeout time.Duration, hang bool) *TestResult {
	t.Helper()
	withEndCheck(t, window)
	d := &endDriver{fakeDriver: &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}, hang: hang}
	o := testOptions(endOpener{d})
	o.RunsDir = ""
	o.Timeout = timeout
	return guardRun(t, o, "1000", assertThenTap, "")
}

func wantEndTimeout(t *testing.T, tr *TestResult) {
	t.Helper()
	s := endStepOf(t, tr)
	if tr.Result == Passed || s == nil || s.ErrorCode != string(errcode.ActionTimeout) || s.Message != endTimeoutMsg {
		t.Fatalf("result=%s end-check=%+v", tr.Result, s)
	}
}

func TestEndCheck_TimeoutInsideTheWindow(t *testing.T) {
	wantEndTimeout(t, endTimeoutRun(t, 2*time.Second, 300*time.Millisecond, false))
}

func TestEndCheck_ReadBlocksUntilTheTestTimeout(t *testing.T) {
	wantEndTimeout(t, endTimeoutRun(t, 50*time.Millisecond, 400*time.Millisecond, true))
}

func TestEndCheck_CancelDuringTheWindow(t *testing.T) {
	withEndCheck(t, 2*time.Second)
	d := &endDriver{fakeDriver: &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}}
	o := testOptions(endOpener{d})
	o.RunsDir = ""
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	defer cancel()
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertThenTap)
	res, err := Run(ctx, []string{p}, o)
	if err != nil {
		t.Fatal(err)
	}
	tr := res.Tests[0]
	if tr.Result != InfrastructureError || tr.ExitCode != errcode.ExitCancelled || endStepOf(t, &tr) == nil {
		t.Fatalf("result=%s exit=%d end-check=%+v", tr.Result, tr.ExitCode, endStepOf(t, &tr))
	}
}
