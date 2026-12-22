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

// K: an app that dies while starting made the launch (a hub iPhone), or the read after it (a simulator), hang, and
// the step ended ACTION_TIMEOUT. When the driver then says the app does not run, the step fails as a crash.

type probeAnswer struct {
	gone bool
	err  error
}

// crashLaunchDriver hangs every launch (or, with hangRead, every read after the first Execute) until its context
// ends, and answers AppUnderTestNotRunning from a script (the last answer repeats).
type crashLaunchDriver struct {
	*fakeDriver
	hangRead bool
	mu       sync.Mutex
	script   []probeAnswer
	probes   int
	// markOld models the Apple driver's launch mark: set from an earlier launch, cleared by ForgetLaunch, set again
	// when a launch reaches Execute; without it the probe answers "the launch command was not sent".
	markOld bool
	mark    bool
	// hangLaunchRead: the read before the launch fails at once the first time (the runner's own), and every later
	// one (inside Session.Do) hangs until its context ends, so the launch never reaches Execute.
	hangLaunchRead bool
	reads          int
}

func (c *crashLaunchDriver) Execute(ctx context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
	c.mu.Lock()
	c.mark = c.markOld
	c.mu.Unlock()
	if c.hangRead {
		return c.fakeDriver.Execute(ctx, ra)
	}
	<-ctx.Done()
	return driver.ActionResult{}, ctx.Err()
}

func (c *crashLaunchDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	if c.hangLaunchRead {
		c.mu.Lock()
		c.reads++
		n := c.reads
		c.mu.Unlock()
		if n == 1 {
			return driver.RawObservation{}, errcode.New(errcode.DriverError, "the read failed")
		}
		<-ctx.Done()
		return driver.RawObservation{}, ctx.Err()
	}
	if c.hangRead && c.fakeDriver.executeCount() > 0 {
		<-ctx.Done()
		return driver.RawObservation{}, ctx.Err()
	}
	return c.fakeDriver.Observe(ctx, o)
}

func (c *crashLaunchDriver) AppUnderTestNotRunning(context.Context) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.markOld && !c.mark {
		return false, errcode.New(errcode.UnsupportedCapability, "the launch command was not sent")
	}
	i := c.probes
	c.probes++
	if i >= len(c.script) {
		i = len(c.script) - 1
	}
	return c.script[i].gone, c.script[i].err
}

func (c *crashLaunchDriver) ForgetLaunch() {
	c.mu.Lock()
	c.mark = false
	c.mu.Unlock()
}

func (c *crashLaunchDriver) probeCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.probes
}

// noProbeDriver is the same hanging launch on a driver without the method.
type noProbeDriver struct{ *crashLaunchDriver }

// AppUnderTestNotRunning hides the embedded method: a different signature, so noProbeDriver is no appRunProber.
func (noProbeDriver) AppUnderTestNotRunning() {}

type crashLaunchOpener struct {
	script         []probeAnswer
	hangRead       bool
	noProbe        bool
	oldMark        bool // an earlier launch left the mark set, and the app does not run
	hangLaunchRead bool
	got            *crashLaunchDriver
}

func (o *crashLaunchOpener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	op, err := (&fakeOpener{newDrv: func(int) *fakeDriver { return &fakeDriver{scene: staticScene(titleNode, goNode)} }}).Open(ctx, opt)
	if err != nil {
		return nil, err
	}
	d := &crashLaunchDriver{fakeDriver: op.Session.Driver.(*fakeDriver), hangRead: o.hangRead, script: o.script,
		markOld: o.oldMark, mark: o.oldMark, hangLaunchRead: o.hangLaunchRead}
	o.got = d
	var drv driver.Driver = d
	if o.noProbe {
		drv = noProbeDriver{d}
	}
	op.Session = session.New(opt.SessionID, drv, target.RedactPolicy(opt.Config.Privacy), 0)
	return op, nil
}

func shortLaunchProbeWait(t *testing.T, d time.Duration) {
	t.Helper()
	old := launchProbeWait
	launchProbeWait = d
	t.Cleanup(func() { launchProbeWait = old })
}

const launchCrashMessage = "the app under test crashed (it ended while starting"

func wantStartCrash(t *testing.T, tr *TestResult) {
	t.Helper()
	s := stepByID(lastAttempt(tr), "open")
	if s.Status != StepFailed || s.ErrorCode != string(errcode.PreconditionFailed) || s.Outcome != "failed" ||
		!strings.Contains(s.Message, launchCrashMessage) || !strings.Contains(s.Message, "foregroundGuardMs: 0") {
		t.Fatalf("step = %+v", s)
	}
	if tr.Result != Failed { // Failed ends the run with exit code 1, InfrastructureError with 4
		t.Fatalf("result = %s", tr.Result)
	}
}

func wantLaunchTimeout(t *testing.T, tr *TestResult) {
	t.Helper()
	s := stepByID(lastAttempt(tr), "open")
	if s.Status != StepFailed || s.ErrorCode != string(errcode.ActionTimeout) || s.Outcome != "unknown" ||
		s.Message != "the driver did not answer within 5 s (actionTimeoutMs + 5 s); the action may or may not have happened" {
		t.Fatalf("step = %+v", s)
	}
}

