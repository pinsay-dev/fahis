// Package doctor implements read-only host and platform diagnostic checks (SPEC §16.1).
package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

// Status is the outcome of one diagnostic check.
type Status string

const (
	Pass          Status = "pass"
	Warn          Status = "warn"
	Fail          Status = "fail"
	NotApplicable Status = "not_applicable"
)

const (
	checkTimeout      = 10 * time.Second
	appleTimeout      = 30 * time.Second
	tvTimeout         = 30 * time.Second
	minMemoryBytes    = 4 << 30  // 4 GiB
	minDiskFreeBytes  = 10 << 30 // 10 GiB
	minCPUCores       = 2
	bytesPerMiB       = 1 << 20
	uia2ComponentName = "appium-uiautomator2-server"
)

// Result is the structured output of one doctor check (SPEC §16.1).
type Result struct {
	ID                     string `json:"id"`
	Status                 Status `json:"status"`
	Summary                string `json:"summary"`
	Evidence               string `json:"evidence"`
	Fix                    string `json:"fix"`
	Automatic              bool   `json:"automatic"`
	EstimatedDownloadBytes int64  `json:"estimatedDownloadBytes"`
}

// Check runs one bounded read-only diagnostic check.
type Check func(ctx context.Context, env Env) Result

// Env supplies configuration, platform context, and host tool runners for doctor checks.
type Env struct {
	Lang      i18n.Lang
	Home      string
	SDKRoot   string
	Device    string
	Platforms []driver.Platform
	// TizenDevTools maps each tizen browser target's name to its DevTools endpoint (targets.NAME.devtools).
	TizenDevTools map[string]string
	// TizenTV is true when a tizen target has a device (a TV through sdb).
	TizenTV bool
	Lock    buildinfo.Lock
	Run     android.Runner
	Getenv  func(string) string
	GOOS    string

	// TestingBot enables the TestingBot checks (nil: not listed).
	TestingBot *TestingBotEnv

	// Optional unexported test seams; zero values use real host queries.
	goarch   string
	memTotal func(context.Context) (uint64, error)
	cpuCount func(context.Context) (int, error)
	diskFree func(context.Context, string) (uint64, error)
	lookPath func(string) (string, error)
	userHome func() (string, error)

	executable  func() (string, error)
	quarantined func(string) (bool, error)
}

// ExitCode returns 3 if any check failed, or 0 otherwise.
func ExitCode(results []Result) int {
	for _, r := range results {
		if r.Status == Fail {
			return 3
		}
	}
	return 0
}

// group runs one or more checks and returns their results in order.
type group struct {
	run     func(ctx context.Context, env Env) []Result
	timeout time.Duration
}

func one(c Check) group {
	return group{run: func(ctx context.Context, env Env) []Result { return []Result{c(ctx, env)} }, timeout: checkTimeout}
}

// Run executes all Phase 1 read-only diagnostic checks in a fixed order, bounding each check by 10 seconds, the Apple group by 30.
func Run(ctx context.Context, env Env) []Result {
	e := normalizeEnv(env)
	groups := []group{
		one(checkHostOS),
		one(checkHostGatekeeper),
		one(checkHostMemory),
		one(checkHostCPU),
		one(checkHostDisk),
		one(checkHomePermissions),
		one(checkBuildLock),
		one(checkAndroidSDK),
		one(checkAndroidADB),
		one(checkAndroidDevices),
		one(checkAndroidEmulator),
		one(checkAndroidAVD),
		one(checkAndroidAcceleration),
		one(checkAndroidBoot),
		one(checkAndroidUIA2),
		one(checkAndroidIME),
		{run: checkApple, timeout: appleTimeout},
		{run: checkTizen, timeout: tvTimeout},
		{run: checkWebOS, timeout: tvTimeout},
		one(checkWorkerTLS),
		{run: checkTestingBot, timeout: testingBotTimeout},
	}

	results := make([]Result, 0, len(groups))
	for _, g := range groups {
		groupCtx, cancel := context.WithTimeout(ctx, g.timeout)
		results = append(results, g.run(groupCtx, e)...)
		cancel()
	}
	return results
}

