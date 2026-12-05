package runner

import (
	"context"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

func TestAwaitActionableSeedNeedsFullPollGap(t *testing.T) {
	d := &fakeDriver{scene: staticScene(goNode)}
	s := session.New("gap", d, redact.Policy{}, 0)
	defer s.Close(context.Background())
	if _, err := s.Observe(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := &executor{sess: s, t: &testspec.Test{Defaults: testspec.Defaults{ActionTimeoutMs: 20, PollMs: 200}}}
	err := e.awaitActionable(context.Background(), selector.Selector{Atom: selector.Atom{ResourceID: "go"}}, "tap")
	ee, ok := errcode.As(err)
	if !ok || ee.Code != errcode.ActionTimeout {
		t.Fatalf("want ACTION_TIMEOUT, got %v", err)
	}
	if want := "the target could not be observed still twice 200ms apart within 20ms"; ee.Message != want {
		t.Fatalf("message %q, want %q", ee.Message, want)
	}
}

// blockingObserver blocks every read for delay (context-aware), after the first which returns at once.
type blockingObserver struct {
	target.Stepper
	snap  *snapshot.Snapshot
	delay time.Duration
}

func (b blockingObserver) ObserveWith(ctx context.Context, _ driver.ObserveOptions) (*snapshot.Snapshot, error) {
	select {
	case <-time.After(b.delay):
		return b.snap, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestSettleBoundsSlowRead(t *testing.T) {
	first := &snapshot.Snapshot{SnapshotID: "snap_0001"}
	e := &executor{sess: blockingObserver{snap: &snapshot.Snapshot{SnapshotID: "snap_0002"}, delay: 2 * time.Second}}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	start := time.Now()
	got, err := e.settle(ctx, selector.Selector{}, first)
	if elapsed := time.Since(start); elapsed > 1800*time.Millisecond {
		t.Fatalf("settle took %s", elapsed)
	}
	if err != nil || e.settledID != "" || got != first {
		t.Fatalf("got %v, err %v, settledID %q; want the first capture, no error, no settled id", got, err, e.settledID)
	}
}

func TestSettleParentCancelReturnsError(t *testing.T) {
	first := &snapshot.Snapshot{SnapshotID: "snap_0001"}
	e := &executor{sess: blockingObserver{snap: first, delay: 2 * time.Second}}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if _, err := e.settle(ctx, selector.Selector{}, first); err == nil {
		t.Fatal("want the parent's cancellation returned")
	}
}
