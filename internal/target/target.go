// Package target opens a ready session on a configured target (SPEC §4.1, §6, §10.3).
package target

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/imeapk"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/session"
)

// Opener opens sessions; the MCP server and the runner depend on this interface (tests use fakes).
type Opener interface {
	Open(ctx context.Context, o Options) (*Opened, error)
}

// Options describes one session to open.
type Options struct {
	Config     config.Config
	TargetName string // key of Config.Targets; "" -> the only target that Selectable accepts, else INVALID_INPUT listing them
	SessionID  string // caller-chosen, already unique
	Headed     bool   // reserved: device start is not done here (see Open)
	Launch     bool   // start the target app after connecting
	ReadOnly   bool   // SPEC §10.6
	Home       string // FAHIS_HOME (UIA2 cache, IME recovery dir)
	SDKRoot    string // as cli.discoverAndroidSDKRoot found it
	Lock       buildinfo.Lock
	IMEAPK     string // path of the Unicode IME APK; "" -> resolveIMEAPK's lookup; missing file -> no IME
	TestName   string // test path for cloud session names; "" for MCP
}

// Opened is a ready session and what the caller needs to describe it.
type Opened struct {
	Session *session.Session // nil for worker targets
	// Stepper is what the runner drives: never nil; equals Session for local targets.
	Stepper      Stepper
	Capabilities driver.Capabilities
	Platform     driver.Platform
	AppID        driver.AppID
	Serial       string
	Warnings     []string // e.g. "unicode IME not available: <why>"
	// TargetMode is how a tizen target is reached: TizenModeDevTools or TizenModeSDB; "" for other platforms.
	TargetMode string
	// Engine is the web engine the session drives (a DevTools endpoint's Browser string, e.g. "Chrome/63.0.3239.0");
	// "" when the target has none.
	Engine string

	// ClearData wipes the app's data (Android: `pm clear <app>`); nil when the target cannot.
	ClearData func(ctx context.Context) error
	// SetLocale sets the app's language (BCP-47) for its next launch; nil when the target cannot.
	SetLocale func(ctx context.Context, locale string) error
	// Launch starts the target app; the runner calls it after ClearData when it opened with Launch false.
	Launch func(ctx context.Context) error
	// Video records the screen for one attempt (privacy.video); nil when the target cannot record.
	Video driver.VideoRecorder

	// Cloud describes the cloud device session (TestingBot); nil for local and worker targets.
	Cloud *CloudInfo
	// Report records an attempt's outcome for the cloud provider's verdict; nil when the target has none.
	Report func(ctx context.Context, o CloudOutcome)
}

// CloudInfo describes a cloud device session.
type CloudInfo struct{ Provider, SessionID, DeviceName, OSVersion, Model, Serial, DashboardURL string }

// CloudOutcome is one test attempt's result, sent to the cloud provider as a verdict.
type CloudOutcome struct {
	TestName string
	Passed   bool
	Message  string
}

// Android is the production Opener for android and android-tv targets.
type Android struct {
	NewADB func(sdkRoot string) (*android.ADB, error) // nil -> the same construction the CLI uses
}

var _ Opener = Android{}

// DefaultIMEAPK is where a user may place an IME APK; it wins over the embedded one.
func DefaultIMEAPK(home string) string {
	return filepath.Join(home, "cache", "ime", "fahis-ime.apk")
}

// embeddedIME is a seam for tests.
var embeddedIME = imeapk.Bytes

// resolveIMEAPK returns the IME APK to install: Options.IMEAPK, else a file the user placed at DefaultIMEAPK, else
// the APK embedded in this binary, written once to the cache under its hash.
func resolveIMEAPK(o Options) (string, error) {
	if o.IMEAPK != "" {
		if !isRegular(o.IMEAPK) {
			return "", errcode.New(errcode.PrerequisiteMissing, "APK not found at "+o.IMEAPK)
		}
		return o.IMEAPK, nil
	}
	placed := DefaultIMEAPK(o.Home)
	if isRegular(placed) {
		return placed, nil
	}
	data, ok := embeddedIME()
	if !ok {
		return "", errcode.New(errcode.PrerequisiteMissing, "this build of Fahis does not contain it and there is no APK at "+placed)
	}
	sum := sha256.Sum256(data)
	path := filepath.Join(filepath.Dir(placed), "fahis-ime-"+hex.EncodeToString(sum[:])[:16]+".apk")
	if sameContent(path, data) {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", errcode.Wrap(errcode.DriverError, "creating the keyboard cache folder failed", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "fahis-ime-*.tmp")
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "creating the cached keyboard file failed", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return "", errcode.Wrap(errcode.DriverError, "writing the cached keyboard file failed", err)
	}
	// Another session may have written it meanwhile (on Windows the rename then fails while the file is open).
	if err := os.Rename(tmp.Name(), path); err != nil && !sameContent(path, data) {
		return "", errcode.Wrap(errcode.DriverError, "replacing the cached keyboard file failed", err)
	}
	return path, nil
}