func normalizeEnv(env Env) Env {
	if env.Lang == "" {
		env.Lang = i18n.AR
	}
	if env.GOOS == "" {
		env.GOOS = runtime.GOOS
	}
	if env.goarch == "" {
		env.goarch = runtime.GOARCH
	}
	if env.Getenv == nil {
		env.Getenv = os.Getenv
	}
	if env.Run == nil {
		env.Run = android.ExecRunner{}
	}
	if env.memTotal == nil {
		env.memTotal = func(ctx context.Context) (uint64, error) {
			v, err := mem.VirtualMemoryWithContext(ctx)
			if err != nil {
				return 0, err
			}
			return v.Total, nil
		}
	}
	if env.cpuCount == nil {
		env.cpuCount = func(ctx context.Context) (int, error) {
			return cpu.CountsWithContext(ctx, true)
		}
	}
	if env.diskFree == nil {
		env.diskFree = func(ctx context.Context, path string) (uint64, error) {
			u, err := disk.UsageWithContext(ctx, path)
			if err != nil {
				return 0, err
			}
			return u.Free, nil
		}
	}
	if env.lookPath == nil {
		env.lookPath = exec.LookPath
	}
	if env.userHome == nil {
		env.userHome = os.UserHomeDir
	}
	if env.executable == nil {
		env.executable = os.Executable
	}
	if env.quarantined == nil {
		env.quarantined = hasQuarantine
	}
	return env
}

func (e Env) wantAndroid() bool {
	if len(e.Platforms) == 0 {
		return true
	}
	return slices.Contains(e.Platforms, driver.Android) || slices.Contains(e.Platforms, driver.AndroidTV)
}

func (e Env) hasPlatform(targets ...driver.Platform) bool {
	for _, t := range targets {
		if slices.Contains(e.Platforms, t) {
			return true
		}
	}
	return false
}

func (e Env) binName(base string) string {
	if e.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func (e Env) discoverSDKRoot() (string, bool) {
	if strings.TrimSpace(e.SDKRoot) != "" {
		if isDir(e.SDKRoot) {
			return e.SDKRoot, true
		}
		return "", false
	}

	var candidates []string
	if e.Home != "" {
		candidates = append(candidates, filepath.Join(e.Home, "android-sdk"))
	}
	if v := e.Getenv("FAHIS_HOME"); v != "" {
		candidates = append(candidates, filepath.Join(v, "android-sdk"))
	}
	if v := e.Getenv("ANDROID_HOME"); v != "" {
		candidates = append(candidates, v)
	}
	if v := e.Getenv("ANDROID_SDK_ROOT"); v != "" {
		candidates = append(candidates, v)
	}

	userHome, _ := e.userHome()
	switch e.GOOS {
	case "darwin":
		if userHome != "" {
			candidates = append(candidates, filepath.Join(userHome, "Library", "Android", "sdk"))
		}
	case "linux":
		if userHome != "" {
			candidates = append(candidates, filepath.Join(userHome, "Android", "Sdk"))
		}
	case "windows":
		if v := e.Getenv("LOCALAPPDATA"); v != "" {
			candidates = append(candidates, filepath.Join(v, "Android", "Sdk"))
		}
	}

	for _, c := range candidates {
		if isDir(c) {
			return c, true
		}
	}
	return "", false
}

func (e Env) findADB() (string, bool) {
	bin := e.binName("adb")
	if sdk, ok := e.discoverSDKRoot(); ok {
		p := filepath.Join(sdk, "platform-tools", bin)
		if isRegularFile(p) {
			return p, true
		}
	}
	if strings.TrimSpace(e.SDKRoot) == "" {
		if p, err := e.lookPath(bin); err == nil && isRegularFile(p) {
			return p, true
		}
	}
	return "", false
}

func (e Env) findEmulator() (string, bool) {
	bin := e.binName("emulator")
	if sdk, ok := e.discoverSDKRoot(); ok {
		p := filepath.Join(sdk, "emulator", bin)
		if isRegularFile(p) {
			return p, true
		}
	}
	if strings.TrimSpace(e.SDKRoot) == "" {
		if p, err := e.lookPath(bin); err == nil && isRegularFile(p) {
			return p, true
		}
	}
	return "", false
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func checkHostOS(_ context.Context, env Env) Result {
	const id = "host.os"
	ev := fmt.Sprintf("%s/%s", env.GOOS, env.goarch)
	if env.GOOS == "windows" && env.goarch == "arm64" {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.host.os.summary.warn", env.GOOS, env.goarch),
			Evidence: ev,
			Fix:      i18n.T(env.Lang, "doctor.host.os.fix"),
		}
	}
	switch env.GOOS {
	case "darwin", "linux", "windows":
		return Result{
			ID:       id,
			Status:   Pass,
			Summary:  i18n.T(env.Lang, "doctor.host.os.summary", env.GOOS, env.goarch),
			Evidence: ev,
		}
	default:
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.host.os.summary.warn", env.GOOS, env.goarch),
			Evidence: ev,
			Fix:      i18n.T(env.Lang, "doctor.host.os.fix"),
		}
	}
}

