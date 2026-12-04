//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/target"
)

// okTitle is the platform's required assertion (never reached by a case that fails earlier).
const okTitle = "  - id: title-ok\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: home-title}\n        expected: \"Fahis Demo\"\n        match: exact\n"

const fpLiveHeader = "schemaVersion: 1\nname: falsepass\nstatus: validated\nplatforms: [android]\napp:\n  android: " + flutterDemoPkg + "\n" +
	"defaults:\n  waitTimeoutMs: 3000\n  pollMs: 100\n  actionTimeoutMs: 5000\nsteps:\n"

// TestFalsePassLive runs seeded wrong tests (spec 20.5) against the Flutter demo: none may pass.
func TestFalsePassLive(t *testing.T) {
	adb, home := setupADB(t)
	serial := requireSerial(t, adb)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	if _, err := adb.Shell(ctx, serial, "pm", "path", flutterDemoPkg); err != nil {
		t.Fatalf("the Flutter demo (%s) is not installed on %s", flutterDemoPkg, serial)
	}
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatalf("LoadLock: %v", err)
	}

	// The demo starts in Arabic on this emulator (home-title is "فاحص"); the control wait proves it before the wrong assertion.
	control := "  - id: ar-title\n    wait:\n      predicate:\n        kind: exists\n        selector: {resourceId: home-title, name: {value: \"فاحص\", match: exact}}\n"
	cases := []struct {
		name, steps, code, failedStep string
	}{
		{
			// fp02: the id was renamed (the demo has lang-toggle).
			name:       "fp02_renamed_id",
			steps:      "  - id: tap-toggle\n    tap:\n      target: {selector: {resourceId: lang_toggle}}\n" + okTitle,
			code:       string(errcode.ElementNotFound),
			failedStep: "tap-toggle",
		},
		{
			// fp03: the name "EN" belongs to lang-toggle, not to home-title (Flutter exposes names, not text).
			name:       "fp03_assert_text_on_wrong_element",
			steps:      "  - id: wrong-element\n    assert:\n      predicate:\n        kind: exists\n        selector: {resourceId: home-title, name: {value: \"EN\", match: exact}}\n",
			code:       string(errcode.AssertionFailed),
			failedStep: "wrong-element",
		},
		{
			// fp04: the Arabic title is "فاحص" (the control wait above passes); a diacritized expectation must fail under exact.
			name:       "fp04_diacritics_exact",
			steps:      control + "  - id: diacritics\n    assert:\n      predicate:\n        kind: exists\n        selector: {resourceId: home-title, name: {value: \"فَاحِص\", match: exact}}\n",
			code:       string(errcode.AssertionFailed),
			failedStep: "diacritics",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := adb.Shell(ctx, serial, "am", "force-stop", flutterDemoPkg); err != nil {
				t.Fatalf("force-stop: %v", err)
			}
			if _, err := adb.Shell(ctx, serial, "am", "start", "-W", "-n", flutterDemoPkg+"/"+flutterDemoAct); err != nil {
				t.Fatalf("am start: %v", err)
			}
			fahisHome := t.TempDir()
			if err := os.Symlink(uia2CacheDir(t, home), filepath.Join(fahisHome, "cache")); err != nil {
				t.Fatalf("symlink cache: %v", err)
			}
			cfg := config.Defaults()
			cfg.ArtifactsDir = filepath.Join(fahisHome, "artifacts")
			cfg.Targets = map[string]config.Target{"dev": {Platform: "android", Device: serial, App: flutterDemoPkg}}
			cfg.AllowedApps = []string{flutterDemoPkg}
			cfg.Privacy.Screenshots = "off"
			p := filepath.Join(t.TempDir(), tc.name+".fahis.yaml")
			if err := os.WriteFile(p, []byte(fpLiveHeader+tc.steps), 0o644); err != nil {
				t.Fatal(err)
			}
			res, err := runner.Run(ctx, []string{p}, runner.Options{
				Config: cfg, Opener: target.Android{}, Home: fahisHome, Lock: lock, SDKRoot: repoRoot(t),
			})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(res.Tests) != 1 {
				t.Fatalf("got %d results", len(res.Tests))
			}
			tr := res.Tests[0]
			a := tr.Attempts[len(tr.Attempts)-1]
			if tr.Result == runner.Passed {
				t.Fatalf("FALSE PASS: %s passed: %+v", tc.name, a.Steps)
			}
			if tr.Result != runner.Failed || a.ErrorCode != tc.code {
				t.Fatalf("result=%s code=%q want failed %q: %+v", tr.Result, a.ErrorCode, tc.code, a.Steps)
			}
			var failed string
			for _, s := range a.Steps {
				if s.Status == runner.StepFailed {
					failed = s.ID
				}
			}
			if failed != tc.failedStep {
				t.Fatalf("failed step %q, want %q: %+v", failed, tc.failedStep, a.Steps)
			}
		})
	}
}
