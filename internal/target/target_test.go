package target

import (
	"context"
	"errors"
	"fmt"
	"github.com/pinsay-dev/fahis/internal/session"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	fahis "github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const demoApp = "dev.pinsay.fahis.demo.nativeapp"

// fakeRunner answers "adb devices -l" and fails every device command (no package is installed).
type fakeRunner struct {
	mu      sync.Mutex
	devices string
	chars   string // ro.build.characteristics; empty -> "nosdcard" (a phone)
	tvFeat  bool   // pm list features declares android.hardware.type.television
	calls   []string

	avds map[string]string // serial -> AVD name, answered to "-s serial emu avd name"

	forwards string // "adb forward --list" output; forward --remove and the video sweep succeed when set
}

func (f *fakeRunner) Run(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, strings.Join(args, " "))
	f.mu.Unlock()
	if len(args) > 0 && args[0] == "devices" {
		return []byte("List of devices attached\n" + f.devices), nil, nil
	}
	if f.forwards != "" {
		joined := strings.Join(args, " ")
		switch {
		case joined == "forward --list":
			return []byte(f.forwards), nil, nil
		case strings.Contains(joined, " forward --remove "), strings.HasSuffix(joined, " shell sh -c "+android.QuoteRemote(android.VideoSweepCommand)):
			return nil, nil, nil
		}
	}
	if len(args) == 5 && args[0] == "-s" && args[2] == "emu" && args[3] == "avd" && args[4] == "name" {
		if name, ok := f.avds[args[1]]; ok {
			return []byte(name + "\nOK\n"), nil, nil
		}
	}
	if strings.HasSuffix(strings.Join(args, " "), "pm list features") && f.tvFeat {
		return []byte("feature:android.hardware.type.television\n"), nil, nil
	}
	if strings.Contains(strings.Join(args, " "), "getprop ro.build.characteristics") {
		if f.chars == "" {
			return []byte("nosdcard\n"), nil, nil
		}
		return []byte(f.chars + "\n"), nil, nil
	}
	return nil, []byte("not found"), errors.New("exit status 1")
}

func (f *fakeRunner) called(sub string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

func opener(f *fakeRunner) Android {
	return Android{NewADB: func(string) (*android.ADB, error) { return android.NewADB("adb", f), nil }}
}

func cfg(targets map[string]config.Target, apps ...string) config.Config {
	return config.Config{Targets: targets, AllowedApps: apps}
}

func androidTarget() config.Target {
	return config.Target{Platform: "android", Device: "emulator-5580", App: demoApp}
}

func opts(t *testing.T, c config.Config) Options {
	t.Helper()
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	return Options{Config: c, SessionID: "s1", Home: t.TempDir(), Lock: lock}
}

func wantCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("want %s, got nil", code)
	}
	if got := errcode.CodeOf(err); got != code {
		t.Fatalf("want %s, got %s: %v", code, got, err)
	}
}

func TestSelectTargetSingleCompatible(t *testing.T) {
	c := cfg(map[string]config.Target{"a": androidTarget(), "tv": {Platform: "tvos", App: demoApp}}, demoApp)
	name, tgt, err := selectTarget(c, "")
	if err != nil || name != "a" || tgt.Device != "emulator-5580" {
		t.Fatalf("got %q %+v %v", name, tgt, err)
	}
}

func TestSelectTargetAmbiguousListsNames(t *testing.T) {
	tv := androidTarget()
	tv.Platform = "android-tv"
	c := cfg(map[string]config.Target{"phone": androidTarget(), "tv": tv}, demoApp)
	_, _, err := selectTarget(c, "")
	wantCode(t, err, errcode.InvalidInput)
	if !strings.Contains(err.Error(), "phone, tv") {
		t.Fatalf("names not listed: %v", err)
	}
}

func TestSelectTargetNone(t *testing.T) {
	_, _, err := selectTarget(cfg(nil, demoApp), "")
	wantCode(t, err, errcode.InvalidInput)
}

func TestSelectTargetUnknown(t *testing.T) {
	_, _, err := selectTarget(cfg(map[string]config.Target{"a": androidTarget()}, demoApp), "nope")
	wantCode(t, err, errcode.InvalidInput)
}