func checkHostMemory(ctx context.Context, env Env) Result {
	const id = "host.memory"
	total, err := env.memTotal(ctx)
	if err != nil {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.host.memory.summary.err"),
			Evidence: err.Error(),
			Fix:      i18n.T(env.Lang, "doctor.host.memory.fix"),
		}
	}
	mib := total / bytesPerMiB
	ev := fmt.Sprintf("%d MiB", mib)
	if total < minMemoryBytes {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.host.memory.summary.warn", mib),
			Evidence: ev,
			Fix:      i18n.T(env.Lang, "doctor.host.memory.fix"),
		}
	}
	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.host.memory.summary", mib),
		Evidence: ev,
	}
}

func checkHostCPU(ctx context.Context, env Env) Result {
	const id = "host.cpu"
	n, err := env.cpuCount(ctx)
	if err != nil || n < 1 {
		ev := "0 logical CPUs"
		if err != nil {
			ev = err.Error()
		}
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.host.cpu.summary.err"),
			Evidence: ev,
			Fix:      i18n.T(env.Lang, "doctor.host.cpu.fix"),
		}
	}
	ev := fmt.Sprintf("%d logical CPUs", n)
	if n < minCPUCores {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.host.cpu.summary.warn", n),
			Evidence: ev,
			Fix:      i18n.T(env.Lang, "doctor.host.cpu.fix"),
		}
	}
	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.host.cpu.summary", n),
		Evidence: ev,
	}
}

func checkHostDisk(ctx context.Context, env Env) Result {
	const id = "host.disk"
	target := nearestExistingDir(env.Home)
	if target == "" {
		target = "."
	}
	free, err := env.diskFree(ctx, target)
	if err != nil {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.host.disk.summary.err"),
			Evidence: err.Error(),
			Fix:      i18n.T(env.Lang, "doctor.host.disk.fix"),
		}
	}
	mib := free / bytesPerMiB
	ev := fmt.Sprintf("%d MiB free", mib)
	if free < minDiskFreeBytes {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.host.disk.summary.warn", mib),
			Evidence: ev,
			Fix:      i18n.T(env.Lang, "doctor.host.disk.fix"),
		}
	}
	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.host.disk.summary", mib),
		Evidence: ev,
	}
}

func nearestExistingDir(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	cur := filepath.Clean(path)
	for {
		if info, err := os.Stat(cur); err == nil {
			if info.IsDir() {
				return cur
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

func checkHomePermissions(_ context.Context, env Env) Result {
	const id = "home.permissions"
	if strings.TrimSpace(env.Home) == "" {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary.fail"),
			Evidence: "FAHIS_HOME is empty",
			Fix:      i18n.T(env.Lang, "doctor.home.permissions.fix"),
		}
	}

	info, err := os.Stat(env.Home)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return Result{
				ID:       id,
				Status:   Fail,
				Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary.fail"),
				Evidence: err.Error(),
				Fix:      i18n.T(env.Lang, "doctor.home.permissions.fix"),
			}
		}
		parent := nearestExistingDir(filepath.Dir(env.Home))
		if parent == "" || !dirRWX(parent) {
			return Result{
				ID:       id,
				Status:   Fail,
				Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary.fail"),
				Evidence: "parent directory is not writable to create FAHIS_HOME (0700)",
				Fix:      i18n.T(env.Lang, "doctor.home.permissions.fix"),
			}
		}
		return Result{
			ID:       id,
			Status:   Pass,
			Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary"),
			Evidence: "not yet created; parent writable for 0700",
		}
	}

	if !info.IsDir() {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary.fail"),
			Evidence: "FAHIS_HOME is not a directory",
			Fix:      i18n.T(env.Lang, "doctor.home.permissions.fix"),
		}
	}

	if !dirRWX(env.Home) {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary.fail"),
			Evidence: "FAHIS_HOME is not readable/writable",
			Fix:      i18n.T(env.Lang, "doctor.home.permissions.fix"),
		}
	}

	cfgPath := filepath.Join(env.Home, "config.json")
	if cfgInfo, cfgErr := os.Stat(cfgPath); cfgErr == nil {
		if cfgInfo.IsDir() {
			return Result{
				ID:       id,
				Status:   Fail,
				Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary.fail"),
				Evidence: "config.json is a directory",
				Fix:      i18n.T(env.Lang, "doctor.home.permissions.fix"),
			}
		}
		f, openErr := os.Open(cfgPath)
		if openErr != nil {
			return Result{
				ID:       id,
				Status:   Fail,
				Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary.fail"),
				Evidence: "config.json is not readable: " + openErr.Error(),
				Fix:      i18n.T(env.Lang, "doctor.home.permissions.fix"),
			}
		}
		_ = f.Close()
	} else if !errors.Is(cfgErr, os.ErrNotExist) {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary.fail"),
			Evidence: cfgErr.Error(),
			Fix:      i18n.T(env.Lang, "doctor.home.permissions.fix"),
		}
	}

	if modeTooBroad(info) {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary.warn"),
			Evidence: fmt.Sprintf("mode %04o (expected 0700)", info.Mode().Perm()),
			Fix:      i18n.T(env.Lang, "doctor.home.permissions.fix"),
		}
	}

	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.home.permissions.summary"),
		Evidence: fmt.Sprintf("mode %04o; config readable", info.Mode().Perm()),
	}
}

