//go:build e2e

package e2e

// qa's live acceptance tests for the Fahis/Maestro parity work (work folder 2026-12-04-fahis-maestro-parity,
// REQUEST items 1, 2, 4, 5 on a device; item 3 in qa_parity_resources_test.go). They drive the built `fahis run`
// binary, as a user does, against the native demo's ParityActivity (T309) on emulator-5580 only.
//
// Run only under the shared device lock (the Labsni benchmark uses it between attempts):
//
//	while ! mkdir /tmp/fahis-5580.lock 2>/dev/null; do sleep 10; done
//	trap 'rmdir /tmp/fahis-5580.lock' EXIT; trap 'exit 130' INT TERM
//	FAHIS_QA_LOCK_HELD=1 FAHIS_E2E_SERIAL=emulator-5580 go test -tags e2e -count=1 -run 'TestQAParity' -v ./tests/e2e/
//
// Test titles: `parity item<N> — <criterion>`.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/target"
)

const (
	qaParitySerial = "emulator-5580" // the shared Fahis emulator; emulator-5554 (a Pixel_8 that is not ours) is never used
	// qaID prefixes the demo's Android resource ids (UIA2 reports them verbatim as <package>:id/<name>).
	// ParityActivity's ids are in examples/demo-native-android/res/layout/parity.xml (link_params, field, …).
	qaID               = nativeDemoPkg + ":id/"
	qaParityDeepLink   = "fahisdemo://parity"
	qaNegativeDeepLink = "fahisdemo://negative" // T314's NegativeActivity: `login`, and `crash` throws on the UI thread
)

type qaParityEnv struct {
	t       *testing.T
	ctx     context.Context
	bin     string
	project string
	home    string
	adb     string
	serial  string
	env     []string // extra environment for `fahis run`
	bin0    string   // when set, run uses this binary instead of the built one
	usage   *qaUsage // filled by run: the fahis process's resource usage (with its waited-for children)
}

func newQAParityEnv(t *testing.T) *qaParityEnv {
	t.Helper()
	if os.Getenv("FAHIS_QA_LOCK_HELD") != "1" {
		t.Skip("live parity tests run only under /tmp/fahis-5580.lock: set FAHIS_QA_LOCK_HELD=1 inside the lock")
	}
	adb, userHome := setupADB(t)
	serial := requireSerial(t, adb)
	if serial != qaParitySerial {
		t.Fatalf("FAHIS_E2E_SERIAL=%s: qa's parity tests run on %s only", serial, qaParitySerial)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	t.Cleanup(cancel)

	root := repoRoot(t)
	if _, err := adb.Shell(ctx, serial, "pm", "path", nativeDemoPkg); err != nil {
		apk := filepath.Join(root, "examples", "demo-native-android", "build", "fahis-native-demo.apk")
		if _, statErr := os.Stat(apk); statErr != nil {
			t.Fatalf("the native demo is not installed and %s is missing (build it with examples/demo-native-android/build.sh)", apk)
		}
		if out, err := exec.CommandContext(ctx, adb.Path, "-s", serial, "install", "-r", apk).CombinedOutput(); err != nil {
			t.Fatalf("install the native demo: %v\n%s", err, out)
		}
	}
	apk, err := os.ReadFile(imeAPK(t))
	if err != nil {
		t.Fatalf("read IME APK: %v", err)
	}

	bin := filepath.Join(t.TempDir(), "fahis")
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/fahis")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build fahis: %v\n%s", err, out)
	}

	home := t.TempDir()
	cacheDir := uia2CacheDir(t, userHome)
	if err := os.Symlink(cacheDir, filepath.Join(home, "cache")); err != nil {
		t.Fatalf("symlink cache: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(cacheDir, "ime"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target.DefaultIMEAPK(home), apk, 0o644); err != nil {
		t.Fatalf("write IME APK: %v", err)
	}

	project := t.TempDir()
	cfg := config.Defaults()
	cfg.ArtifactsDir = filepath.Join(project, ".fahis", "artifacts")
	cfg.Targets = map[string]config.Target{"demo": {Platform: "android", Device: serial, App: nativeDemoPkg}}
	cfg.AllowedApps = []string{nativeDemoPkg}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "fahis.config.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	e := &qaParityEnv{t: t, ctx: ctx, bin: bin, project: project, home: home, adb: adb.Path, serial: serial}
	before := e.shell("settings", "get", "secure", "default_input_method")
	t.Cleanup(func() {
		if after := e.shell("settings", "get", "secure", "default_input_method"); after != before {
			t.Errorf("default IME changed by the run: %q → %q", before, after)
		}
	})
	return e
}

