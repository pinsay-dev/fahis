package mcp

import (
	"sync"
	"testing"
	"time"

	gomcp "github.com/mark3labs/mcp-go/mcp"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func TestDedupDuplicateBatchDispatchesOnce(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	args := batchArgs(id, "b1", tapNext(), fillName())
	first := h.call("execute_batch", args)
	if !first.OK {
		t.Fatalf("%+v", first.Error)
	}
	second := h.call("execute_batch", args)
	if string(mustJSON(t, first)) != string(mustJSON(t, second)) {
		t.Fatalf("repeat differs:\n%s\n%s", mustJSON(t, first), mustJSON(t, second))
	}
	if n := h.op.last().executeCount(); n != 2 {
		t.Fatalf("dispatched %d, want 2 (one batch of two actions)", n)
	}
}

func TestDedupConcurrentDuplicateDispatchesOnce(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	drv := h.op.last()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	drv.mu.Lock()
	drv.onExecute = func(driver.ResolvedAction) {
		once.Do(func() { close(entered) })
		<-release
	}
	drv.mu.Unlock()

	args := batchArgs(id, "b1", tapNext())
	done := make(chan *gomcp.CallToolResult, 1)
	go func() {
		res, err := h.c.CallTool(h.ctx("A"), gomcp.CallToolRequest{Params: gomcp.CallToolParams{Name: "execute_batch", Arguments: args}})
		if err != nil {
			res = nil
		}
		done <- res
	}()
	<-entered
	e := h.mustFail(h.call("execute_batch", args), "SESSION_BUSY")
	if !e.Retryable || e.Outcome != "not_started" || e.Message != "request b1 is in progress" {
		t.Fatalf("%+v", e)
	}
	close(release)
	if res := <-done; res == nil || res.IsError {
		t.Fatalf("first call: %+v", res)
	}
	if again := h.call("execute_batch", args); !again.OK {
		t.Fatalf("%+v", again.Error)
	}
	if n := drv.executeCount(); n != 1 {
		t.Fatalf("dispatched %d, want 1", n)
	}
}

func TestDedupSameIDDifferentPayloadConflicts(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	h.mustOK("execute_batch", batchArgs(id, "b1", tapNext()))
	e := h.mustFail(h.call("execute_batch", batchArgs(id, "b1", tapNext(), tapNext())), "REQUEST_ID_CONFLICT")
	if e.Outcome != "not_started" || e.Retryable {
		t.Fatalf("%+v", e)
	}
	if n := h.op.last().executeCount(); n != 1 {
		t.Fatalf("dispatched %d, want 1", n)
	}
	// press_dpad shares the rule.
	h.mustOK("press_dpad", map[string]any{"sessionId": id, "requestId": "p1", "key": "UP"})
	h.mustFail(h.call("press_dpad", map[string]any{"sessionId": id, "requestId": "p1", "key": "DOWN"}), "REQUEST_ID_CONFLICT")
	// Key order in the payload does not matter.
	a := map[string]any{"sessionId": id, "requestId": "p2", "key": "UP", "repeat": 2}
	h.mustOK("press_dpad", a)
	h.mustOK("press_dpad", map[string]any{"repeat": 2, "key": "UP", "requestId": "p2", "sessionId": id})
	if n := h.op.last().executeCount(); n != 3 { // b1, p1, p2
		t.Fatalf("dispatched %d, want 3", n)
	}
}

func TestDedupRequestIDIsPerClient(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	a := h.callAs("A", "start_session", map[string]any{"requestId": "r", "target": "tv"})
	b := h.callAs("B", "start_session", map[string]any{"requestId": "r", "target": "tv"})
	if !a.OK || !b.OK {
		t.Fatalf("%+v %+v", a.Error, b.Error)
	}
	if string(a.Data) == string(b.Data) {
		t.Fatal("two clients shared one start_session result")
	}
	// The same client repeating gets its own result back, not a new session.
	if again := h.callAs("A", "start_session", map[string]any{"requestId": "r", "target": "tv"}); string(again.Data) != string(a.Data) {
		t.Fatal("repeat start_session did not return the stored result")
	}
	if len(h.op.drivers) != 2 {
		t.Fatalf("%d sessions opened, want 2", len(h.op.drivers))
	}
}

func TestDedupCapacityRejectsNewRequestsBeforeDispatch(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	h.srv.dedup.cap = 3 // the start_session record and two batches
	id, _ := h.start(nil)
	h.mustOK("execute_batch", batchArgs(id, "b1", tapNext()))
	h.mustOK("execute_batch", batchArgs(id, "b2", tapNext()))
	e := h.mustFail(h.call("execute_batch", batchArgs(id, "b3", tapNext())), "RESOURCE_LIMIT")
	if !e.Retryable || e.Outcome != "not_started" {
		t.Fatalf("%+v", e)
	}
	if n := h.op.last().executeCount(); n != 2 {
		t.Fatalf("dispatched %d, want 2", n)
	}
	// Known requests still answer from their records.
	h.mustOK("execute_batch", batchArgs(id, "b1", tapNext()))
}

func TestDedupRecordsExpireTenMinutesAfterSessionEnd(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	advance := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }
	h := newHarness(t, formScene(), func(c *Config) { c.Now = clock })
	id, _ := h.start(nil)
	args := batchArgs(id, "b1", tapNext())
	h.mustOK("execute_batch", args)

	// While the session lives, the record stays however long it takes.
	advance(3 * time.Hour)
	h.mustOK("execute_batch", args)
	if n := h.op.last().executeCount(); n != 1 {
		t.Fatalf("dispatched %d, want 1", n)
	}

	h.mustOK("end_session", map[string]any{"sessionId": id})
	advance(9 * time.Minute)
	h.mustOK("execute_batch", args) // still the stored success
	advance(2 * time.Minute)
	h.mustFail(h.call("execute_batch", args), "SESSION_NOT_FOUND") // record gone, session gone
	if n := h.op.last().executeCount(); n != 1 {
		t.Fatalf("dispatched %d, want 1", n)
	}
}