func checkBuildLock(_ context.Context, env Env) Result {
	const id = "build.lock"
	if err := env.Lock.Validate(); err != nil {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.build.lock.summary.fail"),
			Evidence: err.Error(),
			Fix:      i18n.T(env.Lang, "doctor.build.lock.fix"),
		}
	}
	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.build.lock.summary", len(env.Lock.Components)),
		Evidence: fmt.Sprintf("schemaVersion=%d components=%d", env.Lock.SchemaVersion, len(env.Lock.Components)),
	}
}

// androidFix is the fix text of an Android check: where the locked emulator has no qualified archive for this
// host, installing cannot help, so every such hint says to use a phone or another computer. A lock without an
// Android SDK entry says nothing about the host, so the normal hint stays.
func (env Env) androidFix(id string) string {
	if env.Lock.AndroidSDK != nil && !EmulatorAvailable(env.Lock, env.GOOS, env.goarch) {
		return i18n.T(env.Lang, "doctor.android.noemulator.fix", env.GOOS, env.goarch)
	}
	return i18n.T(env.Lang, id)
}

func checkAndroidSDK(_ context.Context, env Env) Result {
	const id = "android.sdk"
	if !env.wantAndroid() {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.sdk.summary.na"),
			Evidence: "android platform not requested",
		}
	}
	sdk, ok := env.discoverSDKRoot()
	if !ok {
		ev := "no Android SDK directory found"
		if strings.TrimSpace(env.SDKRoot) != "" {
			ev = fmt.Sprintf("SDK root not found: %s", env.SDKRoot)
		}
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.sdk.summary.fail"),
			Evidence: ev,
			Fix:      env.androidFix("doctor.android.sdk.fix"),
		}
	}
	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.android.sdk.summary", sdk),
		Evidence: sdk,
	}
}

func checkAndroidADB(ctx context.Context, env Env) Result {
	const id = "android.adb"
	if !env.wantAndroid() {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.adb.summary.na"),
			Evidence: "android platform not requested",
		}
	}
	adbPath, ok := env.findADB()
	if !ok {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.adb.summary.fail"),
			Evidence: "adb binary not found",
			Fix:      i18n.T(env.Lang, "doctor.android.adb.fix"),
		}
	}
	stdout, stderr, err := env.Run.Run(ctx, adbPath, []string{"version"}, nil)
	if err != nil {
		ev := strings.TrimSpace(string(stderr))
		if ev == "" {
			ev = err.Error()
		}
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.adb.summary.fail"),
			Evidence: ev,
			Fix:      i18n.T(env.Lang, "doctor.android.adb.fix"),
		}
	}
	ver, line := parseADBVersion(string(stdout))
	if ver == "" {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.adb.summary.fail"),
			Evidence: "unrecognized adb version output: " + strings.TrimSpace(string(stdout)),
			Fix:      i18n.T(env.Lang, "doctor.android.adb.fix"),
		}
	}
	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.android.adb.summary", ver),
		Evidence: line,
	}
}

