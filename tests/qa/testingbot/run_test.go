package qatestingbot

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/pinsay-dev/fahis/internal/driver/android/apktest"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// asJSON is v as one JSON string (for substring checks on run.json parts).
func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// runTB runs `fahis run` of the given files on target tb with credentials and returns the result.
func runTB(t *testing.T, dir string, extraEnv []string, args ...string) result {
	t.Helper()
	env := append(baseEnv(t, t.TempDir(), true), extraEnv...)
	return fahisEnv(t, dir, env, 3*time.Minute, append([]string{"run", "--target", "tb"}, args...)...)
}

// qaAPK is a minimal APK whose manifest names the demo app's package (dev.pinsay.fahis.demo.nativeapp), built with
// the repo's apktest helper (the merged build ships no APK under internal/testingbot/testdata/). FAHIS_QA_TB_APK
// overrides it with a real one.
func qaAPK(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("FAHIS_QA_TB_APK"); p != "" {
		return p
	}
	return apktest.WriteAPK(t, apktest.BuildAXML(appFileApp, "1.0", 1, false))
}

// appFileApp is the package of qaAPK.
const appFileApp = appID

// TestQATestingBotRun — SPEC AC5, AC8–AC13, AC15, AC16 against qa's fake TestingBot.
func TestQATestingBotRun(t *testing.T) {
	t.Run("testingbot AC9 — fahis run on a TestingBot real device with no SDK, adb, Xcode or Appium on the machine", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		r := runTB(t, dir, nil, "tests/a.fahis.yaml")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s\nrequests:\n%s", r.Code, r.Out, c.requestLog())
		}
		if len(c.Creates) != 1 {
			t.Fatalf("%d sessions created", len(c.Creates))
		}
		caps := c.Creates[0]
		if caps["platformName"] != "Android" || caps["appium:automationName"] != "UiAutomator2" {
			t.Errorf("caps %v", caps)
		}
		if o := c.tbOptions(t, 0); o["realDevice"] != true {
			t.Errorf("tb:options.realDevice = %v, want true", o["realDevice"])
		}
		if len(c.Deletes) != 1 {
			t.Errorf("session not released: %d deletes", len(c.Deletes))
		}
		c.authAlwaysOK(t)
	})

	t.Run("testingbot AC9 — SIGINT during a run releases the TestingBot session", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("no SIGINT to a child process on Windows")
		}
		c := newFakeCloud(t)
		slow := strings.Replace(head("slow"), "waitTimeoutMs: 3000", "waitTimeoutMs: 120000", 1) + "steps:\n  - id: wait\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: \"" + rid("echo") + "\"}\n        expected: \"لن يظهر أبدا\"\n"
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/slow.fahis.yaml": slow})
		cmd := exec.Command(fahisBin(t), "run", "--target", "tb", "tests/slow.fahis.yaml")
		cmd.Dir, cmd.Env = dir, baseEnv(t, t.TempDir(), true)
		cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		if !waitFor(60*time.Second, func() bool { return c.count("GET", "/wd/hub/session/") > 0 }) {
			_ = cmd.Process.Kill()
			t.Fatalf("the session never started:\n%s", c.requestLog())
		}
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
			t.Fatal("fahis run did not stop within 30 s of SIGINT")
		}
		settleClouds()
		if len(c.Deletes) != 1 {
			t.Errorf("SIGINT left the TestingBot session open (%d deletes):\n%s", len(c.Deletes), c.requestLog())
		}
	})

	t.Run("testingbot AC5 — privacy-safe tb:options by default, never credentials in the capabilities", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		r := runTB(t, dir, nil, "tests/a.fahis.yaml")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s", r.Code, r.Out)
		}
		o := c.tbOptions(t, 0)
		if o["public"] != false || o["screenshot"] != false || o["screenrecorder"] != false {
			t.Errorf("tb:options %v: want public, screenshot and screenrecorder all false", o)
		}
		if rl := o["recordLogs"]; rl != false && rl != "strip-parameters" {
			t.Errorf("tb:options.recordLogs = %v, want false or \"strip-parameters\"", rl)
		}
		for _, k := range []string{"key", "secret", "client_key", "client_secret"} {
			if _, ok := o[k]; ok {
				t.Errorf("tb:options carries %q", k)
			}
		}
		noSecrets(t, "the session create request", asJSON(c.Creates))
		if strings.Contains(strings.ToLower(r.Out), "outside fahis") {
			t.Errorf("a privacy warning was printed with no opt-in:\n%s", r.Out)
		}
	})

	t.Run("testingbot AC5 — cloud video, screenshots and logs only on opt-in, each with a warning", func(t *testing.T) {
		c := newFakeCloud(t)
		tb := tbTarget(c, map[string]any{"cloudVideo": true, "cloudScreenshots": true, "cloudLogs": "full"})
		dir := project(t, tb, nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		r := runTB(t, dir, nil, "tests/a.fahis.yaml")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s", r.Code, r.Out)
		}
		o := c.tbOptions(t, 0)
		if o["screenrecorder"] != true || o["screenshot"] != true || o["recordLogs"] != true || o["public"] != false {
			t.Errorf("opt-in tb:options %v", o)
		}
		// The warning text is testingbot.PrivacyWarnings (PLAN D8): "TestingBot cloud <video|screenshots|logs> is on:
		// what TestingBot records is outside Fahis's redaction", one per opt-in.
		low := strings.ToLower(r.Out)
		for _, w := range []string{"video", "screenshots", "logs"} {
			if !strings.Contains(low, "testingbot cloud "+w) {
				t.Errorf("no warning for cloud %s:\n%s", w, r.Out)
			}
		}
		if strings.Count(low, "outside fahis") < 3 {
			t.Errorf("want 3 warnings saying the recording is outside Fahis's redaction:\n%s", r.Out)
		}
	})

	t.Run("testingbot AC8 — a tb:// app URL is used as is, nothing is uploaded", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		if r := runTB(t, dir, nil, "tests/a.fahis.yaml"); r.Code != 0 {
			t.Fatalf("exit %d\n%s", r.Code, r.Out)
		}
		if c.count("POST", "/v1/storage") != 0 {
			t.Error("a tb:// app was uploaded")
		}
		if c.Creates[0]["appium:app"] != "tb://qa-app" {
			t.Errorf("appium:app = %v", c.Creates[0]["appium:app"])
		}
	})

	t.Run("testingbot AC8 — a local APK is checked, uploaded once per run and its tb:// URL reused", func(t *testing.T) {
		apk := qaAPK(t)
		want, err := os.ReadFile(apk)
		if err != nil {
			t.Fatal(err)
		}
		c := newFakeCloud(t)
		tb := tbTarget(c, map[string]any{"appUrl": nil, "appFile": "app/demo.apk", "sessionPerTest": true})
		dir := project(t, tb, map[string]any{"app": appFileApp}, map[string]any{"allowedApps": []string{appFileApp}}, map[string]string{
			"tests/a.fahis.yaml": loginTest("a", "منى"), "tests/b.fahis.yaml": loginTest("b", "سلمى"),
		})
		write(t, dir, "app/demo.apk", string(want))
		r := runTB(t, dir, nil, "tests")
		if len(c.Uploads) != 1 {
			t.Fatalf("%d uploads for two sessions in one run, want 1\n%s", len(c.Uploads), r.Out)
		}
		if string(c.Uploads[0]) != string(want) {
			t.Error("the uploaded bytes differ from the APK")
		}
		for i, caps := range c.Creates {
			if caps["appium:app"] != "tb://qa-upload-1" {
				t.Errorf("session %d appium:app = %v, want the uploaded tb:// URL", i, caps["appium:app"])
			}
		}
	})

	t.Run("testingbot AC8 — an APK whose package is not the target app is refused before upload", func(t *testing.T) {
		apk := qaAPK(t)
		raw, _ := os.ReadFile(apk)
		c := newFakeCloud(t)
		const other = "com.example.qa.other"
		tb := tbTarget(c, map[string]any{"appUrl": nil, "appFile": "app/demo.apk"})
		dir := project(t, tb, map[string]any{"app": other}, map[string]any{"allowedApps": []string{other}}, nil)
		write(t, dir, "app/demo.apk", string(raw))
		write(t, dir, "tests/a.fahis.yaml", strings.ReplaceAll(loginTest("a", "منى"), "android: "+appID, "android: "+other))
		r := runTB(t, dir, nil, "tests/a.fahis.yaml")
		if r.Code != 5 || !strings.Contains(r.Out, other) {
			t.Errorf("exit %d (want 5, POLICY_DENIED)\n%s", r.Code, r.Out)
		}
		if len(c.Uploads) != 0 || c.sessionCreates() != 0 {
			t.Errorf("%d uploads, %d sessions after a package mismatch", len(c.Uploads), c.sessionCreates())
		}
	})

	t.Run("testingbot AC10 — actions on a TestingBot Android device go through Appium, not adb", func(t *testing.T) {
		c := newFakeCloud(t)
		steps := head("actions") + "steps:\n" +
			"  - id: fill\n    fill:\n      target: {selector: {resourceId: \"" + rid("user") + "\"}}\n      text: \"ليلى\"\n      replace: true\n" +
			"  - id: erase\n    erase_text: {target: {selector: {resourceId: \"" + rid("user") + "\"}}, chars: 1}\n" +
			"  - id: lp\n    long_press:\n      target: {selector: {resourceId: \"" + rid("login") + "\"}}\n" +
			"  - id: sw\n    swipe:\n      direction: up\n" +
			"  - id: k-enter\n    press_key: {key: enter}\n" +
			"  - id: k-back\n    press_key: {key: back}\n" +
			"  - id: k-search\n    press_key: {key: search}\n" +
			"  - id: k-home\n    press_key: {key: home}\n" +
			"  - id: launch\n    launch: {appId: \"" + appID + "\"}\n" +
			"  - id: stop\n    terminate: {appId: \"" + appID + "\"}\n" +
			"  - id: cs\n    clear_state: {}\n" +
			"  - id: relaunch\n    launch: {appId: \"" + appID + "\"}\n" +
			"  - id: link\n    open_link: {url: \"fahisdemo://login?x=1&y=%D8%B3\"}\n" +
			"  - id: linked\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: \"" + rid("echo") + "\"}\n        expected: \"رابط login?x=1&y=%D8%B3\"\n"
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/actions.fahis.yaml": steps})
		r := runTB(t, dir, nil, "tests/actions.fahis.yaml")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s\nscripts: %v\nrequests:\n%s", r.Code, r.Out, c.scriptNames(), c.requestLog())
		}
		got := strings.Join(c.scriptNames(), "\n")
		for _, want := range []string{"mobile: activateApp", "mobile: terminateApp", "mobile: deepLink"} {
			if !strings.Contains(got, want) {
				t.Errorf("no %s sent; scripts:\n%s", want, got)
			}
		}
		if !strings.Contains(got, "mobile: shell pm clear") && !strings.Contains(got, "mobile: clearApp") {
			t.Errorf("clear_state sent neither pm clear nor clearApp; scripts:\n%s", got)
		}
		for _, refused := range []string{"mobile: shell am", "mobile: shell getprop", "mobile: shell monkey", "mobile: shell cmd"} {
			if strings.Contains(got, refused) {
				t.Errorf("sent %q, which TestingBot real devices refuse (spike #7)", refused)
			}
		}
		if c.Actions == 0 || len(c.KeyCodes) < 4 {
			t.Errorf("%d pointer actions, key codes %v", c.Actions, c.KeyCodes)
		}
	})

	t.Run("testingbot AC10 — capabilities TestingBot cannot give fail as unsupported, never faked", func(t *testing.T) {
		c := newFakeCloud(t)
		// A validated test needs an assertion (main's static validation); the add_media step fails before it.
		media := head("media") + "steps:\n  - id: m\n    add_media: {files: [media/one.png]}\n" +
			"  - id: login-shown\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceId: \"" + rid("login") + "\"}\n"
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/m.fahis.yaml": media, "tests/media/one.png": "png"})
		r := runTB(t, dir, nil, "tests/m.fahis.yaml")
		if r.Code == 0 {
			t.Fatalf("add_media passed on TestingBot:\n%s", r.Out)
		}
		rec, _ := runRecord(t, dir)
		if s := asJSON(tests(t, rec)[0]); !strings.Contains(s, "UNSUPPORTED_CAPABILITY") {
			t.Errorf("add_media did not fail with UNSUPPORTED_CAPABILITY:\n%s", s)
		}
		for _, s := range c.scriptNames() {
			if strings.HasPrefix(s, "mobile: shell") && !strings.Contains(s, "dumpsys") && !strings.Contains(s, "input") && !strings.Contains(s, "pm clear") {
				t.Errorf("sent a refused shell command: %s", s)
			}
		}
	})

	t.Run("testingbot AC11 — Arabic and Unicode fill uses Appium set-text with verified read-back, never adb input text", func(t *testing.T) {
		c := newFakeCloud(t)
		text := "مَرْحَبًا Ahmed ١٢٣ ـ أإآ 42"
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/ar.fahis.yaml": loginTest("ar", text)})
		r := runTB(t, dir, nil, "tests/ar.fahis.yaml")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s", r.Code, r.Out)
		}
		found := false
		for _, v := range c.Values {
			if v == text {
				found = true
			}
		}
		if !found {
			t.Errorf("the exact text never reached element/value; sent %q", c.Values)
		}
		for _, s := range c.Scripts {
			if s["script"] == "mobile: shell" && strings.Contains(asJSON(s), "\"input\"") && strings.Contains(asJSON(s), "\"text\"") {
				t.Errorf("used adb input text: %v", s)
			}
		}
		rec, _ := runRecord(t, dir)
		// run.json records no per-step verification field (runner.StepResult); the read-back is what fails a mismatch
		// (next subtest). Here: the fill step passed on the exact bytes above.
		if s := asJSON(tests(t, rec)[0]); !strings.Contains(s, `"op":"fill"`) || strings.Contains(s, "INPUT_VERIFICATION_UNAVAILABLE") {
			t.Errorf("the fill step is not recorded as a passed fill:\n%s", s)
		}
	})

	t.Run("testingbot AC11 — a read-back mismatch fails with INPUT_VERIFICATION_UNAVAILABLE, never a pass", func(t *testing.T) {
		c := newFakeCloud(t)
		c.CorruptFill = true
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/ar.fahis.yaml": loginTest("ar", "منى")})
		r := runTB(t, dir, nil, "tests/ar.fahis.yaml")
		if r.Code == 0 {
			t.Fatalf("a corrupted fill passed:\n%s", r.Out)
		}
		rec, _ := runRecord(t, dir)
		if s := asJSON(tests(t, rec)[0]); !strings.Contains(s, "INPUT_VERIFICATION_UNAVAILABLE") {
			t.Errorf("want INPUT_VERIFICATION_UNAVAILABLE:\n%s", s)
		}
	})

	t.Run("testingbot AC12 — no matching device: exit 2 naming the available devices, no session requested", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, map[string]any{"device": "Nokia 3310*", "version": nil}), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		r := runTB(t, dir, nil, "tests/a.fahis.yaml")
		if r.Code != 2 || !strings.Contains(r.Out, "Galaxy S23") {
			t.Errorf("exit %d (want 2) and the available names:\n%s", r.Code, r.Out)
		}
		if c.sessionCreates() != 0 {
			t.Error("a session was requested for a device that does not exist (TestingBot would queue it forever)")
		}
	})

	t.Run("testingbot AC12 — rejected credentials and an empty account exit 3", func(t *testing.T) {
		c := newFakeCloud(t)
		c.Secret = "not-qa-secret"
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		if r := runTB(t, dir, nil, "tests/a.fahis.yaml"); r.Code != 3 {
			t.Errorf("rejected credentials: exit %d (want 3)\n%s", r.Code, r.Out)
		}
		c2 := newFakeCloud(t)
		c2.User["out_of_minutes"], c2.User["seconds"] = true, 0
		dir = project(t, tbTarget(c2, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		r := runTB(t, dir, nil, "tests/a.fahis.yaml")
		if r.Code != 3 || !strings.Contains(strings.ToLower(r.Out), "minutes") {
			t.Errorf("out of minutes: exit %d (want 3)\n%s", r.Code, r.Out)
		}
		if c2.sessionCreates() != 0 {
			t.Error("a session was requested with no minutes left")
		}
	})

	t.Run("testingbot AC12 — a device that is never allocated ends at allocationTimeoutSec with exit 4 naming the concurrency limit", func(t *testing.T) {
		c := newFakeCloud(t)
		c.CreateHang = true
		dir := project(t, tbTarget(c, map[string]any{"allocationTimeoutSec": 30}), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		r := runTB(t, dir, nil, "tests/a.fahis.yaml", "--timeout", "5m")
		if r.Code != 4 {
			t.Errorf("exit %d (want 4)\n%s", r.Code, r.Out)
		}
		if r.Took > 90*time.Second {
			t.Errorf("took %s with allocationTimeoutSec 30", r.Took)
		}
		low := strings.ToLower(r.Out)
		if !strings.Contains(low, "concurrency") || !strings.Contains(low, "busy") {
			t.Errorf("the message must say devices are busy or the concurrency limit is in use:\n%s", r.Out)
		}
	})

	t.Run("testingbot AC12 — a session TestingBot ended mid-test is reported as lost (exit 4), not as a test failure", func(t *testing.T) {
		c := newFakeCloud(t)
		c.GoneAfter = 4
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		r := runTB(t, dir, nil, "tests/a.fahis.yaml")
		if r.Code != 4 {
			t.Errorf("exit %d (want 4)\n%s", r.Code, r.Out)
		}
		rec, _ := runRecord(t, dir)
		if s := asJSON(tests(t, rec)[0]); !strings.Contains(s, "SESSION_NOT_FOUND") && !strings.Contains(s, "DEVICE") {
			t.Errorf("run.json does not name a lost session:\n%s", s)
		}
	})

	t.Run("testingbot AC13 — tests share one session by default and never exceed one session per target with --workers 4", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{
			"tests/a.fahis.yaml": loginTest("a", "منى"), "tests/b.fahis.yaml": loginTest("b", "سلمى"), "tests/c.fahis.yaml": loginTest("c", "هدى"),
		})
		r := runTB(t, dir, nil, "tests", "--workers", "4")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s", r.Code, r.Out)
		}
		if c.sessionCreates() != 1 || c.MaxLive != 1 || len(c.Deletes) != 1 {
			t.Errorf("creates %d, max live %d, deletes %d: want one reused session", c.sessionCreates(), c.MaxLive, len(c.Deletes))
		}
	})

	t.Run("testingbot AC13 — sessionPerTest: a fresh session per test, each released", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, map[string]any{"sessionPerTest": true}), nil, nil, map[string]string{
			"tests/a.fahis.yaml": loginTest("a", "منى"), "tests/b.fahis.yaml": loginTest("b", "سلمى"),
		})
		r := runTB(t, dir, nil, "tests", "--workers", "4")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s", r.Code, r.Out)
		}
		if c.sessionCreates() != 2 || len(c.Deletes) != 2 || c.MaxLive != 1 {
			t.Errorf("creates %d, deletes %d, max live %d: want 2, 2, 1 (the account allows 1)", c.sessionCreates(), len(c.Deletes), c.MaxLive)
		}
	})

	t.Run("testingbot AC15 — one verdict per session: success, name, fahis tag, build, a redacted status", func(t *testing.T) {
		c := newFakeCloud(t)
		const pw = "QaPass-Hidden-5512"
		failing := head("b") + "secrets:\n  pw: QA_PASSWORD\nsteps:\n" +
			"  - id: pw\n    fill:\n      target: {selector: {resourceId: \"" + rid("password") + "\"}}\n      secret: pw\n" +
			"  - id: never\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: \"" + rid("echo") + "\"}\n        expected: \"" + pw + "\"\n"
		dir := project(t, tbTarget(c, nil), nil, map[string]any{"allowedSecretEnv": []string{"QA_PASSWORD"}}, map[string]string{
			"tests/a.fahis.yaml": loginTest("a", "منى"), "tests/b.fahis.yaml": failing,
		})
		r := runTB(t, dir, []string{"QA_PASSWORD=" + pw, "TESTINGBOT_BUILD=qa-build-77"}, "tests")
		if r.Code == 0 {
			t.Fatalf("a failing test passed:\n%s", r.Out)
		}
		if len(c.Updates) != 1 {
			t.Fatalf("%d verdicts for one session, want 1", len(c.Updates))
		}
		u := c.Updates[0]
		if c.UpdateSIDs[0] != "qa0001-tbsession" {
			t.Errorf("verdict sent for %q", c.UpdateSIDs[0])
		}
		if u.Get("test[success]") != "0" || !strings.Contains(u.Get("groups")+u.Get("test[groups]"), "fahis") || u.Get("test[build]") != "qa-build-77" || u.Get("test[name]") == "" {
			t.Errorf("verdict form %v", u)
		}
		msg := u.Get("test[status_message]")
		if !strings.Contains(msg, "1") || strings.Contains(msg, pw) {
			t.Errorf("status message %q: want the counts and never the sensitive text", msg)
		}
		noSecrets(t, "the verdict", asJSON(c.Updates))
		if strings.Contains(asJSON(c.Updates), pw) {
			t.Error("the typed password reached TestingBot's verdict")
		}
		// Ordering: the verdict comes before the session is deleted.
		var put, del int
		for i, q := range c.reqs() {
			if q.Method == "PUT" && strings.HasPrefix(q.Path, "/v1/tests/") {
				put = i
			}
			if q.Method == "DELETE" && strings.HasPrefix(q.Path, "/wd/hub/session/") {
				del = i
			}
		}
		if put > del {
			t.Error("the verdict was sent after the session was deleted")
		}
	})

	t.Run("testingbot AC15 — all passed is success=1; the build name falls back to CI variables", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		r := runTB(t, dir, []string{"GITHUB_ACTIONS=true", "GITHUB_REPOSITORY=pinsay-dev/qa-app", "GITHUB_RUN_NUMBER=42"}, "tests")
		if r.Code != 0 || len(c.Updates) != 1 {
			t.Fatalf("exit %d, %d verdicts\n%s", r.Code, len(c.Updates), r.Out)
		}
		u := c.Updates[0]
		if u.Get("test[success]") != "1" || !strings.Contains(u.Get("test[build]"), "pinsay-dev/qa-app") || !strings.Contains(u.Get("test[build]"), "42") {
			t.Errorf("verdict form %v", u)
		}
	})

	t.Run("testingbot AC16 — run.json, CLI summary, HTML and Markdown reports show the TestingBot session, device and dashboard", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		r := runTB(t, dir, nil, "tests/a.fahis.yaml", "--report", "json,junit,html,md")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s", r.Code, r.Out)
		}
		const sid, dash = "qa0001-tbsession", "https://testingbot.com/members/tests/56214036"
		rec, runDir := runRecord(t, dir)
		d, _ := tests(t, rec)[0]["device"].(map[string]any)
		if str(d, "provider") != "testingbot" || str(d, "sessionId") != sid || str(d, "dashboardUrl") != dash ||
			str(d, "name") != "Galaxy S23" || !strings.Contains(str(d, "os"), "13") {
			t.Errorf("run.json device %v", d)
		}
		if !strings.Contains(r.Out, sid) {
			t.Errorf("the CLI summary has no session id:\n%s", r.Out)
		}
		for _, pat := range []string{"*.html", "*.md"} {
			files, _ := filepath.Glob(filepath.Join(runDir, pat))
			if len(files) == 0 {
				t.Errorf("no %s report in %s", pat, runDir)
				continue
			}
			b, _ := os.ReadFile(files[0])
			if !strings.Contains(string(b), sid) || !strings.Contains(string(b), dash) || !strings.Contains(string(b), "Galaxy S23") {
				t.Errorf("%s lacks the session, dashboard link or device", files[0])
			}
		}
		noSecrets(t, "reports", r.Out, runDir)
	})
}

