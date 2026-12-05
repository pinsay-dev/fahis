package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

var updateGolden = flag.Bool("update", false, "update golden files")

type cmdCall struct {
	Name string
	Args []string
}

type fakeReply struct {
	stdout []byte
	stderr []byte
	err    error
}

type fakeRunner struct {
	mu          sync.Mutex
	calls       []cmdCall
	hasDeadline []bool
	deadlines   []time.Duration
	handlers    map[string]fakeReply
}

func newFakeRunner() *fakeRunner {
	return &fakeRunner{
		handlers: make(map[string]fakeReply),
	}
}

func (f *fakeRunner) on(key string, stdout []byte, stderr []byte, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[key] = fakeReply{stdout: stdout, stderr: stderr, err: err}
}

func (f *fakeRunner) Run(ctx context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	cp := append([]string(nil), args...)
	f.calls = append(f.calls, cmdCall{Name: name, Args: cp})
	if dl, ok := ctx.Deadline(); ok {
		f.hasDeadline = append(f.hasDeadline, true)
		f.deadlines = append(f.deadlines, time.Until(dl))
	} else {
		f.hasDeadline = append(f.hasDeadline, false)
	}

	key := normalizeCmdKey(name, args)
	if rep, ok := f.handlers[key]; ok {
		return rep.stdout, rep.stderr, rep.err
	}
	return nil, nil, errors.New("unexpected command: " + key)
}

func normalizeCmdKey(name string, args []string) string {
	base := strings.TrimSuffix(filepath.Base(name), ".exe")
	if len(args) == 0 {
		return base
	}
	return base + " " + strings.Join(args, " ")
}

func assertReadOnlyAllowlist(t *testing.T, calls []cmdCall, device string) {
	t.Helper()
	allowed := []string{
		"adb version",
		"adb devices -l",
		"emulator -version",
		"emulator -list-avds",
		"emulator -accel-check",
	}
	if device != "" {
		allowed = append(allowed,
			"adb -s "+device+" shell getprop",
			"adb -s "+device+" shell dumpsys package",
			"adb -s "+device+" shell ime list",
		)
	}
	for _, c := range calls {
		full := normalizeCmdKey(c.Name, c.Args)
		ok := false
		for _, prefix := range allowed {
			if full == prefix || strings.HasPrefix(full, prefix+" ") {
				ok = true
				break
			}
		}
		if !ok {
			t.Errorf("command %q is outside the read-only doctor allowlist", full)
		}
	}
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "doctor", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

func loadRepoLock(t *testing.T) buildinfo.Lock {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "drivers.lock.json"))
	if err != nil {
		t.Fatalf("read drivers.lock.json: %v", err)
	}
	l, err := buildinfo.LoadLock(b)
	if err != nil {
		t.Fatalf("LoadLock: %v", err)
	}
	return l
}

func makeFakeSDK(t *testing.T, goos string) string {
	t.Helper()
	sdk := t.TempDir()
	adbBin := "adb"
	emuBin := "emulator"
	if goos == "windows" {
		adbBin = "adb.exe"
		emuBin = "emulator.exe"
	}
	ptDir := filepath.Join(sdk, "platform-tools")
	emuDir := filepath.Join(sdk, "emulator")
	if err := os.MkdirAll(ptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(emuDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ptDir, adbBin), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(emuDir, emuBin), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return sdk
}

func baseHealthyEnv(t *testing.T, runner *fakeRunner) Env {
	t.Helper()
	home := t.TempDir()
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}
	sdk := makeFakeSDK(t, "linux")
	return Env{
		Lang:    i18n.EN,
		Home:    home,
		SDKRoot: sdk,
		Device:  "emulator-5554",
		Lock:    loadRepoLock(t),
		Run:     runner,
		Getenv:  func(string) string { return "" },
		GOOS:    "linux",
		goarch:  "amd64",
		memTotal: func(context.Context) (uint64, error) {
			return 16 << 30, nil
		},
		cpuCount: func(context.Context) (int, error) {
			return 8, nil
		},
		diskFree: func(context.Context, string) (uint64, error) {
			return 50 << 30, nil
		},
		lookPath: func(string) (string, error) {
			return "", exec.ErrNotFound
		},
		userHome: func() (string, error) {
			return t.TempDir(), nil
		},
	}
}

