package target

import (
	"context"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// startEndedRecheck is how long after the first "not running" a hub is asked again (a variable so tests shorten it).
var startEndedRecheck = time.Second

// startCrashed is the error of an app that crashed while a setup launch waited for it to come to the front. It carries
// driver.ErrAppCrashed: the runner reports a failed test, not a failed tool.
func startCrashed(detail string) error {
	return errcode.Wrap(errcode.PreconditionFailed, "the app under test crashed ("+detail+")", driver.ErrAppCrashed)
}

// hubStartEnded reports whether app, launched and never seen in front, does not run: state (queryAppState) says 1
// (not running) twice, startEndedRecheck apart. Any other state, an error, or ctx ending is "not known": false.
func hubStartEnded(ctx context.Context, app string, state func(context.Context, string) (int, error)) bool {
	for i := range 2 {
		if i > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(startEndedRecheck):
			}
		}
		if s, err := state(ctx, app); err != nil || s != 1 {
			return false
		}
	}
	return true
}
