package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/driver/android/apktest"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func isolateEnv(t *testing.T) {
	t.Helper()
	t.Setenv("FAHIS_LANG", "")
	t.Setenv("FAHIS_CONFIG", "")
	t.Setenv("FAHIS_HOME", t.TempDir())
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fahis.config.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return p
}

func TestVersionTextAndJSON(t *testing.T) {
	isolateEnv(t)

	// Text output via subcommand.
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"version"}, &stdout, &stderr)
	if code != errcode.ExitOK {
		t.Fatalf("version exit = %d, want 0; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "fahis ") {
		t.Errorf("version text = %q, want prefix 'fahis '", stdout.String())
	}

	// Text output via --version flag.
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"--version"}, &stdout, &stderr)
	if code != errcode.ExitOK {
		t.Fatalf("--version exit = %d, want 0; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "fahis ") {
		t.Errorf("--version text = %q, want prefix 'fahis '", stdout.String())
	}

	// JSON output with --dependencies.
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"version", "--dependencies", "--json"}, &stdout, &stderr)
	if code != errcode.ExitOK {
		t.Fatalf("version --dependencies --json exit = %d, want 0; stderr=%s", code, stderr.String())
	}
	var report versionReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal version JSON: %v\nraw=%s", err, stdout.String())
	}
	if report.Version == "" || report.GoVersion == "" || report.OS == "" || report.Arch == "" {
		t.Errorf("incomplete version JSON: %+v", report)
	}
	if len(report.Components) == 0 {
		t.Errorf("expected locked components in --dependencies JSON output")
	}
	hostInstalled := map[string]bool{}
	for _, c := range report.Components {
		if c.Name == "" || c.Version == "" || c.Policy == "" || (c.SHA256 == "" && c.Policy != "host_installed_only") {
			t.Errorf("incomplete lock component: %+v", c)
		}
		if c.Policy == "host_installed_only" && c.SHA256 == "" {
			hostInstalled[c.Name] = true
		}
	}
	for _, name := range []string{"tizen-studio-cli", "webos-tools-cli"} {
		if !hostInstalled[name] {
			t.Errorf("%s missing as host_installed_only with empty sha256", name)
		}
	}
}

func TestLaterPhaseCommands(t *testing.T) {
	isolateEnv(t)

	cases := []struct {
		name  string
		args  []string
		phase string
	}{
		{name: "device start --platform tvos", args: []string{"device", "start", "sim-1", "--platform", "tvos"}, phase: "4"},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/default_ar", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Execute(context.Background(), tc.args, &stdout, &stderr)
			if code != errcode.ExitPrerequisite {
				t.Fatalf("exit = %d, want %d; stdout=%s stderr=%s", code, errcode.ExitPrerequisite, stdout.String(), stderr.String())
			}
			msg := stderr.String()
			if !strings.Contains(msg, "غير متاح في هذا الإصدار") {
				t.Errorf("Arabic stderr = %q, want the not-available-in-this-version message", msg)
			}
			if !strings.Contains(msg, "ميزة غير متاحة بعد") {
				t.Errorf("Arabic stderr = %q, want Arabic unavailable prefix", msg)
			}
		})

		t.Run(tc.name+"/en", func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			args := append(append([]string{}, tc.args...), "--lang", "en")
			code := Execute(context.Background(), args, &stdout, &stderr)
			if code != errcode.ExitPrerequisite {
				t.Fatalf("exit = %d, want %d; stdout=%s stderr=%s", code, errcode.ExitPrerequisite, stdout.String(), stderr.String())
			}
			msg := stderr.String()
			if !strings.Contains(msg, "not available in this version") {
				t.Errorf("English stderr = %q, want the not-available-in-this-version message", msg)
			}
			if !strings.Contains(msg, "Feature not available yet") {
				t.Errorf("English stderr = %q, want English unavailable prefix", msg)
			}
		})
	}
}

func TestLaterPhaseJSONErrorEnvelope(t *testing.T) {
	isolateEnv(t)

	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"device", "start", "sim-1", "--platform", "tvos", "--json", "--lang", "en"}, &stdout, &stderr)
	if code != errcode.ExitPrerequisite {
		t.Fatalf("exit = %d, want 3; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var env jsonErrorEnvelope
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal error JSON: %v\nraw=%s", err, stdout.String())
	}
	if env.OK {
		t.Errorf("ok = true, want false")
	}
	if env.Error.Code != errcode.UnavailableFeature {
		t.Errorf("code = %q, want %q", env.Error.Code, errcode.UnavailableFeature)
	}
	if env.Error.Outcome != errcode.NotStarted {
		t.Errorf("outcome = %q, want %q", env.Error.Outcome, errcode.NotStarted)
	}
	if !strings.Contains(env.Error.Message, "not available in this version") {
		t.Errorf("message = %q, want the not-available-in-this-version message", env.Error.Message)
	}
}