func wireHealthyRunner(t *testing.T, r *fakeRunner) {
	t.Helper()
	r.on("adb version", readFixture(t, "adb_version.txt"), nil, nil)
	r.on("adb devices -l", readFixture(t, "adb_devices_ok.txt"), nil, nil)
	r.on("emulator -version", readFixture(t, "emulator_version.txt"), nil, nil)
	r.on("emulator -list-avds", readFixture(t, "emulator_avds_ok.txt"), nil, nil)
	r.on("emulator -accel-check", readFixture(t, "emulator_accel_ok_linux.txt"), nil, nil)
	r.on("adb -s emulator-5554 shell getprop sys.boot_completed", []byte("1\n"), nil, nil)
	r.on("adb -s emulator-5554 shell dumpsys package io.appium.uiautomator2.server", readFixture(t, "dumpsys_uia2_match.txt"), nil, nil)
	r.on("adb -s emulator-5554 shell dumpsys package io.appium.uiautomator2.server.test", readFixture(t, "dumpsys_uia2_test_match.txt"), nil, nil)
	r.on("adb -s emulator-5554 shell ime list -a -s", readFixture(t, "ime_list_installed.txt"), nil, nil)
}

func findResult(t *testing.T, results []Result, id string) Result {
	t.Helper()
	for _, r := range results {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("result with id %q not found", id)
	return Result{}
}

func TestRunAllPassAndReadOnlyAllowlist(t *testing.T) {
	r := newFakeRunner()
	wireHealthyRunner(t, r)
	env := baseHealthyEnv(t, r)

	results := Run(context.Background(), env)

	wantOrder := []string{
		"host.os",
		"host.gatekeeper",
		"host.memory",
		"host.cpu",
		"host.disk",
		"home.permissions",
		"build.lock",
		"android.sdk",
		"android.adb",
		"android.devices",
		"android.emulator",
		"android.avd",
		"android.acceleration",
		"android.boot",
		"android.uia2",
		"android.ime",
		"apple.xcode_select",
		"apple.xcodebuild",
		"apple.simctl_runtimes",
		"apple.wda_source",
		"apple.physical_signing",
		"tizen.tools",
		"webos.tools",
		"webos.inspector_transport",
		"worker.tls",
	}
	if len(results) != len(wantOrder) {
		t.Fatalf("got %d results, want %d", len(results), len(wantOrder))
	}
	for i, id := range wantOrder {
		if results[i].ID != id {
			t.Errorf("results[%d].ID = %q, want %q", i, results[i].ID, id)
		}
	}

	for _, id := range wantOrder[:16] {
		res := findResult(t, results, id)
		want := Pass
		if id == "android.uia2" {
			want = Warn // identity is not verifiable read-only
		}
		if id == "host.gatekeeper" {
			want = NotApplicable // the healthy env is linux
		}
		if res.Status != want {
			t.Errorf("%s: status = %q, want pass (summary=%q evidence=%q)", id, res.Status, res.Summary, res.Evidence)
		}
	}
	for _, id := range wantOrder[16:] {
		res := findResult(t, results, id)
		if res.Status != NotApplicable {
			t.Errorf("%s: status = %q, want not_applicable", id, res.Status)
		}
	}
	if code := ExitCode(results); code != 0 {
		t.Errorf("ExitCode = %d, want 0", code)
	}

	assertReadOnlyAllowlist(t, r.calls, "emulator-5554")
	for i, hasDL := range r.hasDeadline {
		if !hasDL {
			t.Errorf("call %d (%v) had no context deadline", i, r.calls[i])
		}
		if r.deadlines[i] <= 0 || r.deadlines[i] > checkTimeout+time.Second {
			t.Errorf("call %d deadline = %v, want bounded by %v", i, r.deadlines[i], checkTimeout)
		}
	}
}

func TestHostChecks(t *testing.T) {
	t.Run("windows_arm64_unqualified", func(t *testing.T) {
		env := normalizeEnv(Env{Lang: i18n.EN, GOOS: "windows", goarch: "arm64"})
		res := checkHostOS(context.Background(), env)
		if res.Status != Warn || !strings.Contains(strings.ToLower(res.Summary), "unqualified") {
			t.Fatalf("got %+v, want warn with unqualified", res)
		}
	})

	t.Run("memory_low_warn", func(t *testing.T) {
		env := normalizeEnv(Env{
			Lang:     i18n.EN,
			memTotal: func(context.Context) (uint64, error) { return 2 << 30, nil },
		})
		res := checkHostMemory(context.Background(), env)
		if res.Status != Warn || res.Fix == "" {
			t.Fatalf("got %+v, want warn with fix", res)
		}
	})

	t.Run("cpu_low_warn", func(t *testing.T) {
		env := normalizeEnv(Env{
			Lang:     i18n.EN,
			cpuCount: func(context.Context) (int, error) { return 1, nil },
		})
		res := checkHostCPU(context.Background(), env)
		if res.Status != Warn || res.Fix == "" {
			t.Fatalf("got %+v, want warn with fix", res)
		}
	})

	t.Run("disk_low_warn", func(t *testing.T) {
		env := normalizeEnv(Env{
			Lang:     i18n.EN,
			Home:     t.TempDir(),
			diskFree: func(context.Context, string) (uint64, error) { return 5 << 30, nil },
		})
		res := checkHostDisk(context.Background(), env)
		if res.Status != Warn || res.Fix == "" {
			t.Fatalf("got %+v, want warn with fix", res)
		}
	})
}

func TestHomePermissionsReadOnly(t *testing.T) {
	t.Run("missing_home_not_created", func(t *testing.T) {
		parent := t.TempDir()
		home := filepath.Join(parent, "fahis-home-does-not-exist")
		env := normalizeEnv(Env{Lang: i18n.EN, Home: home})
		res := checkHomePermissions(context.Background(), env)
		if res.Status != Pass {
			t.Fatalf("got %+v, want pass", res)
		}
		if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("doctor created %s; must remain read-only", home)
		}
	})

	t.Run("file_instead_of_dir_fail", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		env := normalizeEnv(Env{Lang: i18n.EN, Home: f})
		res := checkHomePermissions(context.Background(), env)
		if res.Status != Fail {
			t.Fatalf("got %+v, want fail", res)
		}
	})

	t.Run("config_is_dir_fail", func(t *testing.T) {
		home := t.TempDir()
		if err := os.Mkdir(filepath.Join(home, "config.json"), 0o700); err != nil {
			t.Fatal(err)
		}
		env := normalizeEnv(Env{Lang: i18n.EN, Home: home})
		res := checkHomePermissions(context.Background(), env)
		if res.Status != Fail {
			t.Fatalf("got %+v, want fail", res)
		}
	})

	if runtime.GOOS != "windows" {
		t.Run("broad_mode_warn", func(t *testing.T) {
			home := t.TempDir()
			if err := os.Chmod(home, 0o755); err != nil {
				t.Fatal(err)
			}
			env := normalizeEnv(Env{Lang: i18n.EN, Home: home})
			res := checkHomePermissions(context.Background(), env)
			if res.Status != Warn {
				t.Fatalf("got %+v, want warn", res)
			}
		})
	}
}

