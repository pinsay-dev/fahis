package config

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const tbApp = "dev.pinsay.fahis.demo.nativeapp"

func tbConfig(target string) string {
	return `{"allowedApps":["` + tbApp + `"],"targets":{"cloud":` + target + `}}`
}

func tbTarget(extra, tb string) string {
	return `{"platform":"android","app":"` + tbApp + `"` + extra + `,"testingbot":` + tb + `}`
}

func iosConfig(extra, tb string) string {
	return `{"allowedApps":["` + tbApp + `"],"targets":{"cloud":{"platform":"ios","app":"` + tbApp + `"` + extra + `,"testingbot":` + tb + `}}}`
}

func TestTestingBotIOSValid(t *testing.T) {
	l, dir, err := loadTB(t, iosConfig("", `{"appFile":"build/Demo.IPA","device":"iPhone*"}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "build", "Demo.IPA"); l.Config.Targets["cloud"].TestingBot.AppFile != want {
		t.Fatalf("appFile = %q, want %q", l.Config.Targets["cloud"].TestingBot.AppFile, want)
	}
}

func loadTB(t *testing.T, content string) (Loaded, string, error) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fahis.config.json")
	writeFile(t, path, content)
	l, err := Load(Options{ExplicitPath: path, Env: envFrom(map[string]string{"FAHIS_HOME": t.TempDir()})})
	return l, dir, err
}

func TestTestingBotValid(t *testing.T) {
	l, dir, err := loadTB(t, tbConfig(tbTarget("", `{"appFile":"build/demo.apk","device":"Galaxy S2*","version":"13*"}`)))
	if err != nil {
		t.Fatal(err)
	}
	tb := l.Config.Targets["cloud"].TestingBot
	if tb == nil {
		t.Fatal("testingbot is nil")
	}
	if want := filepath.Join(dir, "build", "demo.apk"); tb.AppFile != want {
		t.Fatalf("appFile = %q, want %q", tb.AppFile, want)
	}
	if tb.Allocation().Seconds() != 300 || tb.Idle().Seconds() != 300 || tb.MaxDuration().Seconds() != 1800 ||
		!tb.IsRealDevice() || tb.LogsMode() != "off" || tb.Appium() != "latest" {
		t.Fatalf("defaults wrong: %+v", tb)
	}
}

func TestTestingBotAbsoluteAppFileKept(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "x.apk")
	l, _, err := loadTB(t, tbConfig(tbTarget("", `{"appFile":"`+filepath.ToSlash(abs)+`","device":"Pixel 8"}`)))
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Config.Targets["cloud"].TestingBot.AppFile; got != filepath.ToSlash(abs) {
		t.Fatalf("appFile = %q, want %q", got, filepath.ToSlash(abs))
	}
}

func TestTestingBotRefusals(t *testing.T) {
	const credMsg = "credentials are never read from fahis.config.json; set TESTINGBOT_KEY and TESTINGBOT_SECRET in the environment"
	const ok = `"appUrl":"tb://x","device":"Pixel 8"`
	cases := []struct {
		name, content, want string
	}{
		{"platform", `{"allowedApps":["` + tbApp + `"],"targets":{"cloud":{"platform":"android-tv","app":"` + tbApp + `","testingbot":{` + ok + `}}}}`,
			"targets.cloud.testingbot: only platforms android and ios are supported on TestingBot"},
		{"ios apk", iosConfig("", `{"appFile":"a.apk","device":"iPhone*"}`), "testingbot.appFile: an iOS target needs an .ipa built for iphoneos"},
		{"ios apple", iosConfig(`,"apple":{"teamId":"T"}`, `{"appUrl":"tb://x","device":"iPhone*"}`), "targets.cloud.apple: not used with testingbot"},
		{"ios device", iosConfig(`,"device":"x"`, `{"appUrl":"tb://x","device":"iPhone*"}`), "targets.cloud.device: not used with testingbot"},
		{"device", tbConfig(tbTarget(`,"device":"x"`, `{`+ok+`}`)), "targets.cloud.device: not used with testingbot"},
		{"avd", tbConfig(tbTarget(`,"avd":"x"`, `{`+ok+`}`)), "targets.cloud.avd: not used with testingbot"},
		{"start", tbConfig(tbTarget(`,"start":true`, `{`+ok+`}`)), "targets.cloud.start: not used with testingbot"},
		{"vendorDevice", tbConfig(tbTarget(`,"vendorDevice":"x"`, `{`+ok+`}`)), "targets.cloud.vendorDevice: not used with testingbot"},
		{"neither app", tbConfig(tbTarget("", `{"device":"x"}`)), "targets.cloud.testingbot: set exactly one of appFile or appUrl"},
		{"both app", tbConfig(tbTarget("", `{"appFile":"a.apk","appUrl":"tb://x","device":"x"}`)), "set exactly one of appFile or appUrl"},
		{"not apk", tbConfig(tbTarget("", `{"appFile":"a.zip","device":"x"}`)), "testingbot.appFile: must be an .apk file"},
		{"appUrl http", tbConfig(tbTarget("", `{"appUrl":"http://x.com/a.apk","device":"x"}`)), "testingbot.appUrl: must be tb://<appkey> or an https:// URL"},
		{"appUrl empty tb", tbConfig(tbTarget("", `{"appUrl":"tb://","device":"x"}`)), "testingbot.appUrl: must be tb://<appkey>"},
		{"appUrl http creds", tbConfig(tbTarget("", `{"appUrl":"http://u:p@example.com/a.apk","device":"x"}`)), "testingbot.appUrl: " + credMsg},
		{"resigning on android", tbConfig(tbTarget("", `{`+ok+`,"resigningEnabled":false}`)), "testingbot.resigningEnabled: only for platform ios"},
		{"appUrl creds", tbConfig(tbTarget("", `{"appUrl":"https://k:s@x.com/a.apk","device":"x"}`)), "testingbot.appUrl: " + credMsg},
		{"deviceId negative", tbConfig(tbTarget("", `{"appUrl":"tb://x","deviceId":-1}`)), "testingbot.deviceId: must be a positive id from fahis devices --testingbot"},
		{"deviceId with device", tbConfig(tbTarget("", `{"appUrl":"tb://x","deviceId":5,"device":"x"}`)), "testingbot.deviceId: set deviceId alone"},
		{"deviceId with phoneOnly", tbConfig(tbTarget("", `{"appUrl":"tb://x","deviceId":5,"phoneOnly":true}`)), "set deviceId alone"},
		{"no device", tbConfig(tbTarget("", `{"appUrl":"tb://x"}`)), "testingbot.device: set a device name or pattern, or deviceId"},
		{"phone and tablet", tbConfig(tbTarget("", `{`+ok+`,"phoneOnly":true,"tabletOnly":true}`)), "phoneOnly and tabletOnly exclude each other"},
		{"locale", tbConfig(tbTarget("", `{`+ok+`,"locale":"AR_sa"}`)), "testingbot.locale: must look like ar or ar-SA"},
		{"cloudLogs", tbConfig(tbTarget("", `{`+ok+`,"cloudLogs":"all"}`)), "testingbot.cloudLogs: must be off, strip-parameters or full"},
		{"allocation low", tbConfig(tbTarget("", `{`+ok+`,"allocationTimeoutSec":10}`)), "testingbot.allocationTimeoutSec: must be 30..3600 seconds"},
		{"idle high", tbConfig(tbTarget("", `{`+ok+`,"idleTimeoutSec":9000}`)), "testingbot.idleTimeoutSec: must be 60..7200 seconds"},
		{"max low", tbConfig(tbTarget("", `{`+ok+`,"maxDurationSec":100}`)), "testingbot.maxDurationSec: must be 300..10800 seconds"},
		{"hub creds", tbConfig(tbTarget("", `{`+ok+`,"hubUrl":"https://k:s@hub.testingbot.com/wd/hub"}`)), "testingbot.hubUrl: " + credMsg},
		{"api creds", tbConfig(tbTarget("", `{`+ok+`,"apiUrl":"https://k:s@api.testingbot.com/v1"}`)), "testingbot.apiUrl: " + credMsg},
		{"hub http", tbConfig(tbTarget("", `{`+ok+`,"hubUrl":"http://example.com"}`)), "testingbot.hubUrl: must be https:// (http only for loopback)"},
		{"api http", tbConfig(tbTarget("", `{`+ok+`,"apiUrl":"http://example.com"}`)), "testingbot.apiUrl: must be https:// (http only for loopback)"},
		{"hub query", tbConfig(tbTarget("", `{`+ok+`,"hubUrl":"https://hub.testingbot.com/wd/hub?x=1"}`)), "testingbot.hubUrl: must be https://"},
		{"hub fragment", tbConfig(tbTarget("", `{`+ok+`,"hubUrl":"https://hub.testingbot.com/wd/hub#x"}`)), "testingbot.hubUrl: must be https://"},
		{"appium control", tbConfig(tbTarget("", `{`+ok+`,"appiumVersion":"1\n"}`)), "testingbot.appiumVersion: must not contain control characters"},
		{"build control", tbConfig(tbTarget("", `{`+ok+`,"build":"a\u0007"}`)), "testingbot.build: must not contain control characters"},
		{"name control", tbConfig(tbTarget("", `{`+ok+`,"name":"a\tb"}`)), "testingbot.name: must not contain control characters"},
		{"tunnel control", tbConfig(tbTarget("", `{`+ok+`,"tunnelIdentifier":"a\rb"}`)), "testingbot.tunnelIdentifier: must not contain control characters"},
		{"app not allowed", `{"allowedApps":["other"],"targets":{"cloud":` + tbTarget("", `{`+ok+`}`) + `}}`, "is not in allowedApps"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := loadTB(t, c.content)
			if err == nil {
				t.Fatal("want an error")
			}
			if errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("code = %v, want INVALID_INPUT (%v)", errcode.CodeOf(err), err)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %q does not contain %q", err.Error(), c.want)
			}
		})
	}
}

func TestTestingBotCredentialMembers(t *testing.T) {
	for _, k := range []string{"secret", "apiKey", "Password", "TOKEN", "clientSecret"} {
		t.Run(k, func(t *testing.T) {
			_, _, err := loadTB(t, tbConfig(tbTarget("", `{"appUrl":"tb://x","device":"x","`+k+`":"in-file-value-7c1e"}`)))
			e, ok := errcode.As(err)
			if !ok || e.Code != errcode.InvalidInput {
				t.Fatalf("err = %v", err)
			}
			// The CLI shows the message, not the cause: the dedicated text must be the message itself, not hidden
			// behind strictjson's generic "JSON does not match the schema".
			want := "testingbot." + k + ": credentials are never read from fahis.config.json; set TESTINGBOT_KEY and TESTINGBOT_SECRET in the environment"
			if e.Message != want {
				t.Fatalf("message %q, want %q", e.Message, want)
			}
			if strings.Contains(err.Error(), "in-file-value-7c1e") {
				t.Fatalf("error echoes the refused value: %q", err.Error())
			}
		})
	}
}

func TestTestingBotLoopbackHubAccepted(t *testing.T) {
	_, _, err := loadTB(t, tbConfig(tbTarget("", `{"appUrl":"tb://x","device":"x","hubUrl":"http://127.0.0.1:9/wd/hub","apiUrl":"http://[::1]:9/v1"}`)))
	if err != nil {
		t.Fatal(err)
	}
}

func TestTestingBotResigningEnabledIOS(t *testing.T) {
	l, _, err := loadTB(t, iosConfig("", `{"appUrl":"tb://x","device":"iPhone*","resigningEnabled":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if r := l.Config.Targets["cloud"].TestingBot.ResigningEnabled; r == nil || *r {
		t.Fatalf("resigningEnabled = %v, want false", r)
	}
}
