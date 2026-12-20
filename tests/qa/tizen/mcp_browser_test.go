//go:build !windows

package qatizen

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// elementByRID returns the element of a snapshot (an MCP data object with "elements") whose resourceId is id.
func elementByRID(snap map[string]any, id string) map[string]any {
	els, _ := snap["elements"].([]any)
	for _, e := range els {
		if m, ok := e.(map[string]any); ok && m["resourceId"] == id {
			return m
		}
	}
	return nil
}

// mcpProject starts Chrome on urls (the first is the page target tv attaches to unless page is set), writes a
// project, and starts `fahis mcp --target tv [extra...]`. It returns the client, the project and Chrome.
func mcpProject(t *testing.T, page string, top map[string]any, urls []string, extraEnv []string, extra ...string) (*mcpClient, string, *chrome) {
	t.Helper()
	c := startChrome(t, urls...)
	var tgt map[string]any
	if page != "" {
		tgt = tvTarget(c.Base, map[string]any{"page": page})
	} else {
		tgt = tvTarget(c.Base, nil)
	}
	dir := project(t, map[string]any{"tv": tgt}, top, nil)
	e, _ := env(t)
	return startMCP(t, dir, append(e, extraEnv...), extra...), dir, c
}

func dpad(key string, repeat int) map[string]any {
	a := map[string]any{"op": "press_dpad", "key": key}
	if repeat > 1 {
		a["repeat"] = repeat
	}
	return a
}

func waitOp(pred map[string]any) map[string]any {
	return map[string]any{"op": "wait", "predicate": pred, "timeoutMs": 5000}
}

func assertOp(pred map[string]any) map[string]any {
	return map[string]any{"op": "assert", "predicate": pred}
}

func focusedOn(id string) map[string]any {
	return map[string]any{"kind": "focused", "selector": rid(id)}
}

