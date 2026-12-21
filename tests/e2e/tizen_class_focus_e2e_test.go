//go:build e2e && !windows

package e2e

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startClassFocusApp opens testdata/tv-class-focus: an app that marks focus with the CSS class f, has zero-height
// wrappers, and shows its text box only when window.tizen exists.
func startClassFocusApp(t *testing.T) string {
	t.Helper()
	page := url.URL{Scheme: "file", Path: filepath.Join(repoRoot(t), "tests", "e2e", "testdata", "tv-class-focus", "index.html")}
	return startPageChrome(t, page, `document.readyState === "complete" && document.getElementById("tizen-state").textContent`, "no tizen")
}

func classFocusProject(t *testing.T, port, extra string) string {
	t.Helper()
	return projectFor(t, "http://127.0.0.1:"+port, "tv-class-focus", extra)
}

func (s *tbSteps) absent(id string) { s.assert("{kind: absent, selector: " + sel(id) + "}") }

// runPasses runs file on the target tv and fails the test unless it exits 0. It returns everything printed and written.
func (r *tbRig) runPasses(dir, file string) string {
	r.t.Helper()
	out := r.t.TempDir()
	res := r.run(dir, "run", file, "--target", "tv", "--report", "json", "--output", out)
	all := res.stdout + res.stderr + allRunText(r.t, out)
	if res.code != 0 {
		r.t.Fatalf("run exit %d\n%s", res.code, all)
	}
	return all
}

// Contents that overflow a zero-size box are on screen; contents clipped by an empty or off-screen box are not.
func TestTizenBrowserZeroSizeWrappers(t *testing.T) {
	port := startClassFocusApp(t)
	rig := newTBRig(t)
	dir := classFocusProject(t, port, "")

	s := &tbSteps{}
	s.assert(predText("top-bar", "Top bar"))
	s.assert("{kind: visible, selector: " + sel("card-2") + "}")
	s.assert("{kind: visible, selector: {text: {value: Series}, within: {resourceId: wrapper}}}")
	s.assert("{kind: visible, selector: {text: {value: Bare text}}}")
	s.assert(predText("contents-child", "Contents child"))
	s.assert(predText("visible-child", "Visible child"))
	s.assert(predText("escaped", "Escaped badge"))
	s.assert("{kind: visible, selector: " + sel("grown-child") + "}")
	s.assert(predText("fixed-badge", "Fixed badge"))
	s.assert("{kind: absent, selector: {text: {value: Offscreen bare text}}}")
	s.assert(predText("zero-font-child", "Visible card"))
	s.assert("{kind: absent, selector: {text: {value: Zero font label}}}")
	s.assert(predText("hidden-focus-child", "Unfocused badge"))
	s.assert("{kind: absent, selector: {text: {value: Invisible parent}}}")
	for _, id := range []string{"collapsed", "collapsed-text", "collapsed-relative", "collapsed-absolute", "drawer", "drawer-text", "gone", "gone-text", "collapsed-transform", "trapped-fixed", "clipped-button", "trapped-3d"} {
		s.absent(id)
	}
	ver := struct {
		Browser string `json:"Browser"`
	}{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/json/version", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewDecoder(resp.Body).Decode(&ver); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if !strings.Contains(ver.Browser, "/63.") {
		s.absent("trapped-translate")
	}
	writeTBTest(t, dir, "wrappers.fahis.yaml", "zero-size wrappers", s)
	rig.runPasses(dir, "wrappers.fahis.yaml")
	rig.noToolCalls()
}

func TestTizenBrowserFocusClass(t *testing.T) {
	port := startClassFocusApp(t)
	rig := newTBRig(t)
	dir := classFocusProject(t, port, `,"focusClass":"f"`)

	notFocused := func(id string) string {
		return "{kind: exists, selector: {resourceId: " + id + ", state: {focused: false}}}"
	}
	s := &tbSteps{}
	s.wait(predFocused("card-1"))
	s.assert(notFocused("card-2"))
	s.assert(notFocused("hidden-focus-wrap"))
	s.dpad("RIGHT")
	s.assert(predFocused("card-2"))
	s.assert(notFocused("card-1"))
	s.dpad("RIGHT")
	// A lit card without an id: its title lies inside the one focused element.
	s.assert(`{kind: within_bounds, selector: {text: {value: Kids}}, other: {resourceIdRegex: ".*", state: {focused: true}}}`)
	writeTBTest(t, dir, "focus.fahis.yaml", "focus class", s)
	rig.runPasses(dir, "focus.fahis.yaml")

	// A card that is not lit fails the test.
	s = &tbSteps{}
	s.assert(predFocused("card-1"))
	writeTBTest(t, dir, "wrong.fahis.yaml", "wrong card", s)
	out := t.TempDir()
	if res := rig.run(dir, "run", "wrong.fahis.yaml", "--target", "tv", "--report", "json", "--output", out); res.code != 1 {
		t.Fatalf("exit %d, want 1\n%s%s", res.code, res.stdout, res.stderr)
	}

	m := startTBMCP(t, rig, dir)
	sid := m.session(false)
	m.ok("press_dpad", map[string]any{"sessionId": sid, "key": "LEFT"})
	if d := m.ok("get_focused_element", map[string]any{"sessionId": sid}); !strings.Contains(string(d), `"card-2"`) {
		t.Fatalf("get_focused_element: %s", d)
	}
	m.ok("end_session", map[string]any{"sessionId": sid})
	rig.noToolCalls()
}

