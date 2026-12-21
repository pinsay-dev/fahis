package runner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// fgGuard ends a step early when the app under test has left the front: a crash or a jump to another app.
type fgGuard struct {
	allowed map[string]bool // attempt app id + Config.AllowedApps
	grace   time.Duration   // 0 = off
	since   time.Time       // zero while the app is in front
	other   string
	now     func() time.Time
}

// see records one observation; it returns a PRECONDITION_FAILED error once a foreign app has been in front for
// grace. A nil guard never trips.
func (g *fgGuard) see(snap *snapshot.Snapshot) error {
	if err := g.crashed(snap); err != nil {
		return err
	}
	if g == nil || g.grace <= 0 || snap == nil || snap.AppID == "" || g.allowed[snap.AppID] {
		if g != nil {
			g.since = time.Time{}
		}
		return nil
	}
	now := time.Now
	if g.now != nil {
		now = g.now
	}
	if g.since.IsZero() {
		g.since = now()
	}
	g.other = snap.AppID
	if now().Sub(g.since) >= g.grace {
		return errcode.New(errcode.PreconditionFailed, fmt.Sprintf("the app under test is not in front for %.1f s (in front: %s); "+
			"it may have crashed or opened another app. Set defaults.foregroundGuardMs: 0 if that is expected", g.grace.Seconds(), g.other))
	}
	return nil
}

// crashError is the guard's error for a crash the driver saw; it ends the step even when the selector or
// predicate matches (the screen Android brought back after a crash is not the app's answer).
type crashError struct{ error }

func (c crashError) Unwrap() error { return c.error }

func isCrash(err error) bool { var c crashError; return errors.As(err, &c) }

// crashed returns a crashError when snap carries a crash and the guard is on; nil otherwise. A nil guard never trips.
func (g *fgGuard) crashed(snap *snapshot.Snapshot) error {
	if g == nil || g.grace <= 0 || snap == nil || snap.AppCrash == "" {
		return nil
	}
	return crashError{errcode.New(errcode.PreconditionFailed, "the app under test crashed ("+snap.AppCrash+
		"). Set defaults.foregroundGuardMs: 0 if that is expected")}
}

// foreign returns the app in front when the guard is on and snap names an app that is neither the app under test
// nor allowed; "" otherwise (an unknown app id never counts).
func (g *fgGuard) foreign(snap *snapshot.Snapshot) string {
	if g == nil || g.grace <= 0 || snap == nil || snap.AppID == "" || g.allowed[snap.AppID] {
		return ""
	}
	return snap.AppID
}

// notInFront is the error of a check that cannot be judged on another app's screen (an absence check) or of a
// launch whose app did not come to the front.
func notInFront(what, other string) error {
	return errcode.New(errcode.PreconditionFailed, fmt.Sprintf("the app under test is not in front (in front: %s); %s. "+
		"It may have crashed or opened another app. Set defaults.foregroundGuardMs: 0 if that is expected", other, what))
}

// absenceWhat ends notInFront's message for an absence check.
const absenceWhat = "an absence check is only judged on its screen"

// isAbsence reports whether p is satisfied by an empty screen (assertion.Predicate.IsAbsence): the guard judges such
// a check before the predicate does.
func isAbsence(p assertion.Predicate) bool { return p.IsAbsence() }

// conditionWhat ends notInFront's message for a when: or repeat while condition, skipWhat for a skipIfAbsent step.
const (
	conditionWhat = "an absence condition is only judged on its screen"
	skipWhat      = "a skipIfAbsent step is only skipped on its screen"
)

// foreignFrame is an absence wait's observation of another app's screen: a DRIVER_ERROR to assertion.Wait (one
// unsatisfied poll), and step (notInFront) when the wait ends on it.
type foreignFrame struct {
	error
	step error
}

func (f foreignFrame) Unwrap() error { return f.error }

// leaveEnd is when the app under test can no longer be named in front although the last action left it
// (session.AppLeaveWindow; iOS only). The zero time when that does not apply or the guard is off.
func (e *executor) leaveEnd() time.Time {
	if e.platform != driver.IOS || e.actedAt.IsZero() || !e.guard.on() {
		return time.Time{}
	}
	return e.actedAt.Add(session.AppLeaveWindow)
}

// observeFor is Observe for judging p once. An absence that holds on a screen read before leaveEnd is read again at
// leaveEnd, and that later screen is the one to judge: on a real iPhone a check right after the tap that opened another
// app passed on the screen being left. A wait gives its clock, so the pause does not use up its timeout (nil: no wait).
func (e *executor) observeFor(ctx context.Context, p assertion.Predicate, clock *assertion.PausableClock) (*snapshot.Snapshot, error) {
	began := time.Now()
	snap, err := e.sess.Observe(ctx)
	end := e.leaveEnd()
	if err != nil || !began.Before(end) || !isAbsence(p) || e.guard.crashed(snap) != nil || e.guard.foreign(snap) != "" {
		return snap, err
	}
	if c, cerr := assertion.Evaluate(p, snap, assertion.Options{AllowsApp: e.policy().AllowsApp, Overflow: session.OverflowOf(e.sess)}); cerr != nil || !c.Satisfied {
		return snap, nil
	}
	if err := clock.Pause(ctx, end); err != nil {
		return nil, err
	}
	return e.sess.Observe(ctx)
}

// on reports whether the guard is on (a nil guard is off).
func (g *fgGuard) on() bool { return g != nil && g.grace > 0 }
