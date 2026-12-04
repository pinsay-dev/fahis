package mcp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBatchNewOpsPolicyAndFiles(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, formScene(), func(c *Config) { c.ProjectRoot = root })
	id, _ := h.start(nil)
	const allowed = "dev.pinsay.fahis.demo"

	// A disallowed app is refused for open_link, clear_state and launch alike, before anything is dispatched.
	for _, a := range []map[string]any{
		{"op": "open_link", "url": "https://e.com", "appId": "com.evil.app"},
		{"op": "clear_state", "appId": "com.evil.app"},
		{"op": "launch", "appId": "com.evil.app", "clearState": true},
	} {
		e := h.mustFail(h.call("execute_batch", batchArgs(id, "p-"+a["op"].(string), tapNext(), a)), "POLICY_DENIED")
		if e.FailedIndex == nil || *e.FailedIndex != 1 || e.Outcome != "not_started" {
			t.Fatalf("%v: %+v", a["op"], e)
		}
	}

	// add_media files stay inside the project directory.
	for _, bad := range []string{"../a.png", "missing.png", "a.exe"} {
		add := map[string]any{"op": "add_media", "files": []string{bad}}
		h.mustFail(h.call("execute_batch", batchArgs(id, "m-"+bad, add)), "INVALID_INPUT")
	}
	// A valid file passes validation and reaches the session, whose driver here has no media_push.
	add := map[string]any{"op": "add_media", "files": []string{"a.png"}}
	h.mustFail(h.call("execute_batch", batchArgs(id, "m-ok", add)), "UNSUPPORTED_CAPABILITY")
	// So does every other new op without its capability.
	for _, a := range []map[string]any{
		{"op": "open_link", "url": "https://e.com", "appId": allowed},
		{"op": "press_key", "key": "enter"},
		{"op": "clear_state", "appId": allowed},
	} {
		h.mustFail(h.call("execute_batch", batchArgs(id, "u-"+a["op"].(string), a)), "UNSUPPORTED_CAPABILITY")
	}
	if n := h.op.last().executeCount(); n != 0 {
		t.Fatalf("dispatched %d", n)
	}
}

func TestReadOnlyRejectsNewOps(t *testing.T) {
	h := newHarness(t, formScene(), readOnly)
	id, _ := h.start(map[string]any{"launch": false})
	for _, a := range []map[string]any{
		{"op": "open_link", "url": "https://e.com", "appId": "dev.pinsay.fahis.demo"},
		{"op": "press_key", "key": "enter"},
		{"op": "clear_state", "appId": "dev.pinsay.fahis.demo"},
		{"op": "add_media", "files": []string{"a.png"}},
	} {
		h.mustFail(h.call("execute_batch", batchArgs(id, "r-"+a["op"].(string), assertWelcome(), a)), "POLICY_DENIED")
	}
}