func TestLaunchCrash_NotRunningIsACrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		op := &crashLaunchOpener{script: []probeAnswer{{err: errcode.New(errcode.DriverError, "hub busy")}, {err: errcode.New(errcode.DriverError, "hub busy")}, {gone: true}}}
		tr := guardRun(t, guardOptions(nil).withOpener(op), "1000", launchStep+assertTitle, "")
		wantStartCrash(t, tr)
		if n := op.got.probeCount(); n != 3 {
			t.Fatalf("probes = %d", n)
		}
	})
}

func TestLaunchCrash_RunningStaysTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		op := &crashLaunchOpener{script: []probeAnswer{{gone: false}}}
		tr := guardRun(t, guardOptions(nil).withOpener(op), "1000", launchStep+assertTitle, "")
		wantLaunchTimeout(t, tr)
		if n := op.got.probeCount(); n != 1 {
			t.Fatalf("probes = %d", n)
		}
	})
}

func TestLaunchCrash_NoAnswerStaysTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		shortLaunchProbeWait(t, 150*time.Millisecond)
		op := &crashLaunchOpener{script: []probeAnswer{{err: errcode.New(errcode.DriverError, "hub busy")}}}
		start := time.Now()
		tr := guardRun(t, guardOptions(nil).withOpener(op), "1000", launchStep+assertTitle, "")
		wantLaunchTimeout(t, tr)
		if d := time.Since(start); d > 5*time.Second+time.Second {
			t.Fatalf("took %v: more than a second beyond the bound", d)
		}
	})
}

func TestLaunchCrash_NoProber(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		op := &crashLaunchOpener{script: []probeAnswer{{gone: true}}, noProbe: true}
		tr := guardRun(t, guardOptions(nil).withOpener(op), "1000", launchStep+assertTitle, "")
		wantLaunchTimeout(t, tr)
		if n := op.got.probeCount(); n != 0 {
			t.Fatalf("probes = %d", n)
		}
	})
}

func TestLaunchCrash_GuardOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		op := &crashLaunchOpener{script: []probeAnswer{{gone: true}}}
		tr := guardRun(t, guardOptions(nil).withOpener(op), "0", launchStep+assertTitle, "")
		wantLaunchTimeout(t, tr)
		if n := op.got.probeCount(); n != 0 {
			t.Fatalf("probes = %d", n)
		}
	})
}

func TestLaunchCrash_OtherAppLaunch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		op := &crashLaunchOpener{script: []probeAnswer{{gone: true}}}
		o := guardOptions(nil).withOpener(op)
		o.Config.AllowedApps = append(o.Config.AllowedApps, launcher)
		steps := "  - id: open\n    launch:\n      appId: " + launcher + "\n" + assertTitle
		tr := guardRun(t, o, "1000", steps, "")
		wantLaunchTimeout(t, tr)
		if n := op.got.probeCount(); n != 0 {
			t.Fatalf("probes = %d", n)
		}
	})
}

func TestLaunchCrash_ReadAfterLaunchHangs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		op := &crashLaunchOpener{script: []probeAnswer{{gone: true}}, hangRead: true}
		tr := guardRun(t, guardOptions(nil).withOpener(op), "1000", launchStep+assertTitle, "")
		wantStartCrash(t, tr)
	})
}

// An error that can never turn into an answer stops the probe at once: no wait for launchProbeWait.
func TestLaunchCrash_FinalErrorStopsTheProbe(t *testing.T) {
	for _, code := range []errcode.Code{errcode.UnsupportedCapability, errcode.SessionNotFound} {
		t.Run(string(code), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				shortLaunchProbeWait(t, 2*time.Second)
				op := &crashLaunchOpener{script: []probeAnswer{{err: errcode.New(code, "no app under test")}}}
				start := time.Now()
				tr := guardRun(t, guardOptions(nil).withOpener(op), "1000", launchStep+assertTitle, "")
				wantLaunchTimeout(t, tr)
				if n := op.got.probeCount(); n != 1 {
					t.Fatalf("probes = %d, want 1", n)
				}
				if d := time.Since(start); d > 5*time.Second+500*time.Millisecond {
					t.Fatalf("took %v: the step waited for the probe", d)
				}
			})
		})
	}
}

// An earlier launch left its mark and the app does not run; this launch never reaches the driver (the read inside
// Session.Do uses up the bound). The old mark is no evidence about this step: ACTION_TIMEOUT, not a crash.
func TestLaunchCrash_OldMarkIsNoEvidence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		op := &crashLaunchOpener{script: []probeAnswer{{gone: true}}, oldMark: true, hangLaunchRead: true}
		tr := guardRun(t, guardOptions(nil).withOpener(op), "1000", launchStep+assertTitle, "")
		wantLaunchTimeout(t, tr)
	})
}