func isRegular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func sameContent(path string, data []byte) bool {
	got, err := os.ReadFile(path)
	return err == nil && bytes.Equal(got, data)
}

// sessionPolicy is RedactPolicy plus the values of the allowed secret environment variables, so a configured secret
// shown anywhere on screen is redacted before MCP output, journals and reports (SPEC §17.2).
func sessionPolicy(c config.Config) redact.Policy {
	p := RedactPolicy(c.Privacy)
	for _, name := range c.AllowedSecretEnv {
		if v := os.Getenv(name); v != "" {
			p.SecretValues = append(p.SecretValues, v)
		}
	}
	return p
}

// RedactPolicy maps config privacy to the session redaction policy (SensitiveIDs, SensitiveLabels; detectors off).
func RedactPolicy(p config.Privacy) redact.Policy {
	return redact.Policy{
		SensitiveIDs:    slices.Clone(p.SensitiveIDs),
		SensitiveLabels: slices.Clone(p.SensitiveLabels),
	}
}

// LaunchApp starts appID's launcher activity (monkey, exactly as `fahis app launch` does).
func LaunchApp(ctx context.Context, adb *android.ADB, serial, appID string) error {
	_, err := adb.Shell(ctx, serial, "monkey", "-p", appID, "-c", "android.intent.category.LAUNCHER", "1")
	return err
}

// Foreground wait after a launch; variables so tests shorten them.
var (
	foregroundTimeout = 15 * time.Second
	foregroundPoll    = 250 * time.Millisecond
)

