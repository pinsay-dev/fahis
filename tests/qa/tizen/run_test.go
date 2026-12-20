//go:build !windows

package qatizen

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

// env is a fresh FAHIS_HOME and fresh fake tools; it returns the environment and the tools.
func env(t *testing.T) ([]string, fakeTools) {
	t.Helper()
	tools := newFakeTools(t)
	return baseEnv(t, t.TempDir(), tools), tools
}

// mustRefuse runs the YAML file name and fails unless the run fails (any non-zero exit) with every want in its
// output.
func mustRefuse(t *testing.T, dir, name string, e []string, want ...string) result {
	t.Helper()
	r := fahisEnv(t, dir, e, 3*time.Minute, "run", name, "--target", "tv", "--report", "json")
	if r.Code == 0 {
		t.Errorf("fahis run %s passed; want a refusal with %q\n%s", name, want, r.Out)
	}
	for _, w := range want {
		if !strings.Contains(r.Out, w) {
			t.Errorf("fahis run %s: output lacks %q\n%s", name, w, r.Out)
		}
	}
	return r
}

// mediaKeys are the eight TV media keys: press_dpad name, DOM key name, keyCode (SPEC §5, PLAN § Phase 1a Keys).
var mediaKeys = []struct {
	Name, Key string
	Code      int
}{
	{"MEDIA_PLAY", "MediaPlay", 415},
	{"MEDIA_PAUSE", "MediaPause", 19},
	{"MEDIA_PLAY_PAUSE", "MediaPlayPause", 10252},
	{"MEDIA_STOP", "MediaStop", 413},
	{"MEDIA_FAST_FORWARD", "MediaFastForward", 417},
	{"MEDIA_REWIND", "MediaRewind", 412},
	{"MEDIA_NEXT", "MediaTrackNext", 10233},
	{"MEDIA_PREVIOUS", "MediaTrackPrevious", 10232},
}

// lastKeyName is the demo's label of the last keydown's `key` (T09 added <output id="last-key-name"> beside
// #last-key, which shows the keyCode; examples/demo-web/index.html).
const lastKeyName = "last-key-name"