func parseADBVersion(out string) (ver, evidence string) {
	var bridgeVer, bridgeLine string
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if v, ok := strings.CutPrefix(line, "Version "); ok {
			v = strings.TrimSpace(v)
			if v != "" {
				return v, line
			}
		}
		if v, ok := strings.CutPrefix(line, "Android Debug Bridge version "); ok {
			v = strings.TrimSpace(v)
			if v != "" && bridgeVer == "" {
				bridgeVer = v
				bridgeLine = line
			}
		}
	}
	return bridgeVer, bridgeLine
}

func checkAndroidDevices(ctx context.Context, env Env) Result {
	const id = "android.devices"
	if !env.wantAndroid() {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.devices.summary.na"),
			Evidence: "android platform not requested",
		}
	}
	adbPath, ok := env.findADB()
	if !ok {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.devices.summary.na"),
			Evidence: "adb unavailable",
		}
	}
	adb := android.NewADB(adbPath, env.Run)
	devices, err := adb.Devices(ctx)
	if err != nil {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.devices.summary.fail"),
			Evidence: err.Error(),
			Fix:      i18n.T(env.Lang, "doctor.android.devices.fix"),
		}
	}
	if len(devices) == 0 {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.android.devices.summary.none"),
			Evidence: "0 devices attached",
			Fix:      i18n.T(env.Lang, "doctor.android.devices.fix"),
		}
	}

	var parts []string
	var unauthorized []string
	readyCount := 0
	for _, d := range devices {
		parts = append(parts, fmt.Sprintf("%s (%s)", d.ID, d.State))
		switch d.State {
		case "unauthorized":
			unauthorized = append(unauthorized, string(d.ID))
		case "device":
			readyCount++
		}
	}
	ev := strings.Join(parts, ", ")
	if len(unauthorized) > 0 {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.devices.summary.unauthorized"),
			Evidence: ev,
			Fix:      i18n.T(env.Lang, "doctor.android.devices.fix.unauthorized"),
		}
	}
	if readyCount == 0 {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.android.devices.summary.offline"),
			Evidence: ev,
			Fix:      i18n.T(env.Lang, "doctor.android.devices.fix"),
		}
	}
	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.android.devices.summary", readyCount),
		Evidence: ev,
	}
}

func checkAndroidEmulator(ctx context.Context, env Env) Result {
	const id = "android.emulator"
	if !env.wantAndroid() {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.emulator.summary.na"),
			Evidence: "android platform not requested",
		}
	}
	emuPath, ok := env.findEmulator()
	if !ok {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.emulator.summary.fail"),
			Evidence: "emulator binary not found",
			Fix:      env.androidFix("doctor.android.emulator.fix"),
		}
	}
	stdout, stderr, err := env.Run.Run(ctx, emuPath, []string{"-version"}, nil)
	if err != nil {
		ev := strings.TrimSpace(string(stderr))
		if ev == "" {
			ev = err.Error()
		}
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.emulator.summary.fail"),
			Evidence: ev,
			Fix:      env.androidFix("doctor.android.emulator.fix"),
		}
	}
	ver, line := parseEmulatorVersion(string(stdout))
	if ver == "" {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.emulator.summary.fail"),
			Evidence: "unrecognized emulator -version output: " + strings.TrimSpace(string(stdout)),
			Fix:      env.androidFix("doctor.android.emulator.fix"),
		}
	}
	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.android.emulator.summary", ver),
		Evidence: line,
	}
}

func parseEmulatorVersion(out string) (ver, evidence string) {
	const prefix = "android emulator version "
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		lower := strings.ToLower(line)
		if idx := strings.Index(lower, prefix); idx >= 0 {
			rest := strings.TrimSpace(line[idx+len(prefix):])
			fields := strings.Fields(rest)
			if len(fields) > 0 {
				return fields[0], line
			}
		}
	}
	return "", ""
}

