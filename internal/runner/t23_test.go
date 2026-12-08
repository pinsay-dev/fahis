package runner

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// terminateObserves runs one test and returns the Observe count seen at the terminate's Execute, the count at
// the Execute before it (0 when none), and the final count.
func terminateObserves(t *testing.T, steps string) (atTerminate, atPrev, final int, tr *TestResult) {
	t.Helper()
	var f *fakeDriver
	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		f = &fakeDriver{scene: staticScene(titleNode, goNode)}
		f.executeHook = func(n int, ra driver.ResolvedAction) (driver.ActionResult, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			if ra.Kind == driver.KindTerminate {
				atTerminate = f.observes
			} else {
				atPrev = f.observes
			}
			return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
		}
		return f
	}}
	tr = runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
	f.mu.Lock()
	defer f.mu.Unlock()
	return atTerminate, atPrev, f.observes, tr
}

func TestTerminateReadsNoTree(t *testing.T) {
	// The tap's Execute sees the observes before it; its own post-action observation adds one more.
	atTerminate, atTap, final, tr := terminateObserves(t, assertTitle+tapGo+stopApp)
	if tr.Result != Passed {
		t.Fatalf("result=%s: %+v", tr.Result, tr.Attempts)
	}
	if atTerminate != atTap+1 {
		t.Fatalf("observes at terminate = %d, want %d (the tap's post-action one, no pre-observe)", atTerminate, atTap+1)
	}
	if final != atTerminate {
		t.Fatalf("final observes = %d, want %d (no post-observe)", final, atTerminate)
	}
}

func TestTerminateObservesWhenNoValidCapture(t *testing.T) {
	const onlyTerminate = "  - id: stop\n    terminate:\n      appId: \"$app\"\n"
	// A test needs a required assertion, so it follows the terminate: its own read is the only one after.
	atTerminate, _, final, tr := terminateObserves(t, onlyTerminate+assertTitle)
	if tr.Result != Passed {
		t.Fatalf("result=%s: %+v", tr.Result, tr.Attempts)
	}
	if atTerminate != 1 || final != atTerminate+1 {
		t.Fatalf("observes at terminate = %d, final = %d, want 1 (the session's own pre-observation) and one more (the assertion's read, none from the terminate)", atTerminate, final)
	}
}
