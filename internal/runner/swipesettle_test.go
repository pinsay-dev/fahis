package runner

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
)

const swipeLeftEvening = `  - id: swipe
    swipe:
      direction: left
      target: {selector: {accessibilityId: occ-evening}}
`

const assertWorkVisible = `  - id: work
    assert:
      predicate: {kind: visible, selector: {accessibilityId: occ-work}}
`

// swipeScene is a list that is still moving for movingFor observations after the first swipe (occ-work absent,
// the other bounds shifting) and stable with occ-work visible afterwards; movingFor < 0 never stops moving.
func swipeScene(movingFor int, swipedAt *atomic.Int32) func(n int) []node {
	return func(n int) []node {
		at := int(swipedAt.Load())
		if at == 0 {
			return []node{{id: "occ-evening", text: "Evening", bounds: driver.Bounds{80, 800, 1000, 900}}}
		}
		k := n - at // 1 = the post-swipe observation
		if movingFor < 0 || k <= movingFor {
			return []node{{id: "occ-evening", text: "Evening", bounds: driver.Bounds{80 - 10*k, 800, 1000 - 10*k, 900}}}
		}
		return []node{
			{id: "occ-evening", text: "Evening", bounds: driver.Bounds{0, 800, 920, 900}},
			{id: "occ-work", text: "Work", bounds: driver.Bounds{920, 800, 1840, 900}},
		}
	}
}

func swipeOpener(movingFor int) (*fakeOpener, *atomic.Int32) {
	var swipedAt atomic.Int32
	scene := swipeScene(movingFor, &swipedAt)
	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		caps := defaultCaps()
		caps[driver.CapPhysicalSwipe] = driver.Supported()
		d := &fakeDriver{scene: scene, caps: caps}
		d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			d.mu.Lock()
			swipedAt.Store(int32(d.observes))
			d.mu.Unlock()
			return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC()}, nil
		}
		return d
	}}
	return op, &swipedAt
}

// postSwipeOpts is the options of every observation after the swipe's dispatch.
func postSwipeOpts(d *fakeDriver, swipedAt int) []driver.ObserveOptions {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]driver.ObserveOptions(nil), d.observeOpts[swipedAt:]...)
}

// J05 run 11: the step after a plain swipe read the list mid-fling and failed.
func TestAssertAfterSwipeSeesSettledScreen(t *testing.T) {
	op, swipedAt := swipeOpener(3)
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", swipeLeftEvening+assertWorkVisible))
	if tr.Result != Passed {
		t.Fatalf("result=%s %+v", tr.Result, lastAttempt(tr).Steps)
	}
	post := postSwipeOpts(op.driverAt(0), int(swipedAt.Load()))
	if len(post) < 4 {
		t.Fatalf("post-swipe observations = %d, want >= 4", len(post))
	}
	for i, o := range post[:4] {
		if !o.NoIdleWait {
			t.Fatalf("post-swipe observation %d took the idle wait: %+v", i+1, post)
		}
	}
}

func TestSwipeSettleBounded(t *testing.T) {
	op, _ := swipeOpener(-1)
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "",
		swipeLeftEvening+"  - id: still\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: occ-evening}}\n"))
	if tr.Result != Passed {
		t.Fatalf("result=%s code=%s", tr.Result, lastAttempt(tr).ErrorCode)
	}
	sw := stepByID(lastAttempt(tr), "swipe")
	if sw == nil || sw.Status != StepPassed || sw.Outcome != driver.OutcomeConfirmed {
		t.Fatalf("swipe step = %+v", sw)
	}
	if d := time.Duration(sw.DurationMs) * time.Millisecond; d > 1800*time.Millisecond {
		t.Fatalf("the swipe step took %s, want <= ~1.6 s (bound 1.8 s for scheduling slack)", d)
	}
}
