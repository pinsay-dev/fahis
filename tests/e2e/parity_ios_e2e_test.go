//go:build e2e && darwin

package e2e

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/target"
)

// iosParityEnv is the setup of TestParityIOS: the native demo only (no Flutter build), a copy of the parity-ios
// fixtures whose photo is unique per run, and one target on a fahis-* simulator.
type iosParityEnv struct {
	home, fixtures, sim, udid string
	cfg                       config.Config
	lock                      buildinfo.Lock
	opener                    target.Opener
}

func newIOSParityEnv(t *testing.T) *iosParityEnv {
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
	if !strings.HasPrefix(sim, "fahis-") {
		t.Fatalf("FAHIS_E2E_IOS_SIM=%q: only simulators named fahis-* may be used", sim)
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
		t.Fatalf("WebDriverAgent is not built in %s: run `fahis doctor --fix --platform ios --device %s` first", wdaCache, sim)
	}

	root := repoRoot(t)
	nativeDir := filepath.Join(root, "examples", "demo-native-ios")
	nativeApp := filepath.Join(nativeDir, "build", "DemoNativeIOS.app")
	iosBuildIfMissing(ctx, t, nativeApp, root, "sh", filepath.Join(nativeDir, "build.sh"))
	iosSimctl(ctx, t, "install", udid, nativeApp)
	// The demo asks for no photos permission itself: put photos and camera back to "not asked" afterwards.
	t.Cleanup(func() {
		_ = iosSimctlQuiet("privacy", udid, "reset", "photos", iosNativeBundle)
		_ = iosSimctlQuiet("privacy", udid, "reset", "camera", iosNativeBundle)
		_ = iosSimctlQuiet("terminate", udid, iosNativeBundle)
	})

	fixtures := filepath.Join(t.TempDir(), "parity-ios")
	iosCopyTree(t, filepath.Join(root, "tests", "e2e", "testdata", "parity-ios"), fixtures)
	iosUniquePNG(t, filepath.Join(fixtures, "media", "one.png"))

	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Defaults()
	cfg.ArtifactsDir = filepath.Join(t.TempDir(), ".fahis", "artifacts")
	cfg.Targets = map[string]config.Target{iosTargetName: {Platform: "ios", Device: sim, App: iosNativeBundle}}
	cfg.AllowedApps = []string{iosNativeBundle}
	t.Cleanup(func() { _ = target.ShutdownApple() })
	return &iosParityEnv{
		home: home, fixtures: fixtures, sim: sim, udid: udid, cfg: cfg, lock: lock,
		opener: target.Routed{Local: target.ByPlatform{Android: target.Android{}, Apple: target.Apple{}}},
	}
}

func iosSimctlQuiet(args ...string) error {
	return exec.Command("xcrun", append([]string{"simctl"}, args...)...).Run()
}

func iosCopyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.Walk(from, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(to, rel)
		if info.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// iosUniquePNG writes a small PNG with a random colour, so the photo library cannot treat it as a duplicate of
// one an earlier run added.
func iosUniquePNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	c := color.RGBA{uint8(rand.Intn(256)), uint8(rand.Intn(256)), uint8(rand.Intn(256)), 255}
	for x := 0; x < 16; x++ {
		for y := 0; y < 16; y++ {
			img.Set(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// run replays one fixture once (no retries) and returns its result; it never judges it.
func (e *iosParityEnv) run(ctx context.Context, t *testing.T, name string) runner.TestResult {
	t.Helper()
	_ = iosSimctlQuiet("terminate", e.udid, iosNativeBundle)
	res, err := runner.Run(ctx, []string{filepath.Join(e.fixtures, name)}, runner.Options{
		Config: e.cfg, Opener: e.opener, Targets: []string{iosTargetName}, Timeout: 5 * time.Minute,
		Home: e.home, Lock: e.lock, Log: io.Discard,
	})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if len(res.Tests) != 1 || len(res.Tests[0].Attempts) != 1 {
		t.Fatalf("%s: %d tests", name, len(res.Tests))
	}
	return res.Tests[0]
}

func iosDump(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

func iosStep(t *testing.T, tr runner.TestResult, id string) runner.StepResult {
	t.Helper()
	for _, s := range tr.Attempts[0].Steps {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no step %q in\n%s", id, iosDump(tr.Attempts[0].Steps))
	return runner.StepResult{}
}

func iosMustPass(t *testing.T, tr runner.TestResult) {
	t.Helper()
	if tr.Result != runner.Passed {
		t.Fatalf("result=%s\n%s", tr.Result, iosDump(tr.Attempts[0]))
	}
}

// iosFirstFailed is the first failed step of the only attempt.
func iosFirstFailed(t *testing.T, tr runner.TestResult) runner.StepResult {
	t.Helper()
	if tr.Result != runner.Failed {
		t.Fatalf("result=%s, want failed\n%s", tr.Result, iosDump(tr.Attempts[0]))
	}
	for _, s := range tr.Attempts[0].Steps {
		if s.Status == runner.StepFailed && !s.Cleanup {
			return s
		}
	}
	t.Fatalf("failed with no failed step\n%s", iosDump(tr.Attempts[0]))
	return runner.StepResult{}
}

// TestParityIOS is the live proof of the matching, digits, new actions, control flow and swipe-until work on an
// iOS simulator (T311): the Parity screen of the native demo, one YAML file per feature.
func TestParityIOS(t *testing.T) {
	e := newIOSParityEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()

	t.Run("matching", func(t *testing.T) { iosMustPass(t, e.run(ctx, t, "matching.fahis.yaml")) })
	t.Run("digits", func(t *testing.T) { iosMustPass(t, e.run(ctx, t, "digits.fahis.yaml")) })
	t.Run("digits-fail", func(t *testing.T) {
		s := iosFirstFailed(t, e.run(ctx, t, "digits-fail.fahis.yaml"))
		if s.ID != "version-arabic-indic" || s.ErrorCode != string(errcode.AssertionFailed) ||
			!strings.Contains(s.Message, "U+0031 DIGIT ONE") {
			t.Fatalf("want ASSERTION_FAILED naming U+0031 DIGIT ONE at version-arabic-indic, got\n%s", iosDump(s))
		}
	})
	t.Run("actions", func(t *testing.T) { iosMustPass(t, e.run(ctx, t, "actions.fahis.yaml")) })
	t.Run("flow", func(t *testing.T) {
		tr := e.run(ctx, t, "flow.fahis.yaml")
		iosMustPass(t, tr)
		if s := iosStep(t, tr, "banner-not-yet"); s.Status != runner.StepSkipped || s.Reason != "when_false" {
			t.Errorf("banner-not-yet: %s", iosDump(s))
		}
		if s := iosStep(t, tr, "banner-now"); s.Status != runner.StepPassed {
			t.Errorf("banner-now: %s", iosDump(s))
		}
		if s := iosStep(t, tr, "until-three"); s.Status != runner.StepPassed || s.Iterations != 3 || s.StopReason != "while_false" {
			t.Errorf("until-three: want 3 iterations, stop while_false: %s", iosDump(s))
		}
		if s := iosStep(t, tr, "cancel-if-shown"); s.Status != runner.StepSkipped || s.Reason != "absent" {
			t.Errorf("cancel-if-shown: %s", iosDump(s))
		}
		if s := iosStep(t, tr, "remember-counter"); s.Value == "" {
			t.Errorf("remember-counter captured nothing: %s", iosDump(s))
		}
	})
	t.Run("swipe", func(t *testing.T) {
		tr := e.run(ctx, t, "swipe.fahis.yaml")
		iosMustPass(t, tr)
		for _, id := range []string{"chips-to-20", "rows-to-end"} {
			if s := iosStep(t, tr, id); s.Iterations < 1 {
				t.Errorf("%s: want at least 1 swipe: %s", id, iosDump(s))
			}
		}
	})
	t.Run("swipe-end", func(t *testing.T) {
		s := iosFirstFailed(t, e.run(ctx, t, "swipe-end.fahis.yaml"))
		if s.ID != "chips-to-nowhere" || s.ErrorCode != string(errcode.ElementNotFound) ||
			!strings.Contains(s.Message, "reached the end") || s.Iterations < 1 || s.Iterations >= 30 {
			t.Fatalf("want ELEMENT_NOT_FOUND \"reached the end\" in fewer than 30 swipes, got\n%s", iosDump(s))
		}
	})
	// The iOS side of the Android suggestions-popup check: the edit menu a long press opens is the app's own.
	t.Run("edit-menu", func(t *testing.T) { iosMustPass(t, e.run(ctx, t, "edit-menu.fahis.yaml")) })
	t.Run("unsupported", func(t *testing.T) {
		s := iosFirstFailed(t, e.run(ctx, t, "unsupported.fahis.yaml"))
		if s.ID != "clear-state" || s.ErrorCode != string(errcode.UnsupportedCapability) {
			t.Fatalf("want UNSUPPORTED_CAPABILITY at clear-state, got\n%s", iosDump(s))
		}
	})
	t.Run("picker", func(t *testing.T) { iosMustPass(t, e.run(ctx, t, "picker.fahis.yaml")) })
	t.Run("deep", func(t *testing.T) { iosMustPass(t, e.run(ctx, t, "deep.fahis.yaml")) })
	t.Run("permissions", func(t *testing.T) { iosMustPass(t, e.run(ctx, t, "permissions.fahis.yaml")) })
}