func checkAndroidAVD(ctx context.Context, env Env) Result {
	const id = "android.avd"
	if !env.wantAndroid() {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.avd.summary.na"),
			Evidence: "android platform not requested",
		}
	}
	managed := managedAVDNames(env.Home)
	emuPath, ok := env.findEmulator()
	if !ok {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.avd.summary.na"),
			Evidence: "emulator unavailable",
		}
	}
	stdout, stderr, err := env.Run.Run(ctx, emuPath, []string{"-list-avds"}, nil)
	if err != nil {
		ev := strings.TrimSpace(string(stderr))
		if ev == "" {
			ev = err.Error()
		}
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.avd.summary.fail"),
			Evidence: ev,
			Fix:      env.androidFix("doctor.android.avd.fix"),
		}
	}
	avds := unionNames(parseAVDList(string(stdout)), managed)
	if len(avds) == 0 {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.android.avd.summary.warn"),
			Evidence: "0 AVDs found",
			Fix:      env.androidFix("doctor.android.avd.fix"),
		}
	}
	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.android.avd.summary", len(avds)),
		Evidence: strings.Join(avds, ", "),
	}
}

// managedAVDNames lists the base names of the *.ini files directly in <home>/android-sdk/avd, where WriteAVD
// puts the AVDs `doctor --fix` creates. A missing or unreadable directory adds nothing.
func managedAVDNames(home string) []string {
	if strings.TrimSpace(home) == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(home, "android-sdk", "avd"))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".ini" {
			continue
		}
		names = append(names, strings.TrimSuffix(e.Name(), ".ini"))
	}
	return names
}

func unionNames(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range append(append([]string{}, a...), b...) {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

func parseAVDList(out string) []string {
	var avds []string
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "INFO ") || strings.HasPrefix(line, "WARNING ") {
			continue
		}
		avds = append(avds, line)
	}
	return avds
}

func checkAndroidAcceleration(ctx context.Context, env Env) Result {
	const id = "android.acceleration"
	if !env.wantAndroid() {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.acceleration.summary.na"),
			Evidence: "android platform not requested",
		}
	}
	emuPath, ok := env.findEmulator()
	if !ok {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.acceleration.summary.na"),
			Evidence: "emulator unavailable",
		}
	}
	stdout, stderr, err := env.Run.Run(ctx, emuPath, []string{"-accel-check"}, nil)
	combined := strings.TrimSpace(string(stdout) + "\n" + string(stderr))
	usable, detail := parseAccelCheck(combined, err)
	if !usable {
		return Result{
			ID:        id,
			Status:    Fail,
			Summary:   i18n.T(env.Lang, "doctor.android.acceleration.summary.fail"),
			Evidence:  detail,
			Fix:       accelFix(env.Lang, env.GOOS),
			Automatic: false,
		}
	}
	return Result{
		ID:        id,
		Status:    Pass,
		Summary:   i18n.T(env.Lang, "doctor.android.acceleration.summary"),
		Evidence:  detail,
		Automatic: false,
	}
}

func parseAccelCheck(out string, runErr error) (usable bool, detail string) {
	var code *int
	var msgLines []string
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || line == "accel:" || line == "accel" {
			continue
		}
		if code == nil {
			if n, err := strconv.Atoi(line); err == nil {
				code = &n
				continue
			}
		}
		msgLines = append(msgLines, line)
	}
	detail = strings.Join(msgLines, "; ")
	if detail == "" {
		if runErr != nil {
			detail = runErr.Error()
		} else {
			detail = strings.TrimSpace(out)
		}
	}
	lower := strings.ToLower(detail)
	if runErr != nil {
		return false, detail
	}
	if strings.Contains(lower, "is installed and usable") {
		return true, detail
	}
	if code != nil && *code == 0 && !strings.Contains(lower, "not installed") && !strings.Contains(lower, "not usable") {
		return true, detail
	}
	return false, detail
}

func accelFix(lang i18n.Lang, goos string) string {
	switch goos {
	case "darwin":
		return i18n.T(lang, "doctor.android.acceleration.fix.darwin")
	case "linux":
		return i18n.T(lang, "doctor.android.acceleration.fix.linux")
	case "windows":
		return i18n.T(lang, "doctor.android.acceleration.fix.windows")
	default:
		return i18n.T(lang, "doctor.android.acceleration.fix")
	}
}

