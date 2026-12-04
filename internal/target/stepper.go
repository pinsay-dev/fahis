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
