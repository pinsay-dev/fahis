//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testsupport/avdguard"
)

const (
	paritySerialEnv   = "FAHIS_E2E_ANDROID_SERIAL"
	paritySerial      = "emulator-5580"
	parityMediaDevDir = "/sdcard/Pictures/Fahis"
)

// parityStep returns the step with the given id of the test's last attempt, failing the test when it is absent.
func parityStep(t *testing.T, tr runner.TestResult, id string) runner.StepResult {
	t.Helper()
	if len(tr.Attempts) == 0 {
		t.Fatalf("no attempts")
	}
	for _, s := range tr.Attempts[len(tr.Attempts)-1].Steps {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("step %q not in the result", id)
	return runner.StepResult{}
}

func parityDump(tr runner.TestResult) string {
	out, _ := json.MarshalIndent(tr, "", "  ")
	return string(out)
}

// TestParityAndroid runs the parity flows (T309) live on emulator-5580: Arabic matching, digits, the new actions,
// control flow and swipe until. Run it under /tmp/fahis-5580.lock.
func TestParityAndroid(t *testing.T) {
	serial := strings.TrimSpace(os.Getenv(paritySerialEnv))
	if serial == "" {
		t.Skipf("%s not set", paritySerialEnv)
	}
	if serial != paritySerial {
		t.Fatalf("%s=%q: the parity flows run on %s only", paritySerialEnv, serial, paritySerial)
	}
	adb, userHome := setupADB(t)
	avdguard.RequireSerial(t, adb.Path, serial) // refuses Pixel_8 and every AVD off the allowlist
	imeSrc := imeAPK(t)
	root := repoRoot(t)

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()

	// The demo APK: build it when missing, then install it (the other e2e tests expect it installed).
	apk := filepath.Join(root, "examples", "demo-native-android", "build", "fahis-native-demo.apk")
	if _, err := os.Stat(apk); err != nil {
		if out, err := exec.CommandContext(ctx, "sh", filepath.Join(root, "examples", "demo-native-android", "build.sh")).CombinedOutput(); err != nil {
			t.Fatalf("build the demo: %v\n%s", err, out)
		}
	}
	if err := adb.Install(ctx, serial, apk, true, false); err != nil {
		// A demo signed by another debug key cannot be updated in place: uninstall it (the demo only) and retry.
		t.Logf("install -r failed (%v): uninstalling %s and installing again", err, nativeDemoPkg)
		if _, uerr := adb.Shell(ctx, serial, "pm", "uninstall", nativeDemoPkg); uerr != nil {
			t.Logf("uninstall: %v", uerr)
		}
		if err := adb.Install(ctx, serial, apk, false, false); err != nil {
			t.Fatalf("install demo: %v", err)
		}
	}

	// add_media pushes into /sdcard/Pictures/Fahis: it must be ours alone, and is removed (with a scan for the
	// deleted path, so MediaStore forgets it) whatever happens, so the benchmark's photo picker is unchanged.
	if out, err := adb.Shell(ctx, serial, "ls", parityMediaDevDir); err == nil && strings.TrimSpace(string(out)) != "" {
		t.Fatalf("%s already holds files (%q): not ours to delete", parityMediaDevDir, strings.TrimSpace(string(out)))
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_, _ = adb.Shell(c, serial, "rm", "-rf", parityMediaDevDir)
		_, _ = adb.Shell(c, serial, "am", "broadcast", "-a", "android.intent.action.MEDIA_SCANNER_SCAN_FILE",
			"-d", "file://"+parityMediaDevDir+"/one.png")
		_, _ = adb.Shell(c, serial, "am", "broadcast", "-a", "android.intent.action.MEDIA_SCANNER_SCAN_FILE",
			"-d", "file://"+parityMediaDevDir)
	})

	fahisHome := t.TempDir()
	cacheDir := uia2CacheDir(t, userHome)
	if err := os.Symlink(cacheDir, filepath.Join(fahisHome, "cache")); err != nil {
		t.Fatalf("symlink cache: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(cacheDir, "ime"), 0o755); err != nil {
		t.Fatal(err)
	}
	imeData, err := os.ReadFile(imeSrc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target.DefaultIMEAPK(fahisHome), imeData, 0o644); err != nil {
		t.Fatal(err)
	}
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	cfg := config.Defaults()
	cfg.ArtifactsDir = filepath.Join(project, ".fahis", "artifacts")
	cfg.Targets = map[string]config.Target{"demo": {Platform: "android", Device: serial, App: nativeDemoPkg}}
	cfg.AllowedApps = []string{nativeDemoPkg}
	cfg.AllowedSecretEnv = []string{"FAHIS_E2E_LAUNCH_TOKEN"}

	runRes := func(t *testing.T, file string) *runner.RunResult {
		t.Helper()
		if _, err := adb.Shell(ctx, serial, "am", "force-stop", nativeDemoPkg); err != nil {
			t.Fatalf("force-stop: %v", err)
		}
		res, err := runner.Run(ctx, []string{filepath.Join(root, "tests", "e2e", "testdata", "parity", file)}, runner.Options{
			Config: cfg, Opener: target.Android{}, Targets: []string{"demo"}, Timeout: 3 * time.Minute,
			Home: fahisHome, Lock: lock, Log: io.Discard, RunsDir: filepath.Join(project, "runs"),
		})
		if err != nil {
			t.Fatalf("run %s: %v", file, err)
		}
		if len(res.Tests) != 1 {
			t.Fatalf("run %s: %d tests", file, len(res.Tests))
		}
		return res
	}
	run := func(t *testing.T, file string) runner.TestResult {
		t.Helper()
		return runRes(t, file).Tests[0]
	}
	mustPass := func(t *testing.T, file string) runner.TestResult {
		t.Helper()
		tr := run(t, file)
		if tr.Result != runner.Passed {
			t.Fatalf("%s: result %s, want passed\n%s", file, tr.Result, parityDump(tr))
		}
		return tr
	}
	mustFail := func(t *testing.T, file, step, code string) runner.StepResult {
		t.Helper()
		tr := run(t, file)
		if tr.Result != runner.Failed {
			t.Fatalf("%s: result %s, want failed\n%s", file, tr.Result, parityDump(tr))
		}
		s := parityStep(t, tr, step)
		if s.Status != runner.StepFailed || s.ErrorCode != code {
			t.Fatalf("%s: step %s is %s %s, want failed %s\n%s", file, step, s.Status, s.ErrorCode, code, parityDump(tr))
		}
		return s
	}

	t.Run("matching", func(t *testing.T) { mustPass(t, "matching.fahis.yaml") })

	t.Run("digits", func(t *testing.T) { mustPass(t, "digits.fahis.yaml") })

	t.Run("digits-fail", func(t *testing.T) {
		s := mustFail(t, "digits-fail.fahis.yaml", "version-arabic-indic", "ASSERTION_FAILED")
		text := s.Message
		if s.Check != nil {
			text += "\n" + s.Check.Detail
		}
		if !strings.Contains(text, "U+0031 DIGIT ONE") {
			t.Fatalf("failure does not name U+0031 DIGIT ONE: %q", text)
		}
	})

	t.Run("actions", func(t *testing.T) { mustPass(t, "actions.fahis.yaml") })

	// launch with arguments (T424): intent extras of every kind reach a fresh launcher activity, and the secret
	// argument's value is in no file the run wrote.
	t.Run("launch-arguments", func(t *testing.T) {
		const token = "s3cr3t-launch-T424"
		t.Setenv("FAHIS_E2E_LAUNCH_TOKEN", token)
		res := runRes(t, "launch-args.fahis.yaml")
		if tr := res.Tests[0]; tr.Result != runner.Passed {
			t.Fatalf("launch-args.fahis.yaml: result %s, want passed\n%s", tr.Result, parityDump(tr))
		}
		dir := filepath.Join(project, "runs", res.RunID)
		written, err := reporter.Write(dir, res, []string{"json"}, reporter.RenderOptions{LoadArtifact: reporter.RunDirLoader(dir)})
		if err != nil {
			t.Fatalf("write reports: %v", err)
		}
		if len(written) == 0 || filepath.Base(written[0]) != "run.json" {
			t.Fatalf("reports written = %v, want run.json first", written)
		}
		scanned, sawRunJSON := 0, false
		err = filepath.WalkDir(project, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			scanned++
			if path == written[0] {
				sawRunJSON = true
			}
			if strings.Contains(string(data), token) {
				t.Errorf("%s holds the secret launch argument", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !sawRunJSON {
			t.Fatalf("the scan of %d files did not read %s", scanned, written[0])
		}
	})

	t.Run("flow", func(t *testing.T) {
		tr := mustPass(t, "flow.fahis.yaml")
		if s := parityStep(t, tr, "banner-not-yet"); s.Status != runner.StepSkipped || s.Reason != "when_false" {
			t.Fatalf("banner-not-yet: %s reason %q, want skipped when_false\n%s", s.Status, s.Reason, parityDump(tr))
		}
		if s := parityStep(t, tr, "banner-now"); s.Status != runner.StepPassed {
			t.Fatalf("banner-now: %s, want passed\n%s", s.Status, parityDump(tr))
		}
		if s := parityStep(t, tr, "press-inc"); s.Status != runner.StepPassed || s.Iterations != 3 || s.StopReason != "while_false" {
			t.Fatalf("press-inc: %s iterations %d stop %q, want passed 3 while_false\n%s", s.Status, s.Iterations, s.StopReason, parityDump(tr))
		}
		if s := parityStep(t, tr, "cancel"); s.Status != runner.StepSkipped || s.Reason != "absent" {
			t.Fatalf("cancel: %s reason %q, want skipped absent\n%s", s.Status, s.Reason, parityDump(tr))
		}
		if s := parityStep(t, tr, "remember"); s.Value != "العدد ٣" {
			t.Fatalf("remember captured %q, want العدد ٣\n%s", s.Value, parityDump(tr))
		}
	})

	// A tap on the focused field opens the spell-check suggestions popup, a focusable child window of the activity;
	// the next step (press_key back) runs on it instead of failing POLICY_DENIED (0.1.0 to 0.1.2).
	t.Run("suggestions-popup", func(t *testing.T) { mustPass(t, "suggestions-popup.fahis.yaml") })

	t.Run("swipe", func(t *testing.T) {
		tr := mustPass(t, "swipe.fahis.yaml")
		if s := parityStep(t, tr, "chips"); s.Iterations < 1 {
			t.Fatalf("chips: %d swipes, want at least 1\n%s", s.Iterations, parityDump(tr))
		}
	})

	t.Run("swipe-end", func(t *testing.T) {
		s := mustFail(t, "swipe-end.fahis.yaml", "chips-end", "ELEMENT_NOT_FOUND")
		if !strings.Contains(s.Message, "reached the end") {
			t.Fatalf("message lacks \"reached the end\": %q", s.Message)
		}
		m := regexp.MustCompile(`after (\d+) swipes`).FindStringSubmatch(s.Message)
		if m == nil {
			t.Fatalf("message names no swipe count: %q", s.Message)
		}
		if n, _ := strconv.Atoi(m[1]); n >= 30 || s.Iterations >= 30 {
			t.Fatalf("swiped %d times (iterations %d), want fewer than 30: %q", n, s.Iterations, s.Message)
		}
	})
}
