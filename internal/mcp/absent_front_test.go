package mcp

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/session"
)

// Follow-up I of ASR-02: MCP's assert_state, wait_for and execute_batch (assert, wait, preconditions) judged an
// absence on whatever app was in front, so an agent saw "absent: passed" on the launcher after the app crashed.
// Fix 2's rule applies: an absence (absent, count 0) is only judged on the screen of the session's app or an allowed
// app; elsewhere it fails PRECONDITION_FAILED.

const launcherApp = "com.android.launcher3"

// foreignScene is the launcher in front, with a "Welcome" text that a presence check finds.
func foreignScene() driver.RawObservation {
	o := rawBase(rawRoot(&driver.RawNode{Class: "android.widget.TextView", Package: launcherApp, Text: "Welcome",
		Bounds: driver.Bounds{80, 200, 1000, 300}, Enabled: true, Displayed: bptr(true)}))
	o.AppID = launcherApp
	o.Root.Package = launcherApp
	return o
}

func absentPred() map[string]any {
	return map[string]any{"kind": "absent", "selector": map[string]any{"text": map[string]any{"value": "Nothing here"}}}
}

func countZeroPred() map[string]any {
	return map[string]any{"kind": "count", "expected": 0, "selector": map[string]any{"text": map[string]any{"value": "Nothing here"}}}
}

func presencePred() map[string]any {
	return map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Welcome"}}}
}

func wantForeign(t *testing.T, e *errBody) {
	t.Helper()
	if !strings.Contains(e.Message, "not in front") || !strings.Contains(e.Message, launcherApp) {
		t.Fatalf("error %+v", e)
	}
}

func TestMCPAbsenceFailsOnForeignApp(t *testing.T) {
	for name, pred := range map[string]map[string]any{"absent": absentPred(), "count 0": countZeroPred()} {
		t.Run(name, func(t *testing.T) { synctest.Test(t, func(t *testing.T) { foreignChecks(t, name, pred) }) })
	}
}

func foreignChecks(t *testing.T, name string, pred map[string]any) {
	h := newHarness(t, foreignScene, nil)
	id, _ := h.start(nil)
	wantForeign(t, h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": pred}), "PRECONDITION_FAILED"))
	e := h.mustFail(h.call("wait_for", map[string]any{"sessionId": id, "predicate": pred, "timeoutMs": 150, "pollMs": 50}), "PRECONDITION_FAILED")
	wantForeign(t, e)
	if e.SnapshotID == "" {
		t.Errorf("no snapshotId: %+v", e)
	}
	for _, a := range []map[string]any{
		{"op": "assert", "predicate": pred},
		{"op": "wait", "predicate": pred, "timeoutMs": 150},
	} {
		wantForeign(t, h.mustFail(h.call("execute_batch", map[string]any{"sessionId": id, "requestId": "r-" + a["op"].(string) + name,
			"actions": []any{a}}), "PRECONDITION_FAILED"))
	}
	wantForeign(t, h.mustFail(h.call("execute_batch", map[string]any{"sessionId": id, "requestId": "r-pre-" + name,
		"preconditions": []any{pred}, "actions": []any{map[string]any{"op": "assert", "predicate": presencePred()}}}), "PRECONDITION_FAILED"))
}

// Controls: the session's app in front, an allowed app in front, and a presence check on another app keep today's
// results.
func TestMCPAbsenceControls(t *testing.T) {
	check := func(t *testing.T, h *harness, pred map[string]any) {
		t.Helper()
		id, _ := h.start(nil)
		h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": pred})
		h.mustOK("wait_for", map[string]any{"sessionId": id, "predicate": pred, "timeoutMs": 150, "pollMs": 50})
		h.mustOK("execute_batch", map[string]any{"sessionId": id, "requestId": "r-ok", "preconditions": []any{pred},
			"actions": []any{map[string]any{"op": "assert", "predicate": pred}, map[string]any{"op": "wait", "predicate": pred, "timeoutMs": 150}}})
	}
	virtual := func(f func(t *testing.T)) func(t *testing.T) { return func(t *testing.T) { synctest.Test(t, f) } }
	t.Run("app in front", virtual(func(t *testing.T) { check(t, newHarness(t, formScene(), nil), absentPred()) }))
	t.Run("allowed app", virtual(func(t *testing.T) {
		check(t, newHarness(t, foreignScene, func(c *Config) { c.Config.AllowedApps = append(c.Config.AllowedApps, launcherApp) }), absentPred())
	}))
	t.Run("presence on another app", virtual(func(t *testing.T) { check(t, newHarness(t, foreignScene, nil), presencePred()) }))
}

// The app comes back to the front within the wait: the absence is judged on its screen and passes. On virtual time
// (synctest), so slow scheduling cannot end the wait on the foreign polls.
func TestMCPAbsenceWaitAppComesBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var n atomic.Int32
		app := formScene()
		h := newHarness(t, func() driver.RawObservation {
			if n.Add(1) <= 3 { // start_session's read and the first two polls
				return foreignScene()
			}
			return app()
		}, nil)
		id, _ := h.start(nil)
		h.mustOK("wait_for", map[string]any{"sessionId": id, "predicate": absentPred(), "timeoutMs": 2000, "pollMs": 50})
		if n.Load() < 4 {
			t.Fatalf("observations = %d, want the app's screen after the foreign ones", n.Load())
		}
	})
}

