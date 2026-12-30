package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// The mark of a crash is the error's cause, not its words (a secret may be masked in them), it is the same for a repeated
// request, and an MCP client's answer is the plain envelope.
func TestCallToolCrashReadsTheCauseNotTheMessage(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"a crash, masked words": {errcode.Wrap(errcode.PreconditionFailed, "[REDACTED] app under test crashed", driver.ErrAppCrashed), true},
		"only the words":        {errcode.New(errcode.PreconditionFailed, driver.AppCrashedMessage), false},
		"another code":          {errcode.Wrap(errcode.DriverError, "x", driver.ErrAppCrashed), false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, formScene(), nil)
			h.op.err = tc.err
			args := json.RawMessage(`{"requestId":"r1","target":"dev"}`)
			first, a := h.srv.CallToolCrash(context.Background(), "A", "start_session", args)
			again, b := h.srv.CallToolCrash(context.Background(), "A", "start_session", args)
			if a != tc.want || b != tc.want || string(first) != string(again) || len(h.op.opts) != 1 {
				t.Fatalf("crashed %v, repeated %v, %d opens\n%s\n%s", a, b, len(h.op.opts), first, again)
			}
			wire, err := json.Marshal(failResult(toolFailure{err: tc.err}).StructuredContent)
			if err != nil || string(wire) != string(first) {
				t.Fatalf("%v: %s, want %s", err, wire, first)
			}
		})
	}
}