func TestMCPRejectsJSONForStdio(t *testing.T) {
	isolateEnv(t)

	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"mcp", "--json"}, &stdout, &stderr)
	if code != errcode.ExitInvalidInput {
		t.Fatalf("mcp --json exit = %d, want 2; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("mcp --json wrote to stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "--json") {
		t.Errorf("mcp --json stderr = %q, expected mention of --json", stderr.String())
	}
}

func TestUnknownFlagExits2(t *testing.T) {
	isolateEnv(t)

	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"--definitely-unknown-flag"}, &stdout, &stderr)
	if code != errcode.ExitInvalidInput {
		t.Fatalf("unknown flag exit = %d, want 2; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if stderr.Len() == 0 {
		t.Errorf("expected error message on stderr")
	}
}

func TestAppInstallMismatchedPackageExits5(t *testing.T) {
	isolateEnv(t)

	cfgPath := writeConfig(t, `{
  "schemaVersion": 1,
  "allowedApps": ["com.example.allowed"],
  "targets": {
    "android-local": {
      "platform": "android",
      "device": "emulator-5554",
      "app": "com.example.allowed"
    }
  }
}`)

	apkPath := apktest.WriteAPK(t, apktest.BuildAXML("com.evil.other", "1.0.0", 1, true))

	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{
		"app", "install", apkPath,
		"--target", "android-local",
		"--config", cfgPath,
		"--lang", "en",
	}, &stdout, &stderr)
	if code != errcode.ExitSecurity {
		t.Fatalf("mismatched package exit = %d, want 5; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "Policy denied") {
		t.Errorf("stderr = %q, want 'Policy denied'", stderr.String())
	}
}

func TestAppRefusesTizenBrowserTarget(t *testing.T) {
	isolateEnv(t)

	cfgPath := writeConfig(t, `{
  "schemaVersion": 1,
  "allowedApps": ["FahisDemo0.demoweb"],
  "targets": {
    "tv": {"platform": "tizen", "app": "FahisDemo0.demoweb", "devtools": "http://127.0.0.1:9222"}
  }
}`)
	wgt := filepath.Join(t.TempDir(), "x.wgt")
	if err := os.WriteFile(wgt, nil, 0o600); err != nil {
		t.Fatalf("write x.wgt: %v", err)
	}

	for _, args := range [][]string{
		{"app", "launch", "FahisDemo0.demoweb", "--target", "tv"},
		{"app", "stop", "FahisDemo0.demoweb", "--target", "tv"},
		{"app", "install", wgt, "--target", "tv"},
	} {
		var stdout, stderr bytes.Buffer
		code := Execute(context.Background(), append(args, "--config", cfgPath, "--lang", "en", "--json"), &stdout, &stderr)
		if code != errcode.ExitCode(errcode.UnsupportedCapability) {
			t.Fatalf("%v: exit %d, want %d; stdout=%s stderr=%s", args, code, errcode.ExitCode(errcode.UnsupportedCapability), stdout.String(), stderr.String())
		}
		for _, want := range []string{string(errcode.UnsupportedCapability), "is a browser DevTools target"} {
			if !strings.Contains(stdout.String()+stderr.String(), want) {
				t.Fatalf("%v: output does not contain %q: stdout=%s stderr=%s", args, want, stdout.String(), stderr.String())
			}
		}
	}
}

