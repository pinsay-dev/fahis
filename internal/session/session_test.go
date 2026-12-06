package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
)

func sampleObs(buttons ...*driver.RawNode) driver.RawObservation {
	displayed := true
	root := &driver.RawNode{
		Class:     "android.widget.FrameLayout",
		Bounds:    driver.Bounds{0, 0, 1080, 1920},
		Enabled:   true,
		Displayed: &displayed,
		Children:  buttons,
	}
	return driver.RawObservation{
		Platform:        driver.Android,
		AppID:           "com.example.app",
		Context:         driver.ContextNative,
		Window:          "MainActivity",
		Viewport:        driver.Viewport{Width: 1080, Height: 1920, Unit: "px"},
		Locale:          "en-US",
		LayoutDirection: "ltr",
		Root:            root,
		CapturedAt:      time.Now().UTC(),
	}
}

func rawButton(id, text, handle string, b driver.Bounds) *driver.RawNode {
	displayed := true
	return &driver.RawNode{
		Class:      "android.widget.Button",
		ResourceID: id,
		Text:       text,
		Bounds:     b,
		Enabled:    true,
		Displayed:  &displayed,
		Clickable:  true,
		Handle:     handle,
	}
}

func TestSessionStaleRefZeroExecute(t *testing.T) {
	d := newFakeDriver(sampleObs(rawButton("com.example:id/go", "Go", "h1", driver.Bounds{10, 10, 210, 90})))
	s := New("sess_stale", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())

	snap, err := s.Observe(context.Background())
	if err != nil {
		t.Fatalf("observe: %v", err)
	}

	// Screen drifts before Do: button moves by 5px.
	d.setObservation(sampleObs(rawButton("com.example:id/go", "Go", "h2", driver.Bounds{15, 10, 215, 90})))

	_, _, err = s.Do(context.Background(), action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Ref: snap.Elements[0].Ref},
	}, allowExample)
	if got := errcode.CodeOf(err); got != errcode.StaleReference {
		t.Fatalf("got %s (%v), want STALE_REFERENCE", got, err)
	}
	if n := d.executeCount(); n != 0 {
		t.Fatalf("expected 0 Execute calls on stale ref, got %d", n)
	}
}

func TestSessionAmbiguousSelectorZeroExecute(t *testing.T) {
	d := newFakeDriver(sampleObs(
		rawButton("com.example:id/a", "Buy", "h1", driver.Bounds{10, 10, 210, 90}),
		rawButton("com.example:id/b", "Buy", "h2", driver.Bounds{10, 110, 210, 190}),
	))
	s := New("sess_ambig", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())

	_, _, err := s.Do(context.Background(), action.Action{
		Op: action.OpTap,
		Target: &action.Target{
			Selector: &selector.Selector{
				Atom: selector.Atom{Role: "button", Text: &selector.TextMatch{Value: "Buy"}},
			},
		},
	}, allowExample)
	if got := errcode.CodeOf(err); got != errcode.AmbiguousSelector {
		t.Fatalf("got %s (%v), want AMBIGUOUS_SELECTOR", got, err)
	}
	if n := d.executeCount(); n != 0 {
		t.Fatalf("expected 0 Execute calls on ambiguous selector, got %d", n)
	}
}

func TestSessionSerializationBusy(t *testing.T) {
	d := newFakeDriver(sampleObs(rawButton("com.example:id/go", "Go", "h1", driver.Bounds{10, 10, 210, 90})))
	started := make(chan struct{})
	release := make(chan struct{})
	d.executeHook = func(_ context.Context, _ driver.ResolvedAction) (driver.ActionResult, error) {
		close(started)
		<-release
		return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
	}

	s := New("sess_busy", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())

	act := action.Action{
		Op: action.OpTap,
		Target: &action.Target{
			Selector: &selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/go"}},
		},
	}

	var wg sync.WaitGroup
	wg.Add(1)
	var firstErr error
	go func() {
		defer wg.Done()
		_, _, firstErr = s.Do(context.Background(), act, allowExample)
	}()

	<-started
	// Second concurrent Do must fail with SESSION_BUSY after ~100ms.
	_, _, secondErr := s.Do(context.Background(), act, allowExample)
	close(release)
	wg.Wait()

	if firstErr != nil {
		t.Fatalf("first Do failed: %v", firstErr)
	}
	if got := errcode.CodeOf(secondErr); got != errcode.SessionBusy {
		t.Fatalf("second Do got %s (%v), want SESSION_BUSY", got, secondErr)
	}
	if n := d.executeCount(); n != 1 {
		t.Fatalf("expected exactly 1 Execute call, got %d", n)
	}
}

func TestSessionInvalidatesAfterFailedExecute(t *testing.T) {
	d := newFakeDriver(sampleObs(rawButton("com.example:id/go", "Go", "h1", driver.Bounds{10, 10, 210, 90})))
	d.executeHook = func(_ context.Context, _ driver.ResolvedAction) (driver.ActionResult, error) {
		return driver.ActionResult{Outcome: driver.OutcomeFailed}, errors.New("transport dropped")
	}

	s := New("sess_fail", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())

	snap, err := s.Observe(context.Background())
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	ref := snap.Elements[0].Ref

	_, _, err = s.Do(context.Background(), action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Ref: ref},
	}, allowExample)
	if err == nil {
		t.Fatalf("expected execute error, got nil")
	}
	if d.executeCount() != 1 {
		t.Fatalf("expected 1 execute call, got %d", d.executeCount())
	}

	// Refs from before the attempted dispatch must be invalidated even though Execute errored.
	if _, _, err := s.Store.Resolve(ref); errcode.CodeOf(err) != errcode.StaleReference {
		t.Fatalf("expected STALE_REFERENCE after failed Execute, got %v", err)
	}
	d.executeHook = nil
	_, _, err = s.Do(context.Background(), action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Ref: ref},
	}, allowExample)
	if got := errcode.CodeOf(err); got != errcode.StaleReference {
		t.Fatalf("second Do with invalidated ref: got %s (%v), want STALE_REFERENCE", got, err)
	}
	if d.executeCount() != 1 {
		t.Fatalf("expected no second Execute call, got %d", d.executeCount())
	}
}

func TestSessionIdleExpiryAndRenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Fake time: the 80 ms idle timer and the sleeps below run on the bubble's clock, so load cannot reorder them.
		d := newFakeDriver(sampleObs(rawButton("com.example:id/go", "Go", "h1", driver.Bounds{10, 10, 210, 90})))
		s := New("sess_idle", d, redact.Policy{}, 80*time.Millisecond)

		// Renew halfway through.
		time.Sleep(45 * time.Millisecond)
		if _, err := s.Observe(context.Background()); err != nil {
			t.Fatalf("observe to renew idle timer: %v", err)
		}
		time.Sleep(45 * time.Millisecond)
		synctest.Wait()
		if s.Closed() {
			t.Fatalf("session closed too early despite renewal")
		}

		// Now let it expire: 80 ms after the renewal (45 ms of it already passed).
		time.Sleep(40 * time.Millisecond)
		synctest.Wait()
		if !s.Closed() {
			t.Fatalf("session did not close after idle timeout")
		}
		if d.closeCount() != 1 {
			t.Fatalf("driver Close count = %d, want 1", d.closeCount())
		}
		if _, err := s.Observe(context.Background()); errcode.CodeOf(err) != errcode.SessionNotFound {
			t.Fatalf("observe after close: got %v, want SESSION_NOT_FOUND", err)
		}
	})
}
