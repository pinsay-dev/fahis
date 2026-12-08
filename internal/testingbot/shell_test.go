package testingbot_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testingbot"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

const demoPkg = "dev.pinsay.fahis.demo.nativeapp"

func newHub(t *testing.T, s *tbtest.Server) *android.UIA2 {
	t.Helper()
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte(s.Key+":"+s.Secret))
	hub := &android.UIA2{BaseURL: s.HubURL(), Remote: &android.RemoteHub{Authorization: auth}}
	if err := hub.CreateSession(context.Background(), map[string]any{"platformName": "Android"}); err != nil {
		t.Fatal(err)
	}
	return hub
}

func runShell(sh *testingbot.Shell, line string) (string, error) {
	out, _, err := sh.Run(context.Background(), "adb", []string{"-s", "SER", "shell", line}, nil)
	return string(out), err
}

func executeBodies(s *tbtest.Server) []string {
	var out []string
	for _, r := range s.Requests {
		if r.Method == "POST" && strings.HasSuffix(r.Path, "/execute/sync") {
			out = append(out, string(r.Body))
		}
	}
	return out
}

func sameJSON(t *testing.T, got, want string) bool {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("got body %q: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want body %q: %v", want, err)
	}
	return reflect.DeepEqual(g, w)
}

func hubRequests(s *tbtest.Server) int {
	n := 0
	for _, r := range s.Requests {
		if strings.Contains(r.Path, "/session/") {
			n++
		}
	}
	return n
}

func TestShellTable(t *testing.T) {
	rows := []struct {
		line, out, body string
	}{
		{"dumpsys window windows", "", `{"script":"mobile: shell","args":[{"args":["window","windows"],"command":"dumpsys"}]}`},
		{"dumpsys window displays", "", `{"script":"mobile: shell","args":[{"args":["window","displays"],"command":"dumpsys"}]}`},
		{"dumpsys window InputMethod", "", `{"script":"mobile: shell","args":[{"args":["window","InputMethod"],"command":"dumpsys"}]}`},
		{"getprop persist.sys.locale", "ar-SA\n", `{"script":"mobile: deviceInfo","args":[{}]}`},
		{"getprop ro.product.locale", "ar-SA\n", `{"script":"mobile: deviceInfo","args":[{}]}`},
		{"getprop ro.build.version.sdk", "33\n", `{"script":"mobile: deviceInfo","args":[{}]}`},
		{"monkey -p " + demoPkg + " -c android.intent.category.LAUNCHER 1", "Events injected: 1\n", `{"script":"mobile: activateApp","args":[{"appId":"` + demoPkg + `"}]}`},
		{"am force-stop " + demoPkg, "", `{"script":"mobile: terminateApp","args":[{"appId":"` + demoPkg + `"}]}`},
		{"pm clear " + demoPkg, "Success\n", `{"script":"mobile: shell","args":[{"args":["clear","` + demoPkg + `"],"command":"pm"}]}`},
		{"input keyevent 4", "", `{"script":"mobile: shell","args":[{"args":["keyevent","4"],"command":"input"}]}`},
		{"am start -W -a android.intent.action.VIEW -d 'https://x.test/a?b=1&c=2' " + demoPkg, "", `{"script":"mobile: deepLink","args":[{"package":"` + demoPkg + `","url":"https://x.test/a?b=1&c=2","waitForLaunch":true}]}`},
	}
	for _, row := range rows {
		t.Run(row.line, func(t *testing.T) {
			s := tbtest.New(t)
			sh := &testingbot.Shell{Hub: newHub(t, s)}
			got, err := runShell(sh, row.line)
			if err != nil {
				t.Fatal(err)
			}
			if got != row.out {
				t.Errorf("stdout = %q, want %q", got, row.out)
			}
			bodies := executeBodies(s)
			if len(bodies) != 1 || !sameJSON(t, bodies[0], row.body) {
				t.Errorf("bodies = %q, want [%s]", bodies, row.body)
			}
		})
	}
}