func TestAndroidOpenRefusesWorkerTarget(t *testing.T) {
	tg := androidTarget()
	tg.Worker = "w1"
	c := cfg(map[string]config.Target{"a": tg}, demoApp)
	_, err := opener(&fakeRunner{}).Open(context.Background(), opts(t, c))
	wantCode(t, err, errcode.UnsupportedCapability)
	if !strings.Contains(err.Error(), "runs on worker w1: use the routed opener") {
		t.Fatalf("message: %v", err)
	}
}

func TestSelectTargetOtherPlatforms(t *testing.T) {
	for _, p := range []string{"ios", "tvos", "tizen", "webos"} {
		tg := config.Target{Platform: p, Device: "d", App: demoApp}
		_, _, err := selectTarget(cfg(map[string]config.Target{"a": tg}, demoApp), "a")
		if errcode.CodeOf(err) != errcode.UnsupportedCapability {
			t.Fatalf("%s: got %v", p, err)
		}
	}
}

func TestSelectTargetUnknownPlatform(t *testing.T) {
	tg := config.Target{Platform: "palm", Device: "d", App: demoApp}
	_, _, err := selectTarget(cfg(map[string]config.Target{"a": tg}, demoApp), "a")
	wantCode(t, err, errcode.InvalidInput)
}

func TestSelectTargetAppNotAllowed(t *testing.T) {
	_, _, err := selectTarget(cfg(map[string]config.Target{"a": androidTarget()}, "other.app"), "a")
	wantCode(t, err, errcode.PolicyDenied)
}

func TestOpenReadOnlyRejectsLaunch(t *testing.T) {
	o := opts(t, cfg(map[string]config.Target{"a": androidTarget()}, demoApp))
	o.ReadOnly, o.Launch = true, true
	f := &fakeRunner{}
	_, err := opener(f).Open(context.Background(), o)
	wantCode(t, err, errcode.InvalidInput)
	if !strings.Contains(err.Error(), "launch:false") {
		t.Fatalf("message: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("adb used before validation: %v", f.calls)
	}
}

func TestOpenDeviceNotConnected(t *testing.T) {
	o := opts(t, cfg(map[string]config.Target{"a": androidTarget()}, demoApp))
	f := &fakeRunner{}
	_, err := opener(f).Open(context.Background(), o)
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "fahis device start") || !strings.Contains(err.Error(), "emulator-5580") {
		t.Fatalf("message: %v", err)
	}
}

func TestOpenDeviceOfflineIsNotConnected(t *testing.T) {
	o := opts(t, cfg(map[string]config.Target{"a": androidTarget()}, demoApp))
	f := &fakeRunner{devices: "emulator-5580\toffline\n"}
	_, err := opener(f).Open(context.Background(), o)
	wantCode(t, err, errcode.PrerequisiteMissing)
}

func TestOpenNeverStartsDeviceEvenWithStart(t *testing.T) {
	tg := androidTarget()
	tg.Start = true
	o := opts(t, cfg(map[string]config.Target{"a": tg}, demoApp))
	f := &fakeRunner{}
	_, err := opener(f).Open(context.Background(), o)
	wantCode(t, err, errcode.PrerequisiteMissing)
}

func TestOpenReadOnlyNeedsHelperInstalled(t *testing.T) {
	o := opts(t, cfg(map[string]config.Target{"a": androidTarget()}, demoApp))
	o.ReadOnly = true
	f := &fakeRunner{devices: "emulator-5580\tdevice\n"}
	_, err := opener(f).Open(context.Background(), o)
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "automation helper") {
		t.Fatalf("message: %v", err)
	}
	for _, bad := range []string{"install", "set-ime", "ime "} {
		if f.called(bad) {
			t.Fatalf("read-only session ran %q: %v", bad, f.calls)
		}
	}
}

func TestOpenRequiresHome(t *testing.T) {
	o := opts(t, cfg(map[string]config.Target{"a": androidTarget()}, demoApp))
	o.Home = ""
	_, err := opener(&fakeRunner{}).Open(context.Background(), o)
	wantCode(t, err, errcode.InvalidInput)
}

func TestOpenADBConstructionError(t *testing.T) {
	o := opts(t, cfg(map[string]config.Target{"a": androidTarget()}, demoApp))
	boom := errcode.New(errcode.PrerequisiteMissing, "adb not found")
	_, err := Android{NewADB: func(string) (*android.ADB, error) { return nil, boom }}.Open(context.Background(), o)
	wantCode(t, err, errcode.PrerequisiteMissing)
}