// waitForeground polls the focused window until it belongs to appID. adb errors while polling are retried until
// the timeout.
func waitForeground(ctx context.Context, adb *android.ADB, serial, appID string, timeout, poll time.Duration) error {
	deadline := time.Now().Add(timeout)
	lastWindow := ""
	for {
		cur, win, err := android.CurrentFocus(ctx, adb, serial)
		if err == nil {
			lastWindow = win
			if cur == appID {
				return nil
			}
		}
		if !time.Now().Add(poll).Before(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
	if lastWindow == "" {
		lastWindow = "none"
	}
	return errcode.New(errcode.DriverError, fmt.Sprintf("app %s did not reach the foreground within %s (focus: %s)", appID, timeout, lastWindow))
}

// launchAndWait starts appID and returns once it holds the foreground window. When it never does and the device's crash
// log records a crash of it since the launch, the error is startCrashed; when the app ends again and again, it is stopped
// and the error says that. note (nil = none) gets the device's time before a launch that worked (Driver.NoteLaunched).
func launchAndWait(ctx context.Context, adb *android.ADB, serial, appID string, note func(began time.Time, since string)) error {
	began := time.Now()
	since := android.LogTime(ctx, adb, serial)
	if err := LaunchApp(ctx, adb, serial, appID); err != nil {
		return err
	}
	err := waitForeground(ctx, adb, serial, appID, foregroundTimeout, foregroundPoll)
	if err == nil && note != nil {
		note(began, since)
	}
	if err == nil || ctx.Err() != nil {
		return err
	}
	if detail := android.CrashSince(ctx, adb, serial, appID, since); detail != "" {
		return startCrashed(detail)
	}
	if loop := android.StopRestartLoop(ctx, adb, serial, appID); loop != nil {
		return loop
	}
	return err
}

func defaultNewADB(sdkRoot string) (*android.ADB, error) {
	userHome, _ := os.UserHomeDir()
	if sdkRoot != "" {
		bin := "adb"
		if runtime.GOOS == "windows" {
			bin = "adb.exe"
		}
		p := filepath.Join(sdkRoot, "platform-tools", bin)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			return android.NewADB(p, nil), nil
		}
	}
	path, err := android.FindADB(os.Getenv, runtime.GOOS, userHome)
	if err != nil {
		return nil, err
	}
	return android.NewADB(path, nil), nil
}

// selectTarget resolves the target by SPEC §6 rules and applies the target policy checks.
func selectTarget(cfg config.Config, name string) (string, config.Target, error) {
	if name == "" {
		n, err := DefaultTarget(cfg, "name one")
		if err != nil {
			return "", config.Target{}, err
		}
		name = n
	}
	t, ok := cfg.Targets[name]
	if !ok {
		return "", config.Target{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown target %q", name))
	}
	switch driver.Platform(t.Platform) {
	case driver.Android, driver.AndroidTV:
	case driver.IOS, driver.TVOS, driver.Tizen, driver.WebOS:
		return "", config.Target{}, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("platform %s is not supported yet", t.Platform))
	default:
		return "", config.Target{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported target platform %q", t.Platform))
	}
	if !slices.Contains(cfg.AllowedApps, t.App) {
		return "", config.Target{}, errcode.New(errcode.PolicyDenied, fmt.Sprintf("app %q is not in allowedApps", t.App))
	}
	return name, t, nil
}

// Open turns a configured target into a ready session.
//
// It never starts a device: not even when Target.Start is true. In Phase 2 starting a device stays
// `fahis device start`'s job, so a device that is not connected is PREREQUISITE_MISSING (UNSUPPORTED_CAPABILITY
// family exit code) and the caller is told how to start it.
func (a Android) Open(ctx context.Context, o Options) (*Opened, error) {
	name, t, err := selectTarget(o.Config, o.TargetName)
	if err != nil {
		return nil, err
	}
	if t.Worker != "" {
		return nil, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("target %s runs on worker %s: use the routed opener", name, t.Worker))
	}
	if o.ReadOnly && o.Launch {
		return nil, errcode.New(errcode.InvalidInput, "read-only sessions require launch:false")
	}
	if strings.TrimSpace(o.Home) == "" {
		return nil, errcode.New(errcode.InvalidInput, "FAHIS_HOME is required")
	}
	newADB := a.NewADB
	if newADB == nil {
		newADB = defaultNewADB
	}
	adb, err := newADB(o.SDKRoot)
	if err != nil {
		return nil, err
	}
	if adb.Home == "" {
		adb.Home = o.Home // persist forward ownership (ADB.Home) so a later session can reclaim it after a crash
	}

	serial, err := AndroidSerial(ctx, adb, t)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(serial) == "" {
		return nil, errcode.New(errcode.InvalidInput, "target has no device serial")
	}

	// The device lease comes first (SPEC §4.1): no device command, IME change or UIA2 start happens on a device another
	// session holds. Until session.Open takes it over, every error path releases it.
	lease, err := session.LeaseStore{Dir: session.LeaseDir(o.Home)}.Acquire(serial, o.SessionID)
	if err != nil {
		return nil, err
	}
	owned := false
	defer func() {
		if !owned {
			_ = lease.Release()
		}
	}()

	if err := requireConnected(ctx, adb, serial, name); err != nil {
		return nil, err
	}

	// Before the UIA2 and IME setup: remove what a killed Fahis process left on this device.
	warnings := reclaimLeftovers(ctx, adb, serial, nil)

	platform, warnings, err := resolvePlatform(ctx, adb, serial, driver.Platform(t.Platform), warnings)
	if err != nil {
		return nil, err
	}

	cacheDir := filepath.Join(o.Home, "cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "create cache directory", err)
	}
	if resolved, err := filepath.EvalSymlinks(cacheDir); err == nil {
		cacheDir = resolved
	}
	srv := &android.UIA2Server{ADB: adb, Serial: serial, Lock: o.Lock, CacheDir: cacheDir}

	var (
		ime      *android.IME
		uia2     *android.UIA2
		stopUIA2 func(context.Context) error
	)
	if o.ReadOnly {
		installed, err := srv.Installed(ctx)
		if err != nil {
			return nil, err
		}
		if !installed {
			return nil, errcode.New(errcode.PrerequisiteMissing, "read-only session needs the automation helper installed; run a normal session once")
		}
		if uia2, stopUIA2, err = srv.Start(ctx); err != nil {
			return nil, err
		}
	} else {
		// The IME and UIA2 touch different packages and own different forwards, and ADB is safe for concurrent
		// use: set them up side by side (each takes 1-3 s of adb round trips).
		type imeSetup struct {
			ime      *android.IME
			warnings []string
			err      error
		}
		imeDone := make(chan imeSetup, 1)
		go func() {
			var r imeSetup
			r.ime, r.warnings, r.err = readyIME(ctx, adb, serial, o, nil)
			imeDone <- r
		}()
		uiaNotes, uerr := srv.EnsureInstalled(ctx)
		warnings = append(warnings, uiaNotes...) // e.g. "replaced the automation helper …" (shown by fahis run and MCP)
		if uerr == nil {
			uia2, stopUIA2, uerr = srv.Start(ctx)
		}
		r := <-imeDone
		ime = r.ime
		warnings = append(warnings, r.warnings...)
		if r.err != nil || uerr != nil {
			if uerr == nil {
				stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				_ = stopUIA2(stopCtx)
				cancel()
			}
			restoreIME(ime)
			if r.err != nil { // the IME recovery error was reported first before this change: keep that
				return nil, r.err
			}
			return nil, uerr
		}
	}

	drv := android.New(android.Config{
		ADB:      adb,
		Serial:   serial,
		Platform: platform,
		UIA2:     uia2,
		StopUIA2: stopUIA2,
		IME:      ime,
		AppID:    driver.AppID(t.App),
		ReadOnly: o.ReadOnly,
	})
	sess, err := session.Open(o.SessionID, lease, drv, sessionPolicy(o.Config), session.DefaultIdleTimeout)
	if err != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = drv.Close(closeCtx)
		return nil, err
	}
	owned = true // the session releases the lease when it closes

	fail := func(err error) (*Opened, error) {
		closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = sess.Close(closeCtx)
		return nil, err
	}
	if o.Launch {
		if err := launchAndWait(ctx, adb, serial, t.App, drv.NoteLaunched); err != nil {
			return fail(err)
		}
	}
	caps, err := drv.Capabilities(ctx)
	if err != nil {
		return fail(err)
	}
	var apiLevel int // read once by SetLocale
	return &Opened{
		Session:      sess,
		Stepper:      sess,
		Capabilities: caps,
		Platform:     platform,
		AppID:        driver.AppID(t.App),
		Serial:       serial,
		Warnings:     warnings,
		ClearData: func(ctx context.Context) error {
			out, err := adb.Shell(ctx, serial, "pm", "clear", t.App)
			if err != nil {
				return err
			}
			if !strings.Contains(string(out), "Success") {
				return errcode.New(errcode.DriverError, "pm clear did not report success")
			}
			return nil
		},
		SetLocale: func(ctx context.Context, locale string) error {
			return setAppLocale(ctx, adb, serial, t.App, locale, &apiLevel)
		},
		Launch: func(ctx context.Context) error { return launchAndWait(ctx, adb, serial, t.App, drv.NoteLaunched) },
		Video:  android.NewVideoRecorder(adb, serial),
	}, nil
}

