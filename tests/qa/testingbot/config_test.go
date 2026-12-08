package qatestingbot

import (
	"strings"
	"testing"
	"time"
)

// validate loads the project's config through `fahis validate` (every command loads fahis.config.json first) and
// returns the result. No device, no network.
func validate(t *testing.T, dir string, env []string) result {
	t.Helper()
	write(t, dir, "tests/a.fahis.yaml", loginTest("a", "منى"))
	return fahisEnv(t, dir, env, time.Minute, "validate", "tests/a.fahis.yaml")
}

// TestQATestingBotConfig — SPEC AC1, AC2, AC4: the testingbot target object under Schema 1.
func TestQATestingBotConfig(t *testing.T) {
	c := newFakeCloud(t)

	t.Run("testingbot AC1 — a TestingBot android target with every documented field is accepted", func(t *testing.T) {
		full := tbTarget(c, map[string]any{
			"phoneOnly": true, "appiumVersion": "latest", "locale": "ar-SA", "tunnelIdentifier": "qa-tunnel",
			"build": "qa build", "name": "qa session", "sessionPerTest": true,
			"cloudVideo": false, "cloudScreenshots": false, "cloudLogs": "off",
		})
		// The three timeouts and realDevice: the names in the merged internal/config/config.go (PLAN D1).
		full["allocationTimeoutSec"], full["idleTimeoutSec"], full["maxDurationSec"], full["realDevice"] = 60, 300, 1800, true
		for name, tb := range map[string]map[string]any{
			"pattern + appUrl": tbTarget(c, nil),
			"deviceId alone":   tbTarget(c, map[string]any{"device": nil, "version": nil, "deviceId": 23}),
			"every field":      full,
		} {
			dir := project(t, tb, nil, nil, nil)
			if r := validate(t, dir, baseEnv(t, t.TempDir(), false)); r.Code != 0 {
				t.Errorf("%s: exit %d\n%s", name, r.Code, r.Out)
			}
		}
		if n := len(c.reqs()); n != 0 {
			t.Errorf("loading a config sent %d requests to TestingBot", n)
		}
	})

	t.Run("testingbot AC1 — unknown fields and invalid combinations are refused with INVALID_INPUT (exit 2)", func(t *testing.T) {
		cases := []struct {
			name   string
			tb     map[string]any
			target map[string]any
			want   string // a word the message must name
		}{
			{"unknown field", tbTarget(c, map[string]any{"colour": "red"}), nil, ""},
			{"with avd", tbTarget(c, nil), map[string]any{"avd": "Pixel_8"}, "avd"},
			{"with local USB device serial", tbTarget(c, nil), map[string]any{"device": "R58M123"}, "device"},
			{"with worker", tbTarget(c, nil), map[string]any{"worker": "lab"}, "worker"},
			{"appFile and appUrl", tbTarget(c, map[string]any{"appFile": "app.apk"}), nil, "appFile"},
			{"neither appFile nor appUrl", tbTarget(c, map[string]any{"appUrl": nil}), nil, "appUrl"},
			{"appFile not an apk", tbTarget(c, map[string]any{"appUrl": nil, "appFile": "app.zip"}), nil, "appFile"},
			{"appUrl not tb:// or https", tbTarget(c, map[string]any{"appUrl": "ftp://x/app.apk"}), nil, "appUrl"},
			{"no device and no deviceId", tbTarget(c, map[string]any{"device": nil, "version": nil}), nil, "device"},
			{"deviceId with device", tbTarget(c, map[string]any{"deviceId": 23}), nil, "deviceId"},
			{"phoneOnly and tabletOnly", tbTarget(c, map[string]any{"phoneOnly": true, "tabletOnly": true}), nil, "phoneOnly"},
			{"bad cloudLogs", tbTarget(c, map[string]any{"cloudLogs": "everything"}), nil, "cloudLogs"},
			{"bad locale", tbTarget(c, map[string]any{"locale": "Arabic"}), nil, "locale"},
			{"wrong type", tbTarget(c, map[string]any{"sessionPerTest": "yes"}), nil, ""},
		}
		for _, tc := range cases {
			dir := project(t, tc.tb, tc.target, nil, nil)
			r := validate(t, dir, baseEnv(t, t.TempDir(), false))
			if strings.Contains(r.Out, `unknown member "testingbot"`) {
				t.Errorf("%s: refused only because the testingbot object is unknown:\n%s", tc.name, r.Out)
				continue
			}
			// SPEC AC1 asks for INVALID_INPUT, exit 2; an unknown member or a wrong type is refused by the schema check,
			// whose message names no field (want ""), the combination rules name theirs.
			if r.Code != 2 || !strings.Contains(r.Out, tc.want) || !strings.Contains(r.Out, "Invalid input") {
				t.Errorf("%s: exit %d (want 2), output does not name %q:\n%s", tc.name, r.Code, tc.want, r.Out)
			}
		}
	})

	t.Run("testingbot AC1 — the target app must be in allowedApps", func(t *testing.T) {
		dir := project(t, tbTarget(c, nil), nil, map[string]any{"allowedApps": []string{"com.example.other"}}, nil)
		r := validate(t, dir, baseEnv(t, t.TempDir(), false))
		if r.Code == 0 || !strings.Contains(r.Out, appID) {
			t.Errorf("app outside allowedApps: exit %d\n%s", r.Code, r.Out)
		}
	})

	t.Run("testingbot AC1 — Phase A accepts platform android only", func(t *testing.T) {
		dir := project(t, tbTarget(c, nil), map[string]any{"platform": "tvos"}, nil, nil)
		if r := validate(t, dir, baseEnv(t, t.TempDir(), false)); r.Code != 2 {
			t.Errorf("platform tvos with testingbot: exit %d\n%s", r.Code, r.Out)
		}
	})

	t.Run("testingbot AC2 — credentials in fahis.config.json are refused and point to the environment", func(t *testing.T) {
		const leaked = "in-file-secret-9d2b"
		for _, k := range []string{"key", "secret", "apiKey", "apiSecret", "accessKey", "Password", "token"} {
			dir := project(t, tbTarget(c, map[string]any{k: leaked}), nil, nil, nil)
			r := validate(t, dir, baseEnv(t, t.TempDir(), false))
			if r.Code != 2 || !strings.Contains(r.Out, "TESTINGBOT_KEY") || !strings.Contains(r.Out, "TESTINGBOT_SECRET") {
				t.Errorf("testingbot.%s in the file: exit %d, message must name TESTINGBOT_KEY and TESTINGBOT_SECRET:\n%s", k, r.Code, r.Out)
			}
			if strings.Contains(r.Out, leaked) {
				t.Errorf("testingbot.%s: the refused value is echoed back:\n%s", k, r.Out)
			}
		}
		for _, field := range []string{"hubUrl", "apiUrl", "appUrl"} {
			u := "https://qa:" + leaked + "@hub.testingbot.com/wd/hub"
			dir := project(t, tbTarget(c, map[string]any{field: u}), nil, nil, nil)
			r := validate(t, dir, baseEnv(t, t.TempDir(), false))
			if r.Code != 2 || !strings.Contains(r.Out, "TESTINGBOT_KEY") {
				t.Errorf("%s with user:pass@: exit %d\n%s", field, r.Code, r.Out)
			}
			if strings.Contains(r.Out, leaked) {
				t.Errorf("%s: the refused credential is echoed back:\n%s", field, r.Out)
			}
		}
	})

	t.Run("testingbot AC4 — plain http to a non-loopback endpoint is refused before any credential is sent", func(t *testing.T) {
		for _, tc := range []struct{ field, url string }{
			{"hubUrl", "http://hub.testingbot.com/wd/hub"},
			{"apiUrl", "http://api.testingbot.com/v1"},
			{"hubUrl", "http://10.0.0.7:4444/wd/hub"},
		} {
			dir := project(t, tbTarget(c, map[string]any{tc.field: tc.url}), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
			r := fahis(t, dir, "run", "tests/a.fahis.yaml", "--target", "tb")
			if r.Code != 2 && r.Code != 5 {
				t.Errorf("%s=%s: exit %d (want 2 or 5)\n%s", tc.field, tc.url, r.Code, r.Out)
			}
			if r.Took > 20*time.Second {
				t.Errorf("%s=%s: took %s, looks like a connection was attempted", tc.field, tc.url, r.Took)
			}
		}
		// Loopback http is allowed (every other test here runs that way); https needs no flag.
		dir := project(t, tbTarget(c, map[string]any{"hubUrl": "https://hub.testingbot.com/wd/hub", "apiUrl": "https://api.testingbot.com/v1"}), nil, nil, nil)
		if r := validate(t, dir, baseEnv(t, t.TempDir(), false)); r.Code != 0 {
			t.Errorf("https endpoints refused: exit %d\n%s", r.Code, r.Out)
		}
	})
}