func TestBuildLockCheck(t *testing.T) {
	good := normalizeEnv(Env{Lang: i18n.EN, Lock: loadRepoLock(t)})
	if res := checkBuildLock(context.Background(), good); res.Status != Pass {
		t.Fatalf("valid lock: got %+v, want pass", res)
	}

	bad := normalizeEnv(Env{Lang: i18n.EN, Lock: buildinfo.Lock{}})
	if res := checkBuildLock(context.Background(), bad); res.Status != Fail || res.Fix == "" {
		t.Fatalf("invalid lock: got %+v, want fail with fix", res)
	}
}

func TestAndroidFixHintsWithoutEmulator(t *testing.T) {
	want := i18n.T(i18n.EN, "doctor.android.noemulator.fix", "windows", "arm64")
	r := newFakeRunner()
	env := baseHealthyEnv(t, r)
	env.SDKRoot, env.GOOS, env.goarch = "", "windows", "arm64"
	env = normalizeEnv(env)
	if env.Lock.AndroidSDK == nil || EmulatorAvailable(env.Lock, "windows", "arm64") {
		t.Fatal("the repo lock is expected to have no windows/arm64 emulator archive")
	}
	if res := checkAndroidSDK(context.Background(), env); res.Status != Fail || res.Fix != want {
		t.Errorf("android.sdk = %+v, want fail with fix %q", res, want)
	}
	if got := env.androidFix("doctor.android.avd.fix"); got != want {
		t.Errorf("avd fix = %q, want %q", got, want)
	}
	if got := env.androidFix("doctor.android.emulator.fix"); got != want {
		t.Errorf("emulator fix = %q, want %q", got, want)
	}
	// A qualified host keeps today's hint.
	env.GOOS, env.goarch = "linux", "amd64"
	if got := env.androidFix("doctor.android.emulator.fix"); got != i18n.T(i18n.EN, "doctor.android.emulator.fix") {
		t.Errorf("linux/amd64 emulator fix = %q", got)
	}
}

