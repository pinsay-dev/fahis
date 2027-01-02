package mcp

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// A session scrubs its own errors. An error from before the session exists (the target could not be opened) has no
// session: the server scrubs the allowed secret values itself, and keeps the code and the outcome.
func TestStartSessionErrorIsRedacted(t *testing.T) {
	const secret = "hunter2-SECRET-value"
	t.Setenv("FAHIS_TEST_PW", secret)
	h := newHarness(t, loginScene(0), func(c *Config) { c.Config.AllowedSecretEnv = []string{"FAHIS_TEST_PW"} })
	h.op.err = errcode.New(errcode.DriverError, "cannot open device near "+secret).WithOutcome(errcode.Unknown)
	e := h.mustFail(h.call("start_session", map[string]any{"requestId": "r1", "target": "dev"}), "DRIVER_ERROR")
	if strings.Contains(e.Message, secret) || !strings.Contains(e.Message, "cannot open device near [REDACTED]") {
		t.Fatalf("message = %q", e.Message)
	}
	if e.Outcome != string(errcode.Unknown) {
		t.Fatalf("outcome = %q, want unknown", e.Outcome)
	}
}

// A scrubbed failure still carries its cause: a crash stays a crash for a caller in this process.
func TestScrubFailureKeepsTheCause(t *testing.T) {
	const secret = "hunter2-SECRET-value"
	t.Setenv("FAHIS_TEST_PW", secret)
	h := newHarness(t, loginScene(0), func(c *Config) { c.Config.AllowedSecretEnv = []string{"FAHIS_TEST_PW"} })
	in := fmt.Errorf("outer: %w", errcode.Wrap(errcode.PreconditionFailed, "crashed near "+secret, driver.ErrAppCrashed))
	out := h.srv.scrubFailure(toolFailure{err: in, snapshotID: "snap_1"})
	e, ok := errcode.As(out.err)
	if !ok || e.Code != errcode.PreconditionFailed || e.Message != "crashed near [REDACTED]" || out.snapshotID != "snap_1" {
		t.Fatalf("out = %+v, err = %v", out, out.err)
	}
	if !errors.Is(out.err, driver.ErrAppCrashed) {
		t.Fatal("the cause is gone")
	}
	plain := errcode.New(errcode.DriverError, "nothing to hide")
	if got := h.srv.scrubFailure(toolFailure{err: plain}); got.err != error(plain) {
		t.Fatalf("an error without a secret was changed: %v", got.err)
	}
}

// Errors that never reach a tool echo the caller's own text (the request id, the tool's name): same rule.
func TestEarlyErrorsAreRedacted(t *testing.T) {
	const secret = "hunter2-SECRET-value"
	t.Setenv("FAHIS_TEST_PW", secret)
	h := newHarness(t, loginScene(0), func(c *Config) { c.Config.AllowedSecretEnv = []string{"FAHIS_TEST_PW"} })
	h.mustOK("start_session", map[string]any{"requestId": secret, "target": "dev"})
	e := h.mustFail(h.call("start_session", map[string]any{"requestId": secret, "target": "other"}), "REQUEST_ID_CONFLICT")
	if strings.Contains(e.Message, secret) || !strings.Contains(e.Message, "request [REDACTED] was already used") {
		t.Errorf("request id: message = %q", e.Message)
	}
	env, _ := h.srv.CallToolCrash(h.ctx("A"), "A", secret, nil)
	if strings.Contains(string(env), secret) || !strings.Contains(string(env), "unknown tool [REDACTED]") {
		t.Errorf("unknown tool: %s", env)
	}
}
