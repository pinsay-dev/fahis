//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/target"
)

// docExample returns the yaml fahis block that follows "<!-- fahis:example NAME -->" in docs/en/file.
func docExample(t *testing.T, file, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "en", file))
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile("(?s)<!-- fahis:example " + regexp.QuoteMeta(name) + " -->\n```yaml fahis\n(.*?)\n```\n")
	m := re.FindSubmatch([]byte(strings.ReplaceAll(string(data), "\r\n", "\n")))
	if m == nil {
		t.Fatalf("docs/en/%s: no <!-- fahis:example %s --> marker directly above a yaml fahis block", file, name)
	}
	return string(m[1]) + "\n"
}

// TestReplayDocExamples replays the marked examples of docs/en on a device, from a cold launch, the way
// `fahis run` does: no model, no network. The login example runs on FAHIS_E2E_SERIAL, the TV example on
// FAHIS_E2E_TV_SERIAL; each skips when its serial is unset, and both go through the AVD allowlist guard.
func TestReplayDocExamples(t *testing.T) {
	cases := []struct {
		name, file, platform string
		serial               func(*testing.T) string
	}{
		{"login", "yaml-tests.md", "android", func(t *testing.T) string { a, _ := setupADB(t); return requireSerial(t, a) }},
		{"tv", "android-tv.md", "android-tv", func(t *testing.T) string { s, _ := requireTVSerial(t); return s }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			serial := tc.serial(t)
			t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
			t.Setenv("https_proxy", "http://127.0.0.1:9")
			t.Setenv(demoPasswordEnv, dummyPassword)

			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
			defer cancel()

			fahisHome := t.TempDir()
			_, userHome := setupADB(t)
			if err := os.Symlink(uia2CacheDir(t, userHome), filepath.Join(fahisHome, "cache")); err != nil {
				t.Fatalf("symlink cache: %v", err)
			}
			imeAPK := os.Getenv("FAHIS_E2E_IME_APK")
			if imeAPK == "" {
				imeAPK = filepath.Join(repoRoot(t), "android", "unicode-ime", "build", "fahis-ime.apk")
			}
			if data, err := os.ReadFile(imeAPK); err == nil {
				if err := os.MkdirAll(filepath.Join(uia2CacheDir(t, userHome), "ime"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target.DefaultIMEAPK(fahisHome), data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			lock, err := buildinfo.LoadLock(fahis.DriversLock)
			if err != nil {
				t.Fatal(err)
			}

			project := t.TempDir()
			file := filepath.Join(t.TempDir(), tc.name+".fahis.yaml")
			if err := os.WriteFile(file, []byte(docExample(t, tc.file, tc.name)), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg := config.Defaults()
			cfg.ArtifactsDir = filepath.Join(project, ".fahis", "artifacts")
			cfg.Targets = map[string]config.Target{"doc": {Platform: tc.platform, Device: serial, App: flutterDemoPkg}}
			cfg.AllowedApps = []string{flutterDemoPkg}
			cfg.AllowedSecretEnv = []string{demoPasswordEnv}

			forceStop(t, ctx, serial, flutterDemoPkg)
			res, err := runner.Run(ctx, []string{file}, runner.Options{
				Config: cfg, Opener: target.Android{}, Targets: []string{"doc"}, Timeout: 2 * time.Minute,
				Home: fahisHome, Lock: lock, Log: io.Discard,
			})
			if err != nil {
				t.Fatalf("replay: %v", err)
			}
			if len(res.Tests) != 1 || res.Tests[0].Result != runner.Passed || res.ExitCode != 0 {
				out, _ := json.MarshalIndent(res, "", "  ")
				t.Fatalf("the %s doc example did not pass:\n%s", tc.name, out)
			}
		})
	}
}

// repoRoot is the repository root (two levels above this file).
func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}
