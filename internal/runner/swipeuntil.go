package runner

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// swipeSettleTimeout bounds how long swipeUntil waits for the screen to stop moving after one swipe.
const swipeSettleTimeout = 1500 * time.Millisecond

// swipeSettlePoll is the gap between the observations settle compares.
const swipeSettlePoll = 100 * time.Millisecond

// swipeUntil runs a swipe step that has an until: it swipes the target's scroll container (or the viewport)
// until the until-selector is visible, stopping early when a swipe moves nothing. The returned result carries
// Iterations (the swipes dispatched), Outcome and, on success, the message; the error is the failure, if any.
func (e *executor) swipeUntil(ctx context.Context, s testspec.Step) (StepResult, error) {
	a := s.Action
	until, maxSwipes := *a.Until, action.DefaultMaxSwipes
	if a.MaxSwipes != nil {
		maxSwipes = *a.MaxSwipes
	}
	fully := until.Fully == nil || *until.Fully
	sr := StepResult{Outcome: string(errcode.NotStarted)}
	summary := selectorSummary(until.Selector)

	surfaceKey := ""
	if a.Target != nil && a.Target.Selector != nil {
		if err := e.actionable(ctx, *a.Target.Selector); err != nil {
			return sr, err
		}
		snap := e.lastSnap
		idx, err := selector.Resolve(*a.Target.Selector, snap.Elements)
		if err != nil {
			return sr, err
		}
		surfaceKey = snap.Elements[scrollSurface(snap.Elements, idx)].Key
	}

	snap, err := e.observeGuarded(ctx, until.Selector)
	if err != nil {
		return sr, err
	}
	e.lastSnap = snap
	var reason string
	for n := 0; ; n++ {
		var ok bool
		if ok, reason = untilSatisfied(until.Selector, fully, snap); ok {
			sr.Iterations = n
			if n == 0 {
				sr.Outcome = ""
			}
			sr.Message = fmt.Sprintf("visible after %s", swipes(n))
			return sr, nil
		}
		if n == maxSwipes {
			return sr, notFound(fmt.Sprintf("%s not visible after %s", summary, swipes(n)), reason, until.Selector, snap)
		}
		swipe := action.Action{Op: action.OpSwipe, Direction: a.Direction, Distance: a.Distance, DurationMs: a.DurationMs}
		if surfaceKey != "" {
			i := indexByKey(snap.Elements, surfaceKey)
			if i < 0 {
				return sr, notFound(fmt.Sprintf("swipe surface left the screen after %s", swipes(n)), "", until.Selector, snap)
			}
			swipe.Target = &action.Target{Ref: snap.Elements[i].Ref}
		}
		before := digest(snap)
		var res driver.ActionResult
		var after *snapshot.Snapshot
		var err error
		if od, ok := e.sess.(target.OptionDoer); ok {
			res, after, err = od.DoWith(ctx, swipe, e.policy(), session.DoOptions{After: driver.ObserveOptions{NoIdleWait: true}})
		} else {
			res, after, err = e.sess.Do(ctx, swipe, e.policy())
		}
		e.actedAt = dispatchEnded(res)
		e.lastTerminate = false
		sr.Outcome = swipeOutcome(ctx, res, err)
		if err != nil {
			return sr, err
		}
		sr.Iterations = n + 1
		switch res.Outcome {
		case driver.OutcomeUnknown:
			sr.Outcome = string(errcode.Unknown)
			return sr, errcode.New(errcode.UncertainOutcome, "the action's outcome is unknown")
		case driver.OutcomeFailed:
			sr.Outcome = string(errcode.Failed)
			return sr, errcode.New(errcode.DriverError, "the action failed")
		}
		if snap, err = e.settle(ctx, until.Selector, after); err != nil {
			return sr, err
		}
		e.lastSnap = snap
		if digest(snap) == before {
			return sr, notFound(fmt.Sprintf("reached the end after %s; %s not found", swipes(n+1), summary), reason, until.Selector, snap)
		}
	}
}

// swipes is "3 swipes" (always plural, as the messages are specified).
func swipes(n int) string { return strconv.Itoa(n) + " swipes" }

// notFound is the ELEMENT_NOT_FOUND failure of swipeUntil: msg, the last reason the target did not count (if
// any) and the nearest elements to the until-selector's text or name.
func notFound(msg, reason string, sel selector.Selector, snap *snapshot.Snapshot) error {
	if reason != "" {
		msg += " (" + reason + ")"
	}
	for _, c := range selector.Nearest(sel, snap.Elements, 3) {
		msg += "\nnearest: " + c.Explain
	}
	return errcode.New(errcode.ElementNotFound, msg)
}