// minLocaleAPI is the first Android API level with per-app locales (`cmd locale set-app-locales`).
const minLocaleAPI = 33

// setAppLocale sets appID's language on serial. *apiLevel caches the device's API level (0 = not read yet).
func setAppLocale(ctx context.Context, adb *android.ADB, serial, appID, locale string, apiLevel *int) error {
	if *apiLevel == 0 {
		prop, err := adb.GetProp(ctx, serial, "ro.build.version.sdk")
		if err != nil {
			return err
		}
		n, err := strconv.Atoi(prop)
		if err != nil || n <= 0 {
			return errcode.New(errcode.DriverError, fmt.Sprintf("could not read the Android API level (ro.build.version.sdk = %q)", prop))
		}
		*apiLevel = n
	}
	if *apiLevel < minLocaleAPI {
		return errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("setup.locale needs Android 13 (API 33) or newer; this device runs API %d", *apiLevel))
	}
	out, err := adb.Shell(ctx, serial, "cmd", "locale", "set-app-locales", appID, "--locales", locale)
	if err != nil {
		return errcode.New(errcode.DriverError, fmt.Sprintf("cmd locale set-app-locales failed: %s", strings.TrimSpace(err.Error()+" "+string(out))))
	}
	return nil
}

// resolvePlatform detects the device's platform (ro.build.characteristics) and checks it against the configured
// one: android-tv on a non-TV device is PREREQUISITE_MISSING; android on a TV device opens as android-tv with a warning.
func resolvePlatform(ctx context.Context, adb *android.ADB, serial string, configured driver.Platform, warnings []string) (driver.Platform, []string, error) {
	detected, err := android.DetectPlatform(ctx, adb, serial)
	if err != nil {
		return "", warnings, err
	}
	switch {
	case configured == driver.AndroidTV && detected != driver.AndroidTV:
		return "", warnings, errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf("target platform is android-tv but device %s is not an Android TV device", serial))
	case configured == driver.Android && detected == driver.AndroidTV:
		warnings = append(warnings, fmt.Sprintf("device %s is an Android TV device; opened as android-tv although the target says android", serial))
	}
	return detected, warnings, nil
}