// TestQATizenRun — `fahis run` on a Tizen browser target in headless Chrome (FAHIS_CHROME): SPEC AC 3, 6, 7–12,
// 16, 16a.
func TestQATizenRun(t *testing.T) {
	requireChrome(t)

	t.Run("tizen AC3 — fahis run passes a Tizen YAML test on a devtools target and never calls sdb or tizen", func(t *testing.T) {
		// Served copy: http://127.0.0.1:P/FahisDemo0/index.html, matched by the app id's package (no page setting).
		test := yamlTest("served", waitDemoReady,
			stepDpad("select", "SELECT", 1),
			stepWaitText("selected", "selected", "card-1"),
			stepAssertText("enter-code", "last-key", "13"))
		dir, _, _ := browserProject(t, "", nil, map[string]string{"tests/a.fahis.yaml": test})
		e, tools := env(t)
		r := mustRun(t, dir, "tests/a.fahis.yaml", e)
		if c := tools.Calls(t); c != "" {
			t.Errorf("fahis run called sdb/tizen:\n%s", c)
		}
		rec, _ := runRecord(t, dir)
		if st := str(testsOf(t, rec)[0], "result"); st != "passed" {
			t.Errorf("test result %q", st)
		}
		// setup.launch defaults to true: a browser target attaches and warns instead of launching a .wgt.
		if !strings.Contains(r.Out+asJSON(rec), "do not launch a .wgt") {
			t.Errorf("no warning that browser DevTools targets do not launch a .wgt\n%s", r.Out)
		}

		// file:// copy of examples/demo-web, matched by page "demo-web".
		abs := filepath.Join(repoRoot(), "examples", "demo-web", "index.html")
		c := startChrome(t, (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String())
		dir2 := project(t, map[string]any{"tv": tvTarget(c.Base, map[string]any{"page": "demo-web"})}, nil,
			map[string]string{"tests/a.fahis.yaml": test})
		e2, tools2 := env(t)
		mustRun(t, dir2, "tests/a.fahis.yaml", e2)
		if c := tools2.Calls(t); c != "" {
			t.Errorf("fahis run (file://) called sdb/tizen:\n%s", c)
		}
	})

	t.Run("tizen AC6 — with several tabs open, fahis run attaches to the one page the target matches", func(t *testing.T) {
		app := appServer(t)
		en := demoURL(app, "FahisDemo0", "en", "")
		ar := demoURL(app, "FahisDemo0x", "", "") // a near-miss segment: never /FahisDemo0/
		c := startChrome(t, en, ar, app+"/qa/nofocus/")
		english := yamlTest("english", waitDemoReady, stepAssertText("title", "title", "Fahis TV demo"))
		arabic := yamlTest("arabic", waitDemoReady, stepAssertText("title", "title", "فاحص — عرض التلفاز"))
		for name, cse := range map[string]struct {
			page any
			test string
		}{
			"default /FahisDemo0/ (package of the app id)": {nil, english},
			"page segment FahisDemo0x":                     {"FahisDemo0x", arabic},
			"page URL prefix":                              {app + "/FahisDemo0x/", arabic},
		} {
			dir := project(t, map[string]any{"tv": tvTarget(c.Base, map[string]any{"page": cse.page})}, nil,
				map[string]string{"tests/a.fahis.yaml": cse.test})
			e, _ := env(t)
			r := fahisEnv(t, dir, e, 3*time.Minute, "run", "tests/a.fahis.yaml", "--target", "tv", "--report", "json")
			if r.Code != 0 {
				t.Errorf("%s: exit %d (attached to the wrong page?)\n%s", name, r.Code, r.Out)
			}
		}
	})

	t.Run("tizen AC6 — a page URL prefix on a non-loopback origin selects the page while the WebSocket stays loopback", func(t *testing.T) {
		app := appServer(t)
		c := startChrome(t, demoURL(app, "FahisDemo0", "en", ""), demoURL(app, "FahisDemo0x", "", ""))
		f := newFakeDevTools(t)
		f.Upstream = c.Base
		f.Rewrite = func(u string) string { // the English demo looks hosted on a staging server (hosted web app)
			if strings.Contains(u, "/FahisDemo0/") {
				return "https://staging.example.com/tv/index.html?lang=en&token=qa-secret-z9#frag"
			}
			return u
		}
		dir := project(t, map[string]any{"tv": tvTarget(f.Base(), map[string]any{"page": "https://staging.example.com/tv/"})}, nil,
			map[string]string{"tests/a.fahis.yaml": yamlTest("hosted", waitDemoReady, stepAssertText("title", "title", "Fahis TV demo"))})
		e, _ := env(t)
		r := mustRun(t, dir, "tests/a.fahis.yaml", e)
		_, runDir := runRecord(t, dir)
		if strings.Contains(r.Out, "qa-secret-z9") || len(filesContaining(t, runDir, "qa-secret-z9")) > 0 {
			t.Errorf("the page URL's query reached the output or the run folder")
		}
	})

	t.Run("tizen AC7 — press_dpad UP, DOWN, LEFT, RIGHT, SELECT and BACK through fahis run, with repeat (English LTR)", func(t *testing.T) {
		test := yamlTest("dpad-ltr", waitDemoReady,
			stepDpad("right", "RIGHT", 1), stepWaitFocused("on-card-2", "card-2"),
			stepDpad("down", "DOWN", 1), stepWaitFocused("on-card-5", "card-5"),
			stepDpad("left", "LEFT", 1), stepWaitFocused("on-card-4", "card-4"),
			stepDpad("up", "UP", 1), stepWaitFocused("on-card-1", "card-1"),
			stepDpad("right-twice", "RIGHT", 2), stepWaitFocused("on-card-3", "card-3"),
			stepAssertFocused("card-3-focused", "card-3"),
			stepDpad("select", "SELECT", 1), stepWaitText("selected", "selected", "card-3"),
			stepDpad("back-twice", "BACK", 2), stepWaitText("back-status", "back-status", "back:10009:2"),
			stepAssertText("back-code", "last-key", "10009"))
		dir, _, _ := browserProject(t, "en", nil, map[string]string{"tests/a.fahis.yaml": test})
		e, _ := env(t)
		mustRun(t, dir, "tests/a.fahis.yaml", e)
	})

	t.Run("tizen AC7 — LEFT and RIGHT stay physical on an Arabic RTL page (never mirrored)", func(t *testing.T) {
		// RTL grid: card-1 is on the right, so the physical LEFT key reaches card-2.
		test := yamlTest("dpad-rtl", waitDemoReady,
			"  - id: rtl\n    assert:\n      predicate: {kind: layout_direction, selector: {resourceId: cards}, expected: rtl}\n",
			stepDpad("left", "LEFT", 1), stepWaitFocused("on-card-2", "card-2"),
			stepDpad("right", "RIGHT", 1), stepWaitFocused("back-on-card-1", "card-1"),
			stepAssertFocused("card-1-focused", "card-1"))
		dir, _, _ := browserProject(t, "", nil, map[string]string{"tests/a.fahis.yaml": test})
		e, _ := env(t)
		mustRun(t, dir, "tests/a.fahis.yaml", e)
	})

	t.Run("tizen AC7 — press_dpad HOME is UNSUPPORTED_CAPABILITY", func(t *testing.T) {
		test := yamlTest("home", waitDemoReady, stepDpad("home", "HOME", 1), stepAssertFocused("focused", "card-1"))
		dir, _, _ := browserProject(t, "en", nil, map[string]string{"tests/a.fahis.yaml": test})
		e, _ := env(t)
		mustRefuse(t, dir, "tests/a.fahis.yaml", e, "UNSUPPORTED_CAPABILITY", "HOME")
	})

	t.Run("tizen AC8 — each TV media key reaches the page with its exact key name and key code (fahis run)", func(t *testing.T) {
		steps := []string{waitDemoReady}
		for i, k := range mediaKeys {
			repeat := 1
			if i == len(mediaKeys)-1 {
				repeat = 3
			}
			id := strings.ToLower(strings.ReplaceAll(k.Name, "_", "-"))
			steps = append(steps, stepDpad(id, k.Name, repeat),
				stepWaitText(id+"-code", "last-key", fmt.Sprint(k.Code)),
				stepAssertText(id+"-name", lastKeyName, k.Key))
		}
		dir, _, _ := browserProject(t, "en", nil, map[string]string{"tests/a.fahis.yaml": yamlTest("media", steps...)})
		e, _ := env(t)
		mustRun(t, dir, "tests/a.fahis.yaml", e)
	})

	t.Run("tizen AC9 — press_key enter, back, backspace and tab are delivered", func(t *testing.T) {
		test := yamlTest("keys", waitDemoReady,
			stepKey("enter", "enter", 1), stepWaitText("selected", "selected", "card-1"), stepAssertText("enter-code", "last-key", "13"),
			stepKey("back", "back", 1), stepWaitText("back-1", "back-status", "back:10009:1"),
			stepKey("back-twice", "back", 2), stepWaitText("back-3", "back-status", "back:10009:3"),
			stepKey("backspace", "backspace", 1), stepWaitText("backspace-code", "last-key", "8"),
			stepKey("tab", "tab", 1), stepWaitText("tab-code", "last-key", "9"),
			stepAssertText("last", "last-key", "9"))
		dir, _, _ := browserProject(t, "en", nil, map[string]string{"tests/a.fahis.yaml": test})
		e, _ := env(t)
		mustRun(t, dir, "tests/a.fahis.yaml", e)
	})

	t.Run("tizen AC9 — press_key home and search are UNSUPPORTED_CAPABILITY", func(t *testing.T) {
		dir, _, _ := browserProject(t, "en", nil, map[string]string{
			"tests/home.fahis.yaml":   yamlTest("home", waitDemoReady, stepKey("home", "home", 1), stepAssertFocused("f", "card-1")),
			"tests/search.fahis.yaml": yamlTest("search", waitDemoReady, stepKey("search", "search", 1), stepAssertFocused("f", "card-1")),
		})
		for _, name := range []string{"home", "search"} {
			e, _ := env(t)
			mustRefuse(t, dir, "tests/"+name+".fahis.yaml", e, "UNSUPPORTED_CAPABILITY", name)
		}
	})

	t.Run("tizen AC10 — fill writes Arabic, Latin, Arabic-Indic digits and whitespace verbatim, fires input and change, erase_text deletes code points or clears", func(t *testing.T) {
		app := appServer(t)
		c := startChrome(t, app+"/qa/form/")
		text := " أهلاً  Ahmed ١٢٣\tok 😀ab"
		afterErase := " أهلاً  Ahmed ١٢٣\tok " // erase_text chars: 3 removes 3 code points: 😀 (two UTF-16 units), a, b
		u16 := func(s string) string { return fmt.Sprint(len(utf16.Encode([]rune(s)))) }
		fill := func(id, field, value string) string {
			return fmt.Sprintf("  - id: %s\n    fill:\n      target: {selector: {resourceId: %s}}\n      text: %s\n", id, field, quote(value))
		}
		test := yamlTest("fill", stepWaitFocused("ready", "field"),
			fill("fill-field", "field", text),
			stepWaitText("len", "value-len", u16(text)),
			"  - id: input-fired\n    assert:\n      predicate: {kind: text, selector: {resourceId: inputs}, regex: \"[1-9][0-9]*\"}\n",
			"  - id: change-fired\n    assert:\n      predicate: {kind: text, selector: {resourceId: changes}, regex: \"[1-9][0-9]*\"}\n",
			"  - id: erase-3\n    erase_text:\n      target: {selector: {resourceId: field}}\n      chars: 3\n",
			stepWaitText("len-after-erase", "value-len", u16(afterErase)),
			"  - id: erase-all\n    erase_text:\n      target: {selector: {resourceId: field}}\n",
			stepWaitText("cleared", "value-len", "0"),
			fill("fill-notes", "notes", "سطر ١\nline 2"),
			stepWaitText("notes-len", "value-len", u16("سطر ١\nline 2")),
			fill("fill-rich", "rich", "نص  غني"),
			stepWaitText("rich-len", "value-len", u16("نص  غني")))
		dir := project(t, map[string]any{"tv": tvTarget(c.Base, map[string]any{"page": "form"})}, nil,
			map[string]string{"tests/a.fahis.yaml": test})
		e, _ := env(t)
		mustRun(t, dir, "tests/a.fahis.yaml", e)
		rec, _ := runRecord(t, dir)
		// fahis run records a verified fill as a passed step with outcome "confirmed" (as on Android); a fill whose DOM
		// value does not read back as the text (verification "mismatch") fails with INPUT_VERIFICATION_UNAVAILABLE
		// (internal/runner/runner.go), checked below on a field that rewrites its value.
		fills := 0
		for _, st := range stepsOf(t, rec) {
			if op, _ := st["op"].(string); op == "fill" || op == "erase_text" {
				fills++
				if st["status"] != "passed" || st["outcome"] != "confirmed" {
					t.Errorf("run.json step %v: status %v outcome %v, want passed and confirmed", st["id"], st["status"], st["outcome"])
				}
			}
		}
		if fills != 5 {
			t.Errorf("run.json records %d fill/erase_text steps, want 5: %s", fills, asJSON(rec))
		}
		mismatch := yamlTest("mismatch", "  - id: ready\n    wait:\n      predicate: {kind: exists, selector: {resourceId: upper}}\n", fill("fill-upper", "upper", "abc"),
			stepAssertText("upper-len", "value-len", "0"))
		dir2 := project(t, map[string]any{"tv": tvTarget(c.Base, map[string]any{"page": "form"})}, nil,
			map[string]string{"tests/m.fahis.yaml": mismatch})
		mustFail(t, dir2, "tests/m.fahis.yaml", e, 1, "INPUT_VERIFICATION_UNAVAILABLE")
	})

	t.Run("tizen AC10 — a password field filled from a secret never shows the value in output, run.json or reports", func(t *testing.T) {
		const pin = "qa-pin-60417"
		test := head("secret") + "secrets:\n  pin: QA_TIZEN_PIN\nsteps:\n" + waitDemoReady +
			"  - id: fill-pin\n    fill:\n      target: {selector: {resourceId: pin-input}}\n      secret: pin\n" +
			stepAssertFocused("still-focused", "pin-input")
		dir, _, _ := browserProject(t, "en", map[string]any{"allowedSecretEnv": []string{"QA_TIZEN_PIN"}},
			map[string]string{"tests/a.fahis.yaml": test})
		e, _ := env(t)
		e = append(e, "QA_TIZEN_PIN="+pin)
		r := fahisEnv(t, dir, e, 3*time.Minute, "run", "tests/a.fahis.yaml", "--target", "tv", "--report", "json,junit,html,md")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s", r.Code, r.Out)
		}
		if strings.Contains(r.Out, pin) {
			t.Error("the secret is in the output")
		}
		if hits := filesContaining(t, filepath.Join(dir, ".fahis"), pin); len(hits) > 0 {
			t.Errorf("the secret is in run files: %v", hits)
		}
	})

	t.Run("tizen AC10 — fill with inputMode ime is UNSUPPORTED_CAPABILITY", func(t *testing.T) {
		test := yamlTest("ime", waitDemoReady,
			"  - id: ime\n    fill:\n      target: {selector: {resourceId: name-input}}\n      text: \"أهلا\"\n      inputMode: ime\n",
			stepAssertFocused("f", "card-1"))
		dir, _, _ := browserProject(t, "en", nil, map[string]string{"tests/a.fahis.yaml": test})
		e, _ := env(t)
		mustRefuse(t, dir, "tests/a.fahis.yaml", e, "UNSUPPORTED_CAPABILITY", "ime")
	})

	t.Run("tizen AC11 — focused holds for the focused card and fails when only <body> is active", func(t *testing.T) {
		app := appServer(t)
		c := startChrome(t, demoURL(app, "FahisDemo0", "en", ""), app+"/qa/nofocus/", app+"/qa/bodyfocus/")
		oneFocused := func(n int) string {
			return fmt.Sprintf("  - id: focused-count\n    assert:\n      predicate: {kind: count, selector: {resourceIdRegex: \".*\", state: {focused: true}}, expected: %d}\n", n)
		}
		for name, cse := range map[string]struct {
			page, test string
			pass       bool
			want       string
		}{
			"demo: card-1 focused, exactly one element focused": {"FahisDemo0",
				yamlTest("demo", waitDemoReady, stepAssertFocused("card-1", "card-1"), oneFocused(1)), true, ""},
			"nothing focused: no element reports focus": {"nofocus",
				yamlTest("none", "  - id: ready\n    wait:\n      predicate: {kind: exists, selector: {resourceId: btn}}\n", oneFocused(0)), true, ""},
			"nothing focused: focused on <body> fails": {"nofocus",
				yamlTest("body", "  - id: ready\n    wait:\n      predicate: {kind: exists, selector: {resourceId: btn}}\n",
					stepAssertFocused("body-focused", "page-body")), false, "body-focused"},
			"nothing focused: focused on <html> fails": {"nofocus",
				yamlTest("html", "  - id: ready\n    wait:\n      predicate: {kind: exists, selector: {resourceId: btn}}\n",
					stepAssertFocused("html-focused", "page-root")), false, "html-focused"},
			"a focusable <body> (tabindex 0) that has focus is focused": {"bodyfocus",
				yamlTest("tabindex-body", stepWaitText("ready", "status", "body-focused"), stepAssertFocused("body-focused", "page-body"), oneFocused(1)), true, ""},
		} {
			dir := project(t, map[string]any{"tv": tvTarget(c.Base, map[string]any{"page": cse.page})}, nil,
				map[string]string{"tests/a.fahis.yaml": cse.test})
			e, _ := env(t)
			r := fahisEnv(t, dir, e, 3*time.Minute, "run", "tests/a.fahis.yaml", "--target", "tv", "--report", "json")
			switch {
			case cse.pass && r.Code != 0:
				t.Errorf("%s: exit %d, want a pass\n%s", name, r.Code, r.Out)
			case !cse.pass && (r.Code != 1 || !strings.Contains(r.Out, cse.want)):
				t.Errorf("%s: exit %d, want a test failure (1) at step %s\n%s", name, r.Code, cse.want, r.Out)
			}
		}
	})

	t.Run("tizen AC12 — every observation predicate holds on the English demo as on Android TV", func(t *testing.T) {
		a := func(id, pred string) string {
			return "  - id: " + id + "\n    assert:\n      predicate: " + pred + "\n"
		}
		test := yamlTest("predicates-en", waitDemoReady,
			a("exists", "{kind: exists, selector: {resourceId: card-1}}"),
			a("absent", "{kind: absent, selector: {resourceId: no-such-element}}"),
			a("count", "{kind: count, selector: {resourceIdRegex: \"card-[1-6]\"}, expected: 6}"),
			a("visible", "{kind: visible, selector: {resourceId: title}}"),
			a("enabled", "{kind: enabled, selector: {resourceId: card-1}}"),
			a("focused", "{kind: focused, selector: {resourceId: card-1}}"),
			a("text-exact", "{kind: text, selector: {resourceId: title}, expected: \"Fahis TV demo\", match: exact}"),
			a("text-contains", "{kind: text, selector: {resourceId: title}, contains: \"TV demo\"}"),
			a("text-regex", "{kind: text, selector: {resourceId: title}, regex: \"Fahis [A-Z]+ demo\"}"),
			a("text-negate", "{kind: text, selector: {resourceId: title}, expected: \"Other app\", negate: true}"),
			a("digits", "{kind: digits, selector: {resourceId: mixed}, expected: arabic_indic}"),
			a("no-bidi", "{kind: no_bidi_controls, selector: {resourceId: title}}"),
			a("ltr", "{kind: layout_direction, selector: {resourceId: cards}, expected: ltr}"),
			a("within", "{kind: within_bounds, selector: {resourceId: card-1}, other: {resourceId: cards}}"),
			a("left-of", "{kind: relation, selector: {resourceId: card-1}, other: {resourceId: card-2}, relation: left_of}"),
			a("above", "{kind: relation, selector: {resourceId: card-1}, other: {resourceId: card-4}, relation: above}"),
			a("aligned", "{kind: relation, selector: {resourceId: card-1}, other: {resourceId: card-4}, relation: aligned_start, direction: ltr}"),
			a("no-overflow", "{kind: no_overflow, selector: {resourceId: overflow-box}}"))
		dir, _, _ := browserProject(t, "en", nil, map[string]string{"tests/a.fahis.yaml": test})
		e, _ := env(t)
		mustRun(t, dir, "tests/a.fahis.yaml", e)
	})

	t.Run("tizen AC12 — Arabic matching profiles, Latin digits and RTL relations hold on the Arabic demo", func(t *testing.T) {
		a := func(id, pred string) string {
			return "  - id: " + id + "\n    assert:\n      predicate: " + pred + "\n"
		}
		test := yamlTest("predicates-ar", waitDemoReady,
			// ar folds harakat: the title written with a kasra matches.
			a("text-ar", "{kind: text, selector: {resourceId: title}, expected: \"فاحِص — عرض التلفاز\", match: ar}"),
			a("text-ar-search", "{kind: text, selector: {resourceId: title}, contains: \"التلفاز\", match: ar-search}"),
			a("text-nfc", "{kind: text, selector: {resourceId: title}, expected: \"فاحص — عرض التلفاز\", match: nfc}"),
			a("text-exact-negate", "{kind: text, selector: {resourceId: title}, expected: \"فاحِص — عرض التلفاز\", match: exact, negate: true}"),
			a("digits-latin", "{kind: digits, selector: {resourceId: mixed}, expected: latin}"),
			a("rtl", "{kind: layout_direction, selector: {resourceId: cards}, expected: rtl}"),
			a("right-of", "{kind: relation, selector: {resourceId: card-1}, other: {resourceId: card-2}, relation: right_of}"),
			a("aligned-rtl", "{kind: relation, selector: {resourceId: card-1}, other: {resourceId: card-4}, relation: aligned_start, direction: rtl}"))
		dir, _, _ := browserProject(t, "", nil, map[string]string{"tests/a.fahis.yaml": test})
		e, _ := env(t)
		mustRun(t, dir, "tests/a.fahis.yaml", e)
	})

	t.Run("tizen AC12 — a failing no_overflow writes a masked failure screenshot", func(t *testing.T) {
		app := appServer(t)
		c := startChrome(t, demoURL(app, "FahisDemo0", "en", "defects=overflow"))
		test := yamlTest("overflow", waitDemoReady,
			"  - id: overflow\n    assert:\n      predicate: {kind: no_overflow, selector: {resourceId: overflow-box}}\n")
		dir := project(t, map[string]any{"tv": tvTarget(c.Base, nil)},
			map[string]any{"privacy": map[string]any{"failureScreenshots": "masked"}},
			map[string]string{"tests/a.fahis.yaml": test})
		e, _ := env(t)
		mustFail(t, dir, "tests/a.fahis.yaml", e, 1, "overflow")
		rec, runDir := runRecord(t, dir)
		var pngs []string
		_ = filepath.Walk(runDir, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && strings.HasSuffix(p, ".png") {
				pngs = append(pngs, p)
			}
			return nil
		})
		if len(pngs) == 0 {
			t.Errorf("no failure screenshot in %s", runDir)
		}
		// run.json says the failure screenshots are masked in its privacy block and lists the screenshot as a
		// failure_screenshot artifact of the failing step (the same record Android writes).
		if p, _ := rec["privacy"].(map[string]any); p == nil || p["failureScreenshots"] != "masked" {
			t.Errorf("run.json privacy.failureScreenshots is not masked: %s", asJSON(rec["privacy"]))
		}
		shot := false
		for _, a := range artifactsOf(t, rec) {
			if a["kind"] == "failure_screenshot" && a["stepId"] == "overflow" && strings.HasSuffix(fmt.Sprint(a["path"]), ".png") {
				shot = true
			}
		}
		if !shot {
			t.Errorf("run.json lists no failure_screenshot artifact for step overflow: %s", asJSON(rec))
		}
		if ev := os.Getenv("QA_EVIDENCE"); ev != "" && len(pngs) > 0 {
			b, err := os.ReadFile(pngs[0])
			if err != nil {
				t.Fatalf("read failure screenshot %s: %v", pngs[0], err)
			}
			dst := filepath.Join(ev, "tizen-ac12-masked-failure-screenshot.png")
			if err := os.WriteFile(dst, b, 0o644); err != nil {
				t.Fatalf("write evidence %s: %v", dst, err)
			}
		}
	})

	t.Run("tizen AC12 — visual_match: no baseline fails with a candidate, the approved candidate passes, another element does not", func(t *testing.T) {
		vm := func(name, id string) string {
			return yamlTest(name, waitDemoReady,
				"  - id: look\n    assert:\n      predicate: {kind: visual_match, baseline: tizen/card.png, maxDiffRatio: 0.01, selector: {resourceId: "+id+"}}\n")
		}
		dir, _, _ := browserProject(t, "en", map[string]any{"privacy": map[string]any{"screenshots": "masked", "failureScreenshots": "masked"}},
			map[string]string{"tests/card3.fahis.yaml": vm("card-3", "card-3"), "tests/card2.fahis.yaml": vm("card-2", "card-2")})
		e, _ := env(t)
		r := fahisEnv(t, dir, e, 3*time.Minute, "run", "tests/card3.fahis.yaml", "--target", "tv", "--report", "json", "--record-baselines")
		if r.Code != 1 || !strings.Contains(r.Out, "BASELINE_NOT_FOUND") {
			t.Fatalf("first run: exit %d (want 1 and BASELINE_NOT_FOUND)\n%s", r.Code, r.Out)
		}
		_, runDir := runRecord(t, dir)
		cand := filepath.Join(runDir, "candidates", "a0001", "tizen")
		for _, f := range []string{"card.png", "card.json"} {
			b, err := os.ReadFile(filepath.Join(cand, f))
			if err != nil {
				t.Fatalf("candidate %s: %v", f, err)
			}
			write(t, dir, ".fahis/baselines/tizen/"+f, string(b))
		}
		e2, _ := env(t)
		mustRun(t, dir, "tests/card3.fahis.yaml", e2)
		e3, _ := env(t)
		mustFail(t, dir, "tests/card2.fahis.yaml", e3, 1)
	})

	t.Run("tizen AC16 — touch, app lifecycle and other mobile actions are UNSUPPORTED_CAPABILITY on a browser target", func(t *testing.T) {
		files := map[string]string{}
		cases := map[string][]string{ // file → words the refusal must contain
			"tap":         {"UNSUPPORTED_CAPABILITY", "tap", "press_dpad"},
			"long_press":  {"UNSUPPORTED_CAPABILITY", "long_press"},
			"swipe":       {"UNSUPPORTED_CAPABILITY", "swipe"},
			"clear_state": {"UNSUPPORTED_CAPABILITY", "clear_state"},
			"launch":      {"UNSUPPORTED_CAPABILITY", "launch"},
			"terminate":   {"UNSUPPORTED_CAPABILITY", "terminate"},
			"open_link":   {"UNSUPPORTED_CAPABILITY", "open_link"},
			"reset":       {"UNSUPPORTED_CAPABILITY", "clear_data"},
			"locale":      {"locale", "tizen"}, // refused by static validation (INVALID_INPUT) before any session: fine
		}
		step := map[string]string{
			"tap":         "  - id: tap\n    tap: {target: {selector: {resourceId: card-2}}}\n",
			"long_press":  "  - id: long_press\n    long_press: {target: {selector: {resourceId: card-2}}}\n",
			"swipe":       "  - id: swipe\n    swipe: {direction: left}\n",
			"clear_state": "  - id: clear_state\n    clear_state: {}\n",
			"launch":      "  - id: launch\n    launch: {appId: $app}\n",
			"terminate":   "  - id: terminate\n    terminate: {appId: $app}\n",
			"open_link":   "  - id: open_link\n    open_link: {url: \"https://example.com/tv\"}\n",
		}
		for name, s := range step {
			files["tests/"+name+".fahis.yaml"] = yamlTest(name, waitDemoReady, s, stepAssertFocused("f", "card-1"))
		}
		files["tests/reset.fahis.yaml"] = strings.Replace(yamlTest("reset", waitDemoReady, stepAssertFocused("f", "card-1")),
			"reset: none", "reset: clear_data", 1)
		files["tests/locale.fahis.yaml"] = strings.Replace(yamlTest("locale", waitDemoReady, stepAssertFocused("f", "card-1")),
			"reset: none", "reset: none\n  locale: ar-SA", 1)
		dir, _, _ := browserProject(t, "en", nil, files)
		for name, want := range cases {
			e, tools := env(t)
			mustRefuse(t, dir, "tests/"+name+".fahis.yaml", e, want...)
			if c := tools.Calls(t); c != "" {
				t.Errorf("%s ran sdb/tizen:\n%s", name, c)
			}
		}
	})

	t.Run("tizen AC16a — run.json records the target mode devtools, the endpoint and the engine from /json/version", func(t *testing.T) {
		dir, c, _ := browserProject(t, "en", nil, map[string]string{"tests/a.fahis.yaml": demoTest()})
		e, _ := env(t)
		mustRun(t, dir, "tests/a.fahis.yaml", e)
		rec, _ := runRecord(t, dir)
		tr := testsOf(t, rec)[0]
		if m := str(tr, "device", "mode"); m != "devtools" {
			t.Errorf("device.mode %q, want devtools: %s", m, asJSON(tr["device"]))
		}
		if s := str(tr, "device", "serial"); s != c.Base {
			t.Errorf("device.serial %q, want the endpoint %s", s, c.Base)
		}
		engine := str(tr, "device", "engine")
		if !strings.HasPrefix(engine, "HeadlessChrome/") && !strings.HasPrefix(engine, "Chrome/") {
			t.Errorf("device.engine %q, want the /json/version Browser string", engine)
		}
		body, _ := getBody(c.Base + "/json/version")
		if engine == "" || !strings.Contains(string(body), engine) {
			t.Errorf("device.engine %q is not Chrome's Browser string %s", engine, body)
		}
		// doctor on the same live endpoint reports the same engine.
		rep, r, _ := doctor(t, map[string]any{"tv": tvTarget(c.Base, nil)})
		if st, text, _, _ := rep.byID("tizen.devtools.tv"); st != "pass" || !strings.Contains(text, engine) {
			t.Errorf("doctor tizen.devtools.tv = %q %q (want pass naming %s)\n%s", st, text, engine, r.Out)
		}
	})
}
