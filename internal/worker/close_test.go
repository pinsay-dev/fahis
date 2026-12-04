package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

// createDirect creates a session through the create handler (no sockets) and returns the session's compiler.Journal
// (as a reflect.Value), so a test can read its closed flag; unlinking a file alone does not prove closure on Windows.
func createDirect(t *testing.T, s *Server, n int) reflect.Value {
	t.Helper()
	body, err := json.Marshal(CreateRequest{RequestID: fmt.Sprintf("close-%d", n),
		Deadline: time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano), Launch: bptr(false),
		Target: TargetRef{Platform: "android", Device: "emulator-5580", App: demoApp}})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/v1/sessions", bytes.NewReader(body))
	req = req.WithContext(withIdentity(req.Context(), "ctl-a"))
	out := httptest.NewRecorder()
	s.handleCreate(out, req)
	var env struct {
		OK   bool
		Data struct {
			SessionID string `json:"sessionId"`
		}
	}
	if err := json.Unmarshal(out.Body.Bytes(), &env); err != nil || !env.OK || env.Data.SessionID == "" {
		t.Fatalf("create: %d %s %v", out.Code, out.Body.String(), err)
	}
	reg := reflect.ValueOf(s.mcp).Elem().FieldByName("reg").Elem()
	entry := reg.FieldByName("active").MapIndex(reflect.ValueOf(env.Data.SessionID)).Elem()
	return entry.FieldByName("rec").Elem().FieldByName("j").Elem()
}

// TestCloseAfterBudgetExpiresClosesEveryJournal: with two sessions whose drivers hold Close until their context is
// done, a short shutdown budget is used up by the first session; the second must still end and close its journal.
func TestCloseAfterBudgetExpiresClosesEveryJournal(t *testing.T) {
	op, clock := &fakeOpener{}, newFakeClock()
	s, err := New(Config{Policy: testPolicy(), Opener: op, Home: t.TempDir(), Clock: clock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, d := range op.drivers {
			d.slowClose = false
		}
		s.Close(context.Background())
		s.mcp.Close()
	})
	journals := []reflect.Value{createDirect(t, s, 1), createDirect(t, s, 2)}
	for _, d := range op.drivers {
		d.slowClose = true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	s.Close(ctx)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Close took %v, want under 2s", d)
	}
	closed := 0
	for _, j := range journals {
		if j.FieldByName("closed").Bool() {
			closed++
		}
	}
	if closed != len(journals) {
		t.Fatalf("shutdown returned with %d/%d journals closed", closed, len(journals))
	}
}
