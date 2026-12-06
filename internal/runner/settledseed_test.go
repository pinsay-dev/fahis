package runner

import (
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
)

const swipeLeftEveningAgain = `  - id: swipe2
    swipe:
      direction: left
      target: {selector: {accessibilityId: occ-evening}}
`

const tapEvening = `  - id: tap
    tap:
      target: {selector: {accessibilityId: occ-evening}}
`

// settledRun is swipeScene on a fake that records the observation count at each dispatch and the time of each
// observation. coverFor, when > 0, puts a clickable overlay over occ-evening for the first coverFor observations
// after the first swipe's post-swipe observation (k = 2..coverFor+1).
type settledRun struct {
	mu      sync.Mutex
	obsAt   []int
	times   []time.Time
	firstAt time.Time // the first dispatch
}

func settledOpener(movingFor, coverFor int) (*fakeOpener, *settledRun) {
	var swipedAt, firstAt atomic.Int32
	l := &settledRun{}
	base := swipeScene(movingFor, &swipedAt)
	scene := func(n int) []node {
		l.mu.Lock()
		l.times = append(l.times, time.Now())
		l.mu.Unlock()
		ns := base(n)
		if movingFor < 0 {
			// Moves until just after the first settle's deadline, then stays put (the second swipe can settle).
			l.mu.Lock()
			moving := !l.firstAt.IsZero() && time.Since(l.firstAt) < swipeSettleTimeout+200*time.Millisecond
			l.mu.Unlock()
			if !moving {
				return []node{{id: "occ-evening", text: "Evening", bounds: driver.Bounds{0, 800, 920, 900}}}
			}
			return []node{{id: "occ-evening", text: "Evening", bounds: driver.Bounds{80 - n, 800, 1000 - n, 900}}}
		}
		if k := n - int(firstAt.Load()); coverFor > 0 && firstAt.Load() != 0 && k >= 2 && k <= coverFor+1 {
			ns = append(ns, node{id: "overlay", text: "Cover", bounds: driver.Bounds{0, 700, 1900, 1000}})
		}
		return ns
	}
	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		caps := defaultCaps()
		caps[driver.CapPhysicalSwipe] = driver.Supported()
		d := &fakeDriver{scene: scene, caps: caps}
		d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			d.mu.Lock()
			n := d.observes
			d.mu.Unlock()
			swipedAt.Store(int32(n))
			firstAt.CompareAndSwap(0, int32(n))
			l.mu.Lock()
			l.obsAt = append(l.obsAt, n)
			if l.firstAt.IsZero() {
				l.firstAt = time.Now()
			}
			l.mu.Unlock()
			return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC()}, nil
		}
		return d
	}}
	return op, l
}

func runSettled(t *testing.T, op *fakeOpener, steps string) *TestResult {
	t.Helper()
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
	if tr.Result != Passed {
		t.Fatalf("result=%s %+v", tr.Result, lastAttempt(tr).Steps)
	}
	return tr
}

// assertEvening ends a test (static validation needs an assertion); occ-evening exists in every scene.
const assertEvening = `  - id: end
    assert:
      predicate: {kind: exists, selector: {accessibilityId: occ-evening}}
`

func TestSwipeAfterSettledSwipeNeedsNoObservation(t *testing.T) {
	op, l := settledOpener(1, 0)
	runSettled(t, op, swipeLeftEvening+swipeLeftEveningAgain+assertEvening)
	if len(l.obsAt) != 2 {
		t.Fatalf("dispatches = %d, want 2", len(l.obsAt))
	}
	// Swipe 1 observes once before dispatch, then the post-action observation (moving) and two more that settle
	// (k=2 differs, k=3 equals k=2): swipe 2 must dispatch with no observation after those.
	if want := l.obsAt[0] + 3; l.obsAt[1] != want {
		t.Fatalf("observations at swipe 2's dispatch = %d, want %d (swipe 1's settle's last observation, none of its own)", l.obsAt[1], want)
	}
}

func TestSettleDeadlineDoesNotSeedFastPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Fake time: the scene's "moving until the first settle's deadline + 200 ms" and both settle windows are
		// measured on the bubble's clock, which advances only when every goroutine waits, so load cannot change them.
		op, l := settledOpener(-1, 0)
		runSettled(t, op, swipeLeftEvening+swipeLeftEveningAgain+assertEvening)
		// The first swipe's screen keeps moving, so settle ended on the deadline: swipe 2 observes first.
		if len(l.obsAt) != 2 {
			t.Fatalf("dispatches = %d, want 2", len(l.obsAt))
		}
		// Observations up to the first settle's deadline belong to swipe 1; swipe 2 must make at least one more
		// before it dispatches (nothing is accepted from the unsettled capture).
		inFirst := 0
		for _, ts := range l.times {
			if ts.Sub(l.firstAt) < swipeSettleTimeout {
				inFirst++
			}
		}
		if l.obsAt[1] < inFirst+1 {
			t.Fatalf("swipe 2 dispatched at observation %d, want at least one after swipe 1's settle (%d)", l.obsAt[1], inFirst)
		}
	})
}

func TestSettledSeedNotUsedAfterAnotherObservation(t *testing.T) {
	op, l := settledOpener(1, 0)
	runSettled(t, op, swipeLeftEvening+assertWorkVisible+tapEvening+assertEvening)
	// The assert made a newer capture than the one settle proved still: the tap takes T372's seeded path, which
	// observes once more after the poll gap.
	if len(l.obsAt) != 2 {
		t.Fatalf("dispatches = %d, want 2", len(l.obsAt))
	}
	// swipe: settles at obsAt[0]+3; assert: one observation (+1); tap: seeded wait: one more (+1), then dispatch.
	if want := l.obsAt[0] + 3 + 1 + 1; l.obsAt[1] != want {
		t.Fatalf("observations at the tap's dispatch = %d, want %d (settle, assert, one for the tap)", l.obsAt[1], want)
	}
	// The gap between the assert's observation and the tap's is T372's pollMs.
	i := l.obsAt[1] - 1 // index of the tap's observation (n-1 in l.times)
	if gap := l.times[i].Sub(l.times[i-1]); gap < 50*time.Millisecond {
		t.Fatalf("the tap's observation came %s after the assert's, want >= pollMs (50ms)", gap)
	}
}

func TestSettledSeedCoveredTargetPolls(t *testing.T) {
	op, l := settledOpener(1, 3)
	runSettled(t, op, swipeLeftEvening+tapEvening+assertEvening)
	if len(l.obsAt) != 2 {
		t.Fatalf("dispatches = %d, want 2", len(l.obsAt))
	}
	// The settled capture (k=3) has the overlay over the target: the tap polls past it (k=4 covered, k=5 clear,
	// k=6 equal) instead of dispatching on the settled capture.
	if settled := l.obsAt[0] + 3; l.obsAt[1] <= settled {
		t.Fatalf("the tap dispatched at observation %d without observing past the covered settled capture (%d)", l.obsAt[1], settled)
	}
}
