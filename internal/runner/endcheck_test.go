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
//
// Which reads belong to the last step and which one is the end check is decided by counting, never by the clock: the
// reads after the first action are numbered, and once stepReads (what the same test reads with the end check off,
// learned by learnStepReads) is known, read number stepReads+1 is the end check's. stepReads 0 means "not learned".
type endDriver struct {
	*fakeDriver
	obs func(o *driver.RawObservation) error
	// hang makes the end check's read block until its context ends.
	hang bool
	// lateClean makes a hanging read return a clean snapshot and no error once its context ended.
	lateClean bool
	stepReads int

	mu         sync.Mutex
	observes   int
	afterExec  int // reads started after the first action
	endReading bool
}

// endRead reports whether the read in progress is the end check's.
func (d *endDriver) endRead() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.endReading
}

func (d *endDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	acted := d.executeCount() >= 1
	end := false
	if acted {
		time.Sleep(3 * time.Millisecond) // a read after an action is stamped later than the action's end, even with a 1 ms window
		d.mu.Lock()
		d.afterExec++
		end = d.stepReads > 0 && d.afterExec > d.stepReads
		d.endReading = end
		d.mu.Unlock()
	}
	if d.hang && end {
		<-ctx.Done()
		if d.lateClean {
			return d.fakeDriver.Observe(context.Background(), o)
		}
		return driver.RawObservation{}, ctx.Err()
	}
	raw, err := d.fakeDriver.Observe(ctx, o)
	d.mu.Lock()
	d.observes++
	d.mu.Unlock()
	if err != nil || d.obs == nil || !acted {
		return raw, err
	}
	if oerr := d.obs(&raw); oerr != nil {
		return driver.RawObservation{}, oerr
	}
	return raw, nil
}

func (d *endDriver) observeCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.observes
}

func (d *endDriver) readsAfterExec() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.afterExec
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

// learnStepReads is (with no expect and no obs) how many reads after the first action the steps make with the end check off: every later read is
// the end check's.
func learnStepReads(t *testing.T, guardMs, steps string) int {
	t.Helper()
	withEndCheck(t, -1)
	d := &endDriver{fakeDriver: &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}}
	o := testOptions(endOpener{d})
	o.RunsDir = ""
	if tr := guardRun(t, o, guardMs, steps, ""); tr.Result != Passed {
		t.Fatalf("the learning run did not pass: %s", tr.Result)
	}
	return d.readsAfterExec()
}

// endRun runs steps with the end check window and returns the result and the driver's observation count.
func endRun(t *testing.T, window time.Duration, guardMs, extraTop, steps string, obs func(*endDriver) func(*driver.RawObservation) error) (*TestResult, int) {
	t.Helper()
	var stepReads int
	if window >= 0 {
		stepReads = learnStepReads(t, guardMs, steps)
	}
	withEndCheck(t, window)
	d := &endDriver{fakeDriver: &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}, stepReads: stepReads}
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
			if !d.endRead() {
				return nil
			}
			return errcode.New(errcode.DriverError, "boom")
		}
	})
	w := lastAttempt(tr).Warnings
	if tr.Result != Passed || endStepOf(t, tr) != nil || len(w) != 1 ||
		w[0] != "the app could not be checked after the last step (DRIVER_ERROR): a crash after it would not be seen" {
		t.Fatalf("result=%s end-check=%+v warnings=%q", tr.Result, endStepOf(t, tr), w)
	}
}

const endUnreadWarning = "the app could not be checked after the last step (DRIVER_ERROR): a crash after it would not be seen"

func unreadObs(*endDriver) func(*driver.RawObservation) error {
	return func(o *driver.RawObservation) error {
		o.AppCrashUnread = true
		return nil
	}
}

// A driver that had to ask whether the app runs and got no answer: an empty AppCrash says nothing. The test passes
// with a warning.
func TestEndCheck_UnreadCrashStateWarns(t *testing.T) {
	tr, _ := endRun(t, 50*time.Millisecond, "1000", "", assertThenTap, unreadObs)
	w := lastAttempt(tr).Warnings
	if tr.Result != Passed || endStepOf(t, tr) != nil || len(w) != 1 || w[0] != endUnreadWarning {
		t.Fatalf("result=%s end-check=%+v warnings=%q", tr.Result, endStepOf(t, tr), w)
	}
}