// reclaimLeftovers removes what a Fahis process killed without cleaning up (SIGKILL, crash) left for serial: the
// adb forwards whose recorded owner no longer runs, and the device's leftover screen recordings. The caller holds
// serial's device lease, so no other Fahis session uses the device. Failures are warnings, never open failures.
func reclaimLeftovers(ctx context.Context, adb *android.ADB, serial string, warnings []string) []string {
	if _, err := adb.ReclaimDeadForwards(ctx, serial); err != nil {
		warnings = append(warnings, "leftover adb forwards not reclaimed: "+err.Error())
	}
	if err := android.SweepVideoLeftovers(ctx, adb, serial); err != nil {
		warnings = append(warnings, "leftover screen recordings not removed: "+err.Error())
	}
	return warnings
}

func requireConnected(ctx context.Context, adb *android.ADB, serial, targetName string) error {
	devs, err := adb.Devices(ctx)
	if err != nil {
		return err
	}
	for _, d := range devs {
		if string(d.ID) == serial && d.State == "device" {
			return nil
		}
	}
	return errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf("device %s is not connected; start it with `fahis device start <avd>` or set targets.%s.device to a connected serial (`fahis devices` lists them; MCP re-reads fahis.config.json at every start_session)", serial, targetName))
}

// readyIME recovers the IME a crashed session left changed on this device (the caller holds serial's lease;
// records of other devices are never touched, they may belong to live sessions), then sets up the Unicode IME. Its warnings are
// appended to warnings, so the platform's warnings stay (review B10).
func readyIME(ctx context.Context, adb *android.ADB, serial string, o Options, warnings []string) (*android.IME, []string, error) {
	recoveryDir := filepath.Join(o.Home, "ime-recovery")
	if err := android.RecoverIMEFor(ctx, adb, recoveryDir, serial); err != nil {
		return nil, warnings, err
	}
	ime, imeWarnings := setupIME(ctx, adb, serial, recoveryDir, o)
	return ime, append(warnings, imeWarnings...), nil
}

// setupIME installs, activates and connects the Unicode IME. Any failure restores the previous IME and the
// session goes on without it, with a warning; the IME never fails a session. An IME that is selected but has not
// started yet is no failure: it connects at the first step that needs it.
func setupIME(ctx context.Context, adb *android.ADB, serial, recoveryDir string, o Options) (*android.IME, []string) {
	apk, err := resolveIMEAPK(o)
	if err != nil {
		return nil, []string{"unicode IME not available: " + err.Error()}
	}
	ime := android.NewIME(adb, serial, 0, recoveryDir)
	if err = ime.Ensure(ctx, apk); err == nil {
		if err = ime.Activate(ctx); err == nil {
			err = connectIME(ctx, ime)
		}
	}
	if err != nil {
		restoreIME(ime)
		return nil, []string{"unicode IME not available: " + err.Error()}
	}
	if ime.Pending() {
		return ime, []string{"the Fahis keyboard has not started yet (the app in front may not be responding); Fahis connects to it at the first step that needs it"}
	}
	return ime, nil
}

func connectIME(ctx context.Context, ime interface {
	Connect(context.Context) error
	Pending() bool
}) error {
	err := ime.Connect(ctx)
	if ime.Pending() && ctx.Err() == nil {
		return nil
	}
	return err
}

func restoreIME(ime *android.IME) {
	if ime == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = ime.Restore(ctx)
}
