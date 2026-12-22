//go:build e2e && !windows

package e2e

import (
	"encoding/json"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// startRTLNavPage opens one page of testdata/tv-rtl-nav and returns its DevTools port.
func startRTLNavPage(t *testing.T, file string) string {
	t.Helper()
	page := url.URL{Scheme: "file", Path: filepath.Join(repoRoot(t), "tests", "e2e", "testdata", "tv-rtl-nav", file)}
	ready := `document.readyState === "complete" && String(!!document.querySelector(".pill.f"))`
	want := "true"
	if file == "mixed.html" {
		ready = `document.readyState === "complete" && String(document.querySelectorAll("section").length)`
		want = "2"
	}
	return startPageChrome(t, page, ready, want)
}

func rtlNavProject(t *testing.T, port string) string {
	t.Helper()
	return projectFor(t, "http://127.0.0.1:"+port, "tv-rtl-nav", `,"focusClass":"f"`)
}

func mcpFocusedText(text string) map[string]any {
	return map[string]any{
		"kind":     "focused",
		"selector": map[string]any{"text": map[string]any{"value": text}},
	}
}

func mcpWithinFocusedLabel(text string) map[string]any {
	return map[string]any{
		"kind":     "within_bounds",
		"selector": map[string]any{"text": map[string]any{"value": text}},
		"other":    map[string]any{"resourceIdRegex": ".*", "state": map[string]any{"focused": true}},
	}
}

func yamlWithinFocusedLabel(text string) string {
	return "{kind: within_bounds, selector: {text: {value: " + jsonQ(text) +
		`}}, other: {resourceIdRegex: ".*", state: {focused: true}}}`
}

func TestTizenBrowserColorKeys(t *testing.T) {
	port := startRTLNavPage(t, "index.html")
	rig := newTBRig(t)
	dir := rtlNavProject(t, port)

	keys := []struct {
		key  string
		text string
	}{
		{"RED", "403 ColorF0Red"},
		{"GREEN", "404 ColorF1Green"},
		{"YELLOW", "405 ColorF2Yellow"},
		{"BLUE", "406 ColorF3Blue"},
	}
	s := &tbSteps{}
	for _, k := range keys {
		s.dpad(k.key)
		s.assert(predText("last-key", k.text))
	}
	writeTBTest(t, dir, "color.fahis.yaml", "color keys", s)
	rig.runPasses(dir, "color.fahis.yaml")

	m := startTBMCP(t, rig, dir)
	sid := m.session(true)
	m.ok("press_dpad", map[string]any{"sessionId": sid, "key": "YELLOW"})
	m.ok("assert_state", map[string]any{"sessionId": sid, "predicate": mcpTextPred("last-key", "405 ColorF2Yellow")})
	m.ok("execute_batch", map[string]any{"sessionId": sid, "actions": []any{
		map[string]any{"op": "press_dpad", "key": "YELLOW"},
	}})
	m.ok("assert_state", map[string]any{"sessionId": sid, "predicate": mcpTextPred("last-key", "405 ColorF2Yellow")})
	m.ok("end_session", map[string]any{"sessionId": sid})
	rig.noToolCalls()
}

func TestTizenBrowserFocusedLabel(t *testing.T) {
	port := startRTLNavPage(t, "index.html")
	rig := newTBRig(t)
	dir := rtlNavProject(t, port)

	m := startTBMCP(t, rig, dir)
	sid := m.session(true)
	focusedTexts := func() []string {
		t.Helper()
		var out struct {
			Texts []string `json:"texts"`
		}
		if err := json.Unmarshal(m.ok("get_focused_element", map[string]any{"sessionId": sid}), &out); err != nil {
			t.Fatal(err)
		}
		return out.Texts
	}
	if got := focusedTexts(); !slices.Equal(got, []string{"المكتبة"}) {
		t.Fatalf("focused texts = %v, want [المكتبة]", got)
	}
	m.ok("press_dpad", map[string]any{"sessionId": sid, "key": "LEFT"})
	if got := focusedTexts(); !slices.Equal(got, []string{"البحث"}) {
		t.Fatalf("focused texts after LEFT = %v, want [البحث]", got)
	}

	fails := func(pred map[string]any, wantHint bool) {
		t.Helper()
		env := m.call("assert_state", map[string]any{"sessionId": sid, "predicate": pred})
		if env.OK || env.Error == nil || env.Error.Code != "ASSERTION_FAILED" {
			t.Fatalf("assert_state %v: ok=%v error=%+v, want ASSERTION_FAILED", pred, env.OK, env.Error)
		}
		if got := strings.Contains(env.Error.Message, "inside the focused element"); got != wantHint {
			t.Fatalf("assert_state %v message %q: hint %v, want %v", pred, env.Error.Message, got, wantHint)
		}
	}
	fails(mcpFocusedText("البحث"), true)
	fails(mcpFocusedText("المكتبة"), false)

	m.ok("assert_state", map[string]any{"sessionId": sid, "predicate": mcpWithinFocusedLabel("البحث")})
	for _, other := range []string{"المكتبة", "الإعدادات"} {
		env := m.call("assert_state", map[string]any{"sessionId": sid, "predicate": mcpWithinFocusedLabel(other)})
		if env.OK || env.Error == nil || env.Error.Code != "ASSERTION_FAILED" {
			t.Fatalf("within_bounds %s: ok=%v error=%+v, want ASSERTION_FAILED", other, env.OK, env.Error)
		}
	}
	m.ok("end_session", map[string]any{"sessionId": sid})

	s := &tbSteps{}
	s.assert(yamlWithinFocusedLabel("البحث"))
	writeTBTest(t, dir, "lit.fahis.yaml", "lit label", s)
	rig.runPasses(dir, "lit.fahis.yaml")

	s = &tbSteps{}
	s.assert(yamlWithinFocusedLabel("المكتبة"))
	writeTBTest(t, dir, "other.fahis.yaml", "other label", s)
	out := t.TempDir()
	if res := rig.run(dir, "run", "other.fahis.yaml", "--target", "tv", "--report", "json", "--output", out); res.code != 1 {
		t.Fatalf("exit %d, want 1\n%s\n%s\n%s", res.code, res.stdout, res.stderr, allRunText(t, out))
	}
	rig.noToolCalls()
}

func TestTizenBrowserPageLanguage(t *testing.T) {
	rig := newTBRig(t)
	cases := []struct {
		file, locale, direction string
	}{
		{"index.html", "ar", "rtl"},
		{"body.html", "ar", "rtl"},
		{"container.html", "ar", "rtl"},
		{"mixed.html", "en", "ltr"},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			port := startRTLNavPage(t, tc.file)
			dir := rtlNavProject(t, port)
			m := startTBMCP(t, rig, dir)
			sid := m.session(true)
			var page struct {
				Locale          string `json:"locale"`
				LayoutDirection string `json:"layoutDirection"`
			}
			if err := json.Unmarshal(m.ok("get_screen", map[string]any{"sessionId": sid}), &page); err != nil {
				t.Fatal(err)
			}
			m.ok("end_session", map[string]any{"sessionId": sid})
			if page.Locale != tc.locale || page.LayoutDirection != tc.direction {
				t.Fatalf("locale %q layoutDirection %q, want %q/%q", page.Locale, page.LayoutDirection, tc.locale, tc.direction)
			}
		})
	}
	rig.noToolCalls()
}
