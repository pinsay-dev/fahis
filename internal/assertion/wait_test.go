package assertion

import (
	"context"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

type fakeClock struct{ now time.Time }

func (f *fakeClock) Now() time.Time { return f.now }
func (f *fakeClock) After(d time.Duration) <-chan time.Time {
	f.now = f.now.Add(d)
	ch := make(chan time.Time, 1)
	ch <- f.now
	return ch
}

func waitSnap(ids ...string) *snapshot.Snapshot {
	els := make([]distiller.Element, 0, len(ids))
	for _, id := range ids {
		els = append(els, rtlEl(id, "x", driver.Bounds{0, 0, 10, 10}))
	}
	return snap(driver.Android, els...)
}

// script returns an Observer that yields the snapshots in order (the last one repeats) and counts calls.
func script(calls *int, snaps ...*snapshot.Snapshot) Observer {
	return func(context.Context) (*snapshot.Snapshot, error) {
		i := *calls
		*calls++
		if i >= len(snaps) {
			i = len(snaps) - 1
		}
		return snaps[i], nil
	}
}

var existsA = Predicate{Kind: KindExists, Selector: sel("a")}

func codeOf(err error) errcode.Code {
	if err == nil {
		return ""
	}
	return errcode.CodeOf(err)
}

func TestWaitImmediateSuccess(t *testing.T) {
	var n int
	c, s, err := Wait(context.Background(), script(&n, waitSnap("a")), existsA, WaitOptions{Timeout: time.Second}, Options{}, &fakeClock{})
	if err != nil || !c.Satisfied || s == nil || n != 1 {
		t.Fatalf("c=%+v err=%v n=%d", c, err, n)
	}
}

func TestWaitSuccessAfterPolls(t *testing.T) {
	var n int
	clk := &fakeClock{}
	none := waitSnap("b")
	c, _, err := Wait(context.Background(), script(&n, none, none, none, waitSnap("a")), existsA,
		WaitOptions{Timeout: 5 * time.Second, Poll: 100 * time.Millisecond}, Options{}, clk)
	if err != nil || !c.Satisfied || n != 4 {
		t.Fatalf("c=%+v err=%v n=%d", c, err, n)
	}
	if clk.now != (time.Time{}).Add(300*time.Millisecond) {
		t.Fatalf("clock %v", clk.now)
	}
}

func TestWaitStabilityResetByFalseSample(t *testing.T) {
	var n int
	a, b := waitSnap("a"), waitSnap("b")
	// poll 100ms, stableFor 300ms: a a b a a a a -> window restarts at sample 4 (t=300), success at sample 7 (t=600)
	c, _, err := Wait(context.Background(), script(&n, a, a, b, a, a, a, a), existsA,
		WaitOptions{Timeout: 5 * time.Second, Poll: 100 * time.Millisecond, StableFor: 300 * time.Millisecond}, Options{}, &fakeClock{})
	if err != nil || !c.Satisfied || n != 7 {
		t.Fatalf("c=%+v err=%v n=%d", c, err, n)
	}
}

func TestWaitStableExactlyAtStableFor(t *testing.T) {
	var n int
	_, _, err := Wait(context.Background(), script(&n, waitSnap("a")), existsA,
		WaitOptions{Timeout: time.Second, Poll: 100 * time.Millisecond, StableFor: 200 * time.Millisecond}, Options{}, &fakeClock{})
	if err != nil || n != 3 {
		t.Fatalf("err=%v n=%d", err, n)
	}
}

func TestWaitStableForExceedsTimeout(t *testing.T) {
	var n int
	_, _, err := Wait(context.Background(), script(&n, waitSnap("a")), existsA,
		WaitOptions{Timeout: time.Second, StableFor: 2 * time.Second}, Options{}, &fakeClock{})
	if codeOf(err) != errcode.InvalidInput || n != 0 {
		t.Fatalf("err=%v n=%d", err, n)
	}
}

func TestWaitInvalidTiming(t *testing.T) {
	for _, wo := range []WaitOptions{
		{Timeout: -1}, {Timeout: time.Second, StableFor: -1},
		{Timeout: time.Second, Poll: 10 * time.Millisecond}, {Timeout: time.Second, Poll: 6 * time.Second},
	} {
		var n int
		_, _, err := Wait(context.Background(), script(&n, waitSnap("a")), existsA, wo, Options{}, &fakeClock{})
		if codeOf(err) != errcode.InvalidInput || n != 0 {
			t.Fatalf("%+v: err=%v n=%d", wo, err, n)
		}
	}
}

func TestWaitInvalidPredicate(t *testing.T) {
	var n int
	_, _, err := Wait(context.Background(), script(&n, waitSnap("a")), Predicate{Kind: "bogus"}, WaitOptions{}, Options{}, &fakeClock{})
	if codeOf(err) != errcode.InvalidInput || n != 0 {
		t.Fatalf("err=%v n=%d", err, n)
	}
}

func TestWaitTimeoutZero(t *testing.T) {
	var n int
	if c, _, err := Wait(context.Background(), script(&n, waitSnap("a")), existsA, WaitOptions{}, Options{}, &fakeClock{}); err != nil || !c.Satisfied || n != 1 {
		t.Fatalf("satisfied: c=%+v err=%v n=%d", c, err, n)
	}
	n = 0
	c, s, err := Wait(context.Background(), script(&n, waitSnap("b")), existsA, WaitOptions{}, Options{}, &fakeClock{})
	if codeOf(err) != errcode.WaitTimeout || c.Satisfied || s == nil || n != 1 {
		t.Fatalf("not satisfied: c=%+v err=%v n=%d", c, err, n)
	}
	// Positive stability cannot be satisfied with timeout 0: rejected as INVALID_INPUT.
	n = 0
	_, _, err = Wait(context.Background(), script(&n, waitSnap("a")), existsA, WaitOptions{StableFor: time.Millisecond}, Options{}, &fakeClock{})
	if codeOf(err) != errcode.InvalidInput || n != 0 {
		t.Fatalf("stability: err=%v n=%d", err, n)
	}
}

func TestWaitAmbiguousThenUnique(t *testing.T) {
	var n int
	c, _, err := Wait(context.Background(), script(&n, waitSnap("a", "a"), waitSnap("a")),
		Predicate{Kind: KindVisible, Selector: sel("a")}, WaitOptions{Timeout: time.Second}, Options{}, &fakeClock{})
	if err != nil || !c.Satisfied || n != 2 || c.Count != 1 {
		t.Fatalf("c=%+v err=%v n=%d", c, err, n)
	}
}

func TestWaitObserveErrorImmediate(t *testing.T) {
	boom := errcode.New(errcode.PolicyDenied, "no")
	n := 0
	obs := func(context.Context) (*snapshot.Snapshot, error) {
		n++
		if n == 3 {
			return nil, boom
		}
		return waitSnap("b"), nil
	}
	c, s, err := Wait(context.Background(), obs, existsA, WaitOptions{Timeout: 10 * time.Second}, Options{}, &fakeClock{})
	if err != boom || n != 3 || s != nil || c.Kind != "" {
		t.Fatalf("c=%+v s=%v err=%v n=%d", c, s, err, n)
	}
}

func TestWaitIncompleteSnapshotInvalid(t *testing.T) {
	s := waitSnap("a")
	s.Complete = false
	var n int
	_, _, err := Wait(context.Background(), script(&n, s), existsA, WaitOptions{Timeout: time.Second}, Options{}, &fakeClock{})
	if codeOf(err) != errcode.InvalidInput || n != 1 {
		t.Fatalf("err=%v n=%d", err, n)
	}
}

func TestWaitTimeoutReturnsLast(t *testing.T) {
	var n int
	last := waitSnap("b")
	c, s, err := Wait(context.Background(), script(&n, last), existsA,
		WaitOptions{Timeout: 250 * time.Millisecond, Poll: 100 * time.Millisecond}, Options{}, &fakeClock{})
	if codeOf(err) != errcode.WaitTimeout || c.Reason != reasonMismatch || s != last {
		t.Fatalf("c=%+v err=%v", c, err)
	}
	// samples at 0, 100, 200 and the last one at exactly the deadline (250)
	if n != 4 {
		t.Fatalf("n=%d", n)
	}
}

func TestWaitLastSampleAtDeadlinePasses(t *testing.T) {
	var n int
	b := waitSnap("b")
	c, _, err := Wait(context.Background(), script(&n, b, b, waitSnap("a")), existsA,
		WaitOptions{Timeout: 200 * time.Millisecond, Poll: 100 * time.Millisecond}, Options{}, &fakeClock{})
	if err != nil || !c.Satisfied || n != 3 {
		t.Fatalf("c=%+v err=%v n=%d", c, err, n)
	}
}

func TestWaitSatisfiedButNotStableTimeout(t *testing.T) {
	var n int
	a, b := waitSnap("a"), waitSnap("b")
	// a b a: the window restarts at the last sample (the deadline) and has no time to mature.
	c, _, err := Wait(context.Background(), script(&n, a, b, a), existsA,
		WaitOptions{Timeout: 200 * time.Millisecond, Poll: 100 * time.Millisecond, StableFor: 100 * time.Millisecond}, Options{}, &fakeClock{})
	if codeOf(err) != errcode.WaitTimeout || !c.Satisfied {
		t.Fatalf("c=%+v err=%v", c, err)
	}
}

func TestWaitContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	obs := func(context.Context) (*snapshot.Snapshot, error) {
		n++
		if n == 2 {
			cancel()
		}
		return waitSnap("b"), nil
	}
	c, s, err := Wait(ctx, obs, existsA, WaitOptions{Timeout: 10 * time.Second}, Options{}, &fakeClock{})
	if err != context.Canceled || n != 2 || s == nil || c.Reason != reasonMismatch {
		t.Fatalf("c=%+v err=%v n=%d", c, err, n)
	}
}

