package mcp

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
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
		t.Run(name, func(t *testing.T) {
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
		})
	}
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
	t.Run("app in front", func(t *testing.T) { check(t, newHarness(t, formScene(), nil), absentPred()) })
	t.Run("allowed app", func(t *testing.T) {
		check(t, newHarness(t, foreignScene, func(c *Config) { c.Config.AllowedApps = append(c.Config.AllowedApps, launcherApp) }), absentPred())
	})
	t.Run("presence on another app", func(t *testing.T) { check(t, newHarness(t, foreignScene, nil), presencePred()) })
}

// The app comes back to the front within the wait: the absence is judged on its screen and passes.
func TestMCPAbsenceWaitAppComesBack(t *testing.T) {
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
}
