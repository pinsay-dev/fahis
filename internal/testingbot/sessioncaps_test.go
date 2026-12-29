package testingbot_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/testingbot"
)

func tbo(t *testing.T, caps map[string]any) map[string]any {
	t.Helper()
	m, ok := caps["tb:options"].(map[string]any)
	if !ok {
		t.Fatalf("no tb:options in %v", caps)
	}
	return m
}

func TestCapsDefaults(t *testing.T) {
	caps := testingbot.Caps(testingbot.CapsInput{
		Platform: "android",
		TB:       config.TestingBot{Device: "Galaxy S2*", Version: "13"},
		Sel:      testingbot.Selection{Device: testingbot.Device{ID: 7, Name: "Galaxy S23", Version: "13.0"}},
		AppURL:   "tb://abc", Name: "n", Build: "b",
	})
	want := map[string]any{
		"platformName":             "Android",
		"appium:automationName":    "UiAutomator2",
		"appium:app":               "tb://abc",
		"appium:deviceName":        "Galaxy S23",
		"appium:logcatFilterSpecs": []string{"ActivityManager:I", "AndroidRuntime:E", "DEBUG:F", "*:S"},
		"appium:platformVersion":   "13.0",
		"tb:options": map[string]any{
			"realDevice": true, "public": false, "screenrecorder": false, "screenshot": false, "recordLogs": false,
			"idletimeout": 300, "maxduration": 1800, "name": "n", "build": "b",
		},
	}
	if !reflect.DeepEqual(caps, want) {
		t.Fatalf("caps = %#v\nwant %#v", caps, want)
	}
	b, _ := json.Marshal(caps)
	for _, bad := range []string{`"key"`, `"secret"`} {
		if strings.Contains(string(b), bad) {
			t.Fatalf("caps contain %s: %s", bad, b)
		}
	}
}

// TestingBot refuses "latest" on phones that do not have its newest Appium; without the capability it picks one the phone has.
func TestCapsAppiumVersionOnlyWhenSet(t *testing.T) {
	for _, platform := range []string{"android", "ios"} {
		opts := func(v string) map[string]any {
			return testingbot.Caps(testingbot.CapsInput{Platform: platform, TB: config.TestingBot{Device: "x", AppiumVersion: v}})["tb:options"].(map[string]any)
		}
		if v, ok := opts("")["appiumVersion"]; ok {
			t.Errorf("%s: appiumVersion sent without being set: %v", platform, v)
		}
		for _, set := range []string{"latest", "3.2.2"} {
			if v := opts(set)["appiumVersion"]; v != set {
				t.Errorf("%s: appiumVersion = %v, want %q", platform, v, set)
			}
		}
	}
}

func TestCapsPatternSendsResolvedDevice(t *testing.T) {
	caps := testingbot.Caps(testingbot.CapsInput{
		Platform: "ios",
		TB:       config.TestingBot{Device: "iPhone*", Version: "26*"},
		Sel:      testingbot.Selection{Device: testingbot.Device{ID: 33, Name: "iPhone 16", Version: "26.5"}},
		AppURL:   "tb://abc",
	})
	if caps["appium:deviceName"] != "iPhone 16" || caps["appium:platformVersion"] != "26.5" {
		t.Fatalf("caps = %v", caps)
	}
	for k, v := range caps {
		if s, ok := v.(string); ok && strings.Contains(s, "*") {
			t.Fatalf("caps[%s] = %q contains *", k, s)
		}
	}
}

func TestCapsDeviceID(t *testing.T) {
	caps := testingbot.Caps(testingbot.CapsInput{
		Platform: "android",
		TB:       config.TestingBot{DeviceID: 23, Device: "ignored*", Version: "1*"},
		Sel:      testingbot.Selection{Device: testingbot.Device{ID: 23, Name: "Galaxy S23", Version: "13.0"}},
		AppURL:   "tb://abc",
	})
	if caps["appium:deviceName"] != "Galaxy S23" || caps["appium:platformVersion"] != "13.0" {
		t.Fatalf("caps = %v", caps)
	}
}

