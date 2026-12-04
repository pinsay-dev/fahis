package runner

import (
	"fmt"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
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
