//go:build e2e && darwin

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	fahismcp "github.com/pinsay-dev/fahis/internal/mcp"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/target"
)

const (
	iosNativeBundle  = "dev.pinsay.fahis.demo.nativeios"
	iosFlutterBundle = "dev.pinsay.fahis.demo"
	iosTargetName    = "iphone"
)

// iosEnv is the shared setup of the iOS tests: a Fahis home whose WebDriverAgent cache is the shared one, the
// simulator and a config with one target.
type iosEnv struct {
	home    string
	project string
	sim     string
	udid    string
	cfg     config.Config
	lock    buildinfo.Lock
	opener  target.Opener
}

func iosSimctl(ctx context.Context, t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(ctx, "xcrun", append([]string{"simctl"}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("xcrun simctl %s: %v\n%s", strings.Join(args, " "), err, errb.String())
	}
	return out.String()
}

// iosSimUDID returns the UDID of the booted simulator named sim; a simulator that is not named fahis-* is a
// test bug, one that is not booted skips the test.
func iosSimUDID(ctx context.Context, t *testing.T, sim string) string {
	t.Helper()
	if !strings.HasPrefix(sim, "fahis-") {
		t.Fatalf("FAHIS_E2E_IOS_SIM=%q: only simulators named fahis-* may be used", sim)
	}
	var list struct {
		Devices map[string][]struct {
			Name, UDID, State string
		} `json:"devices"`
	}
	if err := json.Unmarshal([]byte(iosSimctl(ctx, t, "list", "devices", "-j")), &list); err != nil {
		t.Fatal(err)
	}
	for _, ds := range list.Devices {
		for _, d := range ds {
			if d.Name != sim {
				continue
			}
			if d.State != "Booted" {
				t.Skipf("simulator %s is %s: boot it with `xcrun simctl boot %s`", sim, d.State, sim)
			}
			return d.UDID
		}
	}
	t.Skipf("no simulator named %s: create it with `xcrun simctl create %s <device type> <runtime>` and boot it", sim, sim)
	return ""
}

func iosBuildIfMissing(ctx context.Context, t *testing.T, app, dir string, name string, args ...string) {
	t.Helper()
	if _, err := os.Stat(app); err == nil {
		return
	}
	start := time.Now()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	t.Logf("built %s in %s", app, time.Since(start).Round(time.Second))
}

// wdaReady reports whether the cache root (<FAHIS_HOME>/cache, holding wda/<version>) has the locked WebDriverAgent
// source, verified, with its iOS build.
func wdaReady(cache string) bool {
	if _, err := apple.VerifiedWDASource(cache, apple.WDASource); err != nil {
		return false
	}
	dd := apple.WDADerivedData(cache, apple.WDASource, driver.IOS)
	return apple.WDABuild{DerivedData: dd}.Built(driver.IOS)
}

func TestWDAReady(t *testing.T) {
	ver := apple.WDASource.Version
	// cacheRoot builds the layout newIOSEnv uses: a cache root whose wda entry is a symlink to a separate WDA cache dir.
	// Files are written through the symlink, at <wda cache>/<rel>; wdaReady gets the cache root.
	cacheRoot := func() string {
		wda, cache := t.TempDir(), t.TempDir()
		if err := os.Symlink(wda, filepath.Join(cache, "wda")); err != nil {
			t.Fatal(err)
		}
		return cache
	}
	write := func(cache, rel, body string) {
		p := filepath.Join(cache, "wda", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	xctestrun := filepath.Join(ver, "dd-ios", "Build", "Products", "WebDriverAgentRunner_iphonesimulator27.2-arm64.xctestrun")

	partial := cacheRoot()
	write(partial, filepath.Join(ver, "dd-ios", "x"), "x")
	if wdaReady(partial) {
		t.Error("dd-ios without an xctestrun reported ready")
	}

	old := cacheRoot()
	write(old, filepath.Join("0.0.0-old", "dd-ios", "Build", "Products", "WebDriverAgentRunner_iphonesimulator1.xctestrun"), "x")
	write(old, filepath.Join("0.0.0-old", ".verified"), apple.WDASource.SHA256+"\n")
	if wdaReady(old) {
		t.Error("an old version dir reported ready")
	}

	ok := cacheRoot()
	write(ok, filepath.Join(ver, ".verified"), apple.WDASource.SHA256+"\n")
	if err := os.MkdirAll(filepath.Join(ok, "wda", ver, "package", "WebDriverAgent.xcodeproj"), 0o755); err != nil {
		t.Fatal(err)
	}
	if wdaReady(ok) {
		t.Error("verified source without a build reported ready")
	}
	write(ok, xctestrun, "x")
	if !wdaReady(ok) {
		t.Error("verified source with an xctestrun reported not ready")
	}
	// The WDA cache dir itself (one level too deep) is not a cache root.
	if wda, err := filepath.EvalSymlinks(filepath.Join(ok, "wda")); err != nil || wdaReady(wda) {
		t.Errorf("the wda dir itself reported ready (%v)", err)
	}
}

// newIOSEnv prepares the simulator, WebDriverAgent cache, demo apps and config. bundle is the app the target
// launches; both demos are installed.
func newIOSEnv(t *testing.T, bundle string) *iosEnv {
	t.Helper()
	if os.Getenv("FAHIS_IOS_E2E") != "1" {
		t.Skip("set FAHIS_IOS_E2E=1 to run against an iOS simulator")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()
	sim := os.Getenv("FAHIS_E2E_IOS_SIM")
	if sim == "" {
		sim = "fahis-ios-27-2"
	}
	udid := iosSimUDID(ctx, t, sim)

	userHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	wdaCache := os.Getenv("FAHIS_E2E_WDA_CACHE")
	if wdaCache == "" {
		wdaCache = filepath.Join(userHome, ".fahis", "cache", "wda")
	}
	if err := os.MkdirAll(wdaCache, 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(wdaCache, filepath.Join(home, "cache", "wda")); err != nil {
		t.Fatalf("symlink wda cache: %v", err)
	}
	if !wdaReady(filepath.Join(home, "cache")) {
		start := time.Now()
		cmd := exec.CommandContext(ctx, "go", "run", "./cmd/fahis", "doctor", "--fix", "--platform", "ios", "--device", sim)
		cmd.Dir = repoRoot(t)
		cmd.Env = append(os.Environ(), "FAHIS_HOME="+home)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("fahis doctor --fix --platform ios: %v\n%s", err, out)
		}
		t.Logf("built WebDriverAgent into %s in %s", wdaCache, time.Since(start).Round(time.Second))
	}

	root := repoRoot(t)
	nativeDir := filepath.Join(root, "examples", "demo-native-ios")
	nativeApp := filepath.Join(nativeDir, "build", "DemoNativeIOS.app")
	iosBuildIfMissing(ctx, t, nativeApp, root, "sh", filepath.Join(nativeDir, "build.sh"))
	flutterDir := filepath.Join(root, "examples", "demo-app")
	flutterApp := filepath.Join(flutterDir, "build", "ios", "iphonesimulator", "Runner.app")
	iosBuildIfMissing(ctx, t, flutterApp, flutterDir, "flutter", "build", "ios", "--simulator", "--debug")
	for _, app := range []string{nativeApp, flutterApp} {
		iosSimctl(ctx, t, "install", udid, app)
	}

	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	cfg := config.Defaults()
	cfg.ArtifactsDir = filepath.Join(project, ".fahis", "artifacts")
	cfg.Targets = map[string]config.Target{iosTargetName: {Platform: "ios", Device: sim, App: bundle}}
	cfg.AllowedApps = []string{iosNativeBundle, iosFlutterBundle}
	cfg.AllowedSecretEnv = []string{demoPasswordEnv}
	t.Setenv(demoPasswordEnv, dummyPassword)

	t.Cleanup(func() { _ = target.ShutdownApple() })
	return &iosEnv{
		home: home, project: project, sim: sim, udid: udid, cfg: cfg, lock: lock,
		opener: target.Routed{Local: target.ByPlatform{Android: target.Android{}, Apple: target.Apple{}}},
	}
}

func (e *iosEnv) terminate(ctx context.Context, t *testing.T, bundle string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, "xcrun", "simctl", "terminate", e.udid, bundle)
	_ = cmd.Run() // not running is fine
}

// runYAML replays file once and requires a clean pass.
func (e *iosEnv) runYAML(ctx context.Context, t *testing.T, file, label string) {
	t.Helper()
	res, err := runner.Run(ctx, []string{file}, runner.Options{
		Config: e.cfg, Opener: e.opener, Targets: []string{iosTargetName}, Timeout: 2 * time.Minute,
		Home: e.home, Lock: e.lock, Log: io.Discard,
	})
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	if len(res.Tests) != 1 {
		t.Fatalf("%s: %d tests", label, len(res.Tests))
	}
	tr := res.Tests[0]
	if tr.Result != runner.Passed || res.ExitCode != 0 {
		out, _ := json.MarshalIndent(res, "", "  ")
		t.Fatalf("%s: result=%s exit=%d\n%s", label, tr.Result, res.ExitCode, out)
	}
	if tr.RequiredAssertionsExecuted < 1 || len(tr.Attempts) != 1 {
		t.Fatalf("%s: required assertions=%d attempts=%d", label, tr.RequiredAssertionsExecuted, len(tr.Attempts))
	}
	t.Logf("%s: passed in %d ms", label, res.DurationMs)
}

func iosFixture(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "tests", "e2e", "testdata", "ios", name)
}

func TestIOSRunNativeDemo(t *testing.T) {
	env := newIOSEnv(t, iosNativeBundle)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	file := iosFixture(t, "native-login.fahis.yaml")
	for i := 1; i <= 2; i++ {
		env.terminate(ctx, t, iosNativeBundle)
		env.runYAML(ctx, t, file, "native run "+string(rune('0'+i)))
	}
}

func TestIOSRunFlutterDemo(t *testing.T) {
	env := newIOSEnv(t, iosFlutterBundle)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	file := iosFixture(t, "flutter-unicode.fahis.yaml")
	for i := 1; i <= 2; i++ {
		env.terminate(ctx, t, iosFlutterBundle)
		env.runYAML(ctx, t, file, "flutter run "+string(rune('0'+i)))
	}
}

// TestIOSReplayExportedFlutter is TestReplayExportedFlutterLogin on an iOS simulator: explore the Flutter demo
// through the MCP server, export the session, replay it twice with no network.
func TestIOSReplayExportedFlutter(t *testing.T) {
	env := newIOSEnv(t, iosFlutterBundle)
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	t.Setenv("https_proxy", "http://127.0.0.1:9")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	env.terminate(ctx, t, iosFlutterBundle)
	srv, err := fahismcp.New(fahismcp.Config{
		Config: env.cfg, Opener: env.opener, Home: env.home, Lock: env.lock, ProjectRoot: env.project, Logger: io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent := newMCPAgent(t, ctx, srv)

	started := agent.call("start_session", map[string]any{"requestId": agent.reqID("start"), "target": iosTargetName, "launch": true})
	sid := started["sessionId"].(string)

	agent.actOn(sid, "nav-unicode", byID("nav-unicode"), map[string]any{"op": "tap"})
	agent.screenRef(sid, "unicode-input", 15*time.Second)
	agent.actOn(sid, "unicode-input", byID("unicode-input"), map[string]any{"op": "fill", "replace": true, "text": "مرحبا بالعالم 123"})
	agent.call("wait_for", map[string]any{"sessionId": sid, "timeoutMs": 15000, "stableForMs": 300,
		"predicate": map[string]any{"kind": "visible", "selector": map[string]any{"accessibilityId": "unicode-echo"}}})
	agent.call("assert_state", map[string]any{"sessionId": sid,
		"predicate": map[string]any{"kind": "text", "expected": "مرحبا بالعالم 123",
			"selector": map[string]any{"accessibilityId": "unicode-echo"}}})

	if err := os.MkdirAll(filepath.Join(env.project, "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(env.project, "tests", "ios-flutter-unicode.fahis.yaml")
	saved := agent.call("save_test", map[string]any{"sessionId": sid, "requestId": agent.reqID("save"),
		"path": file, "name": "iOS Flutter demo unicode"})
	if saved["status"] != "validated" {
		t.Fatalf("the exported test is %v, want validated; warnings: %v", saved["status"], saved["warnings"])
	}
	agent.call("end_session", map[string]any{"sessionId": sid})
	yaml, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("exported test:\n%s", yaml)

	for i := 1; i <= 2; i++ {
		env.terminate(ctx, t, iosFlutterBundle)
		env.runYAML(ctx, t, file, "replay "+string(rune('0'+i)))
	}
}

// TestIOSFahisRunBinary runs the built `fahis run` binary against the simulator.
func TestIOSFahisRunBinary(t *testing.T) {
	env := newIOSEnv(t, iosNativeBundle)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	bin := filepath.Join(t.TempDir(), "fahis")
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/fahis")
	build.Dir = repoRoot(t)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	raw, err := json.MarshalIndent(env.cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.project, "fahis.config.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(env.project, "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	yaml, err := os.ReadFile(iosFixture(t, "native-login.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.project, "tests", "native-login.fahis.yaml"), yaml, 0o644); err != nil {
		t.Fatal(err)
	}

	env.terminate(ctx, t, iosNativeBundle)
	start := time.Now()
	cmd := exec.CommandContext(ctx, bin, "run", "tests/native-login.fahis.yaml", "--target", iosTargetName)
	cmd.Dir = env.project
	cmd.Env = append(os.Environ(), "FAHIS_HOME="+env.home)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	t.Logf("fahis run took %s\nstdout:\n%s\nstderr:\n%s", time.Since(start).Round(time.Millisecond), stdout.String(), stderr.String())
	if err != nil {
		t.Fatalf("fahis run: %v", err)
	}
	if !strings.Contains(stdout.String(), "1 passed") {
		t.Fatalf("stdout has no \"1 passed\"")
	}
}
