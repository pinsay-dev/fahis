package runner

import (
	"context"
	"errors"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// endCrashWindow is how long after the last action a crash of the app under test still fails a test whose steps all
// passed (J: a last tap that crashed the app passed). Negative: the end check is off (tests).
var endCrashWindow = 2 * time.Second

// EndUnchecked starts the attempt warning that the end check could not be done (ecr replay shows it).
const EndUnchecked = "the app could not be checked after the last step"

// endReadSlack is added to actionTimeoutMs for the end check's read (a variable so a test can shorten it).
var endReadSlack = 5 * time.Second

// endCheck looks at the app once more after the last step passed. It returns the failing "end-check" step when the
// driver reports a crash of the app under test, nil otherwise; the warning says an end read that failed for another
// reason, or whose crash state the driver could not read (AppCrashUnread); the test still passes. The attempt's time
// ending during the read is the timeout step, whatever the read returned. Never a failure: another app in front (a
// test may end by leaving the app), a process that ended with no crash in a readable crash log (AppProcessChanged:
// an app that exits itself), a screen that cannot be read. It does nothing with the foreground guard off, before any
// action, or when the last action was a terminate of the app under test. Limit: a crash later than endCrashWindow.
func (e *executor) endCheck(ctx context.Context) (*StepResult, string) {
	if endCrashWindow < 0 || e.actedAt.IsZero() || e.lastTerminate {
		return nil, ""
	}
	e.guard = e.newGuard()
	if !e.guard.on() {
		return nil, ""
	}
	start := time.Now()
	at := e.actedAt.Add(endCrashWindow)
	var msg string
	if lo, ok := e.sess.(target.LatestObserver); ok {
		if snap, valid := lo.Latest(); valid && snap != nil && !snap.AppCrashUnread && !snap.CapturedAt.Before(at) {
			if snap.AppCrash != "" && !snap.AppProcessChanged {
				msg = snap.AppCrashMessage() + " after the last step. Set defaults.foregroundGuardMs: 0 if that is expected"
			}
			return endCheckStep(msg, start), ""
		}
	}
	if wait := time.Until(at); wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return endTimeoutStep(start), ""
		case <-timer.C:
		}
	}
	actionTimeout := time.Duration(e.t.Defaults.ActionTimeoutMs) * time.Millisecond
	if actionTimeout <= 0 {
		actionTimeout = time.Duration(testspec.DefaultActionTimeoutMs) * time.Millisecond
	}
	octx, cancel := context.WithTimeout(ctx, actionTimeout+endReadSlack)
	defer cancel()
	snap, err := e.sess.Observe(octx)
	var warning string
	switch {
	case errors.Is(err, driver.ErrAppCrashed):
		msg = errMsg(err) + " (seen after the last step). Set defaults.foregroundGuardMs: 0 if that is expected"
	case err == nil && snap != nil && snap.AppCrash != "" && !snap.AppProcessChanged:
		msg = snap.AppCrashMessage() + " after the last step. Set defaults.foregroundGuardMs: 0 if that is expected"
	case ctx.Err() != nil:
		// The attempt's time ended during the read (also when the read still returned a clean screen): not checked.
		return endTimeoutStep(start), ""
	case err == nil && octx.Err() != nil:
		// The read returned but its own bound ended (the test's time did not): the driver may have dropped a late
		// sub-read, so the crash state was not really checked.
		warning = EndUnchecked + " (" + string(errcode.ActionTimeout) + "): a crash after it would not be seen"
	case err == nil && snap != nil && snap.AppCrashUnread:
		warning = EndUnchecked + " (" + string(errcode.DriverError) + "): a crash after it would not be seen"
	case err != nil:
		warning = EndUnchecked + " (" + string(errcode.CodeOf(err)) + "): a crash after it would not be seen"
	}
	return endCheckStep(msg, start), warning
}

// endCheckStep is the failing end-check step for msg, nil when msg is empty.
func endCheckStep(msg string, start time.Time) *StepResult {
	if msg == "" {
		return nil
	}
	return &StepResult{ID: "end-check", Op: "end_check", Status: StepFailed,
		ErrorCode: string(errcode.PreconditionFailed), Message: msg, DurationMs: time.Since(start).Milliseconds()}
}

// endTimeoutStep is the failing end-check step when the attempt's time ended (a deadline or a cancel) before the app could
// be checked: a test that was not checked never passes.
func endTimeoutStep(start time.Time) *StepResult {
	return &StepResult{ID: "end-check", Op: "end_check", Status: StepFailed, ErrorCode: string(errcode.ActionTimeout),
		Message: "the test's time ended before the app could be checked after the last step", DurationMs: time.Since(start).Milliseconds()}
}
