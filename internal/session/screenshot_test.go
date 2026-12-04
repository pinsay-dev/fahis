package session

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

func TestScreenshotsOnClosedSession(t *testing.T) {
	s := New("sess_shot_closed", newFakeDriver(sampleObs()), redact.Policy{}, time.Minute)
	if err := s.Close(context.Background()); err != nil {
		t.Fatalf("close: %v", err)
	}
	_, err := s.Screenshot(context.Background())
	if e, ok := errcode.As(err); !ok || e.Code != errcode.SessionNotFound {
		t.Errorf("Screenshot on a closed session: %v", err)
	}
	called := false
	_, _, err = s.MaskedScreenshot(context.Background(), func(p []byte, b, a *snapshot.Snapshot) ([]byte, error) {
		called = true
		return p, nil
	})
	if e, ok := errcode.As(err); !ok || e.Code != errcode.SessionNotFound {
		t.Errorf("MaskedScreenshot on a closed session: %v", err)
	}
	if called {
		t.Error("mask ran on a closed session")
	}
}

func TestObserveWaitsForMaskedScreenshot(t *testing.T) {
	d := newFakeDriver(sampleObs())
	entered, release := make(chan struct{}), make(chan struct{})
	var holding, observedDuringHold atomic.Bool
	d.shotHook = func(context.Context) (driver.Image, error) {
		holding.Store(true) // the session's own observe before the shot does not count
		close(entered)
		<-release
		return driver.Image{PNG: []byte("x")}, nil
	}
	d.observeHook = func(context.Context) (driver.RawObservation, error) {
		if holding.Load() {
			observedDuringHold.Store(true)
		}
		return sampleObs(), nil
	}
	s := New("sess_shot_order", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())
	// Deferred after Close so it runs first: a failing test never leaves the hooked screenshot holding the
	// session while Close waits for it (T103).
	releaseShot := sync.OnceFunc(func() { holding.Store(false); close(release) })
	defer releaseShot()

	done := make(chan error, 1)
	go func() {
		_, _, err := s.MaskedScreenshot(context.Background(), func(p []byte, b, a *snapshot.Snapshot) ([]byte, error) { return p, nil })
		done <- err
	}()
	<-entered

	// While the masked screenshot holds the session, an Observe must not reach the driver: it either waits or
	// returns SESSION_BUSY. Either way the driver's observe count during the hold is what is checked, not a timer.
	observed := make(chan error, 1)
	go func() {
		_, err := s.Observe(context.Background())
		observed <- err
	}()
	var holdErr error
	holdReturned := false
	select {
	case holdErr = <-observed:
		holdReturned = true
	case <-time.After(2 * busyTimeout):
	}
	if observedDuringHold.Load() {
		t.Fatal("Observe reached the driver while a masked screenshot was in progress")
	}
	if holdReturned && errcode.CodeOf(holdErr) != errcode.SessionBusy {
		t.Fatalf("Observe during the masked screenshot returned %v, want SESSION_BUSY", holdErr)
	}
	releaseShot()
	if err := <-done; err != nil {
		t.Fatalf("masked screenshot: %v", err)
	}
	if !holdReturned {
		select {
		case <-observed:
		case <-time.After(5 * time.Second):
			t.Fatal("the waiting Observe never finished after the masked screenshot")
		}
	}
	if _, err := s.Observe(context.Background()); err != nil {
		t.Fatalf("Observe after the masked screenshot: %v", err)
	}
	if observedDuringHold.Load() {
		t.Fatal("Observe reached the driver while a masked screenshot was in progress")
	}
}