// crashScene is the app's own screen with a crash the driver saw (Android brought back an earlier screen).
func crashScene() driver.RawObservation {
	o := formScene()()
	o.AppCrash = "process 7 ended"
	return o
}

// changedScene is the app's own screen after a process change with no crash logged (an app that restarted itself).
func changedScene() driver.RawObservation {
	o := formScene()()
	o.AppCrash, o.AppProcessChanged = "process 7 ended; Android restarted the app as process 8; no crash in the device's crash log", true
	return o
}

// B4: an absence check after such a change fails at once, worded as a process change.
func TestMCPAbsenceOnProcessChanged(t *testing.T) {
	h := newHarness(t, changedScene, nil)
	id, _ := h.start(nil)
	e := h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": absentPred()}), "PRECONDITION_FAILED")
	if !strings.Contains(e.Message, "the app under test's process changed (process 7 ended;") || strings.Contains(e.Message, "crashed") {
		t.Fatalf("error %+v", e)
	}
}

// Review 3: a crash fails an absence check at once and keeps the crash screen's snapshot id, in every tool. On
// virtual time, each call reads the screen once and no time passes: a wait that kept polling the crash screen until
// its timeout would fail the same way, only later.
func TestMCPAbsenceOnCrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var n atomic.Int32
		h := newHarness(t, func() driver.RawObservation { n.Add(1); return crashScene() }, nil)
		id, _ := h.start(nil)
		for _, call := range []func() envelope{
			func() envelope {
				return h.call("assert_state", map[string]any{"sessionId": id, "predicate": absentPred()})
			},
			func() envelope {
				return h.call("wait_for", map[string]any{"sessionId": id, "predicate": absentPred(), "timeoutMs": 2000, "pollMs": 50})
			},
			func() envelope {
				return h.call("execute_batch", map[string]any{"sessionId": id, "requestId": "r-crash", "actions": []any{map[string]any{"op": "wait", "predicate": absentPred(), "timeoutMs": 2000}}})
			},
		} {
			before, start := n.Load(), time.Now()
			e := h.mustFail(call(), "PRECONDITION_FAILED")
			if !strings.Contains(e.Message, "crashed") || e.SnapshotID == "" {
				t.Fatalf("error %+v", e)
			}
			if reads, took := n.Load()-before, time.Since(start); reads != 1 || took != 0 {
				t.Fatalf("reads = %d, took %v; want 1 read and no time (fail at once)", reads, took)
			}
		}
		// A presence check on the crash screen is judged as before.
		h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": presencePred()})
	})
}

// Review 2: a wait whose context ends right after a read of another app's screen ends with the context's error,
// never the internal DRIVER_ERROR that marks that read.
func TestMCPAbsenceWaitCancelledOnForeignFrame(t *testing.T) {
	h := newHarness(t, foreignScene, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &fakeDriver{scene: func() driver.RawObservation { cancel(); return foreignScene() }}
	e := &entry{appID: "dev.pinsay.fahis.demo", sess: session.New("sess_x", d, redact.Policy{}, 0)}
	_, _, err := h.srv.absenceWait(ctx, e, assertion.Predicate{Kind: assertion.KindAbsent, Selector: selector.Selector{AccessibilityID: "nothing"}},
		assertion.WaitOptions{Timeout: 2 * time.Second})
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "another app") {
		t.Fatalf("err = %v", err)
	}
}

// Review 4: an invalid predicate is INVALID_INPUT on another app's screen too, as in wait_for and execute_batch.
func TestMCPAbsenceAssertInvalidPredicate(t *testing.T) {
	h := newHarness(t, foreignScene, nil)
	id, _ := h.start(nil)
	pred := map[string]any{"kind": "absent", "selector": map[string]any{"text": map[string]any{"regex": "["}}}
	h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": pred}), "INVALID_INPUT")
}

// Review 5: a session without an app id, and a screen whose app is unknown, are judged as before.
func TestMCPAbsenceUnknownApps(t *testing.T) {
	t.Run("screen app unknown", func(t *testing.T) {
		h := newHarness(t, func() driver.RawObservation { o := foreignScene(); o.AppID = ""; return o }, nil)
		id, _ := h.start(nil)
		h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": absentPred()})
	})
	t.Run("session app unknown", func(t *testing.T) {
		h := newHarness(t, foreignScene, nil)
		h.op.noAppID = true
		id, _ := h.start(nil)
		h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": absentPred()})
	})
}