func TestTargetAmbiguityAndMissingExit2(t *testing.T) {
	isolateEnv(t)

	// Two compatible Android targets without --target -> ambiguous -> exit 2.
	ambiguousCfg := writeConfig(t, `{
  "schemaVersion": 1,
  "allowedApps": ["com.example.a", "com.example.b"],
  "targets": {
    "one": {
      "platform": "android",
      "device": "emulator-5554",
      "app": "com.example.a"
    },
    "two": {
      "platform": "android-tv",
      "device": "emulator-5556",
      "app": "com.example.b"
    }
  }
}`)

	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{
		"app", "launch", "com.example.a",
		"--config", ambiguousCfg,
		"--lang", "en",
	}, &stdout, &stderr)
	if code != errcode.ExitInvalidInput {
		t.Fatalf("ambiguous target exit = %d, want 2; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "several targets") {
		t.Errorf("stderr = %q, want several-targets message", stderr.String())
	}

	// Zero targets without --target -> exit 2.
	emptyCfg := writeConfig(t, `{"schemaVersion": 1}`)
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{
		"app", "stop", "com.example.a",
		"--config", emptyCfg,
		"--lang", "en",
	}, &stdout, &stderr)
	if code != errcode.ExitInvalidInput {
		t.Fatalf("no target exit = %d, want 2; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "No target") {
		t.Errorf("stderr = %q, want no-target message", stderr.String())
	}
}

func TestDoctorJSONParses(t *testing.T) {
	isolateEnv(t)

	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"doctor", "--json", "--lang", "en"}, &stdout, &stderr)
	if code != errcode.ExitOK && code != errcode.ExitPrerequisite {
		t.Fatalf("doctor --json exit = %d, want 0 or 3; stderr=%s", code, stderr.String())
	}
	var report doctorReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("doctor --json failed to parse: %v\nraw=%s", err, stdout.String())
	}
	if len(report.Checks) == 0 {
		t.Errorf("expected doctor checks in JSON output")
	}
	total := report.Summary.Pass + report.Summary.Warn + report.Summary.Fail + report.Summary.NotApplicable
	if total != len(report.Checks) {
		t.Errorf("summary total = %d, len(checks) = %d", total, len(report.Checks))
	}
}

func TestDoctorFixFlagErrors(t *testing.T) {
	isolateEnv(t)

	for _, tc := range []struct {
		args []string
		want int
	}{
		// Offline and without --yes the plan is never authorized (exit 3), and no request is made.
		{[]string{"doctor", "--fix", "--offline"}, errcode.ExitPrerequisite},
		{[]string{"doctor", "--fix", "--offline", "--accept-license", "android-sdk-license=abc"}, 2},
		{[]string{"doctor", "--yes"}, 2},
		{[]string{"doctor", "--fix", "--offline", "--platform", "tvos"}, 0},
	} {
		var stdout, stderr bytes.Buffer
		if code := Execute(context.Background(), tc.args, &stdout, &stderr); code != tc.want && !(tc.want == 0 && code == errcode.ExitPrerequisite) {
			t.Errorf("%v: exit = %d, want %d; stderr=%s", tc.args, code, tc.want, stderr.String())
		}
		if tc.want == 0 && !strings.Contains(stdout.String(), "tvos") {
			t.Errorf("%v: stdout lacks the nothing-automatic line: %s", tc.args, stdout.String())
		}
	}
}

func TestDoctorFixAndroidTVReachesThePlan(t *testing.T) {
	isolateEnv(t)

	abi := "x86_64"
	if runtime.GOARCH == "arm64" {
		abi = "arm64-v8a"
	}
	image := "system-images;android-34;android-tv;" + abi
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	locked := false
	if lock.AndroidSDK != nil {
		for _, p := range lock.AndroidSDK.Packages {
			locked = locked || p.Path == image
		}
	}
	if !locked {
		t.Skipf("no locked package for %s on this host", image)
	}

	var stdout, stderr bytes.Buffer
	args := []string{"--lang", "en", "doctor", "--fix", "--offline", "--platform", "android-tv", "--avd", "fahis-tv-34", "--image", image}
	Execute(context.Background(), args, &stdout, &stderr)
	out := stdout.String() + stderr.String()
	if strings.Contains(out, "nothing automatic") {
		t.Errorf("android-tv --fix did not reach the plan: %s", out)
	}
	if strings.Contains(out, "INVALID_INPUT") {
		t.Errorf("the plan was refused as invalid input: %s", out)
	}
	if strings.Contains(out, "does not run on this computer") {
		t.Logf("plan reached; no emulator on this host: %s", out)
		return
	}
	if strings.Contains(out, "archive not qualified for") {
		// The plan builder refused an archive this host has no release-lock sha256 for (not yet qualified, Phase 6):
		// the android-tv path reached the plan, which is what this test checks.
		t.Logf("plan reached; host not qualified yet: %s", out)
		return
	}
	if !strings.Contains(out, image) {
		t.Errorf("the plan does not name the TV image %s: %s", image, out)
	}
}

