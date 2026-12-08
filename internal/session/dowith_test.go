package session

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
)

func countingSession(t *testing.T) (*Session, *fakeDriver, *atomic.Int32) {
	t.Helper()
	d := newFakeDriver(sampleObs(rawButton("com.example:id/go", "Go", "h1", driver.Bounds{10, 10, 210, 90})))
	var n atomic.Int32
	d.observeHook = func(context.Context) (driver.RawObservation, error) {
		n.Add(1)
		return sampleObs(rawButton("com.example:id/go", "Go", "h1", driver.Bounds{10, 10, 210, 90})), nil
	}
	s := New("sess_dowith", d, redact.Policy{}, time.Minute)
	t.Cleanup(func() { s.Close(context.Background()) })
	return s, d, &n
}

func tapGo() action.Action {
	return action.Action{Op: action.OpTap, Target: &action.Target{
		Selector: &selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/go"}}}}
}

func TestDoWithFreshSkipsObserve(t *testing.T) {
	s, d, n := countingSession(t)
	that, err := s.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, valid := s.Latest(); !valid {
		t.Fatal("the capture must be valid before any action")
	}
	if _, _, err := s.DoWith(context.Background(), tapGo(), allowExample, DoOptions{Fresh: that}); err != nil {
		t.Fatalf("DoWith: %v", err)
	}
	if got := n.Load(); got != 2 {
		t.Fatalf("observes = %d, want 2 (the first, then only the post-action one)", got)
	}
	if d.executeCount() != 1 || d.executed[0].SnapshotID != that.SnapshotID {
		t.Fatalf("the action must resolve against %s: %+v", that.SnapshotID, d.executed)
	}
}

func TestDoWithStaleFreshObserves(t *testing.T) {
	s, d, n := countingSession(t)
	that, err := s.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Do(context.Background(), tapGo(), allowExample); err != nil { // invalidates `that`
		t.Fatal(err)
	}
	before := n.Load()
	if _, _, err := s.DoWith(context.Background(), tapGo(), allowExample, DoOptions{Fresh: that}); err != nil {
		t.Fatalf("DoWith: %v", err)
	}
	if got := n.Load() - before; got != 2 {
		t.Fatalf("observes = %d, want 2 (before dispatch and after)", got)
	}
	if d.executed[1].SnapshotID == that.SnapshotID {
		t.Fatal("a stale capture must not be dispatched against")
	}
}

func TestDoWithOlderFreshObserves(t *testing.T) {
	s, d, n := countingSession(t)
	that, err := s.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Observe(context.Background()); err != nil {
		t.Fatal(err)
	}
	before := n.Load()
	if _, _, err := s.DoWith(context.Background(), tapGo(), allowExample, DoOptions{Fresh: that}); err != nil {
		t.Fatalf("DoWith: %v", err)
	}
	if got := n.Load() - before; got != 2 {
		t.Fatalf("observes = %d, want 2", got)
	}
	if d.executed[0].SnapshotID == that.SnapshotID {
		t.Fatal("an older capture must not be dispatched against")
	}
}

func TestDoWithAfterNoIdle(t *testing.T) {
	s, d, _ := countingSession(t)
	if _, _, err := s.DoWith(context.Background(), tapGo(), allowExample,
		DoOptions{After: driver.ObserveOptions{NoIdleWait: true}}); err != nil {
		t.Fatalf("DoWith: %v", err)
	}
	d.mu.Lock()
	got := append([]driver.ObserveOptions(nil), d.observeOpts...)
	d.mu.Unlock()
	if len(got) != 2 || got[0].NoIdleWait || !got[1].NoIdleWait {
		t.Fatalf("observe options = %+v, want [zero, NoIdleWait] (pre-action usual, post-action no idle wait)", got)
	}
}

func terminateApp() action.Action {
	return action.Action{Op: action.OpTerminate, AppID: "com.example.app"}
}

func TestDoWithSkipAfterDoesNotObserve(t *testing.T) {
	s, d, n := countingSession(t)
	if _, err := s.Observe(context.Background()); err != nil {
		t.Fatal(err)
	}
	that, _ := s.Latest()
	_, after, err := s.DoWith(context.Background(), terminateApp(), allowExample, DoOptions{Fresh: that, SkipAfter: true})
	if err != nil {
		t.Fatalf("DoWith: %v", err)
	}
	if after != nil {
		t.Fatalf("snapshot = %+v, want nil", after)
	}
	if got := n.Load(); got != 1 {
		t.Fatalf("observes = %d, want 1 (none during DoWith)", got)
	}
	if d.executeCount() != 1 || d.executed[0].Kind != driver.KindTerminate {
		t.Fatalf("executed = %+v, want one terminate", d.executed)
	}
	if _, valid := s.Latest(); valid {
		t.Fatal("the action must invalidate the capture")
	}

	// Without SkipAfter the post-action observation is taken.
	s2, _, n2 := countingSession(t)
	that2, err := s2.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, after2, err := s2.DoWith(context.Background(), terminateApp(), allowExample, DoOptions{Fresh: that2})
	if err != nil || after2 == nil {
		t.Fatalf("DoWith: snapshot=%v err=%v", after2, err)
	}
	if got := n2.Load(); got != 2 {
		t.Fatalf("observes = %d, want 2", got)
	}
}
