//go:build !windows

package qatizen

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// demoTest is a small valid Tizen test: wait for the demo's load focus, assert it.
func demoTest() string {
	return yamlTest("demo", waitDemoReady, stepAssertFocused("focused", "card-1"))
}

// openRun runs tests/a.fahis.yaml (demoTest) against target tv in a project with the given targets.
func openRun(t *testing.T, targets map[string]any) (result, fakeTools) {
	t.Helper()
	dir := project(t, targets, nil, map[string]string{"tests/a.fahis.yaml": demoTest()})
	return fahis(t, dir, "run", "tests/a.fahis.yaml", "--target", "tv", "--report", "json")
}

// openMCP starts `fahis mcp --target tv` on a project with targets and calls start_session (launch false).
func openMCP(t *testing.T, targets map[string]any) reply {
	t.Helper()
	dir := project(t, targets, nil, nil)
	c := startMCP(t, dir, baseEnv(t, t.TempDir(), newFakeTools(t)))
	return c.call("start_session", map[string]any{"target": "tv", "launch": false})
}

// TestQATizenOpen — SPEC AC 2, 4 (WebSocket), 6 (failure modes), 16 (browser parts): what `fahis run` and MCP
// decide when they open a Tizen browser target, against qa's fake DevTools endpoint (no browser needed).
func TestQATizenOpen(t *testing.T) {
	t.Run("tizen AC2 — fahis run and MCP no longer answer 'platform tizen is not supported yet'", func(t *testing.T) {
		f := newFakeDevTools(t) // answers, lists no page: the open goes past the platform check and stops at selection
		targets := map[string]any{"tv": tvTarget(f.Base(), nil)}
		r, tools := openRun(t, targets)
		if strings.Contains(r.Out, "not supported yet") {
			t.Errorf("fahis run still refuses tizen:\n%s", r.Out)
		}
		if !strings.Contains(r.Out, "no open page matches") {
			t.Errorf("fahis run did not reach page selection:\n%s", r.Out)
		}
		if len(f.Requests()) == 0 {
			t.Error("fahis run never asked the DevTools endpoint")
		}
		if c := tools.Calls(t); c != "" {
			t.Errorf("a browser target ran sdb/tizen:\n%s", c)
		}
		m := openMCP(t, targets)
		if strings.Contains(m.Message, "not supported yet") || m.Code == "UNSUPPORTED_CAPABILITY" {
			t.Errorf("MCP start_session still refuses tizen: %s %s", m.Code, m.Message)
		}
	})

	t.Run("tizen AC2 — a tizen TV (sdb) target is refused as Phase 1b, pointing to devtools; webos stays refused", func(t *testing.T) {
		// Phase 1a wires only the browser mode (PLAN § Phase 1a, opener). AC 14 (sdb wiring) is Phase 1b.
		r, tools := openRun(t, map[string]any{"tv": map[string]any{"platform": "tizen", "app": tizenApp, "device": "emulator-26101"}})
		if r.Code == 0 || !strings.Contains(r.Out, "UNSUPPORTED_CAPABILITY") || !strings.Contains(r.Out, "targets.tv.devtools") ||
			strings.Contains(r.Out, "platform tizen is not supported yet") {
			t.Errorf("sdb target: exit %d (want UNSUPPORTED_CAPABILITY naming targets.tv.devtools)\n%s", r.Code, r.Out)
		}
		if c := tools.Calls(t); c != "" {
			t.Errorf("Phase 1a ran sdb/tizen for a TV target:\n%s", c)
		}
		dir := project(t, map[string]any{"tv": map[string]any{"platform": "webos", "app": tizenApp, "device": "tv"}}, nil,
			map[string]string{"tests/a.fahis.yaml": strings.Replace(demoTest(), "tizen", "webos", 2)})
		w, _ := fahis(t, dir, "run", "tests/a.fahis.yaml", "--target", "tv", "--report", "json")
		if w.Code == 0 || !strings.Contains(w.Out, "not supported yet") {
			t.Errorf("webos is no longer refused: exit %d\n%s", w.Code, w.Out)
		}
	})

	t.Run("tizen AC16 — an unreachable DevTools port is PREREQUISITE_MISSING naming the endpoint and --remote-debugging-port (exit 3)", func(t *testing.T) {
		port := closedPort(t)
		ep := "http://127.0.0.1:" + port
		r, tools := openRun(t, map[string]any{"tv": tvTarget(ep, nil)})
		for _, want := range []string{"PREREQUISITE_MISSING", ep, "--remote-debugging-port=" + port} {
			if !strings.Contains(r.Out, want) {
				t.Errorf("output lacks %q\n%s", want, r.Out)
			}
		}
		if r.Code != 3 {
			t.Errorf("exit %d, want 3 (a setup problem, not a test failure)", r.Code)
		}
		if c := tools.Calls(t); c != "" {
			t.Errorf("ran sdb/tizen:\n%s", c)
		}
		m := openMCP(t, map[string]any{"tv": tvTarget(ep, nil)})
		if m.OK || m.Code != "PREREQUISITE_MISSING" || !strings.Contains(m.Message, "--remote-debugging-port="+port) {
			t.Errorf("MCP start_session: %s %s", m.Code, m.Message)
		}
	})

	t.Run("tizen AC6 — no matching page is PREREQUISITE_MISSING (exit 3) listing open pages without query, fragment or user info", func(t *testing.T) {
		f := newFakeDevTools(t)
		f.Pages = []map[string]any{
			fakePage("A", "page", "http://127.0.0.1:8080/other/index.html?token=qa-secret-a1#qa-frag-a1", "ws://127.0.0.1:1/devtools/page/A"),
			fakePage("B", "page", "https://qauser:qa-pass-b2@staging.example.com/tv/?token=qa-secret-b2", "ws://127.0.0.1:1/devtools/page/B"),
			fakePage("C", "page", "http://127.0.0.1:8080/FahisDemo0x/index.html", "ws://127.0.0.1:1/devtools/page/C"), // near miss
			// Not pages: a worker and an iframe under the app's path never count.
			fakePage("D", "service_worker", "http://127.0.0.1:8080/FahisDemo0/sw.js", "ws://127.0.0.1:1/devtools/page/D"),
			fakePage("E", "iframe", "http://127.0.0.1:8080/FahisDemo0/frame.html", "ws://127.0.0.1:1/devtools/page/E"),
		}
		r, _ := openRun(t, map[string]any{"tv": tvTarget(f.Base(), nil)})
		if r.Code != 3 {
			t.Errorf("exit %d, want 3", r.Code)
		}
		for _, want := range []string{"PREREQUISITE_MISSING", "/FahisDemo0/", "3 open pages", "http://127.0.0.1:8080/other/index.html",
			"https://staging.example.com/tv/", "set targets.tv.page"} {
			if !strings.Contains(r.Out, want) {
				t.Errorf("output lacks %q\n%s", want, r.Out)
			}
		}
		_, runDir := runRecord(t, r.Dir)
		for _, secret := range []string{"qa-secret-a1", "qa-frag-a1", "qa-pass-b2", "qa-secret-b2", "qauser"} {
			if strings.Contains(r.Out, secret) {
				t.Errorf("output shows %q", secret)
			}
			if hits := filesContaining(t, runDir, secret); len(hits) > 0 {
				t.Errorf("run files hold %q: %v", secret, hits)
			}
		}
		m := openMCP(t, map[string]any{"tv": tvTarget(f.Base(), nil)})
		if m.OK || m.Code != "PREREQUISITE_MISSING" {
			t.Errorf("MCP start_session: %s %s", m.Code, m.Message)
		}
		for _, secret := range []string{"qa-secret-a1", "qa-frag-a1", "qa-pass-b2", "qa-secret-b2"} {
			if strings.Contains(m.Raw, secret) {
				t.Errorf("MCP reply shows %q", secret)
			}
		}
	})

	t.Run("tizen AC6 — the page setting replaces the default matcher in the message", func(t *testing.T) {
		f := newFakeDevTools(t)
		f.Pages = []map[string]any{fakePage("A", "page", "http://127.0.0.1:8080/FahisDemo0/index.html", "ws://127.0.0.1:1/devtools/page/A")}
		r, _ := openRun(t, map[string]any{"tv": tvTarget(f.Base(), map[string]any{"page": "my-tv-app"})})
		if r.Code != 3 || !strings.Contains(r.Out, "/my-tv-app/") {
			t.Errorf("exit %d (want 3, naming /my-tv-app/)\n%s", r.Code, r.Out)
		}
		r, _ = openRun(t, map[string]any{"tv": tvTarget(f.Base(), map[string]any{"page": "http://127.0.0.1:8080/app/"})})
		if r.Code != 3 || !strings.Contains(r.Out, "http://127.0.0.1:8080/app/") {
			t.Errorf("prefix: exit %d (want 3, naming the prefix)\n%s", r.Code, r.Out)
		}
	})

	t.Run("tizen AC6 — two matching pages are AMBIGUOUS_SELECTOR saying to close tabs or narrow the page setting", func(t *testing.T) {
		f := newFakeDevTools(t)
		f.Pages = []map[string]any{
			fakePage("A", "page", "http://127.0.0.1:8080/FahisDemo0/index.html", "ws://127.0.0.1:1/devtools/page/A"),
			fakePage("B", "page", "http://127.0.0.1:8080/FahisDemo0/index.html?lang=en", "ws://127.0.0.1:1/devtools/page/B"),
		}
		r, _ := openRun(t, map[string]any{"tv": tvTarget(f.Base(), nil)})
		if r.Code == 0 || !strings.Contains(r.Out, "AMBIGUOUS_SELECTOR") || !strings.Contains(r.Out, "2 open pages match") ||
			!strings.Contains(r.Out, "targets.tv.page") {
			t.Errorf("exit %d (want AMBIGUOUS_SELECTOR, \"2 open pages match\", naming targets.tv.page)\n%s", r.Code, r.Out)
		}
		m := openMCP(t, map[string]any{"tv": tvTarget(f.Base(), nil)})
		if m.OK || m.Code != "AMBIGUOUS_SELECTOR" {
			t.Errorf("MCP start_session: %s %s", m.Code, m.Message)
		}
	})

	t.Run("tizen AC4 — a non-loopback or wss webSocketDebuggerUrl is POLICY_DENIED and never dialled", func(t *testing.T) {
		for _, ws := range []string{
			"ws://203.0.113.7:9222/devtools/page/A", // TEST-NET-3: a dial would hang, not fail fast
			"ws://example.com:9222/devtools/page/A",
			"wss://127.0.0.1:9222/devtools/page/A",
			"ws://0.0.0.0:9222/devtools/page/A",
		} {
			f := newFakeDevTools(t)
			f.Pages = []map[string]any{fakePage("A", "page", "http://127.0.0.1:8080/FahisDemo0/index.html", ws)}
			r, _ := openRun(t, map[string]any{"tv": tvTarget(f.Base(), nil)})
			if r.Code == 0 || !strings.Contains(r.Out, "POLICY_DENIED") {
				t.Errorf("%s: exit %d (want POLICY_DENIED)\n%s", ws, r.Code, r.Out)
			}
			if r.Took > 20*time.Second {
				t.Errorf("%s: took %s (did it dial?)", ws, r.Took)
			}
			m := openMCP(t, map[string]any{"tv": tvTarget(f.Base(), nil)})
			if m.OK || m.Code != "POLICY_DENIED" {
				t.Errorf("%s: MCP start_session %s %s", ws, m.Code, m.Message)
			}
		}
	})

	t.Run("tizen AC4 — MCP re-checks the DevTools endpoint when it opens a session", func(t *testing.T) {
		// A config edited after the server started (MCP re-reads it) must not slip a non-loopback endpoint past the
		// load-time check: start with a valid file, then rewrite it.
		dir := project(t, map[string]any{"tv": tvTarget("http://127.0.0.1:"+closedPort(t), nil)}, nil, nil)
		c := startMCP(t, dir, baseEnv(t, t.TempDir(), newFakeTools(t)))
		writeConfig(t, dir, map[string]any{"tv": tvTarget("http://192.168.1.10:9222", nil)}, nil)
		m := c.call("start_session", map[string]any{"target": "tv", "launch": false})
		// Refused as a policy problem: POLICY_DENIED itself, or the config re-read failing on it (INVALID_INPUT
		// "fahis.config.json could not be re-read: POLICY_DENIED: … loopback"). Never an attempt on the endpoint.
		if m.OK || !strings.Contains(m.Code+" "+m.Message, "POLICY_DENIED") || !strings.Contains(m.Message, "loopback") {
			t.Errorf("start_session after the config changed: %s %s", m.Code, m.Message)
		}
		if m.Code == "PREREQUISITE_MISSING" {
			t.Errorf("start_session tried the non-loopback endpoint: %s", m.Message)
		}
	})
}