func checkAndroidBoot(ctx context.Context, env Env) Result {
	const id = "android.boot"
	if !env.wantAndroid() || strings.TrimSpace(env.Device) == "" {
		ev := "no --device specified"
		if !env.wantAndroid() {
			ev = "android platform not requested"
		}
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.boot.summary.na"),
			Evidence: ev,
		}
	}
	adbPath, ok := env.findADB()
	if !ok {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.boot.summary.na"),
			Evidence: "adb unavailable",
		}
	}
	adb := android.NewADB(adbPath, env.Run)
	val, err := adb.GetProp(ctx, env.Device, "sys.boot_completed")
	if err != nil {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.boot.summary.fail"),
			Evidence: err.Error(),
			Fix:      i18n.T(env.Lang, "doctor.android.boot.fix"),
		}
	}
	if val != "1" {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.boot.summary.fail"),
			Evidence: fmt.Sprintf("sys.boot_completed=%q", val),
			Fix:      i18n.T(env.Lang, "doctor.android.boot.fix"),
		}
	}
	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.android.boot.summary"),
		Evidence: "sys.boot_completed=1",
	}
}

func checkAndroidUIA2(ctx context.Context, env Env) Result {
	const id = "android.uia2"
	if !env.wantAndroid() || strings.TrimSpace(env.Device) == "" {
		ev := "no --device specified"
		if !env.wantAndroid() {
			ev = "android platform not requested"
		}
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.na"),
			Evidence: ev,
		}
	}
	adbPath, ok := env.findADB()
	if !ok {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.na"),
			Evidence: "adb unavailable",
		}
	}
	comp, hasComp := env.Lock.Component(uia2ComponentName)
	if !hasComp {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.err"),
			Evidence: "lock missing component " + uia2ComponentName,
			Fix:      i18n.T(env.Lang, "doctor.android.uia2.fix"),
		}
	}

	adb := android.NewADB(adbPath, env.Run)
	out, err := adb.Shell(ctx, env.Device, "dumpsys", "package", android.UIA2ServerPackage)
	if err != nil {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.err"),
			Evidence: err.Error(),
			Fix:      i18n.T(env.Lang, "doctor.android.uia2.fix"),
		}
	}
	installed := parseDumpsysVersionName(string(out))
	if installed == "" {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.warn"),
			Evidence: android.UIA2ServerPackage + " not installed",
			Fix:      i18n.T(env.Lang, "doctor.android.uia2.fix"),
		}
	}
	wantVer := strings.TrimPrefix(comp.Version, "v")
	gotVer := strings.TrimPrefix(installed, "v")
	if gotVer != wantVer {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.fail", comp.Version),
			Evidence: fmt.Sprintf("installed=%s locked=%s", installed, comp.Version),
			Fix:      i18n.T(env.Lang, "doctor.android.uia2.fix"),
		}
	}
	srvSigs := parseDumpsysSignatures(string(out))

	testOut, err := adb.Shell(ctx, env.Device, "dumpsys", "package", android.UIA2TestPackage)
	if err != nil {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.err"),
			Evidence: err.Error(),
			Fix:      i18n.T(env.Lang, "doctor.android.uia2.fix"),
		}
	}
	if !strings.Contains(string(testOut), "Package ["+android.UIA2TestPackage+"]") {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.test"),
			Evidence: android.UIA2TestPackage + " not installed",
			Fix:      i18n.T(env.Lang, "doctor.android.uia2.fix"),
		}
	}
	// The instrumentation APK may carry no versionName ("null"); only a
	// present, different one is a mismatch.
	if tv := parseDumpsysVersionName(string(testOut)); tv != "" && strings.TrimPrefix(tv, "v") != wantVer {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.fail", comp.Version),
			Evidence: fmt.Sprintf("%s installed=%s locked=%s", android.UIA2TestPackage, tv, comp.Version),
			Fix:      i18n.T(env.Lang, "doctor.android.uia2.fix"),
		}
	}
	// Both APKs ship signed by one key; differing signers mean a foreign build.
	testSigs := parseDumpsysSignatures(string(testOut))
	if len(srvSigs) > 0 && len(testSigs) > 0 && !slices.Equal(srvSigs, testSigs) {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.identity"),
			Evidence: fmt.Sprintf("signers server=%v test=%v", srvSigs, testSigs),
			Fix:      i18n.T(env.Lang, "doctor.android.uia2.fix"),
		}
	}
	// dumpsys prints only a short package-signature hash, never the SHA-256 of
	// the signing certificate the lock records, so identity cannot be proven
	// read-only: versions match, identity is unverified.
	return Result{
		ID:       id,
		Status:   Warn,
		Summary:  i18n.T(env.Lang, "doctor.android.uia2.summary.unverified"),
		Evidence: fmt.Sprintf("versionName=%s signers=%v (lock signingCertSha256 not comparable)", installed, srvSigs),
	}
}

