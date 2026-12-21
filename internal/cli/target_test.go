package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver/android/apktest"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// targetProject is a project directory (cwd) holding the config body; it returns the config path.
func targetProject(t *testing.T, body string) string {
	t.Helper()
	isolateEnv(t)
	dir := t.TempDir()
	t.Chdir(dir)
	p := filepath.Join(dir, "fahis.config.json")
	if body != "" {
		writeTestFile(t, p, body)
	}
	return p
}

func runTarget(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), append([]string{"--lang", "en", "target", "add"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

const baseTargetCfg = `{"schemaVersion":1,"language":"en","allowedApps":["com.old"],"textMatch":"exact","timeouts":{"actionMs":1234,"waitMs":5000,"testMs":60000},"targets":{"old":{"platform":"android","device":"d0","app":"com.old","start":true}}}`

func readCfgMap(t *testing.T, p string) map[string]any {
	t.Helper()
	m := map[string]any{}
	if err := json.Unmarshal([]byte(readFile(t, p)), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTargetAddAPKAvd(t *testing.T) {
	p := targetProject(t, baseTargetCfg)
	apk := apktest.WriteAPK(t, apktest.BuildAXML("com.example.shop", "1.0", 1, true))
	code, out, errOut := runTarget(t, "shop", "--apk", apk, "--avd", "Pixel_8")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "added target shop (android com.example.shop)") || !strings.Contains(out, "next: fahis app install "+apk) {
		t.Fatalf("output: %q", out)
	}
	raw := readFile(t, p)
	if !strings.HasSuffix(raw, "}\n") || !strings.Contains(raw, "\n  \"targets\"") {
		t.Fatalf("not 2-space indented with newline: %q", raw)
	}
	m := readCfgMap(t, p)
	tg := m["targets"].(map[string]any)["shop"].(map[string]any)
	if tg["platform"] != "android" || tg["app"] != "com.example.shop" || tg["avd"] != "Pixel_8" || len(tg) != 3 {
		t.Fatalf("target: %v", tg)
	}
	apps := m["allowedApps"].([]any)
	if len(apps) != 2 || apps[1] != "com.example.shop" {
		t.Fatalf("allowedApps: %v", apps)
	}
	if m["textMatch"] != "exact" || m["timeouts"].(map[string]any)["actionMs"] != float64(1234) {
		t.Fatalf("untouched key dropped: %s", raw)
	}
	if old := m["targets"].(map[string]any)["old"].(map[string]any); old["start"] != true || old["device"] != "d0" {
		t.Fatalf("other target changed: %v", old)
	}
}

func TestTargetAddAppIDDeviceArabic(t *testing.T) {
	p := targetProject(t, baseTargetCfg)
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"--lang", "ar", "target", "add", "tv", "--platform", "android-tv", "--app", "com.example.tv", "--device", "emulator-5554"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "أُضيف الهدف tv (android-tv com.example.tv)") || strings.Contains(stdout.String(), "التالي") {
		t.Fatalf("output: %q", stdout.String())
	}
	tg := readCfgMap(t, p)["targets"].(map[string]any)["tv"].(map[string]any)
	if tg["device"] != "emulator-5554" || tg["app"] != "com.example.tv" {
		t.Fatalf("target: %v", tg)
	}
}

func TestTargetAddExistingNameAndForce(t *testing.T) {
	p := targetProject(t, baseTargetCfg)
	if code, _, e := runTarget(t, "a", "--app", "com.x.one", "--device", "d1"); code != 0 {
		t.Fatalf("first add: %s", e)
	}
	before := readFile(t, p)
	code, _, errOut := runTarget(t, "a", "--app", "com.x.two", "--device", "d2")
	if code != errcode.ExitInvalidInput {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(errOut, `target "a" exists; use --force to replace it`) || readFile(t, p) != before {
		t.Fatalf("stderr %q; file changed=%v", errOut, readFile(t, p) != before)
	}
	if code, _, e := runTarget(t, "a", "--app", "com.x.two", "--device", "d2", "--force"); code != 0 {
		t.Fatalf("force: %s", e)
	}
	m := readCfgMap(t, p)
	if tg := m["targets"].(map[string]any)["a"].(map[string]any); tg["app"] != "com.x.two" || tg["device"] != "d2" {
		t.Fatalf("target: %v", tg)
	}
	if apps := m["allowedApps"].([]any); len(apps) != 3 {
		t.Fatalf("allowedApps: %v", apps)
	}
}

func TestTargetAddTizenDevTools(t *testing.T) {
	p := targetProject(t, baseTargetCfg)
	code, _, errOut := runTarget(t, "tv", "--platform", "tizen", "--app", "FahisDemo0.demoweb", "--devtools", "http://127.0.0.1:9222", "--page", "demo-web")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	m := readCfgMap(t, p)
	tg := m["targets"].(map[string]any)["tv"].(map[string]any)
	if len(tg) != 4 || tg["platform"] != "tizen" || tg["app"] != "FahisDemo0.demoweb" || tg["devtools"] != "http://127.0.0.1:9222" || tg["page"] != "demo-web" {
		t.Fatalf("target: %v", tg)
	}
	if apps := m["allowedApps"].([]any); len(apps) != 2 || apps[1] != "FahisDemo0.demoweb" {
		t.Fatalf("allowedApps: %v", apps)
	}
}

func TestTargetAddTizenFocusClassInitScript(t *testing.T) {
	p := targetProject(t, baseTargetCfg)
	code, _, errOut := runTarget(t, "tv", "--platform", "tizen", "--app", "FahisDemo0.demoweb", "--devtools", "http://127.0.0.1:9222", "--focus-class", "focused", "--init-script", "tizen-stub.js")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	tg := readCfgMap(t, p)["targets"].(map[string]any)["tv"].(map[string]any)
	if len(tg) != 5 || tg["focusClass"] != "focused" || tg["initScript"] != "tizen-stub.js" {
		t.Fatalf("target: %v", tg)
	}
}

func TestTargetAddRefusals(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"both device and avd", []string{"a", "--app", "com.x", "--device", "d", "--avd", "P"}, "not both"},
		{"neither device nor avd", []string{"a", "--app", "com.x"}, "set --device <serial> or --avd <name>"},
		{"neither apk nor app", []string{"a", "--device", "d"}, "exactly one of --apk"},
		{"both apk and app", []string{"a", "--app", "com.x", "--apk", "x.apk", "--device", "d"}, "exactly one of --apk"},
		{"apk on ios", []string{"a", "--platform", "ios", "--apk", "x.apk", "--device", "d"}, "--apk is only for android"},
		{"avd on ios", []string{"a", "--platform", "ios", "--app", "com.x", "--avd", "P"}, "avd is for android targets"},
		{"tizen both device and devtools", []string{"a", "--platform", "tizen", "--app", "FahisDemo0.demoweb", "--device", "d", "--devtools", "http://127.0.0.1:9222"}, "not both"},
		{"tizen neither", []string{"a", "--platform", "tizen", "--app", "FahisDemo0.demoweb"}, "set --device <serial> (a TV through sdb) or --devtools <url> (a browser)"},
		{"devtools on android", []string{"a", "--app", "com.x", "--device", "d", "--devtools", "http://127.0.0.1:9222"}, "only for --platform tizen"},
		{"page on android", []string{"a", "--app", "com.x", "--device", "d", "--page", "x"}, "only for --platform tizen"},
		{"tizen non-loopback", []string{"a", "--platform", "tizen", "--app", "FahisDemo0.demoweb", "--devtools", "http://192.168.1.10:9222"}, "must be loopback"},
		{"focus class without devtools", []string{"a", "--platform", "tizen", "--app", "FahisDemo0.demoweb", "--device", "d", "--focus-class", "f"}, "--focus-class and --init-script are only for --platform tizen with --devtools"},
		{"init script without devtools", []string{"a", "--platform", "tizen", "--app", "FahisDemo0.demoweb", "--device", "d", "--init-script", "s.js"}, "--focus-class and --init-script are only for --platform tizen with --devtools"},
		{"tizen avd", []string{"a", "--platform", "tizen", "--app", "FahisDemo0.demoweb", "--avd", "P"}, "avd is for android targets"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := targetProject(t, baseTargetCfg)
			before := readFile(t, p)
			code, _, errOut := runTarget(t, tc.args...)
			if code == 0 {
				t.Fatalf("exit 0, want failure")
			}
			if !strings.Contains(errOut, tc.want) {
				t.Fatalf("stderr %q, want %q", errOut, tc.want)
			}
			if readFile(t, p) != before {
				t.Fatalf("file changed")
			}
			entries, _ := os.ReadDir(filepath.Dir(p))
			if len(entries) != 1 {
				t.Fatalf("leftover files: %v", entries)
			}
		})
	}
}

