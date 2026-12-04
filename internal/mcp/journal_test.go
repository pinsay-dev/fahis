package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/compiler"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

const literalPassword = "s3cret-literal-9137"

func projectHarness(t *testing.T, mod func(*Config)) (*harness, string) {
	t.Helper()
	root := t.TempDir()
	h := newHarness(t, loginScene(0), func(c *Config) {
		c.ProjectRoot = root
		if mod != nil {
			mod(c)
		}
	})
	return h, root
}

func journalPath(h *harness, id string) string {
	return filepath.Join(h.dir, "artifacts", "sessions", id, compiler.FileName)
}

func exploreLogin(h *harness, id string) {
	h.mustOK("execute_batch", batchArgs(id, "b1",
		map[string]any{"op": "fill", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/pass"}}, "text": literalPassword},
		map[string]any{"op": "tap", "target": map[string]any{"selector": map[string]any{"role": "button", "text": map[string]any{"value": "Sign in"}}}},
		map[string]any{"op": "assert", "predicate": map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Welcome"}}}},
	))
}

func TestJournalNeverHoldsSensitiveLiteral(t *testing.T) {
	h, _ := projectHarness(t, nil)
	id, _ := h.start(nil)
	exploreLogin(h, id)

	raw, err := os.ReadFile(journalPath(h, id))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(literalPassword)) {
		t.Fatalf("journal holds the literal:\n%s", raw)
	}
	if st, _ := os.Stat(journalPath(h, id)); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("journal mode %v", st.Mode().Perm())
	}
	entries, err := compiler.Open(journalPath(h, id))
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range entries {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, ",") != "session_start,action,action,assert" {
		t.Fatalf("kinds %v", kinds)
	}
	fill := entries[1]
	if !fill.UnresolvedSecret || fill.Action.Text != nil || fill.Subject == nil || !fill.Subject.Sensitive || fill.Subject.Text != "" {
		t.Errorf("fill entry %+v %+v", fill, fill.Subject)
	}
	if tap := entries[2]; tap.Subject == nil || tap.Subject.UniqueBy != "accessibilityId" || tap.Outcome != "confirmed" {
		t.Errorf("tap entry %+v %+v", tap, tap.Subject)
	}
	if entries[0].Platform != "android" || entries[0].AppID != "dev.pinsay.fahis.demo" || len(entries[0].Capabilities) == 0 {
		t.Errorf("session_start %+v", entries[0])
	}

	h.mustOK("end_session", map[string]any{"sessionId": id})
	entries, _ = compiler.Open(journalPath(h, id))
	if last := entries[len(entries)-1]; last.Kind != "session_end" {
		t.Errorf("last entry %+v", last)
	}
}

