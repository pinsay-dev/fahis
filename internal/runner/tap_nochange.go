package runner

import (
	"context"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// WarnTapNoChange starts the warning of an iOS tap after which the app's tree did not change (L4).
const WarnTapNoChange = "the screen did not change within about 1 s of the tap"

// tapNoChangeWarning is the whole warning: on iOS a layer that only has a tap gesture is not in the accessibility
// tree, so XCTest reports the target under it hittable and the tap goes to the layer (CEO d-01ma8j4ph3e2tw01d3ztq9g7vg,
// option 2: a warning, the step still passes).
const tapNoChangeWarning = WarnTapNoChange + "; on iOS a touchable layer that is not in the accessibility tree may " +
	"have taken it: check something only this tap causes (Accessibility Limits)"

// tapChangeWindow is how long after an iOS tap a change of the tree is waited for before the warning.
var tapChangeWindow = time.Second

// waitTapWindow waits d, or until ctx ends (false). Tests replace it, so none sleeps for the window.
var waitTapWindow = func(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// tapCheckReadBudget bounds the one late observation (a slow cloud iPhone reads its tree in seconds).
const tapCheckReadBudget = 5 * time.Second

// dispatchEnded is when the driver finished sending the action: its dispatch time plus its duration when it reports
// both, never later than now; otherwise now (after the post-action read). It has a monotonic reading, which
// DispatchedAt (UTC) lacks, so a later change of the host's clock does not move it.
func dispatchEnded(res driver.ActionResult) time.Time {
	now := time.Now()
	if res.DispatchedAt.IsZero() || res.Duration <= 0 {
		return now
	}
	if end := res.DispatchedAt.Add(res.Duration); end.Before(now) {
		return now.Add(-now.Sub(end))
	}
	return now
}

// tapUnchanged reports whether the app's tree was the same before an iOS tap (before), right after it (after), and
// once more when tapChangeWindow has passed since done (the end of the dispatch). A tree that differed right after
// costs no further read; with no complete read right after (a remote worker returns its first page), the late read
// decides. A late read that fails or is cancelled counts as changed (no warning on a guess), and a stopped run reads
// nothing more. With less of the run's time left than the window and two reads, the check is skipped.
func (e *executor) tapUnchanged(ctx context.Context, before, after *snapshot.Snapshot, done time.Time) bool {
	if after != nil && after.Complete && !snapshot.SameContent(before, after) {
		return false
	}
	if dl, ok := ctx.Deadline(); ok && time.Until(dl) < tapChangeWindow+2*tapCheckReadBudget {
		return false // the hint must not eat the time of the steps that check the tap's effect
	}
	if wait := time.Until(done.Add(tapChangeWindow)); wait > 0 && !waitTapWindow(ctx, wait) {
		return false
	}
	if ctx.Err() != nil {
		return false
	}
	rctx, cancel := context.WithTimeout(ctx, tapCheckReadBudget)
	defer cancel()
	late, err := e.sess.Observe(rctx)
	if err != nil || rctx.Err() != nil { // a read the run stopped (or the budget ended) during is no evidence
		return false
	}
	return snapshot.SameContent(before, late)
}