func TestTargetAddTizenNonLoopbackExitCode(t *testing.T) {
	p := targetProject(t, baseTargetCfg)
	before := readFile(t, p)
	code, _, errOut := runTarget(t, "a", "--platform", "tizen", "--app", "FahisDemo0.demoweb", "--devtools", "http://192.168.1.10:9222")
	if code != errcode.ExitSecurity {
		t.Fatalf("exit %d, want %d: %s", code, errcode.ExitSecurity, errOut)
	}
	if readFile(t, p) != before {
		t.Fatalf("file changed")
	}
}

func TestTargetAddNoConfig(t *testing.T) {
	targetProject(t, "")
	code, _, errOut := runTarget(t, "a", "--app", "com.x", "--device", "d")
	if code == 0 || !strings.Contains(errOut, "no fahis.config.json here; run `fahis init` first") {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
}

func TestTargetAddFromSubfolder(t *testing.T) {
	p := targetProject(t, baseTargetCfg)
	sub := filepath.Join(filepath.Dir(p), "sub", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	code, _, errOut := runTarget(t, "shop", "--app", "com.example.shop", "--device", "d1")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if _, ok := readCfgMap(t, p)["targets"].(map[string]any)["shop"]; !ok {
		t.Fatalf("parent config not edited: %s", readFile(t, p))
	}
	if _, err := os.Stat(filepath.Join(sub, "fahis.config.json")); err == nil {
		t.Fatal("created a config in the subfolder")
	}
}