func TestAndroidChecksVariants(t *testing.T) {
	t.Run("sdk_missing_exact_fix", func(t *testing.T) {
		r := newFakeRunner()
		env := baseHealthyEnv(t, r)
		env.SDKRoot = ""
		res := checkAndroidSDK(context.Background(), normalizeEnv(env))
		if res.Status != Fail {
			t.Fatalf("got %+v, want fail", res)
		}
		wantFix := "install Android SDK command-line tools or run `fahis doctor --fix --yes` with the licence flags it prints"
		if !strings.Contains(res.Fix, wantFix) {
			t.Fatalf("fix = %q, want substring %q", res.Fix, wantFix)
		}
	})

	t.Run("adb_error_fail", func(t *testing.T) {
		r := newFakeRunner()
		r.on("adb version", nil, []byte("cannot execute"), errors.New("exit 1"))
		env := baseHealthyEnv(t, r)
		res := checkAndroidADB(context.Background(), normalizeEnv(env))
		if res.Status != Fail {
			t.Fatalf("got %+v, want fail", res)
		}
	})

	t.Run("devices_unauthorized_fail", func(t *testing.T) {
		r := newFakeRunner()
		r.on("adb devices -l", readFixture(t, "adb_devices_unauthorized.txt"), nil, nil)
		env := baseHealthyEnv(t, r)
		res := checkAndroidDevices(context.Background(), normalizeEnv(env))
		if res.Status != Fail || !strings.Contains(res.Fix, "accept the RSA prompt") {
			t.Fatalf("got %+v, want fail with 'accept the RSA prompt'", res)
		}
	})

	t.Run("devices_empty_warn", func(t *testing.T) {
		r := newFakeRunner()
		r.on("adb devices -l", readFixture(t, "adb_devices_empty.txt"), nil, nil)
		env := baseHealthyEnv(t, r)
		res := checkAndroidDevices(context.Background(), normalizeEnv(env))
		if res.Status != Warn {
			t.Fatalf("got %+v, want warn", res)
		}
	})

	t.Run("devices_offline_warn", func(t *testing.T) {
		r := newFakeRunner()
		r.on("adb devices -l", readFixture(t, "adb_devices_offline.txt"), nil, nil)
		env := baseHealthyEnv(t, r)
		res := checkAndroidDevices(context.Background(), normalizeEnv(env))
		if res.Status != Warn {
			t.Fatalf("got %+v, want warn", res)
		}
	})

	t.Run("avd_none_warn_avdmanager_free", func(t *testing.T) {
		r := newFakeRunner()
		r.on("emulator -list-avds", readFixture(t, "emulator_avds_empty.txt"), nil, nil)
		env := baseHealthyEnv(t, r)
		res := checkAndroidAVD(context.Background(), normalizeEnv(env))
		if res.Status != Warn || !strings.Contains(res.Fix, "avdmanager") {
			t.Fatalf("got %+v, want warn with avdmanager-free note", res)
		}
	})

	t.Run("avd_counts_managed_ini_files", func(t *testing.T) {
		r := newFakeRunner()
		r.on("emulator -list-avds", readFixture(t, "emulator_avds_empty.txt"), nil, nil)
		env := baseHealthyEnv(t, r)
		avdDir := filepath.Join(env.Home, "android-sdk", "avd")
		if err := os.MkdirAll(avdDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(avdDir, "fahis-api-35.ini"), []byte("path=x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		res := checkAndroidAVD(context.Background(), normalizeEnv(env))
		if res.Status != Pass || res.Evidence != "fahis-api-35" {
			t.Fatalf("got %+v, want pass with fahis-api-35", res)
		}
		r2 := newFakeRunner()
		r2.on("emulator -list-avds", []byte("Pixel_x\nfahis-api-35\n"), nil, nil)
		env.Run = r2
		res = checkAndroidAVD(context.Background(), normalizeEnv(env))
		if res.Status != Pass || res.Evidence != "Pixel_x, fahis-api-35" && res.Evidence != "fahis-api-35, Pixel_x" {
			t.Fatalf("got %+v, want 2 deduplicated AVDs", res)
		}
		if !strings.Contains(res.Summary, "2") {
			t.Fatalf("summary %q does not count 2", res.Summary)
		}
	})

	t.Run("acceleration_per_os_fixes_never_automatic", func(t *testing.T) {
		cases := []struct {
			goos    string
			wantSub string
		}{
			{"darwin", "HVF"},
			{"linux", "KVM"},
			{"windows", "WHPX"},
		}
		for _, tc := range cases {
			r := newFakeRunner()
			r.on("emulator -accel-check", readFixture(t, "emulator_accel_fail_linux.txt"), nil, errors.New("exit 1"))
			env := baseHealthyEnv(t, r)
			env.GOOS = tc.goos
			env.SDKRoot = makeFakeSDK(t, tc.goos)
			res := checkAndroidAcceleration(context.Background(), normalizeEnv(env))
			if res.Status != Fail {
				t.Errorf("%s: status = %q, want fail", tc.goos, res.Status)
			}
			if res.Automatic {
				t.Errorf("%s: Automatic = true, want false (never auto-fixed)", tc.goos)
			}
			if !strings.Contains(res.Fix, tc.wantSub) {
				t.Errorf("%s: fix = %q, want %q", tc.goos, res.Fix, tc.wantSub)
			}
		}
	})

	t.Run("acceleration_pass_darwin_windows", func(t *testing.T) {
		for _, tc := range []struct {
			goos    string
			fixture string
		}{
			{"darwin", "emulator_accel_ok_darwin.txt"},
			{"windows", "emulator_accel_ok_windows.txt"},
		} {
			r := newFakeRunner()
			r.on("emulator -accel-check", readFixture(t, tc.fixture), nil, nil)
			env := baseHealthyEnv(t, r)
			env.GOOS = tc.goos
			env.SDKRoot = makeFakeSDK(t, tc.goos)
			res := checkAndroidAcceleration(context.Background(), normalizeEnv(env))
			if res.Status != Pass {
				t.Errorf("%s: got %+v, want pass", tc.goos, res)
			}
		}
	})

	t.Run("boot_not_completed_fail", func(t *testing.T) {
		r := newFakeRunner()
		r.on("adb -s emulator-5554 shell getprop sys.boot_completed", []byte("0\n"), nil, nil)
		env := baseHealthyEnv(t, r)
		res := checkAndroidBoot(context.Background(), normalizeEnv(env))
		if res.Status != Fail {
			t.Fatalf("got %+v, want fail", res)
		}
	})

	t.Run("uia2_identity_and_test_apk", func(t *testing.T) {
		const srv = "adb -s emulator-5554 shell dumpsys package io.appium.uiautomator2.server"
		run := func(srvFix, testFix string) Result {
			r := newFakeRunner()
			r.on(srv, readFixture(t, srvFix), nil, nil)
			r.on(srv+".test", readFixture(t, testFix), nil, nil)
			return checkAndroidUIA2(context.Background(), normalizeEnv(baseHealthyEnv(t, r)))
		}
		res := run("dumpsys_uia2_match.txt", "dumpsys_uia2_test_match.txt")
		if res.Status != Warn || res.Summary != "UIA2 version matches; signing identity not verifiable read-only" {
			t.Fatalf("matching: got %+v, want the unverified warn", res)
		}
		if res := run("dumpsys_uia2_match.txt", "dumpsys_uia2_test_missing.txt"); res.Status != Fail {
			t.Fatalf("missing test apk: got %+v, want fail", res)
		}
		if res := run("dumpsys_uia2_match.txt", "dumpsys_uia2_test_wrongsigner.txt"); res.Status != Fail {
			t.Fatalf("same version, wrong identity: got %+v, want fail", res)
		}
	})

	t.Run("uia2_missing_warn_and_mismatch_fail", func(t *testing.T) {
		r := newFakeRunner()
		r.on("adb -s emulator-5554 shell dumpsys package io.appium.uiautomator2.server", readFixture(t, "dumpsys_uia2_missing.txt"), nil, nil)
		env := baseHealthyEnv(t, r)
		if res := checkAndroidUIA2(context.Background(), normalizeEnv(env)); res.Status != Warn {
			t.Fatalf("missing uia2: got %+v, want warn", res)
		}

		r.on("adb -s emulator-5554 shell dumpsys package io.appium.uiautomator2.server", readFixture(t, "dumpsys_uia2_mismatch.txt"), nil, nil)
		if res := checkAndroidUIA2(context.Background(), normalizeEnv(env)); res.Status != Fail {
			t.Fatalf("mismatch uia2: got %+v, want fail", res)
		}
	})

	t.Run("ime_missing_warn_and_recovery_leftover_warn", func(t *testing.T) {
		r := newFakeRunner()
		r.on("adb -s emulator-5554 shell ime list -a -s", readFixture(t, "ime_list_missing.txt"), nil, nil)
		env := baseHealthyEnv(t, r)
		if res := checkAndroidIME(context.Background(), normalizeEnv(env)); res.Status != Warn {
			t.Fatalf("missing ime: got %+v, want warn", res)
		}

		// Leftover recovery record for emulator-5554 -> warn with exact restore hint.
		recDir := filepath.Join(env.Home, "ime-recovery")
		if err := os.MkdirAll(recDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(recDir, "emulator-5554-u0.json"), []byte(`{"v":1}`), 0o600); err != nil {
			t.Fatal(err)
		}
		r.on("adb -s emulator-5554 shell ime list -a -s", readFixture(t, "ime_list_installed.txt"), nil, nil)
		res := checkAndroidIME(context.Background(), normalizeEnv(env))
		if res.Status != Warn || !strings.Contains(res.Fix, "run any fahis session to restore") {
			t.Fatalf("recovery leftover: got %+v, want warn with 'run any fahis session to restore'", res)
		}
	})
}

func TestArabicAndEnglishMessages(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.AR, i18n.EN} {
		r := newFakeRunner()
		wireHealthyRunner(t, r)
		env := baseHealthyEnv(t, r)
		env.Lang = lang
		results := Run(context.Background(), env)
		for _, res := range results {
			if res.Summary == "" || strings.HasPrefix(res.Summary, "doctor.") {
				t.Errorf("lang=%s id=%s unresolved summary %q", lang, res.ID, res.Summary)
			}
			if strings.HasPrefix(res.Fix, "doctor.") {
				t.Errorf("lang=%s id=%s unresolved fix %q", lang, res.ID, res.Fix)
			}
		}
	}
}

func TestCleanHostGolden(t *testing.T) {
	parent := t.TempDir()
	cleanHome := filepath.Join(parent, "fahis-home") // not yet created; parent is writable
	cleanUserHome := t.TempDir()
	r := newFakeRunner()

	env := Env{
		Lang:   i18n.EN,
		Home:   cleanHome,
		Lock:   loadRepoLock(t),
		Run:    r,
		Getenv: func(string) string { return "" },
		GOOS:   "linux",
		goarch: "amd64",
		memTotal: func(context.Context) (uint64, error) {
			return 16 << 30, nil
		},
		cpuCount: func(context.Context) (int, error) {
			return 8, nil
		},
		diskFree: func(context.Context, string) (uint64, error) {
			return 50 << 30, nil
		},
		lookPath: func(string) (string, error) {
			return "", exec.ErrNotFound
		},
		userHome: func() (string, error) {
			return cleanUserHome, nil
		},
	}

	results := Run(context.Background(), env)
	if ExitCode(results) != 3 {
		t.Fatalf("clean host ExitCode = %d, want 3", ExitCode(results))
	}
	if len(r.calls) != 0 {
		t.Fatalf("clean host with no SDK should execute 0 commands, got %v", r.calls)
	}
	if _, err := os.Stat(cleanHome); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("clean host check created %s; must remain read-only", cleanHome)
	}

	got, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		t.Fatalf("marshal results: %v", err)
	}
	got = append(got, '\n')

	goldenPath := filepath.Join("..", "..", "testdata", "golden", "doctor", "clean_host.json")
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatalf("mkdir golden dir: %v", err)
		}
		if err := os.WriteFile(goldenPath, got, 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}

	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden %s: %v", goldenPath, err)
	}
	if string(got) != string(want) {
		t.Fatalf("clean_host golden mismatch:\ngot:\n%s\nwant:\n%s", string(got), string(want))
	}
}
