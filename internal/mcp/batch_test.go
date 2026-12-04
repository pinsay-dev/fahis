package mcp

import (
	"encoding/json"
	"testing"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func sel(text string) map[string]any {
	return map[string]any{"selector": map[string]any{"text": map[string]any{"value": text}}}
}

func tapNext() map[string]any { return map[string]any{"op": "tap", "target": sel("Next")} }
func assertWelcome() map[string]any {
	return map[string]any{"op": "assert", "predicate": map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Welcome"}}}}
}
func fillName() map[string]any {
	return map[string]any{"op": "fill", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/name"}}, "text": "Ali"}
}

func batchArgs(id, rid string, actions ...any) map[string]any {
	return map[string]any{"sessionId": id, "requestId": rid, "actions": actions}
}

func TestBatchSuccess(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	data := h.mustOK("execute_batch", batchArgs(id, "b1", tapNext(), fillName(), assertWelcome()))
	var d struct {
		CompletedCount int `json:"completedCount"`
		Results        []struct {
			Index int             `json:"index"`
			Op    string          `json:"op"`
			Check json.RawMessage `json:"check"`
		} `json:"results"`
		Snapshot map[string]any `json:"snapshot"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	if d.CompletedCount != 3 || len(d.Results) != 3 || d.Results[2].Op != "assert" || d.Results[2].Check == nil || d.Results[0].Check != nil {
		t.Fatalf("%+v", d)
	}
	if d.Snapshot["snapshotId"] == nil {
		t.Fatalf("no final snapshot: %v", d.Snapshot)
	}
	if n := h.op.last().executeCount(); n != 2 {
		t.Fatalf("dispatched %d, want 2", n)
	}
}

func TestBatchValidationFailureDispatchesNothing(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	launch := map[string]any{"op": "launch", "appId": "com.evil.app"}
	e := h.mustFail(h.call("execute_batch", batchArgs(id, "b1", tapNext(), tapNext(), launch)), "POLICY_DENIED")
	if e.FailedIndex == nil || *e.FailedIndex != 2 || e.CompletedCount == nil || *e.CompletedCount != 0 || e.Outcome != "not_started" {
		t.Fatalf("%+v", e)
	}
	if n := h.op.last().executeCount(); n != 0 {
		t.Fatalf("dispatched %d", n)
	}
}

func TestBatchRefAfterFirstMutationRejected(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	byRef := map[string]any{"op": "tap", "target": map[string]any{"ref": "snap_0001:3"}}
	e := h.mustFail(h.call("execute_batch", batchArgs(id, "b1", tapNext(), byRef)), "INVALID_INPUT")
	if e.FailedIndex == nil || *e.FailedIndex != 1 || e.Outcome != "not_started" {
		t.Fatalf("%+v", e)
	}
	if n := h.op.last().executeCount(); n != 0 {
		t.Fatalf("dispatched %d", n)
	}
}

func TestBatchExpectedSnapshotId(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, snap := h.start(nil)
	args := batchArgs(id, "b1", assertWelcome())
	args["expectedSnapshotId"] = "snap_0099"
	e := h.mustFail(h.call("execute_batch", args), "PRECONDITION_FAILED")
	if e.Outcome != "not_started" || e.CompletedCount == nil || *e.CompletedCount != 0 {
		t.Fatalf("%+v", e)
	}
	// The current snapshot, invalidated by a mutation, is refused too.
	cur := snap["snapshotId"].(string)
	ent, err := h.srv.reg.get(id, "A")
	if err != nil {
		t.Fatal(err)
	}
	ent.sess.Store.Invalidate("tap")
	args = batchArgs(id, "b2", assertWelcome())
	args["expectedSnapshotId"] = cur
	h.mustFail(h.call("execute_batch", args), "PRECONDITION_FAILED")
	// A valid current snapshot passes.
	next, _ := ent.sess.Observe(h.ctx("A"))
	args = batchArgs(id, "b3", assertWelcome())
	args["expectedSnapshotId"] = next.SnapshotID
	h.mustOK("execute_batch", args)
}

func TestBatchFailedPrecondition(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	args := batchArgs(id, "b1", tapNext())
	args["preconditions"] = []any{
		map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Welcome"}}},
		map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Nowhere"}}},
	}
	e := h.mustFail(h.call("execute_batch", args), "PRECONDITION_FAILED")
	if e.FailedIndex == nil || *e.FailedIndex != 1 || *e.CompletedCount != 0 || e.Outcome != "not_started" {
		t.Fatalf("%+v", e)
	}
	if n := h.op.last().executeCount(); n != 0 {
		t.Fatalf("dispatched %d", n)
	}
}

func TestBatchSecretEnvNotAllowed(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	fill := map[string]any{"op": "fill", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/name"}}, "secretEnv": "FAHIS_NOT_ALLOWED"}
	e := h.mustFail(h.call("execute_batch", batchArgs(id, "b1", fill)), "POLICY_DENIED")
	if e.FailedIndex == nil || *e.FailedIndex != 0 {
		t.Fatalf("%+v", e)
	}
	if n := h.op.last().executeCount(); n != 0 {
		t.Fatalf("dispatched %d", n)
	}
}

// The MCP input schema learns "arguments" in T423, so this calls validateBatch directly: the policy check must
// refuse a launch argument secretEnv before any driver call.
func TestBatchLaunchArgumentSecretEnvNotAllowed(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	in := &batchInput{SessionID: id, Actions: []action.Action{{Op: action.OpLaunch, AppID: "dev.pinsay.fahis.demo",
		Arguments: map[string]action.LaunchArg{"tok": action.SecretArg("NOT_ALLOWED")}}}}
	i, err := h.srv.validateBatch(in)
	if i != 0 || errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("index=%d err=%v", i, err)
	}
	if n := h.op.last().executeCount(); n != 0 {
		t.Fatalf("dispatched %d", n)
	}
}

func TestBatchStopsAtFirstFailure(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	missing := map[string]any{"op": "tap", "target": sel("Nowhere")}
	e := h.mustFail(h.call("execute_batch", batchArgs(id, "b1", tapNext(), missing, tapNext())), "ELEMENT_NOT_FOUND")
	if e.FailedIndex == nil || *e.FailedIndex != 1 || e.CompletedCount == nil || *e.CompletedCount != 1 || e.SnapshotID == "" {
		t.Fatalf("%+v", e)
	}
	if n := h.op.last().executeCount(); n != 1 {
		t.Fatalf("dispatched %d, want 1", n)
	}
}

func TestBatchUnknownOutcomeStaysUnknown(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	h.op.last().outcome = "unknown"
	args := batchArgs(id, "b1", tapNext(), tapNext())
	first := h.call("execute_batch", args)
	e := h.mustFail(first, "UNCERTAIN_OUTCOME")
	if e.Outcome != "unknown" || *e.FailedIndex != 0 || *e.CompletedCount != 0 {
		t.Fatalf("%+v", e)
	}
	// The same request again returns the same envelope and never dispatches again.
	again := h.call("execute_batch", args)
	if string(mustJSON(t, first)) != string(mustJSON(t, again)) {
		t.Fatalf("repeat differs:\n%s\n%s", mustJSON(t, first), mustJSON(t, again))
	}
	if n := h.op.last().executeCount(); n != 1 {
		t.Fatalf("dispatched %d, want 1", n)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBatchWaitRow(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	wait := map[string]any{"op": "wait", "timeoutMs": 500, "predicate": assertWelcome()["predicate"]}
	data := h.mustOK("execute_batch", batchArgs(id, "b1", wait))
	var d struct {
		Results []struct {
			Op    string `json:"op"`
			Check struct {
				Passed bool `json:"passed"`
			} `json:"check"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &d); err != nil || len(d.Results) != 1 || d.Results[0].Op != "wait" || !d.Results[0].Check.Passed {
		t.Fatalf("%v %s", err, data)
	}
}

// Initial-snapshot refs stay usable up to the first mutation, also after preconditions or a leading assert/wait
// (SPEC §10.4; review B3).
func TestBatchInitialRefAfterPreconditionsAndAssert(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, snap := h.start(nil)
	snapID, _ := snap["snapshotId"].(string)
	byRef := map[string]any{"op": "tap", "target": map[string]any{"ref": snapID + ":3"}}

	args := batchArgs(id, "b1", byRef)
	args["expectedSnapshotId"] = snapID
	args["preconditions"] = []any{
		map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Welcome"}}},
	}
	h.mustOK("execute_batch", args)
	if n := h.op.last().executeCount(); n != 1 {
		t.Fatalf("dispatched %d, want 1", n)
	}

	id2, snap2 := h.start(nil)
	snapID2, _ := snap2["snapshotId"].(string)
	byRef2 := map[string]any{"op": "tap", "target": map[string]any{"ref": snapID2 + ":3"}}
	h.mustOK("execute_batch", batchArgs(id2, "b2", assertWelcome(), byRef2))
	if n := h.op.last().executeCount(); n != 1 {
		t.Fatalf("dispatched %d after [assert, tap(ref)], want 1", n)
	}
}
