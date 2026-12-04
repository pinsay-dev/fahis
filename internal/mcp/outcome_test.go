package mcp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/compiler"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// A mutation the driver dispatched is never journaled as not_started, whatever outcome its error carries (review B1).
func TestOutcomeOfDispatchedIsNeverNotStarted(t *testing.T) {
	notStarted := errcode.New(errcode.SessionBusy, "busy")
	cases := []struct {
		name string
		res  driver.ActionResult
		err  error
		want string
	}{
		{"coded not_started, confirmed result", driver.ActionResult{Outcome: driver.OutcomeConfirmed}, notStarted, compiler.OutcomeUncertain},
		{"coded not_started, unknown result", driver.ActionResult{Outcome: driver.OutcomeUnknown}, notStarted, compiler.OutcomeUncertain},
		{"coded not_started, no result", driver.ActionResult{}, notStarted, compiler.OutcomeNotStarted},
		{"coded unknown", driver.ActionResult{}, notStarted.WithOutcome(errcode.Unknown), compiler.OutcomeUncertain},
		{"coded failed", driver.ActionResult{Outcome: driver.OutcomeConfirmed}, notStarted.WithOutcome(errcode.Failed), compiler.OutcomeFailed},
		{"coded not_started, failed result", driver.ActionResult{Outcome: driver.OutcomeFailed}, notStarted, compiler.OutcomeFailed},
		{"uncoded", driver.ActionResult{}, errors.New("EOF"), compiler.OutcomeUncertain},
	}
	for _, c := range cases {
		if got, _ := outcomeOf(c.res, c.err); got != c.want {
			t.Errorf("%s: outcome %q, want %q", c.name, got, c.want)
		}
	}
}

// press_dpad whose key press was delivered but whose screen could not be read afterwards reports an unknown,
// non-retryable outcome and journals the press as uncertain (review B1).
func TestPressDPadObserveFailureAfterDispatchIsUnknown(t *testing.T) {
	for _, tc := range []struct {
		name     string
		observe  error
		wantCode string
	}{
		{"coded retryable", errcode.New(errcode.SessionBusy, "device busy"), "SESSION_BUSY"},
		{"uncoded", errors.New("connection reset"), "DRIVER_ERROR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := projectHarness(t, nil)
			id, _ := h.start(nil)
			drv := h.op.last()
			drv.onExecute = func(driver.ResolvedAction) {
				drv.mu.Lock()
				drv.observeErr = tc.observe
				drv.mu.Unlock()
			}
			e := h.mustFail(h.call("press_dpad", map[string]any{"sessionId": id, "requestId": "p1", "key": "DOWN"}), tc.wantCode)
			if e.Outcome != string(errcode.Unknown) || e.Retryable {
				t.Fatalf("error %+v: want outcome unknown, retryable false", e)
			}
			if len(drv.executed) != 1 {
				t.Fatalf("executed %d times", len(drv.executed))
			}
			entries, err := compiler.Open(journalPath(h, id))
			if err != nil {
				t.Fatal(err)
			}
			last := entries[len(entries)-1]
			if last.Kind != "action" || last.Outcome != compiler.OutcomeUncertain {
				t.Fatalf("journal entry %+v: want an uncertain action", last)
			}
		})
	}
}

// A tap the driver ran and reports failed, with an error carrying the default outcome (Android: a mapped UIA2
// error), comes back failed, is journaled failed and stays in the export for review (review fix B1, SPEC §12.2).
func TestFailedDispatchStaysInTheExport(t *testing.T) {
	h, root := projectHarness(t, nil)
	id, _ := h.start(nil)
	drv := h.op.last()
	drv.mu.Lock()
	drv.outcome, drv.executeErr = driver.OutcomeFailed, errcode.New(errcode.DriverError, "uia2 refused the tap")
	drv.mu.Unlock()
	tap := map[string]any{"op": "tap", "target": map[string]any{"selector": map[string]any{"role": "button", "text": map[string]any{"value": "Sign in"}}}}
	e := h.mustFail(h.call("execute_batch", batchArgs(id, "b1", tap)), "DRIVER_ERROR")
	if e.Outcome != string(errcode.Failed) || e.Retryable {
		t.Fatalf("error %+v: want outcome failed, retryable false", e)
	}
	drv.mu.Lock()
	drv.outcome, drv.executeErr = "", nil
	drv.mu.Unlock()
	h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Sign in"}}}})

	env := h.call("save_test", map[string]any{"sessionId": id, "requestId": "s", "path": "f.fahis.yaml", "name": "F"})
	if !env.OK {
		t.Fatalf("%+v", env.Error)
	}
	if strings.Contains(string(env.Data), `"status":"validated"`) || strings.Contains(string(env.Data), "not_started") {
		t.Fatalf("a failed mutation must not export as validated or be dropped as not started: %s", env.Data)
	}
	data, err := os.ReadFile(filepath.Join(root, "f.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "tap") {
		t.Fatalf("the failed tap is missing from the export:\n%s", data)
	}
}
