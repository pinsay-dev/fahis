//go:build !windows

package qatizen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// validate loads the project's config through `fahis validate` on a valid Tizen test file (every command loads
// fahis.config.json first). No browser, no network.
func validate(t *testing.T, dir string) (result, fakeTools) {
	t.Helper()
	write(t, dir, "tests/a.fahis.yaml", yamlTest("a", waitDemoReady, stepAssertFocused("focused", "card-1")))
	return fahis(t, dir, "validate", "tests/a.fahis.yaml")
}

// TestQATizenConfig — SPEC AC 3a, 4 (config load), 5: targets.NAME.devtools and targets.NAME.page under Schema 1.
func TestQATizenConfig(t *testing.T) {
	t.Run("tizen AC3a — a tizen target with devtools and no device is accepted", func(t *testing.T) {
		for name, tv := range map[string]map[string]any{
			"127.0.0.1":               tvTarget("http://127.0.0.1:9222", nil),
			"localhost":               tvTarget("http://localhost:9222", nil),
			"[::1]":                   tvTarget("http://[::1]:9222", nil),
			"trailing slash":          tvTarget("http://127.0.0.1:9222/", nil),
			"page segment":            tvTarget("http://127.0.0.1:9222", map[string]any{"page": "demo-web"}),
			"page loopback prefix":    tvTarget("http://127.0.0.1:9222", map[string]any{"page": "http://127.0.0.1:8080/app/"}),
			"page non-loopback https": tvTarget("http://127.0.0.1:9222", map[string]any{"page": "https://staging.example.com/tv/"}),
			"local web app id":        tvTarget("http://127.0.0.1:9222", map[string]any{"app": "demo-web"}),
		} {
			dir := project(t, map[string]any{"tv": tv}, map[string]any{"allowedApps": []string{tizenApp, "demo-web"}}, nil)
			r, tools := validate(t, dir)
			if r.Code != 0 {
				t.Errorf("%s: exit %d\n%s", name, r.Code, r.Out)
			}
			if c := tools.Calls(t); c != "" {
				t.Errorf("%s: validate ran sdb/tizen:\n%s", name, c)
			}
		}
	})

	t.Run("tizen AC3a — devtools or page on a non-tizen target is refused (INVALID_INPUT, exit 2)", func(t *testing.T) {
		for name, tgt := range map[string]map[string]any{
			"android + devtools":    {"platform": "android", "app": tizenApp, "device": "emulator-5554", "devtools": "http://127.0.0.1:9222"},
			"android-tv + page":     {"platform": "android-tv", "app": tizenApp, "device": "emulator-5554", "page": "demo-web"},
			"webos + devtools":      {"platform": "webos", "app": tizenApp, "device": "tv", "devtools": "http://127.0.0.1:9222"},
			"ios + devtools + page": {"platform": "ios", "app": tizenApp, "device": "booted", "devtools": "http://127.0.0.1:9222", "page": "x"},
		} {
			dir := project(t, map[string]any{"tv": tgt}, nil, nil)
			r, _ := validate(t, dir)
			if r.Code != 2 || !strings.Contains(r.Out, "devtools and page are only for tizen targets") {
				t.Errorf("%s: exit %d (want 2 and \"devtools and page are only for tizen targets\")\n%s", name, r.Code, r.Out)
			}
		}
	})

	t.Run("tizen AC3a — a tizen target with neither device nor devtools is refused (INVALID_INPUT, exit 2)", func(t *testing.T) {
		for name, tv := range map[string]map[string]any{
			"no device, no devtools": tvTarget("", map[string]any{"devtools": nil}),
			"blank device":           tvTarget("", map[string]any{"devtools": nil, "device": "   "}),
			"page alone":             tvTarget("", map[string]any{"devtools": nil, "page": "demo-web"}),
		} {
			dir := project(t, map[string]any{"tv": tv}, nil, nil)
			r, _ := validate(t, dir)
			if r.Code != 2 || !strings.Contains(r.Out, "set device (a TV through sdb) or devtools (a browser)") {
				t.Errorf("%s: exit %d (want 2 naming device and devtools)\n%s", name, r.Code, r.Out)
			}
		}
	})

	t.Run("tizen AC4 — a non-loopback DevTools endpoint is refused at config load (POLICY_DENIED, exit 5)", func(t *testing.T) {
		for _, ep := range []string{
			"http://192.168.1.10:9222", "http://10.0.0.2:9222", "http://0.0.0.0:9222", "http://example.com:9222",
			"http://127.0.0.1.nip.io:9222", "http://[::ffff:c0a8:10a]:9222", "http://169.254.169.254:80",
		} {
			dir := project(t, map[string]any{"tv": tvTarget(ep, nil)}, nil, nil)
			r, tools := validate(t, dir)
			if r.Code != 5 || !strings.Contains(r.Out, "targets.tv.devtools") || !strings.Contains(r.Out, "loopback") {
				t.Errorf("%s: exit %d (want 5, naming targets.tv.devtools and loopback)\n%s", ep, r.Code, r.Out)
			}
			if r.Took > 10*time.Second {
				t.Errorf("%s: config load took %s (a connection attempt?)", ep, r.Took)
			}
			if c := tools.Calls(t); c != "" {
				t.Errorf("%s: ran sdb/tizen:\n%s", ep, c)
			}
		}
	})

	t.Run("tizen AC4 — a devtools value that is not a plain loopback http endpoint is refused without echoing it (INVALID_INPUT, exit 2)", func(t *testing.T) {
		for _, ep := range []string{
			"https://127.0.0.1:9222",                          // not http
			"ws://127.0.0.1:9222",                             // not http
			"http://qauser:qa-devtools-pw-41@127.0.0.1:9222",  // user info
			"http://127.0.0.1:9222/json/list",                 // a path
			"http://127.0.0.1:9222/?token=qa-devtools-tok-77", // a query
			"http://127.0.0.1:9222/#qa-frag-19",               // a fragment
			"http://127.0.0.1",                                // no port
			"http://127.0.0.1:0",                              // port 0
			"127.0.0.1:9222",                                  // no scheme
		} {
			dir := project(t, map[string]any{"tv": tvTarget(ep, nil)}, nil, nil)
			r, _ := validate(t, dir)
			if r.Code != 2 || !strings.Contains(r.Out, "targets.tv.devtools") {
				t.Errorf("%s: exit %d (want 2 naming targets.tv.devtools)\n%s", ep, r.Code, r.Out)
			}
			for _, secret := range []string{"qa-devtools-pw-41", "qa-devtools-tok-77", "qa-frag-19"} {
				if strings.Contains(ep, secret) && strings.Contains(r.Out, secret) {
					t.Errorf("%s: the message repeats %q\n%s", ep, secret, r.Out)
				}
			}
		}
	})

	t.Run("tizen AC5 — device and devtools on one tizen target are refused (INVALID_INPUT, exit 2)", func(t *testing.T) {
		for _, device := range []string{"192.168.1.50:26101", "emulator-26101"} {
			dir := project(t, map[string]any{"tv": tvTarget("http://127.0.0.1:9222", map[string]any{"device": device})}, nil, nil)
			r, tools := validate(t, dir)
			if r.Code != 2 || !strings.Contains(r.Out, "not both") {
				t.Errorf("device %s + devtools: exit %d (want 2, \"… not both\")\n%s", device, r.Code, r.Out)
			}
			if c := tools.Calls(t); c != "" {
				t.Errorf("ran sdb/tizen:\n%s", c)
			}
		}
	})

	t.Run("tizen AC3a — an invalid page matcher is refused (INVALID_INPUT, exit 2)", func(t *testing.T) {
		for _, page := range []string{"a/b", "..", ".", "has space", "ftp://127.0.0.1/app/", "http:///app/",
			"http://u:p@127.0.0.1:8080/app/", "http://127.0.0.1:8080/app/?k=v", "http://127.0.0.1:8080/app/#f",
			strings.Repeat("a", 129)} {
			dir := project(t, map[string]any{"tv": tvTarget("http://127.0.0.1:9222", map[string]any{"page": page})}, nil, nil)
			r, _ := validate(t, dir)
			if r.Code != 2 || !strings.Contains(r.Out, "targets.tv.page") {
				t.Errorf("page %q: exit %d (want 2 naming targets.tv.page)\n%s", page, r.Code, r.Out)
			}
		}
	})

	t.Run("tizen AC3a — devtools with a remote worker is refused (INVALID_INPUT, exit 2)", func(t *testing.T) {
		dir := project(t, map[string]any{"tv": tvTarget("http://127.0.0.1:9222", map[string]any{"worker": "w1"})},
			map[string]any{"workers": map[string]any{"w1": map[string]any{"url": "https://worker.example.com:7443",
				"caFile": "certs/ca.pem", "certFile": "certs/client.pem", "keyFile": "certs/client-key.pem"}}},
			map[string]string{"certs/ca.pem": "x", "certs/client.pem": "x", "certs/client-key.pem": "x"})
		r, _ := validate(t, dir)
		// The refusal must be the devtools + worker rule, not an unrelated worker problem.
		if r.Code != 2 || !strings.Contains(r.Out, "targets.tv.devtools: not supported with a worker") {
			t.Errorf("devtools + worker: exit %d (want 2, \"targets.tv.devtools: not supported with a worker\")\n%s", r.Code, r.Out)
		}
	})
}