func TestShellCharacteristicsNoRequest(t *testing.T) {
	s := tbtest.New(t)
	sh := &testingbot.Shell{Hub: newHub(t, s)}
	before := hubRequests(s)
	got, err := runShell(sh, "getprop ro.build.characteristics")
	if err != nil || got != "phone\n" {
		t.Fatalf("got %q, %v", got, err)
	}
	if hubRequests(s) != before {
		t.Error("a hub request was sent")
	}
}

func TestShellUnsupported(t *testing.T) {
	cases := [][]string{
		{"-s", "S", "exec-out", "screencap -p"},
		{"-s", "S", "push", "a", "b"},
		{"-s", "S", "shell", "pm grant p android.permission.CAMERA"},
		{"-s", "S", "shell", "dumpsys window windows | grep x"},
		{"-s", "S", "shell", "cmd locale set-app-locales p --locales ar"},
		{"-s", "S", "shell", "monkey -p p 1"},
		{"-s", "S", "shell", "dumpsys window windows | grep -F mCurrentFocus=; true"},
		{"-s", "S", "shell", "am start -W -a android.intent.action.VIEW -d 'unclosed " + demoPkg},
		{"-s", "S", "shell", "am start -S -n a.b/.C"},
		{"devices"},
	}
	for _, args := range cases {
		s := tbtest.New(t)
		sh := &testingbot.Shell{Hub: newHub(t, s)}
		before := hubRequests(s)
		_, _, err := sh.Run(context.Background(), "adb", args, nil)
		e := wantCode(t, err, errcode.UnsupportedCapability)
		if !errors.Is(err, android.ErrNotStarted) || e.Outcome != errcode.NotStarted {
			t.Errorf("%q: err = %v", args, err)
		}
		if hubRequests(s) != before {
			t.Errorf("%q: a hub request was sent", args)
		}
	}
	// stdin is unsupported
	s := tbtest.New(t)
	sh := &testingbot.Shell{Hub: newHub(t, s)}
	_, _, err := sh.Run(context.Background(), "adb", []string{"-s", "S", "shell", "input keyevent 4"}, strings.NewReader("x"))
	wantCode(t, err, errcode.UnsupportedCapability)
}

func TestShellUnsupportedMessageHasNoURL(t *testing.T) {
	s := tbtest.New(t)
	sh := &testingbot.Shell{Hub: newHub(t, s)}
	_, err := runShell(sh, "am start -S -d 'https://secret.test/?token=abc' "+demoPkg)
	if err == nil || strings.Contains(err.Error(), "secret.test") || !strings.Contains(err.Error(), "am start is not available") {
		t.Fatalf("err = %v", err)
	}
}

func TestShellPmClearFallsBackToClearApp(t *testing.T) {
	s := tbtest.New(t)
	s.Hub["POST /execute/sync"] = func(body []byte) (int, string) {
		if strings.Contains(string(body), "mobile: shell") {
			return 403, `{"status":13,"value":{"error":"invalid argument","message":"Command \"pm\" is not allowed"}}`
		}
		return 200, `{"value":null}`
	}
	sh := &testingbot.Shell{Hub: newHub(t, s)}
	got, err := runShell(sh, "pm clear "+demoPkg)
	if err != nil || got != "Success\n" {
		t.Fatalf("got %q, %v", got, err)
	}
	bodies := executeBodies(s)
	if len(bodies) != 2 || !sameJSON(t, bodies[1], `{"script":"mobile: clearApp","args":[{"appId":"`+demoPkg+`"}]}`) {
		t.Errorf("bodies = %q", bodies)
	}
}

