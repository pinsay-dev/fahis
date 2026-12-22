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

// crashDriver is the runner's fake driver, reporting a crash in every observation.
type crashDriver struct{ *fakeDriver }

func (c crashDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	obs, err := c.fakeDriver.Observe(ctx, o)
	obs.AppCrash = "process 1 ended"
	return obs, err
}

type crashOpener struct{}

func (crashOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	f := &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}
	return &target.Opened{
		Session:      session.New(opt.SessionID, crashDriver{f}, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: f.caps, Platform: driver.Android, AppID: testApp,
	}, nil
}

func crashOptions() Options {
	o := testOptions(crashOpener{})
	o.RunsDir = ""
	return o
}

func TestCrashEndsStepAtOnce(t *testing.T) {
	steps := map[string]string{
		"wait":       waitStep(30000, "exists", "title"),
		"actionable": "  - id: w\n    tap:\n      target: {selector: {accessibilityId: go}}\n",
		"evaluate":   "  - id: w\n    run_flow:\n      when: {visible: {accessibilityId: title}}\n      steps:\n        - id: x\n          tap:\n            target: {selector: {accessibilityId: go}}\n",
		"absent":     "  - id: w\n    tap:\n      target: {selector: {accessibilityId: nothing}}\n    skipIfAbsent: true\n    absentTimeoutMs: 30000\n",
	}
	for name, body := range steps {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			tr := guardRun(t, crashOptions(), "1000", body+assertTitle, "")
			s := stepByID(lastAttempt(tr), "w")
			if d := time.Since(start); d > 1500*time.Millisecond || tr.Result != Failed ||
				s.ErrorCode != string(errcode.PreconditionFailed) || !strings.Contains(s.Message, "crashed") {
				t.Fatalf("took %v, result=%s step=%+v", d, tr.Result, s)
			}
		})
	}
}

func TestCrashGuardOffWaitPasses(t *testing.T) {
	tr := guardRun(t, crashOptions(), "0", waitStep(3000, "exists", "title")+assertTitle, "")
	if s := stepByID(lastAttempt(tr), "w"); s.Status != StepPassed {
		t.Fatalf("step = %+v", s)
	}
}

func TestCrashOneShotAssert(t *testing.T) {
	body := "  - id: w\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: title}}\n"
	tr := guardRun(t, crashOptions(), "1000", body, "")
	if s := stepByID(lastAttempt(tr), "w"); tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) ||
		!strings.Contains(s.Message, "crashed") {
		t.Fatalf("result=%s step=%+v", tr.Result, s)
	}
	tr = guardRun(t, crashOptions(), "0", body, "")
	if s := stepByID(lastAttempt(tr), "w"); s.Status != StepPassed {
		t.Fatalf("guard off: step = %+v", s)
	}
}

// crashAfterSwipeDriver reports a crash in the first observation after a swipe (the post-action capture); every
// later read after a swipe is slower than the swipe-until settle budget.
type crashAfterSwipeDriver struct {
	*scrollDriver
	mu    sync.Mutex
	after int
}

func (c *crashAfterSwipeDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	obs, err := c.scrollDriver.Observe(ctx, o)
	if c.executeCount() == 0 {
		return obs, err
	}
	c.mu.Lock()
	c.after++
	n := c.after
	c.mu.Unlock()
	if n == 1 {
		obs.AppCrash = "process 1 ended"
		return obs, err
	}
	select {
	case <-time.After(1700 * time.Millisecond):
	case <-ctx.Done():
		return obs, ctx.Err()
	}
	return obs, err
}

type crashAfterSwipeOpener struct{ drv *crashAfterSwipeDriver }

func (o crashAfterSwipeOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	return &target.Opened{
		Session:      session.New(opt.SessionID, o.drv, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: o.drv.caps, Platform: driver.Android, AppID: testApp,
	}, nil
}

// TestCrashSwipeUntilSettle: the post-swipe capture carries the crash, the recovered screen matches the
// until-selector and the next settle read hits the settle deadline: the step fails "crashed", never "visible".
func TestCrashSwipeUntilSettle(t *testing.T) {
	sd := newScrollOpener(movingFeed(9, 1)).drv
	op := crashAfterSwipeOpener{drv: &crashAfterSwipeDriver{scrollDriver: sd}}
	steps := swipeStep("{selector: {resourceId: goal}}", "") +
		"  - id: done\n    assert:\n      predicate: {kind: exists, selector: {resourceId: row}}\n"
	tr := guardRun(t, testOptions(op), "1000", steps, "")
	s := stepByID(lastAttempt(tr), "scroll")
	if tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) || !strings.Contains(s.Message, "crashed") ||
		strings.Contains(s.Message, "visible after") {
		t.Fatalf("result=%s step=%+v", tr.Result, s)
	}
}

// changedDriver reports a process change with no crash in the crash log (an app that restarted itself).
type changedDriver struct{ *fakeDriver }

func (c changedDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	obs, err := c.fakeDriver.Observe(ctx, o)
	obs.AppCrash = "process 1 ended; Android restarted the app as process 2; no crash in the device's crash log"
	obs.AppProcessChanged = true
	return obs, err
}

type changedOpener struct{}

func (changedOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	f := &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}
	return &target.Opened{
		Session:      session.New(opt.SessionID, changedDriver{f}, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: f.caps, Platform: driver.Android, AppID: testApp,
	}, nil
}

// B4: a process change with no crash logged still ends the step at once, worded as a process change, never "crashed".
func TestProcessChangedEndsStepNotCrashed(t *testing.T) {
	o := testOptions(changedOpener{})
	o.RunsDir = ""
	tr := guardRun(t, o, "1000", waitStep(30000, "exists", "title")+assertTitle, "")
	s := stepByID(lastAttempt(tr), "w")
	want := "the app under test's process changed (process 1 ended; Android restarted the app as process 2; no crash in the device's crash log)"
	if tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) || !strings.Contains(s.Message, want) ||
		strings.Contains(s.Message, "crashed") {
		t.Fatalf("result=%s step=%+v", tr.Result, s)
	}
}
