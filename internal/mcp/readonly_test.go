package mcp

import "testing"

func readOnly(c *Config) { c.ReadOnly = true }

func TestReadOnlyStartSessionRequiresNoLaunch(t *testing.T) {
	h := newHarness(t, formScene(), readOnly)
	e := h.mustFail(h.call("start_session", map[string]any{"requestId": "r1", "target": "tv"}), "INVALID_INPUT")
	if e.Message != "read-only mode requires launch:false" || e.Outcome != "not_started" {
		t.Fatalf("%+v", e)
	}
	h.mustFail(h.call("start_session", map[string]any{"requestId": "r2", "target": "tv", "launch": true}), "INVALID_INPUT")
	if len(h.op.opts) != 0 {
		t.Fatal("the opener was called")
	}
	h.start(map[string]any{"launch": false})
	if len(h.op.opts) != 1 || !h.op.opts[0].ReadOnly || h.op.opts[0].Launch {
		t.Fatalf("%+v", h.op.opts)
	}
}

func TestReadOnlyRejectsMutationsAndExports(t *testing.T) {
	h := newHarness(t, formScene(), readOnly)
	id, _ := h.start(map[string]any{"launch": false})
	e := h.mustFail(h.call("press_dpad", map[string]any{"sessionId": id, "requestId": "p", "key": "UP"}), "POLICY_DENIED")
	if e.Outcome != "not_started" {
		t.Fatalf("%+v", e)
	}
	e = h.mustFail(h.call("execute_batch", batchArgs(id, "b1", assertWelcome(), tapNext())), "POLICY_DENIED")
	if e.FailedIndex == nil || *e.FailedIndex != 1 || *e.CompletedCount != 0 {
		t.Fatalf("%+v", e)
	}
	h.mustFail(h.call("save_test", map[string]any{"sessionId": id, "requestId": "s", "path": "t.yaml", "name": "t"}), "POLICY_DENIED")
	if n := h.op.last().executeCount(); n != 0 {
		t.Fatalf("dispatched %d", n)
	}
}

func TestReadOnlyAllowsObservationWaitsAndAssertions(t *testing.T) {
	h := newHarness(t, formScene(), readOnly)
	id, _ := h.start(map[string]any{"launch": false})
	h.mustOK("get_screen", map[string]any{"sessionId": id})
	h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": assertWelcome()["predicate"]})
	h.mustOK("execute_batch", batchArgs(id, "b1", assertWelcome(),
		map[string]any{"op": "wait", "timeoutMs": 500, "predicate": assertWelcome()["predicate"]}))
	h.mustOK("end_session", map[string]any{"sessionId": id})
}