// TestQATestingBotMCP — SPEC AC9 (MCP half) and AC10 (capabilities): `fahis mcp --target tb`.
func TestQATestingBotMCP(t *testing.T) {
	t.Run("testingbot AC9 — an MCP session attaches to a TestingBot real device and reports honest capabilities", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, nil)
		cmd := exec.Command(fahisBin(t), "mcp", "--target", "tb")
		cmd.Dir, cmd.Env = dir, baseEnv(t, t.TempDir(), true)
		stdin, _ := cmd.StdinPipe()
		stdout, _ := cmd.StdoutPipe()
		cmd.Stderr = io.Discard
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
		lines := make(chan map[string]any, 16)
		go func() {
			sc := bufio.NewScanner(stdout)
			sc.Buffer(make([]byte, 1<<20), 16<<20)
			for sc.Scan() {
				var m map[string]any
				if json.Unmarshal(sc.Bytes(), &m) == nil {
					lines <- m
				}
			}
			close(lines)
		}()
		send := func(s string) { _, _ = io.WriteString(stdin, s+"\n") }
		reply := func(id int) map[string]any {
			t.Helper()
			deadline := time.After(2 * time.Minute)
			for {
				select {
				case m, ok := <-lines:
					if !ok {
						t.Fatalf("fahis mcp closed stdout before reply %d", id)
					}
					if fmt.Sprint(m["id"]) == fmt.Sprint(id) {
						return m
					}
				case <-deadline:
					t.Fatalf("no reply %d", id)
				}
			}
		}
		send(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"qa","version":"0"}}}`)
		reply(1)
		send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
		send(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"start_session","arguments":{"requestId":"qa-1","target":"tb"}}}`)
		start := asJSON(reply(2))
		// start_session's envelope is structuredContent {ok, data: {sessionId, capabilities, snapshot}} (internal/mcp
		// envelope.go, tools.go startData); there is no separate capabilities tool.
		if !strings.Contains(start, `"ok":true`) {
			t.Fatalf("start_session: %s\nrequests:\n%s", start, c.requestLog())
		}
		if c.sessionCreates() != 1 {
			t.Errorf("%d TestingBot sessions for one MCP session", c.sessionCreates())
		}
		var sc struct {
			Result struct {
				StructuredContent struct {
					Data struct {
						SessionID    string         `json:"sessionId"`
						Capabilities map[string]any `json:"capabilities"`
					} `json:"data"`
				} `json:"structuredContent"`
			} `json:"result"`
		}
		_ = json.Unmarshal([]byte(start), &sc)
		sid := sc.Result.StructuredContent.Data.SessionID
		if sid == "" {
			t.Fatalf("start_session returned no sessionId: %s", start)
		}
		caps := asJSON(sc.Result.StructuredContent.Data.Capabilities)
		for _, want := range []string{"unicode_input", "app_install"} {
			if !strings.Contains(caps, want) {
				t.Errorf("capabilities lack %s: %s", want, caps)
			}
		}
		if !strings.Contains(caps, "unsupported") || !strings.Contains(caps, "limited") {
			t.Errorf("capabilities do not report TestingBot limits as unsupported/limited: %s", caps)
		}
		send(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"end_session","arguments":{"sessionId":"` + sid + `"}}}`)
		reply(4)
		if !waitFor(20*time.Second, func() bool { return c.count("DELETE", "/wd/hub/session/") == 1 }) {
			t.Errorf("end_session did not release the TestingBot session:\n%s", c.requestLog())
		}
		c.mu.Lock()
		updates := append([]url.Values(nil), c.Updates...)
		c.mu.Unlock()
		if len(updates) > 0 {
			if v := updates[0].Get("test[success]"); v != "" {
				t.Errorf("an MCP session sent a pass/fail verdict %q", v)
			}
		}
		noSecrets(t, "mcp replies", start+caps)
	})
}