// TestQATizenApp — SPEC §7 / §8 (Phase 1a part of AC 15, listed in AC 16's error table): `fahis app install|launch|
// stop` on a browser DevTools target is UNSUPPORTED_CAPABILITY and runs neither sdb nor tizen.
func TestQATizenApp(t *testing.T) {
	t.Run("tizen AC16 — fahis app install, launch and stop refuse a browser DevTools target (UNSUPPORTED_CAPABILITY)", func(t *testing.T) {
		f := newFakeDevTools(t)
		dir := project(t, map[string]any{"tv": tvTarget(f.Base(), nil)}, nil, map[string]string{"app.wgt": "not a zip"})
		for _, args := range [][]string{
			{"app", "install", "app.wgt", "--target", "tv"},
			{"app", "launch", tizenApp, "--target", "tv"},
			{"app", "stop", tizenApp, "--target", "tv"},
		} {
			r, tools := fahis(t, dir, args...)
			if r.Code == 0 || !strings.Contains(r.Out, "is a browser DevTools target") {
				t.Errorf("%v: exit %d (want UNSUPPORTED_CAPABILITY, \"target tv is a browser DevTools target\")\n%s", args, r.Code, r.Out)
			}
			if c := tools.Calls(t); c != "" {
				t.Errorf("%v ran sdb/tizen:\n%s", args, c)
			}
		}
	})
}

