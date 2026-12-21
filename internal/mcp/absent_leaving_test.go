package mcp

import (
	"strings"
	"sync"
	"sync/atomic"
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
					h := newHarness(t, func() driver.RawObservation {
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

// The launch of start_session is an action too, and a stable absence wait keeps its own timeout.
func TestMCPAbsenceRightAfterStartSession(t *testing.T) {
	for _, tc := range []struct {
		name           string
		leaves, launch bool
	}{{"leaves", true, true}, {"stays", false, true}, {"no launch", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				h := newHarness(t, func() driver.RawObservation {
					o := formScene()()
					if tc.leaves && time.Since(start) >= 700*time.Millisecond {
						o = foreignScene()
					}
					o.Platform = driver.IOS
					return o
				}, nil)
				id, _ := h.start(map[string]any{"launch": tc.launch})
				e := h.call("wait_for", map[string]any{"sessionId": id, "predicate": absentPred(), "timeoutMs": 1000, "stableForMs": 500})
				if took := time.Since(start); tc.launch != (took >= session.AppLeaveWindow) {
					t.Fatalf("took %v", took)
				}
				if tc.leaves {
					h.mustFail(e, "PRECONDITION_FAILED")
				} else if !e.OK {
					t.Fatalf("%+v", e.Error)
				}
			})
		})
	}
}

// An action that ends while a check waits for the window opens a new window: the check waits for that one too.
func TestMCPAbsenceWaitsForAnActionDuringItsPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var second time.Time
		h := newHarness(t, func() driver.RawObservation {
			mu.Lock()
			defer mu.Unlock()
			o := formScene()()
			if !second.IsZero() && time.Since(second) >= 700*time.Millisecond {
				o = foreignScene()
			}
			o.Platform = driver.IOS
			return o
		}, nil)
		id, _ := h.start(nil)
		tap := func(req string) envelope {
			return h.call("execute_batch", map[string]any{"sessionId": id, "requestId": req, "actions": []any{
				map[string]any{"op": "tap", "target": map[string]any{"selector": map[string]any{"text": map[string]any{"value": "Next"}}}}}})
		}
		if e := tap("r1"); !e.OK {
			t.Fatalf("%+v", e.Error)
		}
		done := make(chan envelope)
		go func() {
			time.Sleep(session.AppLeaveWindow - 300*time.Millisecond)
			e := tap("r2")
			mu.Lock()
			second = time.Now()
			mu.Unlock()
			done <- e
		}()
		e := h.call("assert_state", map[string]any{"sessionId": id, "predicate": absentPred()})
		if t2 := <-done; !t2.OK {
			t.Fatalf("second tap: %+v", t2.Error)
		}
		h.mustFail(e, "PRECONDITION_FAILED")
	})
}

// The session is busy when the check reads again, after the batch's tap ran: the same request sent again gets the
// stored result, never a second tap.
func TestMCPBatchBusyAfterAnActionIsNotReplayed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var slow atomic.Bool
		h := newHarness(t, func() driver.RawObservation {
			if slow.Load() {
				time.Sleep(time.Second)
			}
			o := formScene()()
			o.Platform = driver.IOS
			return o
		}, nil)
		id, _ := h.start(nil)
		batch := batchArgs(id, "b1", tapNext(), map[string]any{"op": "assert", "predicate": absentPred()})
		done := make(chan envelope)
		go func() {
			time.Sleep(session.AppLeaveWindow - 100*time.Millisecond)
			slow.Store(true)
			done <- h.call("get_screen", map[string]any{"sessionId": id})
		}()
		e := h.mustFail(h.call("execute_batch", batch), "SESSION_BUSY")
		if o := <-done; !o.OK {
			t.Fatalf("get_screen: %+v", o.Error)
		}
		slow.Store(false)
		if e.Outcome != "unknown" || e.Retryable || e.CompletedCount == nil || *e.CompletedCount != 1 {
			t.Errorf("error %+v", e)
		}
		h.mustFail(h.call("execute_batch", batch), "SESSION_BUSY")
		if n := h.op.last().executeCount(); n != 1 {
			t.Fatalf("tapped %d times, want 1", n)
		}
	})
}
