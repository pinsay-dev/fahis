package target

import (
	"context"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// Stepper is what the runner drives on an opened target: *session.Session locally, a worker session remotely.
type Stepper interface {
	Observe(ctx context.Context) (*snapshot.Snapshot, error)
	Do(ctx context.Context, a action.Action, p action.Policy) (driver.ActionResult, *snapshot.Snapshot, error)
	Close(ctx context.Context) error
}

var _ Stepper = (*session.Session)(nil)

// OptionDoer is a Stepper that can dispatch with session.DoOptions (session.Session). Others use Do.
type OptionDoer interface {
	DoWith(ctx context.Context, a action.Action, p action.Policy, o session.DoOptions) (driver.ActionResult, *snapshot.Snapshot, error)
}

// LatestObserver is a Stepper that reports its newest capture and whether it is still valid (session.Session).
type LatestObserver interface {
	Latest() (*snapshot.Snapshot, bool)
}

// OptionObserver is a Stepper that observes with driver.ObserveOptions (session.Session).
type OptionObserver interface {
	ObserveWith(ctx context.Context, o driver.ObserveOptions) (*snapshot.Snapshot, error)
}

var (
	_ OptionObserver = (*session.Session)(nil)
	_ OptionDoer     = (*session.Session)(nil)
	_ LatestObserver = (*session.Session)(nil)
)