// TestQATizenMCP — `fahis mcp` on a Tizen browser target in headless Chrome (FAHIS_CHROME): SPEC AC 6 (lease),
// 7–13 (MCP halves).
func TestQATizenMCP(t *testing.T) {
	requireChrome(t)

	t.Run("tizen AC13 — every MCP session tool works on a Tizen target and save_test replays through fahis run", func(t *testing.T) {
		app := appServer(t)
		page := demoURL(app, "FahisDemo0", "en", "")
		c, dir, ch := mcpProject(t, "", map[string]any{"privacy": map[string]any{"screenshots": "masked"}}, []string{page}, nil)
		// launch defaults to true: a browser target attaches instead of failing. (start_session's output schema has no
		// warnings member, so the ".wgt" warning is checked in run.json, AC 3.)
		sid, _ := c.start(nil)
		c.waitText(sid, "title", "Fahis TV demo")
		if r := c.call("wait_for", map[string]any{"sessionId": sid, "predicate": focusedOn("card-1"), "timeoutMs": 5000}); !r.OK {
			t.Fatalf("wait_for card-1 focused: %s %s", r.Code, r.Message)
		}
		s1 := c.must("get_screen", map[string]any{"sessionId": sid})
		base, _ := s1.Data["snapshotId"].(string)
		if elementByRID(s1.Data, "card-1") == nil {
			t.Fatalf("get_screen lacks card-1: %s", s1.Raw)
		}
		c.must("press_dpad", map[string]any{"sessionId": sid, "key": "RIGHT"})
		if d := c.must("get_screen_diff", map[string]any{"sessionId": sid, "baseSnapshotId": base}); len(d.Data) == 0 {
			t.Errorf("get_screen_diff is empty: %s", d.Raw)
		}
		c.must("execute_batch", map[string]any{"sessionId": sid, "actions": []any{
			waitOp(focusedOn("card-2")), dpad("SELECT", 1), waitOp(textIs("selected", "card-2")), assertOp(textIs("last-key", "13")),
		}})
		fe := c.must("get_focused_element", map[string]any{"sessionId": sid})
		if el, _ := fe.Data["element"].(map[string]any); el == nil || el["resourceId"] != "card-2" {
			t.Errorf("get_focused_element: %s", fe.Raw)
		}
		c.must("wait_for", map[string]any{"sessionId": sid, "predicate": focusedOn("card-2"), "timeoutMs": 5000})
		c.must("assert_state", map[string]any{"sessionId": sid, "predicate": textIs("selected", "card-2")})
		if shot := c.must("capture_screenshot", map[string]any{"sessionId": sid}); shot.Data["mimeType"] != "image/png" {
			t.Errorf("capture_screenshot: %s", shot.Raw)
		}
		saved := c.must("save_test", map[string]any{"sessionId": sid, "path": "tests/saved.fahis.yaml", "name": "saved from MCP"})
		if saved.Data["status"] != "validated" {
			t.Errorf("save_test status %v (want validated: the session asserted)\n%s", saved.Data["status"], saved.Raw)
		}
		c.must("end_session", map[string]any{"sessionId": sid})

		body, err := os.ReadFile(filepath.Join(dir, "tests", "saved.fahis.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), "tizen") || strings.Contains(string(body), "android") {
			t.Errorf("saved test is not a tizen test:\n%s", body)
		}
		e, _ := env(t)
		if v := fahisEnv(t, dir, e, time.Minute, "validate", "tests/saved.fahis.yaml"); v.Code != 0 {
			t.Errorf("fahis validate saved test: exit %d\n%s", v.Code, v.Out)
		}
		// Replay on a fresh browser: the saved steps start from the demo's load state.
		ch.stop()
		fresh := startChrome(t, page)
		writeConfig(t, dir, map[string]any{"tv": tvTarget(fresh.Base, nil)}, map[string]any{"privacy": map[string]any{"screenshots": "masked"}})
		e2, _ := env(t)
		mustRun(t, dir, "tests/saved.fahis.yaml", e2)
	})

	t.Run("tizen AC13 — --read-only blocks every mutation with POLICY_DENIED and still observes", func(t *testing.T) {
		app := appServer(t)
		c, _, _ := mcpProject(t, "", nil, []string{demoURL(app, "FahisDemo0", "en", "")}, nil, "--read-only")
		sid, _ := c.start(map[string]any{"launch": false})
		c.must("get_screen", map[string]any{"sessionId": sid})
		c.must("get_focused_element", map[string]any{"sessionId": sid})
		c.must("assert_state", map[string]any{"sessionId": sid, "predicate": map[string]any{"kind": "exists", "selector": rid("card-1")}})
		c.refused("press_dpad", map[string]any{"sessionId": sid, "key": "RIGHT"}, "POLICY_DENIED")
		for _, a := range []map[string]any{
			dpad("DOWN", 1),
			{"op": "press_key", "key": "enter"},
			{"op": "fill", "target": target("name-input"), "text": "x"},
			{"op": "erase_text", "target": target("name-input")},
		} {
			c.refused("execute_batch", map[string]any{"sessionId": sid, "actions": []any{a}}, "POLICY_DENIED")
		}
		c.refused("save_test", map[string]any{"sessionId": sid, "path": "tests/ro.fahis.yaml", "name": "ro"}, "POLICY_DENIED")
		c.must("assert_state", map[string]any{"sessionId": sid, "predicate": focusedOn("card-1")}) // nothing moved
		c.must("end_session", map[string]any{"sessionId": sid})
	})

	t.Run("tizen AC6 — a second session on the same page is SESSION_BUSY while the first holds it", func(t *testing.T) {
		app := appServer(t)
		ch := startChrome(t, demoURL(app, "FahisDemo0", "en", ""))
		dir := project(t, map[string]any{"tv": tvTarget(ch.Base, nil)}, nil, map[string]string{"tests/a.fahis.yaml": demoTest()})
		home := t.TempDir()
		tools := newFakeTools(t)
		shared := baseEnv(t, home, tools) // one FAHIS_HOME: the lease store is shared
		c := startMCP(t, dir, shared)
		sid, _ := c.start(map[string]any{"launch": false})
		c.refused("start_session", map[string]any{"target": "tv", "launch": false}, "SESSION_BUSY")
		r := fahisEnv(t, dir, shared, 3*time.Minute, "run", "tests/a.fahis.yaml", "--target", "tv", "--report", "json")
		if r.Code == 0 || !strings.Contains(r.Out, "SESSION_BUSY") {
			t.Errorf("fahis run while MCP holds the page: exit %d (want SESSION_BUSY)\n%s", r.Code, r.Out)
		}
		c.must("end_session", map[string]any{"sessionId": sid})
		mustRun(t, dir, "tests/a.fahis.yaml", shared) // released
	})

	t.Run("tizen AC7 — MCP press_dpad and execute_batch move focus, select, send BACK with repeat; HOME is UNSUPPORTED_CAPABILITY", func(t *testing.T) {
		app := appServer(t)
		c, _, _ := mcpProject(t, "", nil, []string{demoURL(app, "FahisDemo0", "en", "")}, nil)
		sid, _ := c.start(map[string]any{"launch": false})
		c.must("wait_for", map[string]any{"sessionId": sid, "predicate": focusedOn("card-1"), "timeoutMs": 5000})
		for _, step := range []struct {
			key    string
			repeat int
			to     string
		}{{"DOWN", 1, "card-4"}, {"RIGHT", 2, "card-6"}, {"UP", 1, "card-3"}, {"LEFT", 1, "card-2"}} {
			args := map[string]any{"sessionId": sid, "key": step.key}
			if step.repeat > 1 {
				args["repeat"] = step.repeat
			}
			c.must("press_dpad", args)
			if r := c.call("wait_for", map[string]any{"sessionId": sid, "predicate": focusedOn(step.to), "timeoutMs": 5000}); !r.OK {
				t.Errorf("press_dpad %s ×%d: focus not on %s (%s %s)", step.key, step.repeat, step.to, r.Code, r.Message)
			}
		}
		c.must("press_dpad", map[string]any{"sessionId": sid, "key": "SELECT"})
		c.waitText(sid, "selected", "card-2")
		c.must("press_dpad", map[string]any{"sessionId": sid, "key": "BACK", "repeat": 3})
		c.waitText(sid, "back-status", "back:10009:3")
		c.must("execute_batch", map[string]any{"sessionId": sid, "actions": []any{
			dpad("LEFT", 1), waitOp(focusedOn("card-1")), dpad("BACK", 1), waitOp(textIs("back-status", "back:10009:4")),
		}})
		c.refused("press_dpad", map[string]any{"sessionId": sid, "key": "HOME"}, "UNSUPPORTED_CAPABILITY")
		c.refused("execute_batch", map[string]any{"sessionId": sid, "actions": []any{dpad("HOME", 1)}}, "UNSUPPORTED_CAPABILITY")
		c.must("end_session", map[string]any{"sessionId": sid})
	})

	t.Run("tizen AC8 — MCP press_dpad and execute_batch deliver each TV media key with its key name and code", func(t *testing.T) {
		app := appServer(t)
		c, _, _ := mcpProject(t, "", nil, []string{demoURL(app, "FahisDemo0", "en", "")}, nil)
		sid, _ := c.start(map[string]any{"launch": false})
		for i, k := range mediaKeys {
			if i%2 == 0 {
				c.must("press_dpad", map[string]any{"sessionId": sid, "key": k.Name})
			} else {
				c.must("execute_batch", map[string]any{"sessionId": sid, "actions": []any{dpad(k.Name, 2)}})
			}
			c.waitText(sid, "last-key", fmt.Sprint(k.Code))
			c.waitText(sid, lastKeyName, k.Key)
		}
		c.must("end_session", map[string]any{"sessionId": sid})
	})

	t.Run("tizen AC9 — MCP press_key enter, back, backspace and tab are delivered; home and search are UNSUPPORTED_CAPABILITY", func(t *testing.T) {
		app := appServer(t)
		c, _, _ := mcpProject(t, "", nil, []string{demoURL(app, "FahisDemo0", "en", "")}, nil)
		sid, _ := c.start(map[string]any{"launch": false})
		c.must("wait_for", map[string]any{"sessionId": sid, "predicate": focusedOn("card-1"), "timeoutMs": 5000})
		for _, k := range []struct{ key, code string }{{"enter", "13"}, {"back", "10009"}, {"backspace", "8"}, {"tab", "9"}} {
			c.must("execute_batch", map[string]any{"sessionId": sid, "actions": []any{map[string]any{"op": "press_key", "key": k.key}}})
			c.waitText(sid, "last-key", k.code)
		}
		c.waitText(sid, "selected", "card-1")
		for _, k := range []string{"home", "search"} {
			c.refused("execute_batch", map[string]any{"sessionId": sid, "actions": []any{map[string]any{"op": "press_key", "key": k}}}, "UNSUPPORTED_CAPABILITY")
		}
		c.must("end_session", map[string]any{"sessionId": sid})
	})

	t.Run("tizen AC10 — MCP fill and erase_text on DOM fields, secrets redacted, inputMode ime refused", func(t *testing.T) {
		const pin = "qa-pin-82913"
		app := appServer(t)
		u16 := func(s string) string { return fmt.Sprint(len(utf16.Encode([]rune(s)))) }
		c, _, _ := mcpProject(t, "form", map[string]any{"allowedSecretEnv": []string{"QA_TIZEN_PIN"}},
			[]string{app + "/qa/form/"}, []string{"QA_TIZEN_PIN=" + pin})
		sid, _ := c.start(map[string]any{"launch": false})
		text := "مرحباً  Ahmed ٤٥٦ 😀xy"
		c.must("execute_batch", map[string]any{"sessionId": sid, "actions": []any{
			map[string]any{"op": "fill", "target": target("field"), "text": text},
			waitOp(textIs("value-len", u16(text))),
			map[string]any{"op": "erase_text", "target": target("field"), "chars": 3},
			waitOp(textIs("value-len", u16(strings.TrimSuffix(text, "😀xy")))),
			map[string]any{"op": "erase_text", "target": target("field")},
			waitOp(textIs("value-len", "0")),
		}})
		if r := c.must("assert_state", map[string]any{"sessionId": sid, "predicate": map[string]any{"kind": "text", "selector": rid("changes"), "regex": "[1-9][0-9]*"}}); !r.OK {
			t.Error("no change event")
		}
		c.refused("execute_batch", map[string]any{"sessionId": sid, "actions": []any{
			map[string]any{"op": "fill", "target": target("field"), "text": "x", "inputMode": "ime"}}}, "UNSUPPORTED_CAPABILITY")
		c.must("execute_batch", map[string]any{"sessionId": sid, "actions": []any{
			map[string]any{"op": "fill", "target": target("secret"), "secretEnv": "QA_TIZEN_PIN"}}})
		scr := c.must("get_screen", map[string]any{"sessionId": sid})
		if el := elementByRID(scr.Data, "secret"); el == nil || el["sensitive"] != true {
			t.Errorf("the password field is not reported sensitive: %v", el)
		}
		if strings.Contains(scr.Raw, pin) {
			t.Error("get_screen shows the secret")
		}
		c.must("end_session", map[string]any{"sessionId": sid})
	})

	t.Run("tizen AC11 — get_focused_element returns the focused card, ELEMENT_NOT_FOUND when only <body> is active, a focusable <body>", func(t *testing.T) {
		app := appServer(t)
		ch := startChrome(t, demoURL(app, "FahisDemo0", "en", ""), app+"/qa/nofocus/", app+"/qa/bodyfocus/")
		open := func(page string) (*mcpClient, string) {
			dir := project(t, map[string]any{"tv": tvTarget(ch.Base, map[string]any{"page": page})}, nil, nil)
			e, _ := env(t)
			c := startMCP(t, dir, e)
			sid, _ := c.start(map[string]any{"launch": false})
			return c, sid
		}
		c, sid := open("FahisDemo0")
		c.must("wait_for", map[string]any{"sessionId": sid, "predicate": focusedOn("card-1"), "timeoutMs": 5000})
		if fe := c.must("get_focused_element", map[string]any{"sessionId": sid}); fe.Data["element"].(map[string]any)["resourceId"] != "card-1" {
			t.Errorf("get_focused_element on the demo: %s", fe.Raw)
		}
		c.must("end_session", map[string]any{"sessionId": sid})

		c, sid = open("nofocus")
		c.must("wait_for", map[string]any{"sessionId": sid, "predicate": map[string]any{"kind": "exists", "selector": rid("btn")}, "timeoutMs": 5000})
		c.refused("get_focused_element", map[string]any{"sessionId": sid}, "ELEMENT_NOT_FOUND", "no element has focus")
		if r := c.call("assert_state", map[string]any{"sessionId": sid, "predicate": focusedOn("page-body")}); r.OK {
			t.Errorf("assert_state focused <body> passed with nothing focused: %s", r.Raw)
		}
		if r := c.call("assert_state", map[string]any{"sessionId": sid, "predicate": focusedOn("page-root")}); r.OK {
			t.Errorf("assert_state focused <html> passed: %s", r.Raw)
		}
		if r := c.call("wait_for", map[string]any{"sessionId": sid, "predicate": focusedOn("page-body"), "timeoutMs": 1000}); r.OK {
			t.Errorf("wait_for focused <body> was satisfied: %s", r.Raw)
		}
		c.must("end_session", map[string]any{"sessionId": sid})

		c, sid = open("bodyfocus")
		c.waitText(sid, "status", "body-focused")
		if fe := c.must("get_focused_element", map[string]any{"sessionId": sid}); fe.Data["element"] == nil ||
			fe.Data["element"].(map[string]any)["resourceId"] != "page-body" {
			t.Errorf("a focusable, focused <body> is not reported: %s", fe.Raw)
		}
		c.must("end_session", map[string]any{"sessionId": sid})
	})

	t.Run("tizen AC12 — MCP assert_state and wait_for: each predicate holds when true and fails when false; visual_match is UNAVAILABLE_FEATURE", func(t *testing.T) {
		app := appServer(t)
		c, _, _ := mcpProject(t, "", nil, []string{demoURL(app, "FahisDemo0", "en", "")}, nil)
		sid, _ := c.start(map[string]any{"launch": false})
		c.must("wait_for", map[string]any{"sessionId": sid, "predicate": focusedOn("card-1"), "timeoutMs": 5000})
		p := func(kind string, kv ...any) map[string]any {
			m := map[string]any{"kind": kind}
			for i := 0; i+1 < len(kv); i += 2 {
				m[kv[i].(string)] = kv[i+1]
			}
			return m
		}
		for name, pair := range map[string][2]map[string]any{
			"exists":           {p("exists", "selector", rid("card-1")), p("exists", "selector", rid("no-such"))},
			"absent":           {p("absent", "selector", rid("no-such")), p("absent", "selector", rid("card-1"))},
			"count":            {p("count", "selector", map[string]any{"resourceIdRegex": "card-[1-6]"}, "expected", 6), p("count", "selector", map[string]any{"resourceIdRegex": "card-[1-6]"}, "expected", 5)},
			"visible":          {p("visible", "selector", rid("title")), p("visible", "selector", rid("echo"))},
			"enabled":          {p("enabled", "selector", rid("card-1")), p("enabled", "selector", rid("no-such"))},
			"focused":          {focusedOn("card-1"), focusedOn("card-2")},
			"text contains":    {p("text", "selector", rid("title"), "contains", "TV"), p("text", "selector", rid("title"), "contains", "Phone")},
			"text regex":       {p("text", "selector", rid("title"), "regex", "Fahis .+"), p("text", "selector", rid("title"), "regex", "Phone .+")},
			"text negate":      {p("text", "selector", rid("title"), "expected", "Other", "negate", true), p("text", "selector", rid("title"), "expected", "Fahis TV demo", "negate", true)},
			"digits":           {p("digits", "selector", rid("mixed"), "expected", "arabic_indic"), p("digits", "selector", rid("mixed"), "expected", "latin")},
			"no_bidi_controls": {p("no_bidi_controls", "selector", rid("title")), nil},
			"layout_direction": {p("layout_direction", "selector", rid("cards"), "expected", "ltr"), p("layout_direction", "selector", rid("cards"), "expected", "rtl")},
			"within_bounds":    {p("within_bounds", "selector", rid("card-1"), "other", rid("cards")), p("within_bounds", "selector", rid("cards"), "other", rid("card-1"))},
			"relation":         {p("relation", "selector", rid("card-1"), "other", rid("card-2"), "relation", "left_of"), p("relation", "selector", rid("card-1"), "other", rid("card-2"), "relation", "right_of")},
			"no_overflow":      {p("no_overflow", "selector", rid("overflow-box")), nil},
		} {
			if r := c.call("assert_state", map[string]any{"sessionId": sid, "predicate": pair[0]}); !r.OK {
				t.Errorf("%s (true): %s %s", name, r.Code, r.Message)
			}
			if pair[1] != nil {
				if r := c.call("assert_state", map[string]any{"sessionId": sid, "predicate": pair[1]}); r.OK || r.Code != "ASSERTION_FAILED" {
					t.Errorf("%s (false): ok=%v %s %s, want ASSERTION_FAILED", name, r.OK, r.Code, r.Message)
				}
			}
		}
		c.refused("assert_state", map[string]any{"sessionId": sid, "predicate": p("visual_match", "selector", rid("card-1"), "baseline", "tizen/card.png")}, "UNAVAILABLE_FEATURE")
		c.must("end_session", map[string]any{"sessionId": sid})
	})
}