// untilSatisfied reports whether sel resolves to one visible element (fully inside the viewport when fully);
// otherwise it gives the reason, empty when nothing matched.
func untilSatisfied(sel selector.Selector, fully bool, snap *snapshot.Snapshot) (bool, string) {
	idx, err := selector.Resolve(sel, snap.Elements)
	if err != nil {
		if errcode.CodeOf(err) == errcode.AmbiguousSelector {
			return false, errMsg(err)
		}
		return false, ""
	}
	el := snap.Elements[idx]
	if !el.Visible {
		return false, "the element is not visible"
	}
	if fully {
		b, v := el.Bounds, snap.Viewport
		if b[0] < 0 || b[1] < 0 || b[2] > v.Width || b[3] > v.Height {
			return false, "the element is only partly on screen"
		}
	}
	return true, ""
}

// scrollSurface is the nearest ancestor of els[idx] with role scroll_container, else idx itself.
func scrollSurface(els []distiller.Element, idx int) int {
	p := els[idx].ParentIndex
	for steps := 0; p >= 0 && p < len(els) && steps < len(els); steps++ {
		if els[p].Role == distiller.RoleScrollContainer {
			return p
		}
		p = els[p].ParentIndex
	}
	return idx
}

func indexByKey(els []distiller.Element, key string) int {
	for i := range els {
		if els[i].Key == key {
			return i
		}
	}
	return -1
}

// digest is a hash of every element's key and bounds (system scroll indicators excepted: they change with every
// swipe), in order: equal digests mean the screen did not move.
func digest(snap *snapshot.Snapshot) [sha256.Size]byte {
	h := sha256.New()
	for _, el := range snap.Elements {
		if distiller.IsScrollIndicator(el) {
			continue
		}
		fmt.Fprintf(h, "%s|%d,%d,%d,%d\n", el.Key, el.Bounds[0], el.Bounds[1], el.Bounds[2], el.Bounds[3])
	}
	var out [sha256.Size]byte
	copy(out[:], h.Sum(nil))
	return out
}

// settle observes every swipeSettlePoll (without the platform's idle wait), starting from first (the post-swipe observation, if any), until two
// consecutive digests are equal or swipeSettleTimeout has passed, and returns the last snapshot. Every read runs
// under the settle deadline: a read it ends, or a match that finished after it, leaves settledID empty and returns
// the last successful capture without an error (parent cancellation and other errors are returned).
func (e *executor) settle(ctx context.Context, sel selector.Selector, first *snapshot.Snapshot) (*snapshot.Snapshot, error) {
	e.settledID = ""
	deadline := time.Now().Add(swipeSettleTimeout)
	rctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	// read returns done when the settle deadline ended the read (or passed before it started).
	read := func() (snap *snapshot.Snapshot, done bool, err error) {
		if !time.Now().Before(deadline) {
			return nil, true, ctx.Err()
		}
		snap, err = e.observeNoIdle(rctx, sel)
		if err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return nil, false, cerr
			}
			if rctx.Err() != nil {
				return nil, true, nil
			}
			return nil, false, err
		}
		if !time.Now().Before(deadline) {
			return snap, true, nil
		}
		return snap, false, nil
	}
	if first != nil {
		if cerr := e.guard.crashed(first); cerr != nil {
			return nil, cerr
		}
	}
	prev := first
	if prev == nil {
		snap, done, err := read()
		if err != nil {
			return nil, err
		}
		if snap == nil && done {
			return nil, context.DeadlineExceeded // no capture to return: the first read hit the settle deadline
		}
		prev = snap
	}
	for time.Now().Before(deadline) {
		select {
		case <-time.After(min(swipeSettlePoll, time.Until(deadline))):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		cur, done, err := read()
		if err != nil {
			return nil, err
		}
		if cur == nil {
			break
		}
		same := digest(cur) == digest(prev)
		prev = cur
		if done {
			break // captured too late to count as a settled proof
		}
		if same {
			e.settledID = cur.SnapshotID
			break
		}
	}
	return prev, nil
}

// observeNoIdle is observeGuarded without the platform's idle wait when the session can do that.
func (e *executor) observeNoIdle(ctx context.Context, sel selector.Selector) (*snapshot.Snapshot, error) {
	oo, ok := e.sess.(target.OptionObserver)
	if !ok {
		return e.observeGuarded(ctx, sel)
	}
	snap, err := oo.ObserveWith(ctx, driver.ObserveOptions{NoIdleWait: true})
	return e.guardCheck(sel, snap, err)
}

// swipeOutcome classifies a dispatch the way runStep does: unknown unless the error and the driver result agree
// that nothing started (not_started) or that it failed knownly (failed).
func swipeOutcome(ctx context.Context, res driver.ActionResult, err error) string {
	if err == nil {
		return res.Outcome
	}
	outcome := string(errcode.Unknown)
	if ee, ok := errcode.As(err); ok {
		switch {
		case ee.Code == errcode.UncertainOutcome || ee.Code == errcode.ActionTimeout:
		case ee.Outcome == errcode.NotStarted && (res.Outcome == "" || res.Outcome == string(errcode.NotStarted)):
			outcome = string(errcode.NotStarted)
		case ee.Outcome == errcode.Failed && (res.Outcome == "" || res.Outcome == driver.OutcomeFailed):
			outcome = string(errcode.Failed)
		}
	}
	if ctx.Err() != nil {
		outcome = string(errcode.Unknown)
	}
	return outcome
}