func TestDefaultIMEAPK(t *testing.T) {
	got := DefaultIMEAPK("/h")
	if want := filepath.Join("/h", "cache", "ime", "fahis-ime.apk"); got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestSetupIMEMissingAPKWarns(t *testing.T) {
	f := &fakeRunner{}
	adb := android.NewADB("adb", f)
	o := Options{Home: t.TempDir(), IMEAPK: filepath.Join(t.TempDir(), "absent.apk")}
	ime, warns := setupIME(context.Background(), adb, "emulator-5580", t.TempDir(), o)
	if ime != nil || len(warns) != 1 || !strings.Contains(warns[0], "unicode IME not available") {
		t.Fatalf("ime=%v warns=%v", ime, warns)
	}
	if len(f.calls) != 0 {
		t.Fatalf("adb used without an APK: %v", f.calls)
	}
}

type fakeIMEConn struct {
	err     error
	pending bool
}

func (f fakeIMEConn) Connect(context.Context) error { return f.err }
func (f fakeIMEConn) Pending() bool                 { return f.pending }

func TestConnectIMEKeepsPending(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	boom := errors.New("boom")
	if err := connectIME(ctx, fakeIMEConn{}); err != nil {
		t.Fatal(err)
	}
	if err := connectIME(ctx, fakeIMEConn{err: boom, pending: true}); err != nil {
		t.Fatalf("a pending IME was given up: %v", err)
	}
	if err := connectIME(ctx, fakeIMEConn{err: boom}); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	cancel()
	if err := connectIME(ctx, fakeIMEConn{err: boom, pending: true}); !errors.Is(err, boom) {
		t.Fatalf("cancelled: err = %v, want boom", err)
	}
}

func TestResolveIMEAPKUsesEmbedded(t *testing.T) {
	o := Options{Home: t.TempDir()}
	prev := embeddedIME
	embeddedIME = func() ([]byte, bool) { return []byte("apk-1"), true }
	t.Cleanup(func() { embeddedIME = prev })
	path, err := resolveIMEAPK(o)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(o.Home, "cache", "ime")
	if filepath.Dir(path) != dir || !regexp.MustCompile(`^fahis-ime-[0-9a-f]{16}\.apk$`).MatchString(filepath.Base(path)) {
		t.Fatalf("path %s: want fahis-ime-<16 hex>.apk in %s", path, dir)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "apk-1" {
		t.Fatalf("content %q err %v: want apk-1", got, err)
	}
	again, err := resolveIMEAPK(o)
	if err != nil || again != path {
		t.Fatalf("second call: path %s err %v: want %s", again, err, path)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("folder entries %v err %v: want only %s", entries, err, filepath.Base(path))
	}
}

func TestResolveIMEAPKRewritesDamagedCopy(t *testing.T) {
	o := Options{Home: t.TempDir()}
	prev := embeddedIME
	embeddedIME = func() ([]byte, bool) { return []byte("apk-1"), true }
	t.Cleanup(func() { embeddedIME = prev })
	path, err := resolveIMEAPK(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveIMEAPK(o); err != nil || got != path {
		t.Fatalf("after the damage: path %s err %v: want %s", got, err, path)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "apk-1" {
		t.Fatalf("content %q err %v: want apk-1", got, err)
	}
}

func TestResolveIMEAPKPlacedFileWins(t *testing.T) {
	o := Options{Home: t.TempDir()}
	prev := embeddedIME
	embeddedIME = func() ([]byte, bool) { return []byte("apk-1"), true }
	t.Cleanup(func() { embeddedIME = prev })
	placed := DefaultIMEAPK(o.Home)
	if err := os.MkdirAll(filepath.Dir(placed), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(placed, []byte("placed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveIMEAPK(o); err != nil || got != placed {
		t.Fatalf("path %s err %v: want the placed file %s", got, err, placed)
	}
}

func TestResolveIMEAPKNone(t *testing.T) {
	o := Options{Home: t.TempDir()}
	prev := embeddedIME
	embeddedIME = func() ([]byte, bool) { return nil, false }
	t.Cleanup(func() { embeddedIME = prev })
	_, err := resolveIMEAPK(o)
	if err == nil || !strings.Contains(err.Error(), "does not contain it") || errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("err %v: want one that says this build does not contain it", err)
	}
}

func TestResolveIMEAPKExplicitMissing(t *testing.T) {
	o := Options{Home: t.TempDir(), IMEAPK: filepath.Join(t.TempDir(), "absent.apk")}
	prev := embeddedIME
	embeddedIME = func() ([]byte, bool) { return []byte("apk-1"), true }
	t.Cleanup(func() { embeddedIME = prev })
	_, err := resolveIMEAPK(o)
	if err == nil || !strings.Contains(err.Error(), "APK not found") || errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("err %v: want APK not found", err)
	}
}

func TestResolveIMEAPKCacheNotWritable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "home-is-a-file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	o := Options{Home: file}
	prev := embeddedIME
	embeddedIME = func() ([]byte, bool) { return []byte("apk-1"), true }
	t.Cleanup(func() { embeddedIME = prev })
	_, err := resolveIMEAPK(o)
	if e, ok := errcode.As(err); !ok || e.Code != errcode.DriverError { // CodeOf calls an uncoded error DRIVER_ERROR too
		t.Fatalf("err %v: want a DRIVER_ERROR", err)
	}
}

// An android target opened on a TV device without the IME APK keeps both the platform warning and the IME
// warning (review B10): Open passes resolvePlatform's warnings through readyIME.
func TestTVWithoutIMEKeepsBothWarnings(t *testing.T) {
	ctx := context.Background()
	f := &fakeRunner{chars: "emulator", tvFeat: true}
	adb := android.NewADB("adb", f)
	platform, warns, err := resolvePlatform(ctx, adb, "emulator-5580", driver.Android, nil)
	if err != nil || platform != driver.AndroidTV {
		t.Fatalf("platform %q err %v", platform, err)
	}
	o := Options{Home: t.TempDir(), IMEAPK: filepath.Join(t.TempDir(), "absent.apk")}
	ime, warns, err := readyIME(ctx, adb, "emulator-5580", o, warns)
	if err != nil || ime != nil {
		t.Fatalf("ime %v err %v", ime, err)
	}
	if len(warns) != 2 || !strings.Contains(warns[0], "is an Android TV device") || !strings.Contains(warns[1], "unicode IME not available") {
		t.Fatalf("warnings %q: want the platform warning then the IME warning", warns)
	}
}

func TestRedactPolicy(t *testing.T) {
	p := config.Privacy{SensitiveIDs: []string{"pw"}, SensitiveLabels: []string{"Password"}}
	got := RedactPolicy(p)
	if !slices.Equal(got.SensitiveIDs, []string{"pw"}) || !slices.Equal(got.SensitiveLabels, []string{"Password"}) {
		t.Fatalf("policy: %+v", got)
	}
	p.SensitiveIDs[0] = "changed"
	if got.SensitiveIDs[0] != "pw" {
		t.Fatal("policy shares the config slice")
	}
}

func TestLaunchAppUsesMonkey(t *testing.T) {
	f := &fakeRunner{}
	adb := android.NewADB("adb", f)
	_ = LaunchApp(context.Background(), adb, "emulator-5580", demoApp)
	if !f.called("monkey -p " + demoApp + " -c android.intent.category.LAUNCHER 1") {
		t.Fatalf("calls: %v", f.calls)
	}
}

// focusRunner answers `dumpsys window windows` from a script: one entry per poll ("" = adb error).
type focusRunner struct {
	mu     sync.Mutex
	script []string
	polls  int
}

func (f *focusRunner) Run(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	if len(args) == 0 || !strings.HasSuffix(args[len(args)-1], "dumpsys window windows") {
		return nil, nil, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	i := min(f.polls, len(f.script)-1)
	f.polls++
	if f.script[i] == "" {
		return nil, []byte("device offline"), errors.New("exit status 1")
	}
	return []byte("  mCurrentFocus=Window{abc u0 " + f.script[i] + "}\n"), nil, nil
}

func TestWaitForegroundThirdPoll(t *testing.T) {
	f := &focusRunner{script: []string{"com.android.launcher/.Main", "com.android.launcher/.Main", demoApp + "/.MainActivity"}}
	adb := android.NewADB("adb", f)
	if err := waitForeground(context.Background(), adb, "s", demoApp, 5*time.Second, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if f.polls != 3 {
		t.Fatalf("polls = %d, want 3", f.polls)
	}
}

func TestWaitForegroundTimeoutNamesLastWindow(t *testing.T) {
	f := &focusRunner{script: []string{"com.other/.Main"}}
	adb := android.NewADB("adb", f)
	err := waitForeground(context.Background(), adb, "s", demoApp, 50*time.Millisecond, 5*time.Millisecond)
	wantCode(t, err, errcode.DriverError)
	if !strings.Contains(err.Error(), "com.other/.Main") || !strings.Contains(err.Error(), demoApp) {
		t.Fatalf("error does not name the app and last window: %v", err)
	}
}

func TestWaitForegroundRetriesAdbErrors(t *testing.T) {
	f := &focusRunner{script: []string{"", "", demoApp + "/.MainActivity"}}
	adb := android.NewADB("adb", f)
	if err := waitForeground(context.Background(), adb, "s", demoApp, 5*time.Second, time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

func TestOpenPlatformMismatch(t *testing.T) {
	tv := config.Target{Platform: "android-tv", Device: "emulator-5580", App: demoApp}
	o := opts(t, cfg(map[string]config.Target{"a": tv}, demoApp))
	f := &fakeRunner{devices: "emulator-5580\tdevice\n"}
	_, err := opener(f).Open(context.Background(), o)
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "not an Android TV device") {
		t.Fatalf("message: %v", err)
	}
	for _, bad := range []string{"install", "set-ime", "ime "} {
		if f.called(bad) {
			t.Fatalf("mismatch touched the device with %q: %v", bad, f.calls)
		}
	}
}

func TestResolvePlatform(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		chars, configured string
		tvFeat            bool
		want              string
		warn              bool
		err               bool
	}{
		{"tv,nosdcard", "android-tv", false, "android-tv", false, false},
		{"tv,nosdcard", "android", false, "android-tv", true, false},
		{"emulator", "android-tv", true, "android-tv", false, false},
		{"emulator", "android", true, "android-tv", true, false},
		{"nosdcard", "android", false, "android", false, false},
		{"tablet", "android-tv", false, "", false, true},
		{"television", "android", false, "android", false, false},
	} {
		f := &fakeRunner{chars: tc.chars, tvFeat: tc.tvFeat}
		got, warns, err := resolvePlatform(ctx, android.NewADB("adb", f), "emulator-5580", driver.Platform(tc.configured), nil)
		if (err != nil) != tc.err || string(got) != tc.want || (len(warns) > 0) != tc.warn {
			t.Errorf("%+v: got %q warns=%v err=%v", tc, got, warns, err)
		}
	}
}

// The device lease is taken before any adb call; a device held by another session is SESSION_BUSY and untouched
// (SPEC §4.1, review B8). A failed open releases the lease again.
func TestOpenTakesTheDeviceLeaseFirst(t *testing.T) {
	o := opts(t, cfg(map[string]config.Target{"a": androidTarget()}, demoApp))
	other, err := session.LeaseStore{Dir: session.LeaseDir(o.Home)}.Acquire("emulator-5580", "other")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRunner{}
	_, err = opener(f).Open(context.Background(), o)
	wantCode(t, err, errcode.SessionBusy)
	f.mu.Lock()
	n := len(f.calls)
	f.mu.Unlock()
	if n != 0 {
		t.Fatalf("adb was called %d times on a device another session holds", n)
	}
	if err := other.Release(); err != nil {
		t.Fatal(err)
	}
	// Not connected: Open fails after taking the lease, and must release it.
	_, err = opener(f).Open(context.Background(), o)
	wantCode(t, err, errcode.PrerequisiteMissing)
	again, err := session.LeaseStore{Dir: session.LeaseDir(o.Home)}.Acquire("emulator-5580", "third")
	if err != nil {
		t.Fatalf("lease not released after a failed open: %v", err)
	}
	_ = again.Release()
}

// Values of the allowed secret environment variables join the session's redaction policy (SPEC §17.2, review B8).
func TestSessionPolicyCarriesAllowedSecretValues(t *testing.T) {
	t.Setenv("FAHIS_T_SECRET_A", "alpha-secret")
	t.Setenv("FAHIS_T_SECRET_EMPTY", "")
	c := config.Config{AllowedSecretEnv: []string{"FAHIS_T_SECRET_A", "FAHIS_T_SECRET_EMPTY", "FAHIS_T_SECRET_UNSET"}}
	p := sessionPolicy(c)
	if len(p.SecretValues) != 1 || p.SecretValues[0] != "alpha-secret" {
		t.Fatalf("SecretValues = %q", p.SecretValues)
	}
}

// Opening one device recovers only that device's IME record (security finding 3, T70g): emulator-5582 is held
// by another live session with a normal IME record; opening emulator-5580 with the same home sends no adb
// command naming 5582 and leaves its record in place, and a malformed record of 5582 does not fail the open.
func TestRecoveryTouchesOnlyLeasedDevice(t *testing.T) {
	o := opts(t, cfg(map[string]config.Target{"a": androidTarget()}, demoApp))
	o.IMEAPK = filepath.Join(t.TempDir(), "absent.apk") // the IME setup stops at the APK: only recovery runs
	o.Lock = cacheFakeHelperAPKs(t, o)                  // no download
	held, err := session.LeaseStore{Dir: session.LeaseDir(o.Home)}.Acquire("emulator-5582", "other")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()
	recoveryDir := filepath.Join(o.Home, "ime-recovery")
	if err := os.MkdirAll(recoveryDir, 0o700); err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(recoveryDir, "emulator-5582-u0.json")
	good := `{"v":1,"serial":"emulator-5582","userId":0,"previousDefault":"com.example/.Keyboard","previousEnabled":["com.example/.Keyboard"],"recordedAt":"2026-12-04T00:00:00Z"}`
	malformed := filepath.Join(recoveryDir, "emulator-5582-u10.json")
	for path, data := range map[string]string{record: good, malformed: `{"v":1,"serial":`} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	f := &fakeRunner{devices: "emulator-5580\tdevice\nemulator-5582\tdevice\n"}
	_, err = opener(f).Open(context.Background(), o)
	// The fake adb installs nothing, so Open stops at the automation helper install, after readyIME: never on
	// the other device's records.
	if err == nil || strings.Contains(err.Error(), "IME") {
		t.Fatalf("open failed on IME recovery (or did not reach the helper install): %v", err)
	}
	if !f.called("emulator-5580") {
		t.Fatalf("the selected device was never used: %v", f.calls)
	}
	if !f.called("install -r") {
		t.Fatalf("Open stopped before the helper install: %v (calls %v)", err, f.calls)
	}
	if f.called("5582") {
		t.Fatalf("an adb command named the other session's device: %v", f.calls)
	}
	for _, path := range []string{record, malformed} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("the other device's record %s is gone: %v", filepath.Base(path), err)
		}
	}

	// readyIME itself, as Open calls it after taking the lease: no error, no warning beyond the absent APK.
	adb := android.NewADB("adb", f)
	if _, warns, err := readyIME(context.Background(), adb, "emulator-5580", o, nil); err != nil || len(warns) != 1 {
		t.Fatalf("readyIME: warns %q err %v", warns, err)
	}
	if f.called("5582") {
		t.Fatalf("readyIME named the other device: %v", f.calls)
	}
}

// T70d: opening a device first removes what a SIGKILLed Fahis process left on it: the forwards of dead recorded
// owners that adb still lists with the same mapping, and every fahis-video-*.mp4 recording, through the fixed
// sweep command; both before any IME or UIA2 setup, and a live owner's forward stays.
func TestOpenReclaimsDeadForwardsAndSweepsVideos(t *testing.T) {
	o := opts(t, cfg(map[string]config.Target{"a": androidTarget()}, demoApp))
	o.IMEAPK = filepath.Join(t.TempDir(), "absent.apk")
	o.Lock = cacheFakeHelperAPKs(t, o) // no download
	self, err := session.CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(o.Home, "run", "forwards", "emulator-5580")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	deadRec := filepath.Join(dir, "localabstract%3Afahis_ime_v1_0.json")
	liveRec := filepath.Join(dir, "tcp%3A41004.json")
	records := map[string]string{
		deadRec: fmt.Sprintf(`{"v":1,"serial":"emulator-5580","local":"localabstract:fahis_ime_v1_0","remote":"localabstract:fahis_ime_v1_0","pid":%d,"procStart":1}`, self.PID),
		liveRec: fmt.Sprintf(`{"v":1,"serial":"emulator-5580","local":"tcp:41004","remote":"tcp:6790","pid":%d,"procStart":%d}`, self.PID, self.CreatedMs),
	}
	for path, data := range records {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f := &fakeRunner{
		devices:  "emulator-5580\tdevice\n",
		forwards: "emulator-5580 localabstract:fahis_ime_v1_0 localabstract:fahis_ime_v1_0\nemulator-5580 tcp:41004 tcp:6790\n",
	}
	_, err = opener(f).Open(context.Background(), o)
	if err == nil {
		t.Fatal("the fake adb installs nothing; Open should stop at the automation helper")
	}

	f.mu.Lock()
	calls := slices.Clone(f.calls)
	f.mu.Unlock()
	idx := func(want string) int {
		return slices.Index(calls, want)
	}
	removeIME := idx("-s emulator-5580 forward --remove localabstract:fahis_ime_v1_0")
	sweep := idx("-s emulator-5580 shell sh -c 'rm -f /data/local/tmp/fahis-video-*.mp4'")
	if removeIME < 0 || sweep < 0 {
		t.Fatalf("missing the dead forward removal or the video sweep: %q", calls)
	}
	if f.called("--remove tcp:41004") {
		t.Fatalf("the live owner's forward was removed: %q", calls)
	}
	for i, c := range calls {
		if (strings.Contains(c, "pm path") || strings.Contains(c, "install") || strings.Contains(c, " ime ")) && (i < removeIME || i < sweep) {
			t.Fatalf("setup call %q ran before the reclaim: %q", c, calls)
		}
	}
	if _, err := os.Stat(deadRec); !os.IsNotExist(err) {
		t.Fatalf("dead owner's record kept: %v", err)
	}
	if _, err := os.Stat(liveRec); err != nil {
		t.Fatalf("live owner's record deleted: %v", err)
	}
}

// A failed sweep or reclaim is a warning, never an open failure.
func TestReclaimLeftoversFailuresAreWarnings(t *testing.T) {
	f := &fakeRunner{devices: "emulator-5580\tdevice\n"} // every device command fails
	adb := android.NewADB("adb", f, android.WithHome(t.TempDir()))
	warns := reclaimLeftovers(context.Background(), adb, "emulator-5580", []string{"earlier"})
	if len(warns) != 2 || warns[0] != "earlier" || !strings.Contains(warns[1], "leftover screen recordings not removed") {
		t.Fatalf("warnings %q", warns)
	}
}

// sdkRunner answers getprop ro.build.version.sdk and records every device command.
type sdkRunner struct {
	sdk   string
	calls []string
}

func (f *sdkRunner) Run(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	j := strings.Join(args, " ")
	f.calls = append(f.calls, j)
	if strings.HasSuffix(j, "getprop ro.build.version.sdk") {
		return []byte(f.sdk + "\n"), nil, nil
	}
	return nil, nil, nil
}

func TestSetAppLocale(t *testing.T) {
	f := &sdkRunner{sdk: "34"}
	adb := android.NewADB("adb", f)
	var api int
	for i := 0; i < 2; i++ {
		if err := setAppLocale(context.Background(), adb, "emu-1", demoApp, "ar", &api); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"-s emu-1 shell getprop ro.build.version.sdk",
		"-s emu-1 shell cmd locale set-app-locales " + demoApp + " --locales ar",
		"-s emu-1 shell cmd locale set-app-locales " + demoApp + " --locales ar",
	}
	if !slices.Equal(f.calls, want) {
		t.Fatalf("calls = %q, want %q", f.calls, want)
	}
}

func TestSetAppLocaleOldAndroid(t *testing.T) {
	f := &sdkRunner{sdk: "32"}
	var api int
	err := setAppLocale(context.Background(), android.NewADB("adb", f), "emu-1", demoApp, "ar", &api)
	if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "setup.locale needs Android 13 (API 33) or newer; this device runs API 32") {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls = %q, want only the API level read", f.calls)
	}
}
