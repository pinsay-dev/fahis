package target

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/testingbot"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

func tbConfig(srv *tbtest.Server, mod func(*config.TestingBot)) config.Config {
	tb := &config.TestingBot{AppURL: "tb://app", Device: "Galaxy S23", HubURL: srv.HubURL(), APIURL: srv.APIURL()}
	if mod != nil {
		mod(tb)
	}
	t := config.Target{Platform: "android", App: demoApp, TestingBot: tb}
	c := cfg(map[string]config.Target{"cloud": t}, demoApp)
	c.Timeouts.TestMs = 120000
	return c
}

func tbSetup(t *testing.T) (*tbtest.Server, *TestingBot) {
	t.Helper()
	srv := tbtest.New(t)
	t.Setenv("TESTINGBOT_KEY", srv.Key)
	t.Setenv("TESTINGBOT_SECRET", srv.Secret)
	return srv, &TestingBot{}
}

func tbOpts(t *testing.T, c config.Config, id, test string) Options {
	return Options{Config: c, TargetName: "cloud", SessionID: id, Home: t.TempDir(), TestName: test}
}

func count(srv *tbtest.Server) func(method, path string) int {
	return func(method, path string) int {
		n := 0
		for _, r := range srv.Requests {
			if r.Method == method && r.Path == path {
				n++
			}
		}
		return n
	}
}

func TestTestingBotHappyPath(t *testing.T) {
	srv, x := tbSetup(t)
	c := tbConfig(srv, nil)
	got, err := x.Open(context.Background(), tbOpts(t, c, "s1", ""))
	if err != nil {
		t.Fatal(err)
	}
	ci := got.Cloud
	if ci == nil || ci.Provider != "testingbot" || ci.SessionID != "tbtest-session-1" || ci.DeviceName != "Galaxy S23" ||
		ci.OSVersion != "Android 13" || ci.Model != "SM-S911B" || ci.DashboardURL != "https://testingbot.com/members/tests/56214036" {
		t.Fatalf("cloud: %+v", ci)
	}
	if got.Capabilities[driver.CapVideo].Status != driver.Unsupported("").Status {
		t.Fatalf("video cap: %+v", got.Capabilities[driver.CapVideo])
	}
	var create []byte
	for _, r := range srv.Requests {
		if !r.Auth {
			t.Fatalf("request without valid auth: %+v", r)
		}
		if r.Method == "POST" && r.Path == "/wd/hub/session" {
			create = r.Body
		}
	}
	raw := string(create)
	for _, want := range []string{`"public":false`, `"screenrecorder":false`, `"recordLogs":false`} {
		if !strings.Contains(raw, want) {
			t.Errorf("create body lacks %s: %s", want, raw)
		}
	}
	if strings.Contains(raw, srv.Key) || strings.Contains(raw, srv.Secret) {
		t.Errorf("credentials in create body: %s", raw)
	}
	var probe map[string]any
	if json.Unmarshal(create, &probe) != nil {
		t.Fatal("create body is not JSON")
	}
	if err := got.ClearData(context.Background()); err != nil {
		t.Fatalf("clear data: %v", err)
	}
	if err := got.Session.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestTestingBotMissingEnv(t *testing.T) {
	srv := tbtest.New(t)
	t.Setenv("TESTINGBOT_KEY", "")
	t.Setenv("TESTINGBOT_SECRET", "")
	t.Setenv("TB_KEY", "")
	t.Setenv("TB_SECRET", "")
	_, err := (&TestingBot{}).Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "s1", ""))
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "TESTINGBOT_KEY") || !strings.Contains(err.Error(), "TESTINGBOT_SECRET") {
		t.Fatalf("message: %v", err)
	}
	if len(srv.Requests) != 0 {
		t.Fatalf("requests: %+v", srv.Requests)
	}
}

func TestTestingBotOutOfMinutes(t *testing.T) {
	srv, x := tbSetup(t)
	srv.User.OutOfMinutes = true
	_, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "s1", ""))
	wantCode(t, err, errcode.PrerequisiteMissing)
	if count(srv)("POST", "/wd/hub/session") != 0 {
		t.Fatal("created a session")
	}
}

func TestTestingBotNoDeviceMatch(t *testing.T) {
	srv, x := tbSetup(t)
	_, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, func(tb *config.TestingBot) { tb.Device = "Nokia 3310" }), "s1", ""))
	wantCode(t, err, errcode.InvalidInput)
	if count(srv)("POST", "/wd/hub/session") != 0 {
		t.Fatal("created a session")
	}
}