func TestCapsOptIns(t *testing.T) {
	caps := testingbot.Caps(testingbot.CapsInput{
		Platform: "android",
		TB: config.TestingBot{
			Device: "Pixel*", CloudLogs: "full", CloudVideo: true, Locale: "ar-SA", TunnelIdentifier: "tun",
			PhoneOnly: true, IdleTimeoutSec: 120, MaxDurationSec: 600,
		},
		AppURL: "tb://abc",
	})
	if caps["appium:language"] != "ar" || caps["appium:locale"] != "SA" {
		t.Fatalf("locale caps = %v", caps)
	}
	if _, ok := caps["appium:platformVersion"]; ok {
		t.Fatal("platformVersion set without a version")
	}
	o := tbo(t, caps)
	for k, v := range map[string]any{
		"recordLogs": true, "screenrecorder": true, "screenshot": false, "tunnelIdentifier": "tun",
		"phoneOnly": true, "idletimeout": 120, "maxduration": 600, "public": false,
	} {
		if o[k] != v {
			t.Fatalf("tb:options[%s] = %v, want %v", k, o[k], v)
		}
	}
	if _, ok := o["tabletOnly"]; ok {
		t.Fatal("tabletOnly set")
	}
	caps = testingbot.Caps(testingbot.CapsInput{TB: config.TestingBot{Device: "x", CloudLogs: "strip-parameters", Locale: "ar"}})
	if tbo(t, caps)["recordLogs"] != "strip-parameters" || caps["appium:language"] != "ar" {
		t.Fatalf("caps = %v", caps)
	}
	if _, ok := caps["appium:locale"]; ok {
		t.Fatal("locale region set for bare language")
	}
}

func TestPrivacyWarnings(t *testing.T) {
	if w := testingbot.PrivacyWarnings(config.TestingBot{}); len(w) != 0 {
		t.Fatalf("defaults warn: %v", w)
	}
	w := testingbot.PrivacyWarnings(config.TestingBot{CloudVideo: true, CloudScreenshots: true, CloudLogs: "strip-parameters"})
	want := []string{
		"TestingBot cloud video is on: what TestingBot records is outside Fahis's redaction",
		"TestingBot cloud screenshots is on: what TestingBot records is outside Fahis's redaction",
		"TestingBot cloud logs is on: what TestingBot records is outside Fahis's redaction",
	}
	if !reflect.DeepEqual(w, want) {
		t.Fatalf("warnings = %q", w)
	}
	if w := testingbot.PrivacyWarnings(config.TestingBot{CloudLogs: "full"}); len(w) != 1 {
		t.Fatalf("full: %v", w)
	}
}

func TestBuildName(t *testing.T) {
	now := time.Date(2026, 12, 8, 23, 30, 0, 0, time.UTC)
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	for _, tc := range []struct {
		name string
		tb   config.TestingBot
		env  map[string]string
		want string
	}{
		{"config wins", config.TestingBot{Build: "mine"}, map[string]string{"TESTINGBOT_BUILD": "x"}, "mine"},
		{"env", config.TestingBot{}, map[string]string{"TESTINGBOT_BUILD": "envb", "GITHUB_ACTIONS": "true"}, "envb"},
		{"github", config.TestingBot{}, map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_REPOSITORY": "owner/repo", "GITHUB_RUN_NUMBER": "42"}, "owner/repo #42"},
		{"gitlab", config.TestingBot{}, map[string]string{"GITLAB_CI": "true", "CI_PROJECT_PATH": "g/p", "CI_PIPELINE_ID": "7"}, "g/p #7"},
		{"circle", config.TestingBot{}, map[string]string{"CIRCLECI": "true", "CIRCLE_PROJECT_REPONAME": "r", "CIRCLE_BUILD_NUM": "9"}, "r #9"},
		{"jenkins", config.TestingBot{}, map[string]string{"JENKINS_URL": "http://j", "JOB_NAME": "job", "BUILD_NUMBER": "3"}, "job #3"},
		{"empty github falls through", config.TestingBot{}, map[string]string{"GITHUB_ACTIONS": "true", "JENKINS_URL": "http://j", "JOB_NAME": "job", "BUILD_NUMBER": "3"}, "job #3"},
		{"fallback", config.TestingBot{}, nil, "fahis 2026-12-08"},
	} {
		if got := testingbot.BuildName(tc.tb, env(tc.env), now); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	late := time.Date(2026, 12, 8, 23, 30, 0, 0, time.FixedZone("x", -5*3600)) // 2026-12-09 04:30 UTC
	if got := testingbot.BuildName(config.TestingBot{}, env(nil), late); got != "fahis 2026-12-09" {
		t.Errorf("utc: %q", got)
	}
}

func TestCapsResigningEnabled(t *testing.T) {
	f := false
	in := testingbot.CapsInput{Platform: "ios", TB: config.TestingBot{Device: "iPhone*", ResigningEnabled: &f}, AppURL: "tb://abc"}
	if v, ok := tbo(t, testingbot.Caps(in))["resigningEnabled"]; !ok || v != false {
		t.Fatalf("resigningEnabled = %v, %v; want false", v, ok)
	}
	in.TB.ResigningEnabled = nil
	if _, ok := tbo(t, testingbot.Caps(in))["resigningEnabled"]; ok {
		t.Fatal("resigningEnabled set when nil")
	}
}
