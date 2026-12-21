package assertion

import (
	"context"
	"fmt"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// Clock is the monotonic time source of a wait (tests inject a fake).
type Clock interface {
	Now() time.Time                         // monotonic reading; only differences are used
	After(d time.Duration) <-chan time.Time // like time.After
}

type systemClock struct{}

func (systemClock) Now() time.Time                         { return time.Now() }
func (systemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// SystemClock is the real clock.
var SystemClock Clock = systemClock{}

// PausableClock is the real clock without the time its observer paused: that time does not count against the wait's
// timeout. A nil *PausableClock pauses without counting anything.
type PausableClock struct{ paused time.Duration }

func (c *PausableClock) Now() time.Time                         { return time.Now().Add(-c.paused) }
func (c *PausableClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Pause waits until t, or until ctx ends (its error).
func (c *PausableClock) Pause(ctx context.Context, t time.Time) error {
	start := time.Now()
	select {
	case <-time.After(t.Sub(start)):
	case <-ctx.Done():
		return ctx.Err()
	}
	if c != nil {
		c.paused += time.Since(start)
	}
	return nil
}

// WaitOptions are a wait_for call's timing (SPEC §10.3 wait_for, §11.4). Zero Poll means DefaultPoll.
type WaitOptions struct {
	Timeout   time.Duration // 0 = exactly one evaluation
	Poll      time.Duration // default 200 ms; must be 50 ms..5 s when set
	StableFor time.Duration // 0 = first satisfied sample wins
}

const (
	DefaultWaitTimeout = 10 * time.Second
	DefaultPoll        = 200 * time.Millisecond

	minPoll = 50 * time.Millisecond
	maxPoll = 5 * time.Second
)

// Observer captures one fresh complete observation.
type Observer func(ctx context.Context) (*snapshot.Snapshot, error)

// Wait samples observe every Poll until p has been satisfied continuously for StableFor, or Timeout passes.
// A DRIVER_ERROR from observe counts as one unsatisfied poll
// (when the last poll at the timeout still fails, that error is returned); other errors from observe and Evaluate are
// returned at once, unchanged. At the timeout it returns the last Check and
// snapshot with WAIT_TIMEOUT; when ctx ends first it returns them with ctx.Err().
func Wait(ctx context.Context, observe Observer, p Predicate, wo WaitOptions, opts Options, clock Clock) (Check, *snapshot.Snapshot, error) {
	if clock == nil {
		clock = SystemClock
	}
	switch {
	case wo.Timeout < 0:
		return Check{}, nil, errcode.New(errcode.InvalidInput, "timeout must not be negative")
	case wo.StableFor < 0:
		return Check{}, nil, errcode.New(errcode.InvalidInput, "stableFor must not be negative")
	case wo.Poll != 0 && (wo.Poll < minPoll || wo.Poll > maxPoll):
		return Check{}, nil, errcode.New(errcode.InvalidInput, "poll must be between 50 ms and 5 s")
	case wo.StableFor > wo.Timeout:
		return Check{}, nil, errcode.New(errcode.InvalidInput, "stableFor must not exceed timeout")
	}
	p, err := p.Normalize()
	if err != nil {
		return Check{}, nil, err
	}
	poll := wo.Poll
	if poll == 0 {
		poll = DefaultPoll
	}

	start := clock.Now()
	deadline := start.Add(wo.Timeout)
	var windowStart time.Time
	inWindow := false
	var check Check
	var snap *snapshot.Snapshot
	for {
		if err := ctx.Err(); err != nil {
			return check, snap, err
		}
		s, err := observe(ctx)
		if err != nil {
			// A failed observation (DRIVER_ERROR: e.g. the app's UI thread is too busy to give the accessibility
			// root) is one unsatisfied poll, not the end of the wait. Any other code ends the wait at once.
			if errcode.CodeOf(err) != errcode.DriverError || ctx.Err() != nil {
				return Check{}, nil, err
			}
			inWindow = false
			now := clock.Now()
			if !now.Before(deadline) {
				return check, snap, err
			}
			select {
			case <-clock.After(min(poll, deadline.Sub(now))):
			case <-ctx.Done():
				return check, snap, ctx.Err()
			}
			continue
		}
		c, err := Evaluate(p, s, opts)
		if err != nil {
			return Check{}, nil, err
		}
		check, snap = c, s
		now := clock.Now()
		if c.Satisfied {
			if wo.StableFor == 0 {
				return c, s, nil
			}
			if !inWindow {
				inWindow, windowStart = true, now
			}
			if now.Sub(windowStart) >= wo.StableFor {
				return c, s, nil
			}
		} else {
			inWindow = false
		}
		if !now.Before(deadline) {
			last := c.Reason
			if c.Satisfied {
				last = "satisfied-but-not-stable"
			}
			return c, s, errcode.New(errcode.WaitTimeout,
				fmt.Sprintf("%s not satisfied within %s; last: %s", p.Kind, wo.Timeout, last))
		}
		d := min(poll, deadline.Sub(now))
		select {
		case <-clock.After(d):
		case <-ctx.Done():
			return check, snap, ctx.Err()
		}
	}
}