func TestShellDeepLinkUnresolvable(t *testing.T) {
	s := tbtest.New(t)
	s.Hub["POST /execute/sync"] = func([]byte) (int, string) {
		return 500, `{"value":{"error":"unknown error","message":"unable to resolve Intent {act=android.intent.action.VIEW}"}}`
	}
	sh := &testingbot.Shell{Hub: newHub(t, s)}
	got, err := runShell(sh, "am start -W -a android.intent.action.VIEW -d 'x://y' "+demoPkg)
	if err != nil || !strings.HasPrefix(got, "Error: Activity not started") {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestShellDeviceInfoOnce(t *testing.T) {
	s := tbtest.New(t)
	sh := &testingbot.Shell{Hub: newHub(t, s)}
	for _, p := range []string{"persist.sys.locale", "ro.product.locale", "ro.build.version.sdk"} {
		if _, err := runShell(sh, "getprop "+p); err != nil {
			t.Fatal(err)
		}
	}
	model, maker, api, err := sh.DeviceInfo(context.Background())
	if err != nil || model != "SM-S911B" || maker != "samsung" || api != "33" {
		t.Fatalf("DeviceInfo = %q %q %q %v", model, maker, api, err)
	}
	if n := len(executeBodies(s)); n != 1 {
		t.Errorf("deviceInfo requested %d times, want 1", n)
	}
}

func TestFocus(t *testing.T) {
	s := tbtest.New(t)
	app, win, err := testingbot.Focus(newHub(t, s))(context.Background())
	if err != nil || app != demoPkg || win != demoPkg+"/.MainActivity" {
		t.Fatalf("got %q %q %v", app, win, err)
	}
	s.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) { return 200, `{"value":""}` }
	app, win, err = testingbot.Focus(newHub(t, s))(context.Background())
	if err != nil || app != "" || win != "" {
		t.Fatalf("empty package: got %q %q %v", app, win, err)
	}
	s.Hub["GET /appium/device/current_activity"] = func([]byte) (int, string) {
		return 500, `{"value":{"error":"unknown error","message":"boom"}}`
	}
	if _, _, err := testingbot.Focus(newHub(t, s))(context.Background()); err == nil {
		t.Fatal("want error")
	}
}

// 1x1 transparent PNG.
const pngB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg=="

func TestDriverEndToEnd(t *testing.T) {
	s := tbtest.New(t)
	s.Hub["GET /screenshot"] = func([]byte) (int, string) { return 200, `{"value":"` + pngB64 + `"}` }
	hub := newHub(t, s)
	sh := &testingbot.Shell{Hub: hub}
	d := android.New(android.Config{
		ADB:          android.NewADB("testingbot", sh),
		Serial:       "RFCTC0W0B6L",
		UIA2:         hub,
		Focus:        testingbot.Focus(hub),
		CapOverrides: testingbot.CapOverrides(),
		AppID:        demoPkg,
	})
	ctx := context.Background()
	steps := []struct {
		a      driver.ResolvedAction
		script string
	}{
		{driver.ResolvedAction{Kind: driver.KindLaunch}, "mobile: activateApp"},
		{driver.ResolvedAction{Kind: driver.KindTerminate}, "mobile: terminateApp"},
		{driver.ResolvedAction{Kind: driver.KindOpenLink, URL: "myapp://home?a=1&b=2"}, "mobile: deepLink"},
		{driver.ResolvedAction{Kind: driver.KindClearState}, "mobile: shell"},
	}
	for _, st := range steps {
		before := len(executeBodies(s))
		res, err := d.Execute(ctx, st.a)
		if err != nil || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("%s: %+v, %v", st.a.Kind, res, err)
		}
		bodies := executeBodies(s)[before:]
		if len(bodies) != 1 || !strings.Contains(bodies[0], st.script) {
			t.Errorf("%s: bodies %q, want %s", st.a.Kind, bodies, st.script)
		}
	}
	caps, err := d.Capabilities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range testingbot.CapOverrides() {
		if caps[name] != want {
			t.Errorf("capability %s = %+v, want %+v", name, caps[name], want)
		}
	}
	if len(testingbot.CapOverrides()) != 5 {
		t.Errorf("overrides = %d, want 5", len(testingbot.CapOverrides()))
	}
	img, err := d.Screenshot(ctx)
	if err != nil || img.Width != 1 || img.Height != 1 {
		t.Fatalf("Screenshot: %+v, %v", img, err)
	}
}
