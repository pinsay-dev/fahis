package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// absenceFront is fix 2's rule (ASR-02) for MCP: an absence predicate (absent, count 0) is satisfied by any screen
// that lacks the element, so it is only judged on the screen of the session's app or an allowed app. It returns the
// error of judging p on snap (a crash, or another app in front), or nil when p may be evaluated. A session without
// an app id, and a snapshot without one, are never judged here.
func (s *Server) absenceFront(e *entry, p assertion.Predicate, snap *snapshot.Snapshot) error {
	if e.appID == "" || snap == nil || !p.IsAbsence() {
		return nil
	}
	if snap.AppCrash != "" {
		return errcode.New(errcode.PreconditionFailed, "the app under test crashed ("+snap.AppCrash+"); an absence check is only judged on its screen")
	}
	if snap.AppID == "" || snap.AppID == e.appID || slices.Contains(s.config().AllowedApps, snap.AppID) {
		return nil
	}
	return errcode.New(errcode.PreconditionFailed, fmt.Sprintf("the app under test is not in front (in front: %s); an absence "+
		"check is only judged on its screen. It may have crashed or opened another app; add that app to allowedApps if it is expected", snap.AppID))
}

// observeFor is Observe for judging ps. On iOS, an absence among them that holds on a screen read within
// session.AppLeaveWindow of the session's last action is read again at the window's end, and that later screen is the
// one to judge: a phone still names the app in front for a moment after the action that left it. An action that ends
// meanwhile (another request on the session) opens a new window. A wait gives its clock, so the pause does not use up
// its timeout (nil: no wait).
func (s *Server) observeFor(ctx context.Context, e *entry, clock *assertion.PausableClock, ps ...assertion.Predicate) (*snapshot.Snapshot, error) {
	for {
		began := time.Now()
		snap, err := e.sess.Observe(ctx)
		end := e.sess.ActedAt().Add(session.AppLeaveWindow)
		if err != nil || e.appID == "" || snap.Platform != driver.IOS || !began.Before(end) || !s.absenceHolds(e, snap, ps) {
			return snap, err
		}
		if err := clock.Pause(ctx, end); err != nil {
			return snap, err
		}
	}
}

// absenceHolds reports whether an absence among ps is satisfied on snap, a screen it may be judged on.
func (s *Server) absenceHolds(e *entry, snap *snapshot.Snapshot, ps []assertion.Predicate) bool {
	for _, p := range ps {
		if !p.IsAbsence() || s.absenceFront(e, p, snap) != nil {
			continue
		}
		c, err := assertion.Evaluate(p, snap, assertion.Options{AllowsApp: s.actionPolicy().AllowsApp, Overflow: e.sess.OverflowFunc()})
		if err == nil && c.Satisfied {
			return true
		}
	}
	return false
}

// foreignPoll is an absence wait's observation the check cannot be judged on: a DRIVER_ERROR to assertion.Wait (one
// unsatisfied poll), and err with its snapshot when the wait ends on it.
type foreignPoll struct {
	error
	err  error
	snap *snapshot.Snapshot
}

func (f foreignPoll) Unwrap() error { return f.error }

// crashPoll is an absence wait's observation of a crash: its PRECONDITION_FAILED ends assertion.Wait at once, and the
// crash screen's snapshot goes with it.
type crashPoll struct {
	error
	snap *snapshot.Snapshot
}

func (c crashPoll) Unwrap() error { return c.error }

// absenceObserver wraps observe for a wait on p: a crash ends the wait at once; another app's screen is an
// unsatisfied poll (the app may come back), and the wait's error when it is the last one.
func (s *Server) absenceObserver(e *entry, p assertion.Predicate, observe assertion.Observer) assertion.Observer {
	return func(ctx context.Context) (*snapshot.Snapshot, error) {
		snap, err := observe(ctx)
		if err != nil {
			return snap, err
		}
		if ferr := s.absenceFront(e, p, snap); ferr != nil {
			if snap.AppCrash != "" {
				return nil, crashPoll{ferr, snap}
			}
			return nil, foreignPoll{errcode.New(errcode.DriverError, "another app is in front: "+snap.AppID), ferr, snap}
		}
		return snap, nil
	}
}

// absenceWait runs assertion.Wait with absenceObserver; a wait that ends on another app's screen or on a crash
// returns that error, no check, and that screen's snapshot. The internal DRIVER_ERROR of a foreign read never
// escapes: a context that ended right after one gives the context's error.
func (s *Server) absenceWait(ctx context.Context, e *entry, p assertion.Predicate, wo assertion.WaitOptions) (assertion.Check, *snapshot.Snapshot, error) {
	clock := &assertion.PausableClock{}
	observe := func(ctx context.Context) (*snapshot.Snapshot, error) { return s.observeFor(ctx, e, clock, p) }
	check, snap, err := assertion.Wait(ctx, s.absenceObserver(e, p, observe), p, wo, assertion.Options{AllowsApp: s.actionPolicy().AllowsApp, Overflow: e.sess.OverflowFunc()}, clock)
	var fp foreignPoll
	var cp crashPoll
	switch {
	case errors.As(err, &fp) && ctx.Err() != nil:
		return assertion.Check{}, fp.snap, ctx.Err()
	case errors.As(err, &fp):
		return assertion.Check{}, fp.snap, fp.err
	case errors.As(err, &cp):
		return assertion.Check{}, cp.snap, cp.error
	}
	return check, snap, err
}
