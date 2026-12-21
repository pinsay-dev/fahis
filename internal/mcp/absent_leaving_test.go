package mcp

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/session"
)

// On iOS the app is still named in front for a moment after the tap that left it: an absence checked in that moment
// passed. Every MCP absence check reads the screen again once the window has ended.
func TestMCPAbsenceRightAfterLeavingTheApp(t *testing.T) {
	calls := map[string]func(h *harness, id string) envelope{
		"assert_state": func(h *harness, id string) envelope {
			return h.call("assert_state", map[string]any{"sessionId": id, "predicate": absentPred()})
		},
		"wait_for": func(h *harness, id string) envelope {
			return h.call("wait_for", map[string]any{"sessionId": id, "predicate": absentPred(), "timeoutMs": 100, "pollMs": 50})
		},
		"batch assert": func(h *harness, id string) envelope {
			return h.call("execute_batch", map[string]any{"sessionId": id, "requestId": "r2", "actions": []any{map[string]any{"op": "assert", "predicate": countZeroPred()}}})
		},
		"batch wait": func(h *harness, id string) envelope {
			return h.call("execute_batch", map[string]any{"sessionId": id, "requestId": "r2", "actions": []any{map[string]any{"op": "wait", "predicate": absentPred(), "timeoutMs": 100}}})
		},
		"batch precondition": func(h *harness, id string) envelope {
			return h.call("execute_batch", map[string]any{"sessionId": id, "requestId": "r2", "preconditions": []any{presencePred(), absentPred()},
				"actions": []any{map[string]any{"op": "assert", "predicate": presencePred()}}})
		},
	}
	for name, call := range calls {
		for _, tc := range []struct {
			name     string
			platform driver.Platform
			leaves   bool
		}{{"ios leaves", driver.IOS, true}, {"ios stays", driver.IOS, false}, {"android stays", driver.Android, false}} {
			t.Run(name+" "+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					var tapped time.Time
					var h *harness
					h = newHarness(t, func() driver.RawObservation {
						o := formScene()()
						if tc.leaves && !tapped.IsZero() && time.Since(tapped) >= 700*time.Millisecond {
							o = foreignScene()
						}
						o.Platform = tc.platform
						return o
					}, nil)
					id, _ := h.start(nil)
					h.mustOK("execute_batch", map[string]any{"sessionId": id, "requestId": "r1", "actions": []any{
						map[string]any{"op": "tap", "target": map[string]any{"selector": map[string]any{"text": map[string]any{"value": "Next"}}}}}})
					tapped = time.Now()
					e := call(h, id)
					took := time.Since(tapped)
					if tc.leaves {
						if b := h.mustFail(e, "PRECONDITION_FAILED"); !strings.Contains(b.Message, "not in front (in front: "+launcherApp) {
							t.Fatalf("error %+v", b)
						}
					} else if !e.OK {
						t.Fatalf("%+v", e)
					}
					if late := took >= session.AppLeaveWindow; late != (tc.platform == driver.IOS) {
						t.Fatalf("took %v", took)
					}
				})
			})
		}
	}
}