func TestTizenBrowserInitScript(t *testing.T) {
	port := startClassFocusApp(t)
	rig := newTBRig(t)
	dir := classFocusProject(t, port, `,"focusClass":"f","initScript":"stubs/tizen-stub.js"`)
	stub, err := os.ReadFile(filepath.Join(repoRoot(t), "tests", "e2e", "testdata", "tv-class-focus", "tizen-stub.js"))
	if err != nil {
		t.Fatal(err)
	}
	stubPath := filepath.Join(dir, "stubs", "tizen-stub.js")
	if err := os.MkdirAll(filepath.Dir(stubPath), 0o755); err != nil {
		t.Fatal(err)
	}

	// launch: false attaches to the page as it is: no reload, so no stub, and a warning says so.
	s := &tbSteps{}
	s.assert(predText("tizen-state", "no tizen"))
	writeTBTest(t, dir, "attach.fahis.yaml", "attach", s)
	attach := filepath.Join(dir, "attach.fahis.yaml")
	b, err := os.ReadFile(attach)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(attach, []byte(strings.Replace(string(b), "launch: true", "launch: false", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stubPath, stub, 0o644); err != nil {
		t.Fatal(err)
	}
	if all := rig.runPasses(dir, "attach.fahis.yaml"); !strings.Contains(all, "initScript did not run") {
		t.Errorf("no warning that initScript did not run:\n%s", all)
	}

	// launch: true runs the script before the app's own scripts, in every run.
	s = &tbSteps{}
	s.assert(predText("tizen-state", "tizen FahisDemo0.classfocus"))
	s.assert(predFocused("card-1"))
	s.dpad("RIGHT")
	s.assert(predFocused("card-2"))
	s.fill("search", "Fahis")
	s.assert(predText("typed", "Fahis"))
	s.dpad("DOWN") // the app asks window.confirm: the dialog is dismissed, never left open
	s.assert(predText("typed", "exit false"))
	writeTBTest(t, dir, "stub.fahis.yaml", "tizen stub", s)
	for range 2 { // the second run reloads a page that asks before it is left
		rig.runPasses(dir, "stub.fahis.yaml")
	}

	// Over MCP, launch: true reloads too, and one execute_batch sends a key and the typing together.
	m := startTBMCP(t, rig, dir)
	sid := m.session(true)
	m.ok("execute_batch", map[string]any{"sessionId": sid, "actions": []any{
		map[string]any{"op": "press_dpad", "key": "RIGHT"},
		map[string]any{"op": "fill", "target": map[string]any{"selector": map[string]any{"resourceId": "search"}}, "text": "Batch"},
	}})
	m.ok("assert_state", map[string]any{"sessionId": sid, "predicate": mcpTextPred("typed", "Batch")})
	m.ok("end_session", map[string]any{"sessionId": sid})

	// A script that cannot be used stops the run before it touches the page, and names the setting.
	for name, body := range map[string]string{"syntax error": "window.tizen = {;", "missing": ""} {
		if err := os.Remove(stubPath); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if body != "" {
			if err := os.WriteFile(stubPath, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out := t.TempDir()
		res := rig.run(dir, "run", "stub.fahis.yaml", "--target", "tv", "--report", "json", "--output", out)
		all := res.stdout + res.stderr + allRunText(t, out)
		if res.code != 2 || !strings.Contains(all, "INVALID_INPUT") || !strings.Contains(all, "targets.tv.initScript") {
			t.Errorf("%s: exit %d, want 2 with INVALID_INPUT naming targets.tv.initScript\n%s", name, res.code, all)
		}
	}
	rig.noToolCalls()
}

// `fahis run --json` prints the record itself, the same JSON document as run.json.
func TestTizenBrowserRunJSONOnStdout(t *testing.T) {
	port := startClassFocusApp(t)
	rig := newTBRig(t)
	dir := classFocusProject(t, port, "")
	s := &tbSteps{}
	s.assert(predExists("top-bar"))
	writeTBTest(t, dir, "t.fahis.yaml", "json", s)
	out := t.TempDir()
	res := rig.run(dir, "run", "t.fahis.yaml", "--target", "tv", "--json", "--output", out)
	raw, _ := readRun(t, out)
	if res.code != 0 || strings.TrimSpace(res.stdout) != strings.TrimSpace(raw) {
		t.Fatalf("exit %d; stdout is not run.json:\n%s\n---\n%s", res.code, res.stdout, raw)
	}
}