func TestSecretEnvIsJournaledByName(t *testing.T) {
	t.Setenv("FAHIS_TEST_PW", literalPassword)
	h, _ := projectHarness(t, func(c *Config) { c.Config.AllowedSecretEnv = []string{"FAHIS_TEST_PW"} })
	id, _ := h.start(nil)
	h.mustOK("execute_batch", batchArgs(id, "b1",
		map[string]any{"op": "fill", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/pass"}}, "secretEnv": "FAHIS_TEST_PW"}))
	raw, _ := os.ReadFile(journalPath(h, id))
	if bytes.Contains(raw, []byte(literalPassword)) || !bytes.Contains(raw, []byte(`"secretRef":"FAHIS_TEST_PW"`)) {
		t.Fatalf("journal:\n%s", raw)
	}
	// A literal equal to a configured secret value is redacted even in a field not marked sensitive.
	h.mustOK("execute_batch", batchArgs(id, "b2", map[string]any{"op": "fill", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/pass"}}, "text": literalPassword}))
	raw, _ = os.ReadFile(journalPath(h, id))
	if bytes.Contains(raw, []byte(literalPassword)) {
		t.Fatalf("journal:\n%s", raw)
	}
}

func TestSecretValueRedactedInNonSensitiveField(t *testing.T) {
	t.Setenv("FAHIS_TEST_PW", literalPassword)
	h := newHarness(t, formScene(), func(c *Config) {
		c.ProjectRoot = t.TempDir()
		c.Config.AllowedSecretEnv = []string{"FAHIS_TEST_PW"}
	})
	id, _ := h.start(nil)
	h.mustOK("execute_batch", batchArgs(id, "b1", map[string]any{"op": "fill", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/name"}}, "text": literalPassword}))
	raw, _ := os.ReadFile(journalPath(h, id))
	if bytes.Contains(raw, []byte(literalPassword)) {
		t.Fatalf("journal:\n%s", raw)
	}
}

func TestSaveTestExportsAndConfines(t *testing.T) {
	h, root := projectHarness(t, nil)
	id, _ := h.start(nil)
	exploreLogin(h, id)

	save := func(rid, path string, extra map[string]any) envelope {
		args := map[string]any{"sessionId": id, "requestId": rid, "path": path, "name": "Login"}
		for k, v := range extra {
			args[k] = v
		}
		return h.call("save_test", args)
	}
	h.mustFail(save("s1", filepath.Join(t.TempDir(), "out.fahis.yaml"), nil), "POLICY_DENIED")
	h.mustFail(save("s2", "../escape.fahis.yaml", nil), "POLICY_DENIED")
	h.mustFail(save("s3", "out.yaml", nil), "INVALID_INPUT")
	h.mustFail(save("s4", "out.fahis.yaml", map[string]any{"format": "typescript"}), "INVALID_INPUT")
	if env := save("s5", "nodir/sub/out.fahis.yaml", nil); !env.OK { // missing folders inside the project are created
		t.Fatalf("%+v", env.Error)
	}
	if _, err := os.Stat(filepath.Join(root, "nodir", "sub", "out.fahis.yaml")); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	h.mustFail(save("s6", "link/out.fahis.yaml", nil), "POLICY_DENIED")

	env := save("s7", "out.fahis.yaml", nil)
	if !env.OK {
		t.Fatalf("%+v", env.Error)
	}
	if !strings.Contains(string(env.Data), `"status":"draft"`) || !strings.Contains(string(env.Data), "needs a secret reference") {
		t.Errorf("literal secret must export as draft: %s", env.Data)
	}
	out := filepath.Join(root, "out.fahis.yaml")
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testspec.Parse(data, out); err != nil {
		t.Fatalf("export does not parse: %v\n%s", err, data)
	}
	if bytes.Contains(data, []byte(literalPassword)) {
		t.Fatalf("export holds the literal:\n%s", data)
	}
	if st, _ := os.Stat(out); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode().Perm())
	}

	h.mustFail(save("s8", "out.fahis.yaml", nil), "INVALID_INPUT") // exists
	if env := save("s9", "out.fahis.yaml", map[string]any{"overwrite": true}); !env.OK {
		t.Fatalf("%+v", env.Error)
	}
	// The same requestId is answered from the first result, not run again.
	if env := save("s9", "out.fahis.yaml", map[string]any{"overwrite": true}); !env.OK {
		t.Fatalf("%+v", env.Error)
	}
}

func TestSaveTestValidatedExport(t *testing.T) {
	h, root := projectHarness(t, nil)
	id, _ := h.start(nil)
	h.mustOK("execute_batch", batchArgs(id, "b1", map[string]any{"op": "tap", "target": map[string]any{"selector": map[string]any{"role": "button", "text": map[string]any{"value": "Sign in"}}}},
		map[string]any{"op": "assert", "predicate": map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Welcome"}}}}))
	h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": map[string]any{"kind": "visible", "selector": map[string]any{"text": map[string]any{"value": "Welcome"}}}})
	h.mustOK("wait_for", map[string]any{"sessionId": id, "predicate": map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Welcome"}}}, "timeoutMs": 500})
	h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Nope"}}}}), "ASSERTION_FAILED")

	env := h.call("save_test", map[string]any{"sessionId": id, "requestId": "v", "path": "ok.fahis.yaml", "name": "Ok"})
	if !env.OK || !strings.Contains(string(env.Data), `"status":"validated"`) {
		t.Fatalf("%+v %s", env.Error, env.Data)
	}
	data, _ := os.ReadFile(filepath.Join(root, "ok.fahis.yaml"))
	if _, err := testspec.Parse(data, "ok"); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	if strings.Contains(string(data), "Nope") || !strings.Contains(string(env.Data), "omitted failed assert") {
		t.Errorf("failed assertion handling:\n%s\n%s", data, env.Data)
	}
}

func TestSaveTestUnknownSession(t *testing.T) {
	h, _ := projectHarness(t, nil)
	h.mustFail(h.call("save_test", map[string]any{"sessionId": "sess_0000000000000000", "requestId": "x", "path": "a.fahis.yaml", "name": "a"}), "SESSION_NOT_FOUND")
}

func TestSaveTestSecretEnvExportsValidated(t *testing.T) {
	t.Setenv("FAHIS_TEST_PW", literalPassword)
	h, root := projectHarness(t, func(c *Config) { c.Config.AllowedSecretEnv = []string{"FAHIS_TEST_PW"} })
	id, _ := h.start(nil)
	h.mustOK("execute_batch", batchArgs(id, "b1",
		map[string]any{"op": "fill", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/pass"}}, "secretEnv": "FAHIS_TEST_PW"},
		map[string]any{"op": "assert", "predicate": map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Welcome"}}}},
	))
	env := h.call("save_test", map[string]any{"sessionId": id, "requestId": "s1", "path": "pw.fahis.yaml", "name": "Login"})
	if !env.OK {
		t.Fatalf("%+v", env.Error)
	}
	if !strings.Contains(string(env.Data), `"status":"validated"`) || strings.Contains(string(env.Data), "draft") {
		t.Fatalf("want validated: %s", env.Data)
	}
	data, err := os.ReadFile(filepath.Join(root, "pw.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("FAHIS_TEST_PW")) || bytes.Contains(data, []byte(literalPassword)) {
		t.Fatalf("export:\n%s", data)
	}
}

// TestJournalSecretPredicate: an allowlisted secret value in an assertion's expected value, a wait predicate or
// a tap selector never reaches the journal, and the export of such steps is a draft that names each step (T70e).
func TestJournalSecretPredicate(t *testing.T) {
	const marker = "fx-review-marker-5821"
	t.Setenv("FAHIS_REVIEW_VALUE", marker)
	scene := func() driver.RawObservation {
		title := &driver.RawNode{Class: "android.widget.TextView", Package: "dev.pinsay.fahis.demo", Text: "Welcome",
			Bounds: driver.Bounds{80, 200, 1000, 300}, Enabled: true, Displayed: bptr(true), Heading: true}
		pass := &driver.RawNode{Class: "android.widget.EditText", Package: "dev.pinsay.fahis.demo", ResourceID: "app:id/pass",
			Text: "hunter2", Bounds: loginBounds, Index: 1, Enabled: true, Displayed: bptr(true), Editable: true,
			Password: true, Focusable: true, Clickable: true}
		// The fake opener does not scrub the screen, so the tap below can resolve an element showing the value.
		code := rawButton(2, "Code "+marker, driver.Bounds{80, 800, 1000, 900}, false)
		return rawBase(rawRoot(title, pass, code))
	}
	root := t.TempDir()
	h := newHarness(t, scene, func(c *Config) {
		c.ProjectRoot = root
		c.Config.AllowedSecretEnv = []string{"FAHIS_REVIEW_VALUE"}
	})
	id, _ := h.start(nil)

	// The review's reproduction: a text assertion on the password field expecting the secret (it fails).
	h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": map[string]any{
		"kind": "text", "selector": map[string]any{"resourceId": "app:id/pass"}, "expected": marker}}), "ASSERTION_FAILED")
	// Confirmed steps that carry the secret: a tap by selector text, an assertion and a wait on it.
	h.mustOK("execute_batch", batchArgs(id, "b1", map[string]any{"op": "tap", "target": map[string]any{
		"selector": map[string]any{"role": "button", "text": map[string]any{"value": "Code " + marker}}}}))
	h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": map[string]any{
		"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Code " + marker}}}})
	h.mustOK("wait_for", map[string]any{"sessionId": id, "predicate": map[string]any{
		"kind": "visible", "selector": map[string]any{"text": map[string]any{"value": "Code " + marker}}}, "timeoutMs": 500})

	raw, err := os.ReadFile(journalPath(h, id))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(marker)) {
		t.Fatalf("journal holds the secret value:\n%s", raw)
	}
	entries, err := compiler.Open(journalPath(h, id))
	if err != nil {
		t.Fatal(err)
	}
	flagged := 0
	for _, e := range entries {
		if e.RedactedSecret {
			flagged++
		}
	}
	if flagged != 4 {
		t.Errorf("%d entries marked redactedSecret, want 4:\n%s", flagged, raw)
	}

	env := h.call("save_test", map[string]any{"sessionId": id, "requestId": "s1", "path": "secret.fahis.yaml", "name": "Secret"})
	if !env.OK {
		t.Fatalf("%+v", env.Error)
	}
	var res saveData
	if err := json.Unmarshal(env.Data, &res); err != nil {
		t.Fatal(err)
	}
	if res.Status != "draft" {
		t.Fatalf("want a draft export: %s", env.Data)
	}
	for _, want := range []string{"step-001 (tap at seq", "step-002 (assert at seq", "step-003 (wait at seq"} {
		if !slices.ContainsFunc(res.Warnings, func(w string) bool { return strings.HasPrefix(w, want) && strings.Contains(w, "[REDACTED]") }) {
			t.Errorf("no warning naming %q: %q", want, res.Warnings)
		}
	}
	data, err := os.ReadFile(filepath.Join(root, "secret.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(marker)) {
		t.Fatalf("export holds the secret value:\n%s", data)
	}
	if _, err := testspec.Parse(data, "secret"); err != nil {
		t.Fatalf("draft export does not parse: %v\n%s", err, data)
	}
}

// TestJournalDirectorySymlink: <artifactsDir>/sessions as a symlink to elsewhere makes start_session fail with
// DRIVER_ERROR and no journal lands outside the artifacts root (security finding 4, reproduction (a)).
func TestJournalDirectorySymlink(t *testing.T) {
	h, _ := projectHarness(t, nil)
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(h.dir, "artifacts"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(h.dir, "artifacts", "sessions")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating symlinks needs privileges here: %v", err)
		}
		t.Fatal(err)
	}
	h.mustFail(h.call("start_session", map[string]any{"requestId": "r-start-link", "target": "tv"}), "DRIVER_ERROR")
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("journal written outside the artifacts root: %v", ents)
	}
}