func TestWaitSystemClockTimeoutZero(t *testing.T) {
	var n int
	start := time.Now()
	c, _, err := Wait(context.Background(), script(&n, waitSnap("a")), existsA, WaitOptions{}, Options{}, SystemClock)
	if err != nil || !c.Satisfied || n != 1 || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("c=%+v err=%v n=%d", c, err, n)
	}
}

func TestWaitNilClockUsesSystemClock(t *testing.T) {
	var n int
	c, _, err := Wait(context.Background(), script(&n, waitSnap("a")), existsA, WaitOptions{}, Options{}, nil)
	if err != nil || !c.Satisfied || n != 1 {
		t.Fatalf("c=%+v err=%v n=%d", c, err, n)
	}
}

func TestWaitPollsThroughDriverError(t *testing.T) {
	var n int
	obs := func(context.Context) (*snapshot.Snapshot, error) {
		n++
		if n <= 2 {
			return nil, errcode.New(errcode.DriverError, "root timeout")
		}
		return waitSnap("a"), nil
	}
	c, _, err := Wait(context.Background(), obs, existsA, WaitOptions{Timeout: 5 * time.Second}, Options{}, &fakeClock{})
	if err != nil || !c.Satisfied || n != 3 {
		t.Fatalf("c=%+v err=%v n=%d", c, err, n)
	}
}

func TestWaitDriverErrorUntilTimeout(t *testing.T) {
	var n int
	obs := func(context.Context) (*snapshot.Snapshot, error) {
		n++
		return nil, errcode.New(errcode.DriverError, "root timeout")
	}
	clk := &fakeClock{}
	start := clk.Now()
	_, _, err := Wait(context.Background(), obs, existsA, WaitOptions{Timeout: time.Second, Poll: 100 * time.Millisecond}, Options{}, clk)
	if codeOf(err) != errcode.DriverError || n < 2 || clk.Now().Sub(start) < time.Second {
		t.Fatalf("err=%v n=%d elapsed=%s", err, n, clk.Now().Sub(start))
	}
}

func TestWaitOtherErrorReturnsAtOnce(t *testing.T) {
	var n int
	obs := func(context.Context) (*snapshot.Snapshot, error) {
		n++
		return nil, errcode.New(errcode.PolicyDenied, "x")
	}
	_, _, err := Wait(context.Background(), obs, existsA, WaitOptions{Timeout: 5 * time.Second}, Options{}, &fakeClock{})
	if codeOf(err) != errcode.PolicyDenied || n != 1 {
		t.Fatalf("err=%v n=%d", err, n)
	}
}