func (e *qaParityEnv) shell(args ...string) string {
	e.t.Helper()
	out, err := exec.CommandContext(e.ctx, e.adb, append([]string{"-s", e.serial, "shell"}, args...)...).CombinedOutput()
	if err != nil {
		e.t.Fatalf("adb shell %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// file writes a project file and returns its project-relative path.
func (e *qaParityEnv) file(rel, body string) string {
	e.t.Helper()
	p := filepath.Join(e.project, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return rel
}

// run runs `fahis run <files…> --target demo --report json` and returns the console output, the exit code and the
// run record.
func (e *qaParityEnv) run(extra []string, files ...string) (string, int, map[string]any) {
	e.t.Helper()
	runs := filepath.Join(e.project, ".fahis", "runs-"+strings.ReplaceAll(e.t.Name(), "/", "_"))
	args := append([]string{"run"}, files...)
	args = append(args, "--target", "demo", "--report", "json", "--output", runs)
	args = append(args, extra...)
	bin := e.bin
	if e.bin0 != "" {
		bin = e.bin0
	}
	cmd := exec.CommandContext(e.ctx, bin, args...)
	cmd.Dir = e.project
	cmd.Env = append(append(os.Environ(), "FAHIS_HOME="+e.home), e.env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	start := time.Now()
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		e.t.Fatalf("fahis run: %v", err)
	}
	e.usage = qaUsageOf(cmd.ProcessState)
	e.t.Logf("fahis %s → exit %d in %s\n%s", strings.Join(args, " "), code, time.Since(start).Round(time.Millisecond), out.String())
	return out.String(), code, e.lastRecord(runs)
}

// lastRecord reads the newest run.json under runs.
func (e *qaParityEnv) lastRecord(runs string) map[string]any {
	e.t.Helper()
	dirs, _ := os.ReadDir(runs)
	var newest string
	var when time.Time
	for _, d := range dirs {
		if info, err := d.Info(); err == nil && d.IsDir() && info.ModTime().After(when) {
			newest, when = d.Name(), info.ModTime()
		}
	}
	if newest == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(runs, newest, "run.json"))
	if err != nil {
		e.t.Logf("no run.json in %s: %v", newest, err)
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		e.t.Fatalf("run.json: %v", err)
	}
	m["_dir"] = filepath.Join(runs, newest)
	return m
}

// qaTests returns the run record's tests.
func qaTests(rec map[string]any) []map[string]any {
	var out []map[string]any
	ts, _ := rec["tests"].([]any)
	for _, x := range ts {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// qaStep returns the step result id of a test's last attempt.
func qaStep(test map[string]any, id string) map[string]any {
	atts, _ := test["attempts"].([]any)
	if len(atts) == 0 {
		return nil
	}
	a, _ := atts[len(atts)-1].(map[string]any)
	steps, _ := a["steps"].([]any)
	for _, s := range steps {
		if m, ok := s.(map[string]any); ok && m["id"] == id {
			return m
		}
	}
	return nil
}

func qaStr(m map[string]any, k string) string { v, _ := m[k].(string); return v }

// qaHead is the header of a parity test; open-parity opens ParityActivity through the deep link (item 2) and waits for it.
func qaHead(name, extra string) string {
	return "schemaVersion: 1\nname: " + name + "\nstatus: validated\nplatforms: [android]\napp:\n  android: " + nativeDemoPkg + "\n" +
		"variables: {id: \"" + qaID + "\"}\n" + extra +
		"defaults:\n  waitTimeoutMs: 10000\n  pollMs: 200\n  actionTimeoutMs: 10000\n" +
		"setup:\n  reset: none\n  launch: false\n" +
		"finally:\n  - id: stop\n    terminate: {appId: \"$app\"}\n" +
		"steps:\n" +
		"  - id: open-parity\n    open_link: {url: \"" + qaParityDeepLink + "?from=qa\"}\n" +
		"  - id: parity-shown\n    wait:\n      predicate: {kind: visible, selector: {resourceId: \"${id}link_params\"}}\n"
}

// qaRequired is the required assertion a validated test needs; in the guard tests it is never reached.
const qaRequired = "  - id: required\n    assert:\n      predicate: {kind: visible, selector: {resourceId: \"${id}late_banner\"}}\n"

func qaText(id, sel, expected, extra string) string {
	s := "  - id: " + id + "\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: \"${id}" + sel + "\"}\n        expected: \"" + expected + "\"\n"
	if extra != "" {
		s += "        " + extra + "\n"
	}
	return s
}

// TestQAParityLive — REQUEST items 1, 2, 4 and 5 on emulator-5580 (one device session per test file).
func TestQAParityLive(t *testing.T) {
	e := newQAParityEnv(t)

	t.Run("parity item1 — Arabic matching on real screen text", func(t *testing.T) {
		f := e.file("tests/matching.fahis.yaml", qaHead("qa matching", "")+
			qaText("tashkeel", "ar_tashkeel", "مستخدم جديد", "")+
			qaText("tatweel", "ar_tatweel", "كلاسيك رايق", "")+
			qaText("digits-marbuta", "ar_step", "الخطوه 1 من 3", "")+
			qaText("bidi", "ar_bidi", "تبوك 24°", "")+
			qaText("exact", "ar_step", "الخطوة ١ من ٣", "match: exact")+
			"  - id: regex\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: \"${id}ar_step\"}\n        regex: \".*١ من ٣.*\"\n"+
			"  - id: contains\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: \"${id}ar_marbuta\"}\n        contains: \"عينه\"\n"+
			"  - id: id-regex\n    assert:\n      predicate: {kind: visible, selector: {resourceIdRegex: \".*:id/(ar_step|ar_nothing)\"}}\n"+
			"  - id: no-latin-digits\n    assert:\n      predicate: {kind: digits, expected: arabic_indic}\n")
		out, code, rec := e.run(nil, f)
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, out)
		}
		if ts := qaTests(rec); len(ts) == 1 {
			if c, _ := qaStep(ts[0], "tashkeel")["check"].(map[string]any); c["match"] != "ar" {
				t.Errorf("check.match = %v, want ar", c["match"])
			}
		}
	})

	t.Run("parity item2 — deep link, keys, erase, clear state, permissions, media", func(t *testing.T) {
		media := filepath.Join(e.project, "tests", "media", "qa-one.png")
		if err := os.MkdirAll(filepath.Dir(media), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(media, qaPNG, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			// leave the benchmark's photo picker as it was
			e.shell("rm", "-rf", "/sdcard/Pictures/Fahis")
			e.shell("am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE -d 'file:///sdcard/Pictures/Fahis/qa-one.png'")
		})
		// ParityActivity shows Uri.getEncodedQuery(): the query arrives as sent, still percent-encoded.
		f := e.file("tests/actions.fahis.yaml", qaHead("qa actions", "")+
			"  - id: link-amp\n    open_link: {url: \""+qaParityDeepLink+"?a=1&b=%D8%B3&c=x'y\"}\n"+
			qaText("link-arrived", "link_params", "a=1&b=%D8%B3&c=x'y", "match: exact")+
			"  - id: fill\n    fill: {target: {selector: {resourceId: \"${id}field\"}}, text: \"مرحبا بالعالم\", replace: true}\n"+
			"  - id: erase8\n    erase_text: {target: {selector: {resourceId: \"${id}field\"}}, chars: 8}\n"+
			qaText("after-erase8", "field", "مرحبا", "")+
			"  - id: erase-all\n    erase_text: {target: {selector: {resourceId: \"${id}field\"}}}\n"+
			"  - id: fill2\n    fill: {target: {selector: {resourceId: \"${id}field\"}}, text: \"سلام\", replace: true}\n"+
			"  - id: enter\n    press_key: {key: enter}\n"+
			qaText("submitted", "submitted", "تم: سلام", "")+
			"  - id: open-list\n    tap: {target: {selector: {resourceId: \"${id}open_list\"}}}\n"+
			"  - id: back\n    press_key: {key: back}\n"+
			"  - id: back-on-parity\n    wait:\n      predicate: {kind: visible, selector: {resourceId: \"${id}field\"}}\n"+
			"  - id: home\n    press_key: {key: home}\n"+
			"  - id: relink\n    open_link: {url: \""+qaParityDeepLink+"\"}\n"+
			"  - id: relinked\n    wait:\n      predicate: {kind: visible, selector: {resourceId: \"${id}link_params\"}}\n"+
			"  - id: clear\n    clear_state: {}\n"+
			"  - id: relaunch\n    launch: {appId: \"$app\", permissions: {photos: allow}}\n"+
			"  - id: to-parity\n    open_link: {url: \""+qaParityDeepLink+"\"}\n"+
			qaText("visits-reset", "visits", "الزيارات 1", "")+
			"  - id: media\n    add_media: {files: [media/qa-one.png]}\n"+
			"  - id: count\n    tap: {target: {selector: {resourceId: \"${id}count_media\"}}}\n"+
			"  - id: counted\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: \"${id}media_count\"}\n        contains: \"1\"\n")
		out, code, _ := e.run(nil, f)
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, out)
		}
	})

	t.Run("parity item2 — sub-flows, conditions, repeat, optional, captures", func(t *testing.T) {
		e.file("tests/flows/tap-inc.fahis-flow.yaml", "schemaVersion: 1\nkind: flow\nname: tap inc\nparams:\n  times: {default: \"1\"}\nsteps:\n"+
			"  - id: inc\n    tap: {target: {selector: {resourceId: \"${id}inc\"}}}\n")
		f := e.file("tests/flow.fahis.yaml", qaHead("qa flow", "captures: [before]\n")+
			"  - id: banner-if-shown\n    run_flow:\n      when: {visible: {resourceId: \"${id}late_banner\"}}\n      steps:\n        - id: never\n          tap: {target: {selector: {resourceId: \"${id}inc\"}}}\n"+
			"  - id: show-later\n    tap: {target: {selector: {resourceId: \"${id}show_later\"}}}\n"+
			"  - id: banner\n    wait:\n      predicate: {kind: visible, selector: {resourceId: \"${id}late_banner\"}}\n"+
			"  - id: android-only\n    run_flow:\n      when: {platform: [android]}\n      file: flows/tap-inc.fahis-flow.yaml\n"+
			"  - id: to-three\n    repeat:\n      times: 10\n      while: {kind: absent, selector: {resourceId: \"${id}counter\", text: {regex: \".*٣.*\"}}}\n      steps:\n"+
			"        - id: inc\n          tap: {target: {selector: {resourceId: \"${id}inc\"}}}\n"+
			qaText("three", "counter", "العدد 3", "")+
			"  - id: cancel-if-shown\n    tap: {target: {selector: {text: {regex: \"Cancel|إلغاء\"}}}}\n    skipIfAbsent: true\n    absentTimeoutMs: 500\n"+
			"  - id: copy\n    copy_text: {target: {selector: {resourceId: \"${id}counter\"}}, from: text, into: before}\n"+
			"  - id: inc-again\n    tap: {target: {selector: {resourceId: \"${id}inc\"}}}\n"+
			qaText("changed", "counter", "${before}", "negate: true"))
		out, code, rec := e.run(nil, f)
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, out)
		}
		ts := qaTests(rec)
		if len(ts) != 1 {
			t.Fatalf("%d tests in the record", len(ts))
		}
		if s := qaStep(ts[0], "banner-if-shown"); qaStr(s, "status") != "skipped" || qaStr(s, "reason") != "when_false" {
			t.Errorf("banner-if-shown = %v", s)
		}
		if s := qaStep(ts[0], "to-three"); s["iterations"] != float64(2) || qaStr(s, "stopReason") != "while_false" {
			// android-only tapped once first, so two more passes reach ٣
			t.Errorf("to-three = %v, want iterations 2, while_false", s)
		}
		if s := qaStep(ts[0], "cancel-if-shown"); qaStr(s, "status") != "skipped" || qaStr(s, "reason") != "absent" {
			t.Errorf("cancel-if-shown = %v", s)
		}
	})

	t.Run("parity item4 — swipe until visible by element, end of list detected", func(t *testing.T) {
		f := e.file("tests/swipe.fahis.yaml", qaHead("qa swipe", "")+
			"  - id: chips\n    swipe:\n      target: {selector: {resourceId: \"${id}chip_01\"}}\n      direction: right\n      until: {selector: {resourceId: \"${id}chip_20\"}}\n"+
			"  - id: rows\n    swipe:\n      target: {selector: {resourceId: \"${id}parity_scroll\"}}\n      direction: up\n      until: {selector: {resourceId: \"${id}row_end\"}}\n      maxSwipes: 20\n"+
			"  - id: end-seen\n    assert:\n      predicate: {kind: visible, selector: {resourceId: \"${id}row_end\"}}\n")
		end := e.file("tests/swipe-end.fahis.yaml", qaHead("qa swipe end", "")+
			"  - id: chips\n    swipe:\n      target: {selector: {resourceId: \"${id}chip_01\"}}\n      direction: right\n      until: {selector: {resourceId: \"${id}chip_99\"}}\n      maxSwipes: 30\n"+
			"  - id: never\n    assert:\n      predicate: {kind: visible, selector: {resourceId: \"${id}chip_99\"}}\n")
		out, code, _ := e.run(nil, f)
		if code != 0 {
			t.Fatalf("swipe until: exit %d\n%s", code, out)
		}
		out, code, rec := e.run(nil, end)
		if code == 0 {
			t.Fatalf("swipe to a missing chip passed\n%s", out)
		}
		s := qaStep(qaTests(rec)[0], "chips")
		msg := qaStr(s, "message")
		if qaStr(s, "errorCode") != "ELEMENT_NOT_FOUND" || !strings.Contains(msg, "reached the end") {
			t.Errorf("chips = %v", s)
		}
		if strings.Contains(msg, "after 30 swipes") {
			t.Errorf("end not detected before maxSwipes: %s", msg)
		}
	})

	t.Run("parity item5 — negative tests, failure evidence and recovery in one run", func(t *testing.T) {
		// 1: a seeded break that must fail where declared (expect) → passed
		neg := e.file("tests/1-negative.fahis.yaml", qaHead("qa negative", "expect:\n  result: failed\n  step: no-latin\n  errorCode: ASSERTION_FAILED\n  messageContains: \"U+0031\"\n")+
			"  - id: latin\n    tap: {target: {selector: {resourceId: \"${id}toggle_latin\"}}}\n"+
			"  - id: no-latin\n    assert:\n      predicate: {kind: digits, expected: arabic_indic, selector: {resourceId: \"${id}version_text\"}}\n")
		// 2: the app leaves the front (home) and a long wait follows → the guard ends it in a few seconds
		gone := e.file("tests/2-app-gone.fahis.yaml", qaHead("qa app gone", "")+
			"  - id: home\n    press_key: {key: home}\n"+
			"  - id: wait-long\n    wait:\n      timeoutMs: 30000\n      predicate: {kind: visible, selector: {resourceId: \"${id}late_banner\"}}\n"+
			qaRequired)
		// 2b: the app crashes (T314's crash button) and a long wait follows → the guard ends it in a few seconds
		crash := e.file("tests/2b-crash.fahis.yaml", qaHead("qa crash", "")+
			"  - id: open-negative\n    open_link: {url: \""+qaNegativeDeepLink+"\"}\n"+
			"  - id: negative-shown\n    wait:\n      predicate: {kind: visible, selector: {resourceId: \"${id}login\"}}\n"+
			"  - id: crash\n    tap: {target: {selector: {resourceId: \"${id}crash\"}}}\n"+
			"  - id: wait-after-crash\n    wait:\n      timeoutMs: 30000\n      predicate: {kind: visible, selector: {resourceId: \"${id}late_banner\"}}\n"+
			qaRequired)
		// 3: a plain failure with an Arabic expected text → step, expected vs actual, screenshot
		fail := e.file("tests/3-fail.fahis.yaml", qaHead("qa plain failure", "")+qaText("wrong", "ar_step", "الخطوة ٢ من ٣", ""))
		// 4: passes after all of that (device, app and IME usable)
		pass := e.file("tests/4-pass.fahis.yaml", qaHead("qa still works", "")+
			"  - id: fill\n    fill: {target: {selector: {resourceId: \"${id}field\"}}, text: \"ما زال يعمل ١٢٣\", replace: true}\n"+
			qaText("filled", "field", "ما زال يعمل ١٢٣", "match: exact"))
		start := time.Now()
		out, code, rec := e.run([]string{"--workers", "1"}, neg, gone, crash, fail, pass)
		total := time.Since(start)
		if code != 1 {
			t.Errorf("exit %d, want 1 (test 3 fails)", code)
		}
		ts := qaTests(rec)
		if len(ts) != 5 {
			t.Fatalf("%d tests in the record, want 5\n%s", len(ts), out)
		}
		want := []string{"passed", "failed", "failed", "failed", "passed"}
		for i, w := range want {
			if qaStr(ts[i], "result") != w {
				t.Errorf("test %d (%s) = %s, want %s", i+1, qaStr(ts[i], "path"), qaStr(ts[i], "result"), w)
			}
		}
		if x, _ := ts[0]["expectation"].(map[string]any); x["matched"] != true || x["actualStep"] != "no-latin" {
			t.Errorf("expectation = %v", x)
		}
		if !strings.Contains(out, "expected failure at no-latin") {
			t.Errorf("console does not show the expected failure:\n%s", out)
		}
		g := qaStep(ts[1], "wait-long")
		if qaStr(g, "errorCode") != "PRECONDITION_FAILED" || !strings.Contains(qaStr(g, "message"), "not in front") {
			t.Errorf("app-gone step = %v", g)
		}
		if ms, _ := g["durationMs"].(float64); ms > 6000 {
			t.Errorf("the guard took %.0f ms (want ≤ 6 s, the wait was 30 s)", ms)
		}
		c := qaStep(ts[2], "wait-after-crash")
		if qaStr(c, "errorCode") != "PRECONDITION_FAILED" {
			t.Errorf("after the crash = %v, want PRECONDITION_FAILED (foreground guard)", c)
		}
		if ms, _ := c["durationMs"].(float64); ms > 8000 {
			t.Errorf("the crash was reported after %.0f ms (want < 8 s, the wait was 30 s)", ms)
		}
		w := qaStep(ts[3], "wrong")
		for _, k := range []string{"expected", "actual"} {
			if qaStr(w, k) == "" {
				t.Errorf("failed step has no %s: %v", k, w)
			}
		}
		for _, wantOut := range []string{"wrong", "expected:", "actual:", "screenshot:", "الخطوة ١ من ٣", ".png"} {
			if !strings.Contains(out, wantOut) {
				t.Errorf("console failure report lacks %q", wantOut)
			}
		}
		shots := 0
		for _, ti := range []int{1, 2, 3} {
			arts, _ := ts[ti]["artifacts"].([]any)
			for _, a := range arts {
				am, _ := a.(map[string]any)
				if qaStr(am, "kind") != "failure_screenshot" {
					continue
				}
				if st, err := os.Stat(filepath.Join(qaStr(rec, "_dir"), filepath.FromSlash(qaStr(am, "path")))); err == nil && st.Size() > 0 {
					shots++
				}
			}
		}
		if shots < 3 {
			t.Errorf("failure screenshots on disk: %d, want one per failed test", shots)
		}
		t.Logf("5-test resilience run took %s", total.Round(time.Second))
	})
}

// qaPNG is a valid 1x1 PNG.
var qaPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xff, 0xff, 0x3f,
	0x00, 0x05, 0xfe, 0x02, 0xfe, 0xa7, 0x35, 0x81, 0x84, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
	0x44, 0xae, 0x42, 0x60, 0x82,
}