// doctorReport is `fahis doctor --json`.
type doctorReport struct {
	Checks []struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Summary  string `json:"summary"`
		Evidence string `json:"evidence"`
		Fix      string `json:"fix"`
	} `json:"checks"`
}

func (d doctorReport) byID(id string) (status, text, fix string, ok bool) {
	for _, c := range d.Checks {
		if c.ID == id {
			return c.Status, c.Summary + " " + c.Evidence, c.Fix, true
		}
	}
	return "", "", "", false
}

// doctor runs `fahis doctor --platform tizen --json` on a project with targets and parses its report.
func doctor(t *testing.T, targets map[string]any) (doctorReport, result, fakeTools) {
	t.Helper()
	dir := project(t, targets, nil, nil)
	r, tools := fahis(t, dir, "doctor", "--platform", "tizen", "--json")
	var rep doctorReport
	start := strings.Index(r.Out, "{")
	if start < 0 || json.Unmarshal([]byte(r.Out[start:]), &rep) != nil {
		t.Fatalf("doctor --json output is not a report:\n%s", r.Out)
	}
	return rep, r, tools
}

// TestQATizenDoctor — SPEC AC 16a (doctor half): `fahis doctor --platform tizen` on a devtools target.
func TestQATizenDoctor(t *testing.T) {
	t.Run("tizen AC16a — doctor reports a devtools target's endpoint and Browser version and does not fail on a missing sdb", func(t *testing.T) {
		f := newFakeDevTools(t) // Browser "Chrome/63.0.3239.0", Chromium 63's reply shape
		rep, r, tools := doctor(t, map[string]any{"tv": tvTarget(f.Base(), nil)})
		st, text, _, ok := rep.byID("tizen.devtools.tv")
		if !ok || st != "pass" || !strings.Contains(text, "Chrome/63.0.3239.0") || !strings.Contains(text, f.Base()) {
			t.Errorf("tizen.devtools.tv = %q %q (want pass with the endpoint and Chrome/63.0.3239.0)\n%s", st, text, r.Out)
		}
		if st, text, _, ok := rep.byID("tizen.tools"); ok && st != "not_applicable" {
			t.Errorf("tizen.tools = %q %q (want not_applicable: every tizen target is a browser target)", st, text)
		}
		for _, c := range rep.Checks {
			if strings.HasPrefix(c.ID, "tizen.") && c.Status == "fail" {
				t.Errorf("tizen check %s fails: %s %s", c.ID, c.Summary, c.Evidence)
			}
		}
		// doctor may probe the TV tools' versions (read-only; their failure is what makes tizen.tools not_applicable,
		// SPEC AC 16a "does not fail for a missing sdb"), but must run nothing else with sdb or tizen.
		for _, line := range strings.Split(strings.TrimSpace(tools.Calls(t)), "\n") {
			if line != "" && line != "sdb version" && line != "tizen version" {
				t.Errorf("doctor ran more than a version probe for a browser target: %q\n%s", line, tools.Calls(t))
			}
		}
	})

	t.Run("tizen AC16a — doctor fails a devtools target whose endpoint does not answer, with the fix", func(t *testing.T) {
		port := closedPort(t)
		rep, r, _ := doctor(t, map[string]any{"tv": tvTarget("http://127.0.0.1:"+port, nil)})
		st, text, fix, ok := rep.byID("tizen.devtools.tv")
		if !ok || st != "fail" || !strings.Contains(text+fix, "--remote-debugging-port") {
			t.Errorf("tizen.devtools.tv = %q %q fix %q (want fail naming --remote-debugging-port)\n%s", st, text, fix, r.Out)
		}
		if r.Code == 0 {
			t.Errorf("doctor exits 0 with a failing check")
		}
	})

	t.Run("tizen AC16a — doctor checks every browser target and still checks the TV tools when a TV target exists", func(t *testing.T) {
		f := newFakeDevTools(t)
		rep, r, _ := doctor(t, map[string]any{
			"tv":  tvTarget(f.Base(), nil),
			"tv2": tvTarget("http://127.0.0.1:"+closedPort(t), nil),
			"set": map[string]any{"platform": "tizen", "app": tizenApp, "device": "emulator-26101"},
		})
		if st, _, _, _ := rep.byID("tizen.devtools.tv"); st != "pass" {
			t.Errorf("tizen.devtools.tv = %q\n%s", st, r.Out)
		}
		if st, _, _, _ := rep.byID("tizen.devtools.tv2"); st != "fail" {
			t.Errorf("tizen.devtools.tv2 = %q\n%s", st, r.Out)
		}
		if st, _, _, ok := rep.byID("tizen.tools"); !ok || st == "not_applicable" {
			t.Errorf("tizen.tools = %q (a TV target needs sdb and tizen: it must be checked)\n%s", st, r.Out)
		}
		if _, _, _, ok := rep.byID("tizen.devtools.set"); ok {
			t.Errorf("an sdb target got a devtools check")
		}
	})
}