func TestTestingBotAllocationTimeout(t *testing.T) {
	srv, x := tbSetup(t)
	srv.CreateDelay = 2 * time.Second
	x.allocOverride = 200 * time.Millisecond
	_, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "s1", ""))
	wantCode(t, err, errcode.ResourceLimit)
	if !strings.Contains(err.Error(), "concurrency limit (1)") {
		t.Fatalf("message: %v", err)
	}
}

func TestTestingBotAllocationCutByTestDeadline(t *testing.T) {
	srv, x := tbSetup(t)
	srv.CreateDelay = 5 * time.Second
	x.allocOverride = 300 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := x.Open(ctx, tbOpts(t, tbConfig(srv, nil), "s1", ""))
	wantCode(t, err, errcode.ResourceLimit)
	if !strings.Contains(err.Error(), "the test's timeout ended first") || strings.Contains(err.Error(), "UIA2") {
		t.Fatalf("message: %v", err)
	}
}

func TestTestingBotPoolReusesSession(t *testing.T) {
	srv, x := tbSetup(t)
	var warns []string
	x.Pool = NewTestingBotPool(func(m string) { warns = append(warns, m) })
	c := tbConfig(srv, nil)
	ctx := context.Background()
	a, err := x.Open(ctx, tbOpts(t, c, "sess_r1_1", "a.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.Open(ctx, tbOpts(t, c, "sess_r1_2", "b.fahis.yaml")); errcode.CodeOf(err) != errcode.SessionBusy {
		t.Fatalf("second open while busy: %v", err)
	}
	a.Report(ctx, CloudOutcome{TestName: "a.fahis.yaml", Passed: true})
	if err := a.Session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 0 {
		t.Fatalf("close deleted a pooled session (%d)", n)
	}
	b, err := x.Open(ctx, tbOpts(t, c, "sess_r1_2", "b.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if n := count(srv)("POST", "/wd/hub/session"); n != 1 {
		t.Fatalf("creates: %d", n)
	}
	b.Report(ctx, CloudOutcome{TestName: "b.fahis.yaml", Passed: false})
	if err := b.Session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	x.Pool.Shutdown(ctx)
	if len(warns) != 0 {
		t.Fatalf("warnings: %v", warns)
	}
	if len(srv.Updates) != 1 {
		t.Fatalf("updates: %v", srv.Updates)
	}
	u := srv.Updates[0]
	if u.Get("test[success]") != "0" || u.Get("test[status_message]") != "1 passed, 1 failed; first failure: b.fahis.yaml" || u.Get("test[name]") != "fahis run r1" {
		t.Fatalf("verdict: %v", u)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 1 {
		t.Fatalf("deletes: %d", n)
	}
}

func TestTestingBotPoolQueuedWarningOnlyOnFirstOpen(t *testing.T) {
	for _, platform := range []string{"android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			srv, x := tbSetup(t)
			x.Pool = NewTestingBotPool(func(string) {})
			c := tbConfig(srv, nil)
			if platform == "ios" {
				front := iosApp
				iosHub(t, srv, &front)
				srv.CreateCaps = `{"platformName":"iOS","deviceName":"iPhone 17 Pro","platformVersion":"26.5","udid":"00008150-001234567890401C"}`
				srv.Devices = append(srv.Devices, testingbot.Device{ID: 77, Name: "iPhone 17 Pro", ModelNumber: "A3101", PlatformName: "iOS", Version: "26.5"})
				c = tbIOSConfig(srv)
			}
			for i := range srv.Devices {
				srv.Devices[i].Available = false
			}
			ctx := context.Background()
			busy := func(w []string) bool {
				for _, l := range w {
					if strings.HasPrefix(l, "all matching TestingBot devices are busy") {
						return true
					}
				}
				return false
			}
			a, err := x.Open(ctx, tbOpts(t, c, "sess_q_1", "a.fahis.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if !busy(a.Warnings) {
				t.Fatalf("first open warnings: %v", a.Warnings)
			}
			a.Report(ctx, CloudOutcome{TestName: "a.fahis.yaml", Passed: true})
			if err := a.Session.Close(ctx); err != nil {
				t.Fatal(err)
			}
			b, err := x.Open(ctx, tbOpts(t, c, "sess_q_2", "b.fahis.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if busy(b.Warnings) {
				t.Fatalf("second open warnings: %v", b.Warnings)
			}
			if n := count(srv)("POST", "/wd/hub/session"); n != 1 {
				t.Fatalf("creates: %d", n)
			}
			b.Report(ctx, CloudOutcome{TestName: "b.fahis.yaml", Passed: true})
			if err := b.Session.Close(ctx); err != nil {
				t.Fatal(err)
			}
			x.Pool.Shutdown(ctx)
		})
	}
}

func TestTestingBotPoolRetiresFailingSession(t *testing.T) {
	srv, x := tbSetup(t)
	var warns []string
	x.Pool = NewTestingBotPool(func(m string) { warns = append(warns, m) })
	c := tbConfig(srv, nil)
	ctx := context.Background()
	a, err := x.Open(ctx, tbOpts(t, c, "sess_r1_1", "a.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	a.Report(ctx, CloudOutcome{TestName: "a.fahis.yaml", Passed: true})
	if err := a.Session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	failed := false
	srv.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) {
		if failed {
			return 200, `{"value":"dev.pinsay.fahis.demo.nativeapp"}`
		}
		failed = true
		return 500, `{"value":{"error":"unknown error","message":"boom"}}`
	}
	b, err := x.Open(ctx, tbOpts(t, c, "sess_r1_2", "b.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Session.Close(context.Background()) })
	if n := count(srv)("POST", "/wd/hub/session"); n != 2 {
		t.Fatalf("creates: %d", n)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 1 {
		t.Fatalf("deletes: %d", n)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "no longer answers") {
		t.Fatalf("warnings: %v", warns)
	}
	if len(srv.Updates) < 1 {
		t.Fatalf("the retired session's verdict was not sent: %v", srv.Updates)
	}
}

func TestTestingBotSessionPerTest(t *testing.T) {
	srv, x := tbSetup(t)
	x.Pool = NewTestingBotPool(nil)
	c := tbConfig(srv, func(tb *config.TestingBot) { tb.SessionPerTest = true })
	ctx := context.Background()
	for i, test := range []string{"a.fahis.yaml", "b.fahis.yaml"} {
		o, err := x.Open(ctx, tbOpts(t, c, "sess_r1_"+string(rune('1'+i)), test))
		if err != nil {
			t.Fatal(err)
		}
		o.Report(ctx, CloudOutcome{TestName: test, Passed: true})
		if err := o.Session.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(srv)("POST", "/wd/hub/session"); n != 2 {
		t.Fatalf("creates: %d", n)
	}
	if len(srv.Updates) != 2 || srv.Updates[0].Get("test[name]") != "a.fahis.yaml" || srv.Updates[1].Get("test[name]") != "b.fahis.yaml" || srv.Updates[0].Get("test[success]") != "1" {
		t.Fatalf("updates: %v", srv.Updates)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 2 {
		t.Fatalf("deletes: %d", n)
	}
}

func TestTestingBotMCPVerdict(t *testing.T) {
	srv, x := tbSetup(t)
	o, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "mcp-1", ""))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Session.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(srv.Updates) != 1 {
		t.Fatalf("updates: %v", srv.Updates)
	}
	u := srv.Updates[0]
	if _, has := map[string][]string(url.Values(u))["test[success]"]; has || u.Get("test[name]") != "fahis mcp mcp-1" {
		t.Fatalf("verdict: %v", u)
	}
	if count(srv)("DELETE", "/wd/hub/session/tbtest-session-1") != 1 {
		t.Fatal("session not deleted")
	}
}

func TestTestingBotRedactsSecrets(t *testing.T) {
	srv, x := tbSetup(t)
	srv.Hub["POST /execute/sync"] = func(body []byte) (int, string) {
		if strings.Contains(string(body), "activateApp") {
			return 500, `{"status":13,"value":{"error":"unknown error","message":"boom ` + srv.Secret + `"}}`
		}
		return 200, `{"value":null}`
	}
	o := tbOpts(t, tbConfig(srv, nil), "s1", "")
	o.Launch = true
	_, err := x.Open(context.Background(), o)
	if err == nil || strings.Contains(err.Error(), srv.Secret) {
		t.Fatalf("error: %v", err)
	}

	srv.Hub["POST /execute/sync"] = nil
	delete(srv.Hub, "POST /execute/sync")
	got, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "s2", ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = got.Session.Close(context.Background()) })
	p := got.Session.RedactPolicy()
	if s := redact.Text("k "+srv.Key+" s "+srv.Secret, p); strings.Contains(s, srv.Key) || strings.Contains(s, srv.Secret) {
		t.Fatalf("policy keeps credentials: %q", s)
	}
}

func TestTestingBotRefusals(t *testing.T) {
	srv, x := tbSetup(t)
	c := tbConfig(srv, nil)
	o := tbOpts(t, c, "s1", "")
	o.ReadOnly = true
	_, err := x.Open(context.Background(), o)
	wantCode(t, err, errcode.UnsupportedCapability)
	c.AllowedApps = nil
	_, err = x.Open(context.Background(), tbOpts(t, c, "s1", ""))
	wantCode(t, err, errcode.PolicyDenied)
	c2 := cfg(map[string]config.Target{"cloud": androidTarget()}, demoApp)
	_, err = x.Open(context.Background(), tbOpts(t, c2, "s1", ""))
	wantCode(t, err, errcode.InvalidInput)
}

func TestRunID(t *testing.T) {
	for in, want := range map[string]string{"sess_abc_3": "abc", "sess_a_b_2": "a_b", "mcp-1": "mcp-1", "sess_x": "sess_x"} {
		if got := runID(in); got != want {
			t.Errorf("runID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTestingBotDroppedSessionStillGetsItsVerdict(t *testing.T) {
	srv, x := tbSetup(t)
	x.Pool = NewTestingBotPool(nil)
	c := tbConfig(srv, nil)
	ctx := context.Background()
	a, err := x.Open(ctx, tbOpts(t, c, "sess_r1_1", "a.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	a.Report(ctx, CloudOutcome{TestName: "a.fahis.yaml", Passed: true})
	if err := a.Session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	srv.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) {
		return 404, `{"message":"Session tbtest-session-1 ended (idleTimeout 120 s)"}`
	}
	srv.SessionID = "tbtest-session-2"
	b, err := x.Open(ctx, tbOpts(t, c, "sess_r1_2", "b.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Session.Close(context.Background()) })
	if b.Cloud.SessionID != "tbtest-session-2" || count(srv)("POST", "/wd/hub/session") != 2 {
		t.Fatalf("no new session: %+v", b.Cloud)
	}
	if count(srv)("PUT", "/v1/tests/tbtest-session-1") != 1 || len(srv.Updates) != 1 || srv.Updates[0].Get("test[success]") != "1" {
		t.Fatalf("verdict: %v", srv.Updates)
	}
	if count(srv)("DELETE", "/wd/hub/session/tbtest-session-1") != 0 {
		t.Fatal("deleted the ended session")
	}
}

const iosApp = "dev.pinsay.fahis.demo.nativeios"

// iosHub scripts the XCUITest answers the Apple driver needs on srv: a 100x200 screen, the front app's bundle id
// (frontApp, may change between calls) and the recorded Appium source.
func iosHub(t *testing.T, srv *tbtest.Server, frontApp *string) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 100, 200))); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join("..", "driver", "apple", "testdata", "appium_source_ios26.xml"))
	if err != nil {
		t.Fatal(err)
	}
	quoted := func(b []byte) string { j, _ := json.Marshal(string(b)); return `{"value":` + string(j) + `}` }
	srv.Hub["GET /screenshot"] = func([]byte) (int, string) { return 200, quoted([]byte(base64.StdEncoding.EncodeToString(buf.Bytes()))) }
	srv.Hub["GET /window/rect"] = func([]byte) (int, string) { return 200, `{"value":{"x":0,"y":0,"width":100,"height":200}}` }
	srv.Hub["GET /source"] = func([]byte) (int, string) { return 200, quoted(src) }
	srv.Hub["POST /execute/sync"] = func(body []byte) (int, string) {
		if strings.Contains(string(body), "mobile: activeAppInfo") {
			return 200, `{"value":{"bundleId":"` + *frontApp + `"}}`
		}
		if strings.Contains(string(body), "mobile: queryAppState") {
			return 200, `{"value":1}`
		}
		return 200, `{"value":null}`
	}
	srv.CreateCaps = `{"platformName":"iOS","deviceName":"iPhone 17 Pro","platformVersion":"26.5","udid":"00008150-001234567890401C"}`
	srv.Devices = append(srv.Devices, testingbot.Device{ID: 77, Name: "iPhone 17 Pro", ModelNumber: "A3101", PlatformName: "iOS", Version: "26.5", Available: true})
}

func tbIOSConfig(srv *tbtest.Server) config.Config {
	c := tbConfig(srv, func(tb *config.TestingBot) { tb.Device = "iPhone 17 Pro"; tb.Locale = "ar-SA" })
	t := c.Targets["cloud"]
	t.Platform, t.App = "ios", iosApp
	c.Targets["cloud"] = t
	c.AllowedApps = []string{iosApp}
	return c
}

func TestTestingBotIOS(t *testing.T) {
	srv, x := tbSetup(t)
	front := iosApp
	iosHub(t, srv, &front)
	got, err := x.Open(context.Background(), tbOpts(t, tbIOSConfig(srv), "s1", ""))
	if err != nil {
		t.Fatal(err)
	}
	ci := got.Cloud
	if ci == nil || ci.OSVersion != "iOS 26.5" || ci.DeviceName != "iPhone 17 Pro" || ci.Model != "iPhone 17 Pro" || ci.Serial != "00008150-001234567890401C" {
		t.Fatalf("cloud: %+v", ci)
	}
	if got.Platform != driver.IOS || got.ClearData == nil || got.SetLocale != nil {
		t.Fatalf("platform %s, clear data %v, set locale %v", got.Platform, got.ClearData != nil, got.SetLocale != nil)
	}
	var create string
	for _, r := range srv.Requests {
		if r.Method == "POST" && r.Path == "/wd/hub/session" {
			create = string(r.Body)
		}
		if r.Path == "/wd/hub/session/tbtest-session-1/appium/device/current_package" || strings.Contains(string(r.Body), "mobile: shell") || strings.Contains(string(r.Body), "mobile: deviceInfo") {
			t.Errorf("android request on an ios session: %s %s", r.Method, r.Path)
		}
	}
	for _, want := range []string{`"platformName":"iOS"`, `"appium:automationName":"XCUITest"`} {
		if !strings.Contains(create, want) {
			t.Errorf("create body lacks %s: %s", want, create)
		}
	}
	if strings.Contains(create, "appium:language") || strings.Contains(create, "appium:locale") {
		t.Errorf("ios caps carry a language: %s", create)
	}
	snap, err := got.Session.Observe(context.Background())
	if err != nil || snap == nil {
		t.Fatalf("observe: %v", err)
	}
	if n := count(srv)("GET", "/wd/hub/session/tbtest-session-1/source"); n != 1 {
		t.Errorf("GET source calls = %d", n)
	}
	if err := got.Launch(context.Background()); err != nil {
		t.Fatalf("launch: %v", err)
	}
	var launched bool
	for _, r := range srv.Requests {
		if strings.Contains(string(r.Body), "mobile: launchApp") && strings.Contains(string(r.Body), "-AppleLanguages") {
			launched = true
		}
	}
	if !launched {
		t.Error("launch did not carry the locale arguments")
	}
	if err := got.ClearData(context.Background()); err != nil {
		t.Fatalf("clear data: %v", err)
	}
	var scripts []string
	for _, r := range srv.Requests {
		b := string(r.Body)
		switch {
		case strings.Contains(b, "mobile: removeApp"):
			scripts = append(scripts, "removeApp")
			if !strings.Contains(b, iosApp) {
				t.Errorf("removeApp body: %s", b)
			}
		case strings.Contains(b, "mobile: installApp"):
			scripts = append(scripts, "installApp")
			if !strings.Contains(b, `"app":"tb://app"`) {
				t.Errorf("installApp body: %s", b)
			}
		}
	}
	if strings.Join(scripts, ",") != "removeApp,installApp" {
		t.Errorf("clear data scripts: %v", scripts)
	}
	if err := got.Session.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 1 {
		t.Errorf("DELETE session calls = %d", n)
	}
}

func TestTestingBotIOSBundleMismatch(t *testing.T) {
	srv, x := tbSetup(t)
	front := "com.example.other"
	iosHub(t, srv, &front)
	_, err := x.Open(context.Background(), tbOpts(t, tbIOSConfig(srv), "s1", ""))
	if errcode.CodeOf(err) != errcode.PolicyDenied || !strings.Contains(err.Error(), "targets.cloud.testingbot.appFile runs bundle com.example.other, not the target app "+iosApp) {
		t.Fatalf("error: %v", err)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 1 {
		t.Errorf("DELETE session calls = %d", n)
	}
	if len(srv.Updates) != 1 || srv.Updates[0].Get("test[success]") != "0" || srv.Updates[0].Get("test[status_message]") != "app bundle mismatch" {
		t.Errorf("verdict: %v", srv.Updates)
	}
}

func TestTestingBotIOSBusyDevice(t *testing.T) {
	srv, x := tbSetup(t)
	front := iosApp
	iosHub(t, srv, &front)
	srv.CreateBody = `{"message":"TestingBot was unable to fulfill your request, most likely the device is currently in use"}`
	_, err := x.Open(context.Background(), tbOpts(t, tbIOSConfig(srv), "s1", ""))
	if errcode.CodeOf(err) != errcode.ResourceLimit || !strings.Contains(err.Error(), "no TestingBot device was allocated within") {
		t.Fatalf("error: %v", err)
	}
}

func TestTestingBotIOSNoSecretInErrors(t *testing.T) {
	srv, x := tbSetup(t)
	front := iosApp
	iosHub(t, srv, &front)
	srv.Hub["GET /source"] = func([]byte) (int, string) {
		return 500, `{"value":{"error":"unknown error","message":"boom ` + srv.Secret + ` ` + base64.StdEncoding.EncodeToString([]byte(srv.Key+":"+srv.Secret)) + `"}}`
	}
	got, err := x.Open(context.Background(), tbOpts(t, tbIOSConfig(srv), "s1", ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = got.Session.Close(context.Background()) })
	_, err = got.Session.Observe(context.Background())
	basic := base64.StdEncoding.EncodeToString([]byte(srv.Key + ":" + srv.Secret))
	if err == nil || strings.Contains(err.Error(), srv.Secret) || strings.Contains(err.Error(), basic) {
		t.Fatalf("error: %v", err)
	}
}

func TestTestingBotIOSCreateFailureCleansUpWithItsOwnContext(t *testing.T) {
	srv, x := tbSetup(t)
	front := iosApp
	iosHub(t, srv, &front)
	srv.Hub["POST /execute/sync"] = func([]byte) (int, string) {
		return 500, `{"value":{"error":"unknown error","message":"boom"}}`
	}
	if _, err := x.Open(context.Background(), tbOpts(t, tbIOSConfig(srv), "s1", "")); err == nil {
		t.Fatal("open succeeded")
	}
	if n := count(srv)("PUT", "/v1/tests/tbtest-session-1"); n != 1 {
		t.Errorf("PUT /v1/tests/<sid> calls = %d, requests %v", n, srv.Requests)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 1 {
		t.Errorf("DELETE session calls = %d", n)
	}
}

func TestTestingBotIOSBundleMismatchRecordsVerdictAndDelete(t *testing.T) {
	srv, x := tbSetup(t)
	front := "com.example.other"
	iosHub(t, srv, &front)
	if _, err := x.Open(context.Background(), tbOpts(t, tbIOSConfig(srv), "s1", "")); err == nil {
		t.Fatal("open succeeded")
	}
	if n := count(srv)("PUT", "/v1/tests/tbtest-session-1"); n != 1 {
		t.Errorf("PUT calls = %d", n)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 1 {
		t.Errorf("DELETE calls = %d", n)
	}
}

func TestTestingBotPoolRetiresByTheOpenersClock(t *testing.T) {
	srv, x := tbSetup(t)
	clock := time.Date(2099, 1, 1, 10, 0, 0, 0, time.UTC)
	x.Now = func() time.Time { return clock }
	x.Pool = NewTestingBotPool(func(string) {})
	c := tbConfig(srv, func(tb *config.TestingBot) { tb.MaxDurationSec = 300 })
	c.Timeouts.TestMs = 120000
	ctx := context.Background()
	a, err := x.Open(ctx, tbOpts(t, c, "sess_r1_1", "a.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	a.Report(ctx, CloudOutcome{TestName: "a.fahis.yaml", Passed: true})
	if err := a.Session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(3 * time.Minute)
	b, err := x.Open(ctx, tbOpts(t, c, "sess_r1_2", "b.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Session.Close(context.Background()) })
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 1 {
		t.Errorf("retired session deletes = %d", n)
	}
	if n := count(srv)("POST", "/wd/hub/session"); n != 2 {
		t.Errorf("creates = %d", n)
	}
}

func TestTestingBotAndroidOSVersionFallsBackToCatalog(t *testing.T) {
	srv, x := tbSetup(t)
	srv.CreateCaps = `{"platformName":"Android","deviceName":"Galaxy S23"}`
	got, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "s1", ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = got.Session.Close(context.Background()) })
	want := "Android " + srv.Devices[0].Version
	if got.Cloud == nil || got.Cloud.OSVersion != want || srv.Devices[0].Version == "" {
		t.Fatalf("cloud %+v, want OSVersion %q", got.Cloud, want)
	}
}
