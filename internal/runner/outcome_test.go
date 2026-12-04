package runner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// A dispatched tap whose error carries no code, or whose screen could not be read afterwards, has an unknown
// outcome and is never repeated, even with retries left (review B1).
func TestFailureAfterDispatchIsNeverRetried(t *testing.T) {
	drivers := map[string]func() *fakeDriver{
		"uncoded-execute-error": func() *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), executeHook: func(int, driver.ResolvedAction) (driver.ActionResult, error) {
				return driver.ActionResult{}, errors.New("connection reset by peer")
			}}
		},
		"post-execute-observe-failure": func() *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), observeErrAfter: errcode.New(errcode.DriverError, "hierarchy read failed")}
		},
		"post-execute-uncoded-observe-failure": func() *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), observeErrAfter: errors.New("EOF")}
		},
		// T101: what the Android driver gives for a fill whose read-back could not read the field after the write.
		"fill-read-back-unreadable": func() *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), executeHook: func(int, driver.ResolvedAction) (driver.ActionResult, error) {
				return driver.ActionResult{Outcome: driver.OutcomeUnknown, Verification: driver.VerificationUnavailable, InputMode: "set_text"},
					errcode.Wrap(errcode.InputVerificationUnavailable, "entered text did not match after set_text (the field could not be read back)",
						errors.New("UIA2 HTTP 500")).WithOutcome(errcode.Unknown)
			}}
		},
	}
	for name, mk := range drivers {
		t.Run(name, func(t *testing.T) {
			op := &fakeOpener{newDrv: func(int) *fakeDriver { return mk() }}
			o := testOptions(op)
			o.Retries = 2
			tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
			if tr.Result != InfrastructureError || len(tr.Attempts) != 1 {
				t.Fatalf("result=%s attempts=%d", tr.Result, len(tr.Attempts))
			}
			if n := op.driverAt(0).executeCount(); n != 1 {
				t.Fatalf("Execute count = %d, want 1 (an uncertain mutation is never repeated)", n)
			}
			if s := stepByID(lastAttempt(tr), "go"); s == nil || s.Outcome != string(errcode.Unknown) {
				t.Fatalf("step: %+v", s)
			}
		})
	}
}

// A finally step that uses up the cleanup budget leaves the session close a live context of its own (review B11).
func TestSessionCloseGetsItsOwnDeadline(t *testing.T) {
	oldCleanup := cleanupBudget
	cleanupBudget = 100 * time.Millisecond
	t.Cleanup(func() { cleanupBudget = oldCleanup })

	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		return &fakeDriver{scene: staticScene(titleNode), executeCtx: func(ctx context.Context, _ driver.ResolvedAction) (driver.ActionResult, error) {
			<-ctx.Done() // the terminate hangs until the cleanup budget ends
			return driver.ActionResult{}, ctx.Err()
		}}
	}}
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle+stopApp))
	if s := stepByID(lastAttempt(tr), "stop"); s == nil || s.Status != StepFailed {
		t.Fatalf("cleanup step: %+v", s)
	}
	d := op.driverAt(0)
	d.mu.Lock()
	closed, ctxErr := d.closed, d.closeCtxErr
	d.mu.Unlock()
	if closed != 1 || ctxErr != nil {
		t.Fatalf("Close called %d times with context error %v, want once with a live context", closed, ctxErr)
	}
}

// A dispatched action the driver reports as failed is a known failure, not an uncertain one: the step keeps outcome
// failed and the test is retried like any failure (review fix B1/B2: fill read-back mismatch, mapped UIA2 errors).
func TestKnownFailureAfterDispatchIsRetried(t *testing.T) {
	cases := map[string]struct {
		err    error
		result Result // with no retries
	}{
		"fill-read-back-mismatch": {
			err:    errcode.New(errcode.InputVerificationUnavailable, "the entered text did not verify").WithOutcome(errcode.Failed),
			result: Failed,
		},
		"mapped-driver-error": {
			err:    errcode.New(errcode.DriverError, "uia2 refused the tap"), // default outcome not_started
			result: InfrastructureError,
		},
	}
	for name, c := range cases {
		failFirst := func(attempt int) *fakeDriver {
			d := &fakeDriver{scene: staticScene(titleNode, goNode)}
			if attempt == 1 { // the first Open
				d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
					return driver.ActionResult{Outcome: driver.OutcomeFailed, Verification: driver.VerificationMismatch}, c.err
				}
			}
			return d
		}
		t.Run(name+"/no-retries", func(t *testing.T) {
			op := &fakeOpener{newDrv: failFirst}
			tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
			if tr.Result != c.result || len(tr.Attempts) != 1 {
				t.Fatalf("result=%s attempts=%d, want %s after 1", tr.Result, len(tr.Attempts), c.result)
			}
			if s := stepByID(lastAttempt(tr), "go"); s == nil || s.Outcome != string(errcode.Failed) {
				t.Fatalf("step: %+v, want outcome failed", s)
			}
		})
		t.Run(name+"/retried", func(t *testing.T) {
			op := &fakeOpener{newDrv: failFirst}
			o := testOptions(op)
			o.Retries = 1
			tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
			if tr.Result != Flaky || len(tr.Attempts) != 2 {
				t.Fatalf("result=%s attempts=%d, want flaky after 2 (a known failure is retried)", tr.Result, len(tr.Attempts))
			}
		})
	}
}
