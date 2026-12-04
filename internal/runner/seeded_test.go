package runner

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/target"
)

// timedScene records when each observation was made (index n-1) around scene.
type timedScene struct {
	mu    sync.Mutex
	times []time.Time
	scene func(n int) []node
}

func (ts *timedScene) at(n int) []node {
	ts.mu.Lock()
	ts.times = append(ts.times, time.Now())
	ts.mu.Unlock()
	return ts.scene(n)
}

// runSteps runs steps on a fresh fake and returns the observation count when the first Execute ran.
func runSteps(t *testing.T, ts *timedScene, op *fakeOpener, steps string) (obsAtExec int, tr *TestResult) {
	t.Helper()
	var mu sync.Mutex
	op.newDrv = func(int) *fakeDriver {
		d := &fakeDriver{scene: ts.at}
		d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			d.mu.Lock()
			n := d.observes
			d.mu.Unlock()
			mu.Lock()
			if obsAtExec == 0 {
				obsAtExec = n
			}
			mu.Unlock()
			return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC()}, nil
		}
		return d
	}
	tr = runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
	if tr.Result != Passed {
		t.Fatalf("result=%s %+v", tr.Result, tr.Attempts)
	}
	return obsAtExec, tr
}

func TestTapAfterAssertNeedsOneObservation(t *testing.T) {
	ts := &timedScene{scene: staticScene(titleNode, goNode)}
	n, _ := runSteps(t, ts, &fakeOpener{}, assertTitle+tapGo)
	// Observation 1 is the assert's; the tap's seeded wait needs exactly one more before it dispatches.
	if n != 2 {
		t.Fatalf("observations when the tap dispatched = %d, want 2 (one for the assert, one for the tap)", n)
	}
	if gap := ts.times[1].Sub(ts.times[0]); gap < 50*time.Millisecond {
		t.Fatalf("the tap's observation came %s after the assert's, want >= pollMs (50ms)", gap)
	}
}

func TestTapSeededButMovedPolls(t *testing.T) {
	// The assert's capture has the button elsewhere than every later observation: the seed does not count.
	ts := &timedScene{scene: func(n int) []node {
		b := goNode.bounds
		if n == 1 {
			b[1] -= 40
			b[3] -= 40
		}
		return []node{titleNode, {id: "go", text: "Go", bounds: b}}
	}}
	n, _ := runSteps(t, ts, &fakeOpener{}, assertTitle+tapGo)
	if n != 3 {
		t.Fatalf("observations when the tap dispatched = %d, want 3 (assert, moved, equal after pollMs)", n)
	}
	if gap := ts.times[2].Sub(ts.times[1]); gap < 50*time.Millisecond {
		t.Fatalf("the confirming observation came %s after the moved one, want >= pollMs", gap)
	}
}

// plainStepper hides every optional method of the session it wraps, like a worker session.
type plainStepper struct{ target.Stepper }

type plainOpener struct{ *fakeOpener }

func (o plainOpener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	op, err := o.fakeOpener.Open(ctx, opt)
	if err == nil {
		op.Stepper = plainStepper{op.Session}
	}
	return op, err
}

func TestWorkerStepperStillUsesDo(t *testing.T) {
	ts := &timedScene{scene: staticScene(titleNode, goNode)}
	op := &fakeOpener{}
	n, _ := runSteps(t, ts, op, assertTitle+tapGo) // fills op.newDrv
	_ = n
	po := plainOpener{&fakeOpener{newDrv: op.newDrv}}
	tr := runOne(t, testOptions(po), writeTest(t, t.TempDir(), "w.fahis.yaml", "", assertTitle+tapGo))
	if tr.Result != Passed {
		t.Fatalf("result=%s %+v", tr.Result, tr.Attempts)
	}
	if c := po.driverAt(0).executeCount(); c != 1 {
		t.Fatalf("Execute count = %d, want 1", c)
	}
}
