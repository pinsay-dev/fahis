package session

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
)

const outcomeSecret = "s3cr3t-outcome-4410"

// tapOnce opens a session over one button, makes exec the driver's Execute and afterObserve the result of every
// Observe after it, taps the button, and returns the error of the tap.
func tapOnce(t *testing.T, exec func() (driver.ActionResult, error), afterObserve error) error {
	t.Helper()
	d := newFakeDriver(sampleObs(rawButton("com.example:id/go", "Go", "h1", driver.Bounds{10, 10, 210, 90})))
	var dispatched atomic.Bool
	obs := d.obs
	d.observeHook = func(context.Context) (driver.RawObservation, error) {
		if dispatched.Load() && afterObserve != nil {
			return driver.RawObservation{}, afterObserve
		}
		return obs, nil
	}
	d.executeHook = func(context.Context, driver.ResolvedAction) (driver.ActionResult, error) {
		dispatched.Store(true)
		if exec == nil {
			return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
		}
		return exec()
	}
	s := New("sess_outcome", d, redact.Policy{SecretValues: []string{outcomeSecret}}, time.Minute)
	defer s.Close(context.Background())
	_, _, err := s.Do(context.Background(), action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Selector: &selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/go"}}},
	}, allowExample)
	if d.executeCount() != 1 {
		t.Fatalf("executed %d times, want 1", d.executeCount())
	}
	return err
}

func wantOutcome(t *testing.T, err error, code errcode.Code, outcome errcode.Outcome) {
	t.Helper()
	ec, ok := errcode.As(err)
	if !ok {
		t.Fatalf("error %v (%T) carries no code", err, err)
	}
	if ec.Code != code || ec.Outcome != outcome {
		t.Fatalf("error %s outcome %q, want %s outcome %q", ec.Code, ec.Outcome, code, outcome)
	}
	if strings.Contains(err.Error(), outcomeSecret) {
		t.Fatalf("error leaks the secret: %v", err)
	}
}

// Once Driver.Execute was called, no error leaving the session says not_started (review B1).
func TestDoAfterDispatchIsNeverNotStarted(t *testing.T) {
	t.Run("uncoded execute error", func(t *testing.T) {
		err := tapOnce(t, func() (driver.ActionResult, error) {
			return driver.ActionResult{Outcome: driver.OutcomeFailed}, errors.New("transport dropped near " + outcomeSecret)
		}, nil)
		wantOutcome(t, err, errcode.DriverError, errcode.Unknown)
	})
	t.Run("coded execute error with unknown result", func(t *testing.T) {
		err := tapOnce(t, func() (driver.ActionResult, error) {
			return driver.ActionResult{Outcome: driver.OutcomeUnknown}, errcode.New(errcode.SessionBusy, "device busy")
		}, nil)
		wantOutcome(t, err, errcode.SessionBusy, errcode.Unknown)
	})
	t.Run("coded execute error with confirmed result", func(t *testing.T) {
		err := tapOnce(t, func() (driver.ActionResult, error) {
			return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, errcode.New(errcode.DriverError, "late failure")
		}, nil)
		wantOutcome(t, err, errcode.DriverError, errcode.Unknown)
	})
	t.Run("coded execute refusal with no result keeps not_started", func(t *testing.T) {
		err := tapOnce(t, func() (driver.ActionResult, error) {
			return driver.ActionResult{}, errcode.New(errcode.UnsupportedCapability, "refused before dispatch")
		}, nil)
		wantOutcome(t, err, errcode.UnsupportedCapability, errcode.NotStarted)
	})
	t.Run("coded execute refusal with a dispatch time but no outcome keeps not_started", func(t *testing.T) {
		// T101: the Android IME fill whose first focused read fails returns no outcome and a not_started error.
		err := tapOnce(t, func() (driver.ActionResult, error) {
			return driver.ActionResult{InputMode: "ime", DispatchedAt: time.Now()},
				errcode.New(errcode.DriverError, "focused attribute unreadable")
		}, nil)
		wantOutcome(t, err, errcode.DriverError, errcode.NotStarted)
	})
	t.Run("coded execute error with failed result is a known failure", func(t *testing.T) {
		// Android: a UIA2 error mapped with the default outcome while the action result says failed (review fix B1).
		err := tapOnce(t, func() (driver.ActionResult, error) {
			return driver.ActionResult{Outcome: driver.OutcomeFailed}, errcode.New(errcode.DriverError, "uia2 refused near "+outcomeSecret)
		}, nil)
		wantOutcome(t, err, errcode.DriverError, errcode.Failed)
	})
	t.Run("coded failed execute error with failed result stays failed", func(t *testing.T) {
		err := tapOnce(t, func() (driver.ActionResult, error) {
			return driver.ActionResult{Outcome: driver.OutcomeFailed},
				errcode.New(errcode.InputVerificationUnavailable, "read-back mismatch").WithOutcome(errcode.Failed)
		}, nil)
		wantOutcome(t, err, errcode.InputVerificationUnavailable, errcode.Failed)
	})
	t.Run("coded unknown execute error with failed result stays unknown", func(t *testing.T) {
		err := tapOnce(t, func() (driver.ActionResult, error) {
			return driver.ActionResult{Outcome: driver.OutcomeFailed}, errcode.New(errcode.DriverError, "lost").WithOutcome(errcode.Unknown)
		}, nil)
		wantOutcome(t, err, errcode.DriverError, errcode.Unknown)
	})
	t.Run("uncoded post-action observe failure", func(t *testing.T) {
		err := tapOnce(t, nil, errors.New("hierarchy read failed near "+outcomeSecret))
		wantOutcome(t, err, errcode.DriverError, errcode.Unknown)
	})
	t.Run("coded post-action observe failure", func(t *testing.T) {
		err := tapOnce(t, nil, errcode.New(errcode.ResourceLimit, "hierarchy too large: "+outcomeSecret))
		wantOutcome(t, err, errcode.ResourceLimit, errcode.Unknown)
	})
}
