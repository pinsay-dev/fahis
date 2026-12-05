package mcp

import (
	"errors"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// T505: start_session re-reads the config, so an edited device serial is used without restarting the server.
func TestStartSessionReloadsConfig(t *testing.T) {
	var reloadErr error
	var next config.Config
	h := newHarness(t, formScene(), func(c *Config) {
		c.Reload = func() (config.Config, error) { return next, reloadErr }
	})
	next = testConfig(h.dir, "off")
	h.start(nil)
	if got := h.op.opts[0].Config.Targets["tv"].Device; got != "emulator-5580" {
		t.Fatalf("first session device = %s", got)
	}
	next.Targets = map[string]config.Target{"tv": {Platform: "android", Device: "emulator-5582", App: "dev.pinsay.fahis.demo"}}
	h.start(nil)
	if got := h.op.opts[1].Config.Targets["tv"].Device; got != "emulator-5582" {
		t.Fatalf("second session device = %s, want emulator-5582", got)
	}

	reloadErr = errors.New("invalid character")
	env := h.call("start_session", map[string]any{"requestId": "r-bad", "target": "tv"})
	e := h.mustFail(env, "INVALID_INPUT")
	if !strings.HasPrefix(e.Message, "fahis.config.json could not be re-read: ") {
		t.Fatalf("message %q", e.Message)
	}
	if len(h.op.opts) != 2 {
		t.Fatalf("a failed reload still opened a session")
	}
}

// T505: a session-bound tool whose device is gone fails with the plain message and ends the session.
func TestDeviceGoneEndsTheSession(t *testing.T) {
	h := newHarness(t, formScene(), nil)
	id, _ := h.start(nil)
	h.op.last().mu.Lock()
	h.op.last().observeErr = errcode.Wrap(errcode.PrerequisiteMissing,
		"device emulator-5580 is no longer connected (the emulator may have closed or crashed); start it again with `fahis device start <avd>`, then start a new session",
		errors.Join(driver.ErrDeviceGone, errors.New("adb: device not found")))
	h.op.last().mu.Unlock()

	e := h.mustFail(h.call("get_screen", map[string]any{"sessionId": id}), "PREREQUISITE_MISSING")
	if !strings.Contains(e.Message, "device emulator-5580 is no longer connected") || !strings.HasSuffix(e.Message, " Fahis ended session "+id+".") {
		t.Fatalf("message %q", e.Message)
	}
	if h.srv.reg.live(id) {
		t.Fatal("session is still registered")
	}
	if got := h.op.last().closed; got != 1 {
		t.Fatalf("driver closed %d times, want 1", got)
	}
	h.mustFail(h.call("get_screen", map[string]any{"sessionId": id}), "SESSION_NOT_FOUND")
	h.start(nil) // the device is free again

	// An ordinary driver error leaves the session alone.
	id2, _ := h.start(nil)
	h.op.last().mu.Lock()
	h.op.last().observeErr = errcode.New(errcode.DriverError, "boom")
	h.op.last().mu.Unlock()
	h.mustFail(h.call("get_screen", map[string]any{"sessionId": id2}), "DRIVER_ERROR")
	if !h.srv.reg.live(id2) {
		t.Fatal("an ordinary error ended the session")
	}
}