// TestQATizenTargetAdd — SPEC §7 target registration (browser mode; T05), part of AC 3a: `fahis target add`
// writes a browser target that validates, and refuses what validation refuses.
func TestQATizenTargetAdd(t *testing.T) {
	add := func(t *testing.T, args ...string) (result, map[string]any) {
		t.Helper()
		dir := project(t, map[string]any{}, nil, nil)
		r, _ := fahis(t, dir, append([]string{"target", "add"}, args...)...)
		raw, err := os.ReadFile(filepath.Join(dir, "fahis.config.json"))
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatalf("fahis.config.json is not JSON after target add: %v\n%s", err, raw)
		}
		tgts, _ := cfg["targets"].(map[string]any)
		tv, _ := tgts["tv"].(map[string]any)
		if r.Code == 0 {
			if v, _ := validate(t, dir); v.Code != 0 {
				t.Errorf("the target target add wrote does not validate: exit %d\n%s", v.Code, v.Out)
			}
		}
		return r, tv
	}

	t.Run("tizen AC3a — target add --platform tizen --devtools --page writes a browser target", func(t *testing.T) {
		r, tv := add(t, "tv", "--platform", "tizen", "--app", tizenApp, "--devtools", "http://127.0.0.1:9222", "--page", "demo-web")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s", r.Code, r.Out)
		}
		if tv["platform"] != "tizen" || tv["devtools"] != "http://127.0.0.1:9222" || tv["page"] != "demo-web" || tv["app"] != tizenApp {
			t.Errorf("written target %s", asJSON(tv))
		}
		if d, _ := tv["device"].(string); strings.TrimSpace(d) != "" {
			t.Errorf("a browser target got a device %q", d)
		}
	})

	t.Run("tizen AC3a — target add refuses what validation refuses", func(t *testing.T) {
		for name, c := range map[string]struct {
			args []string
			code int
			want string
		}{
			"both":         {[]string{"tv", "--platform", "tizen", "--app", tizenApp, "--device", "emulator-26101", "--devtools", "http://127.0.0.1:9222"}, 2, "not both"},
			"neither":      {[]string{"tv", "--platform", "tizen", "--app", tizenApp}, 2, "--devtools"},
			"on android":   {[]string{"tv", "--app", tizenApp, "--device", "emulator-5554", "--devtools", "http://127.0.0.1:9222"}, 2, "only for --platform tizen"},
			"non-loopback": {[]string{"tv", "--platform", "tizen", "--app", tizenApp, "--devtools", "http://192.168.1.10:9222"}, 5, "loopback"},
		} {
			r, tv := add(t, c.args...)
			if r.Code != c.code || !strings.Contains(r.Out, c.want) {
				t.Errorf("%s: exit %d (want %d and %q)\n%s", name, r.Code, c.code, c.want, r.Out)
			}
			if tv != nil {
				t.Errorf("%s: a refused target was written: %s", name, asJSON(tv))
			}
		}
	})
}