// parseDumpsysSignatures returns the sorted signer tokens from the
// "signatures=PackageSignatures{... signatures:[a, b], ...}" line.
func parseDumpsysSignatures(out string) []string {
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "signatures=PackageSignatures{") {
			continue
		}
		_, rest, ok := strings.Cut(line, "signatures:[")
		if !ok {
			continue
		}
		list, _, ok := strings.Cut(rest, "]")
		if !ok {
			continue
		}
		var sigs []string
		for _, t := range strings.Split(list, ",") {
			if t = strings.TrimSpace(t); t != "" {
				sigs = append(sigs, t)
			}
		}
		slices.Sort(sigs)
		return sigs
	}
	return nil
}

func parseDumpsysVersionName(out string) string {
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if v, ok := strings.CutPrefix(line, "versionName="); ok {
			v = strings.TrimSpace(v)
			if v != "" && v != "null" {
				return v
			}
		}
	}
	return ""
}

func checkAndroidIME(ctx context.Context, env Env) Result {
	const id = "android.ime"
	if !env.wantAndroid() || strings.TrimSpace(env.Device) == "" {
		ev := "no --device specified"
		if !env.wantAndroid() {
			ev = "android platform not requested"
		}
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.ime.summary.na"),
			Evidence: ev,
		}
	}
	adbPath, ok := env.findADB()
	if !ok {
		return Result{
			ID:       id,
			Status:   NotApplicable,
			Summary:  i18n.T(env.Lang, "doctor.android.ime.summary.na"),
			Evidence: "adb unavailable",
		}
	}

	adb := android.NewADB(adbPath, env.Run)
	out, err := adb.Shell(ctx, env.Device, "ime", "list", "-a", "-s")
	if err != nil {
		return Result{
			ID:       id,
			Status:   Fail,
			Summary:  i18n.T(env.Lang, "doctor.android.ime.summary.fail"),
			Evidence: err.Error(),
			Fix:      i18n.T(env.Lang, "doctor.android.ime.fix"),
		}
	}
	installed := hasFahisIME(string(out))

	if leftovers := findIMERecoveryRecords(env.Home, env.Device); len(leftovers) > 0 {
		ev := fmt.Sprintf("recovery record(s): %s; installed=%t", strings.Join(leftovers, ", "), installed)
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.android.ime.summary.recovery"),
			Evidence: ev,
			Fix:      i18n.T(env.Lang, "doctor.android.ime.fix.recovery"),
		}
	}

	if !installed {
		return Result{
			ID:       id,
			Status:   Warn,
			Summary:  i18n.T(env.Lang, "doctor.android.ime.summary.missing"),
			Evidence: android.IMEPackage + " not listed in ime list",
			Fix:      i18n.T(env.Lang, "doctor.android.ime.fix"),
		}
	}

	return Result{
		ID:       id,
		Status:   Pass,
		Summary:  i18n.T(env.Lang, "doctor.android.ime.summary"),
		Evidence: android.IMEService,
	}
}

func hasFahisIME(out string) bool {
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if line == android.IMEService || strings.HasPrefix(line, android.IMEPackage+"/") {
			return true
		}
	}
	return false
}

func findIMERecoveryRecords(home, serial string) []string {
	if strings.TrimSpace(home) == "" || strings.TrimSpace(serial) == "" {
		return nil
	}
	dir := filepath.Join(home, "ime-recovery")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	prefix := escapeIMESerial(serial) + "-u"
	var found []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".json") {
			found = append(found, name)
		}
	}
	slices.Sort(found)
	return found
}

func escapeIMESerial(serial string) string {
	b := make([]byte, 0, len(serial))
	for i := 0; i < len(serial); i++ {
		c := serial[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b = append(b, c)
		} else {
			b = append(b, fmt.Sprintf("%%%02X", c)...)
		}
	}
	return string(b)
}

func checkWorkerTLS(_ context.Context, env Env) Result {
	const id = "worker.tls"
	return Result{
		ID:       id,
		Status:   NotApplicable,
		Summary:  i18n.T(env.Lang, "doctor.worker.tls.summary"),
		Evidence: "no worker configured",
	}
}