// A fresh latest screen whose crash state was not read is no answer: the end check reads again.
func TestEndCheck_FreshScreenWithUnreadStateIsReadAgain(t *testing.T) {
	steps := tapGo + assertTitle
	_, offReads := endRun(t, -1, "1000", "", steps, unreadObs)
	on, onReads := endRun(t, time.Millisecond, "1000", "", steps, unreadObs)
	w := lastAttempt(on).Warnings
	if on.Result != Passed || endStepOf(t, on) != nil || onReads != offReads+1 || len(w) != 1 || w[0] != endUnreadWarning {
		t.Fatalf("on=%s reads %d (off %d) warnings=%q", on.Result, onReads, offReads, w)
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
	if w := lastAttempt(on).Warnings; len(w) != 0 {
		t.Fatalf("warnings = %q, want none", w)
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
			if d.endRead() {
				o.AppCrash = "process 1 ended"
			}
			return nil
		}
	})
	// The crash shows on the end check's own read (counted, not timed); that the read waited for the window is its duration.
	if s := endStepOf(t, tr); tr.Result != Failed || s == nil || s.DurationMs < 100 {
		t.Fatalf("result=%s end-check=%+v", tr.Result, s)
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
	if w := lastAttempt(on).Warnings; len(w) != 0 {
		t.Fatalf("warnings = %q, want none", w)
	}
}

const endTimeoutMsg = "the test's time ended before the app could be checked after the last step"

func endTimeoutRun(t *testing.T, window, timeout time.Duration, hang bool) *TestResult {
	t.Helper()
	return endTimeoutRunWith(t, window, timeout, hang, false, "")
}

func endTimeoutRunWith(t *testing.T, window, timeout time.Duration, hang, lateClean bool, extraTop string) *TestResult {
	t.Helper()
	stepReads := learnStepReads(t, "1000", assertThenTap)
	withEndCheck(t, window)
	d := &endDriver{fakeDriver: &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}, hang: hang, lateClean: lateClean, stepReads: stepReads}
	o := testOptions(endOpener{d})
	o.RunsDir = ""
	o.Timeout = timeout
	return guardRun(t, o, "1000", assertThenTap, extraTop)
}

func wantEndTimeout(t *testing.T, tr *TestResult) {
	t.Helper()
	s := endStepOf(t, tr)
	if tr.Result != InfrastructureError || tr.ExitCode != errcode.ExitInfrastructure || s == nil ||
		s.ErrorCode != string(errcode.ActionTimeout) || s.Outcome != string(errcode.Unknown) || s.Message != endTimeoutMsg {
		t.Fatalf("result=%s exit=%d end-check=%+v", tr.Result, tr.ExitCode, s)
	}
}

func TestEndCheck_CleanReadAfterTheDeadline(t *testing.T) {
	wantEndTimeout(t, endTimeoutRunWith(t, 50*time.Millisecond, 400*time.Millisecond, true, true, ""))
}

func TestEndCheck_DeadlineIsNotMatchedByExpect(t *testing.T) {
	tr := endTimeoutRunWith(t, 2*time.Second, 300*time.Millisecond, false, false, "expect: {result: failed}\n")
	wantEndTimeout(t, tr)
	if tr.Expectation != nil && tr.Expectation.Matched {
		t.Fatalf("expectation = %+v", tr.Expectation)
	}
}

func TestEndCheck_ExpectStepNeverMatchesTheEndCheck(t *testing.T) {
	steps := assertTitle + strings.Replace(tapGo, "id: go", "id: end-check", 1)
	tr, _ := endRun(t, 50*time.Millisecond, "1000", "expect: {result: failed, step: end-check, errorCode: PRECONDITION_FAILED}\n", steps, crashObs)
	if tr.Result != Failed || tr.Expectation == nil || tr.Expectation.Matched || stepByID(lastAttempt(tr), "expect") == nil {
		t.Fatalf("result=%s expectation=%+v", tr.Result, tr.Expectation)
	}
}

func TestEndCheck_ExpectWithoutStepMatchesACrash(t *testing.T) {
	tr, _ := endRun(t, 50*time.Millisecond, "1000", "expect: {result: failed, errorCode: PRECONDITION_FAILED}\n", assertThenTap, crashObs)
	if tr.Result != Passed || tr.Expectation == nil || !tr.Expectation.Matched {
		t.Fatalf("result=%s expectation=%+v", tr.Result, tr.Expectation)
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

// The read returned a clean screen but its own bound ended while the test's time did not: the driver may have dropped a
// late sub-read, so the crash state was not checked. The test passes with a warning.
func TestEndCheck_CleanReadAfterItsOwnBound(t *testing.T) {
	old := endReadSlack
	endReadSlack = 0 // the read's bound is actionTimeoutMs (300 ms) alone
	t.Cleanup(func() { endReadSlack = old })
	tr := endTimeoutRunWith(t, 50*time.Millisecond, 10*time.Second, true, true, "")
	w := lastAttempt(tr).Warnings
	if tr.Result != Passed || endStepOf(t, tr) != nil || len(w) != 1 ||
		w[0] != "the app could not be checked after the last step (ACTION_TIMEOUT): a crash after it would not be seen" {
		t.Fatalf("result=%s end-check=%+v warnings=%q", tr.Result, endStepOf(t, tr), w)
	}
}