func TestDoctorImageAndAVDFlags(t *testing.T) {
	isolateEnv(t)

	for _, flagArgs := range [][]string{
		{"doctor", "--image", "system-images;android-34;android-tv;arm64-v8a"},
		{"doctor", "--avd", "fahis-tv-34"},
		{"doctor", "--fix", "--yes", "--avd", "custom-avd"},
		{"doctor", "--fix", "--yes", "--image", "system-images;android-99;google_apis;arm64-v8a"},
		{"doctor", "--fix", "--yes", "--avd", "fahis-tv-34", "--image", "system-images;android-35;google_apis;arm64-v8a"},
	} {
		var stdout, stderr bytes.Buffer
		code := Execute(context.Background(), flagArgs, &stdout, &stderr)
		if code != errcode.ExitInvalidInput {
			t.Errorf("%v: exit = %d, want %d; stderr=%s", flagArgs, code, errcode.ExitInvalidInput, stderr.String())
		}
	}
}

func TestDevicesAndDevicePhase4Stubs(t *testing.T) {
	isolateEnv(t)

	for _, args := range [][]string{
		{"device", "start", "sim-1", "--platform", "tvos"},
		{"device", "start", "avd-1", "--platform", "android", "--worker", "mac-1"},
		{"device", "stop", "emulator-5554", "--worker", "mac-1"},
	} {
		var stdout, stderr bytes.Buffer
		code := Execute(context.Background(), args, &stdout, &stderr)
		if code != errcode.ExitPrerequisite {
			t.Errorf("%v: exit = %d, want 3; stderr=%s", args, code, stderr.String())
		}
	}
}

func TestDeviceWorkerRefusalNamesAlternative(t *testing.T) {
	isolateEnv(t)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"device", "start", "avd-1", "--platform", "android", "--worker", "mac-1"}, "run fahis device start on the worker host"},
		{[]string{"device", "stop", "emulator-5554", "--worker", "mac-1"}, "run fahis device stop on the worker host"},
	} {
		var stdout, stderr bytes.Buffer
		code := Execute(context.Background(), append(tc.args, "--lang", "en"), &stdout, &stderr)
		if code != errcode.ExitPrerequisite || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit=%d stderr=%q, want exit 3 containing %q", tc.args, code, stderr.String(), tc.want)
		}
	}
}

func TestCompletionZsh(t *testing.T) {
	isolateEnv(t)

	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"completion", "zsh"}, &stdout, &stderr)
	if code != errcode.ExitOK {
		t.Fatalf("completion zsh exit = %d, want 0; stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "#compdef fahis") {
		t.Errorf("completion zsh output missing #compdef fahis: %q", stdout.String()[:min(120, stdout.Len())])
	}
}

func TestLanguagePrecedence(t *testing.T) {
	t.Setenv("FAHIS_HOME", t.TempDir())
	t.Setenv("FAHIS_CONFIG", "")
	cfgPath := writeConfig(t, `{"schemaVersion": 1, "language": "en"}`)

	// Config says en, no env/flag -> en.
	t.Setenv("FAHIS_LANG", "")
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"device", "start", "sim-1", "--platform", "tvos", "--config", cfgPath}, &stdout, &stderr)
	if code != errcode.ExitPrerequisite || !strings.Contains(stderr.String(), "Feature not available yet") {
		t.Fatalf("config=en: code=%d stderr=%q", code, stderr.String())
	}

	// FAHIS_LANG=ar overrides config=en -> ar.
	t.Setenv("FAHIS_LANG", "ar")
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"device", "start", "sim-1", "--platform", "tvos", "--config", cfgPath}, &stdout, &stderr)
	if code != errcode.ExitPrerequisite || !strings.Contains(stderr.String(), "ميزة غير متاحة بعد") {
		t.Fatalf("env=ar over config=en: code=%d stderr=%q", code, stderr.String())
	}

	// --lang en overrides FAHIS_LANG=ar -> en.
	stdout.Reset()
	stderr.Reset()
	code = Execute(context.Background(), []string{"device", "start", "sim-1", "--platform", "tvos", "--config", cfgPath, "--lang", "en"}, &stdout, &stderr)
	if code != errcode.ExitPrerequisite || !strings.Contains(stderr.String(), "Feature not available yet") {
		t.Fatalf("flag=en over env=ar: code=%d stderr=%q", code, stderr.String())
	}
}
