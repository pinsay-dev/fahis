//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/target"
)

// TestVideoRecording runs the Flutter demo login flow with privacy.video on, then off. On: one mp4 per attempt,
// listed in the run record. Off: no video artifact. Either way nothing named fahis-video is left on the device.
func TestVideoRecording(t *testing.T) {
	adb, userHome := setupADB(t)
	serial := requireSerial(t, adb)
	t.Setenv(demoPasswordEnv, dummyPassword)

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	fahisHome := t.TempDir()
	cacheDir := uia2CacheDir(t, userHome)
	if err := os.Symlink(cacheDir, filepath.Join(fahisHome, "cache")); err != nil {
		t.Fatalf("symlink cache: %v", err)
	}
	imeAPK := os.Getenv("FAHIS_E2E_IME_APK")
	if imeAPK == "" {
		imeAPK = filepath.Join(repoRoot(t), "android", "unicode-ime", "build", "fahis-ime.apk")
	}
	if data, err := os.ReadFile(imeAPK); err == nil {
		if err := os.MkdirAll(filepath.Join(cacheDir, "ime"), 0o755); err != nil {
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
	file := filepath.Join(t.TempDir(), "login.fahis.yaml")
	if err := os.WriteFile(file, []byte(docExample(t, "yaml-tests.md", "login")), 0o600); err != nil {
		t.Fatal(err)
	}

	leftovers := func() string {
		out, _ := adb.Shell(ctx, serial, "ls", "/data/local/tmp/")
		var left []string
		for _, l := range strings.Fields(string(out)) {
			if strings.Contains(l, "fahis-video") {
				left = append(left, l)
			}
		}
		return strings.Join(left, " ")
	}

	runWith := func(video bool) (string, *runner.RunResult, string) {
		project := t.TempDir()
		runsDir := filepath.Join(project, "runs")
		cfg := config.Defaults()
		cfg.ArtifactsDir = filepath.Join(project, ".fahis", "artifacts")
		cfg.Privacy.Video = video
		cfg.Targets = map[string]config.Target{"vid": {Platform: "android", Device: serial, App: flutterDemoPkg}}
		cfg.AllowedApps = []string{flutterDemoPkg}
		cfg.AllowedSecretEnv = []string{demoPasswordEnv}
		forceStop(t, ctx, serial, flutterDemoPkg)
		res, err := runner.Run(ctx, []string{file}, runner.Options{
			Config: cfg, Opener: target.Android{}, Targets: []string{"vid"}, Timeout: 3 * time.Minute,
			Home: fahisHome, Lock: lock, Log: io.Discard, RunsDir: runsDir,
		})
		if err != nil {
			t.Fatalf("run (video=%v): %v", video, err)
		}
		if len(res.Tests) != 1 || res.Tests[0].Result != runner.Passed || res.ExitCode != 0 {
			out, _ := json.MarshalIndent(res, "", "  ")
			t.Fatalf("run (video=%v) did not pass:\n%s", video, out)
		}
		rec, err := json.Marshal(reporter.BuildRecord(res))
		if err != nil {
			t.Fatal(err)
		}
		return runsDir, res, string(rec)
	}

	runsDir, res, recJSON := runWith(true)
	tr := res.Tests[0]
	var vids []runner.Artifact
	for _, a := range tr.Artifacts {
		if a.Kind == "video" {
			vids = append(vids, a)
		}
	}
	if len(vids) != len(tr.Attempts) || len(vids) == 0 {
		t.Fatalf("%d video artifacts for %d attempts: %+v", len(vids), len(tr.Attempts), tr.Artifacts)
	}
	if !strings.Contains(recJSON, `"kind":"video"`) {
		t.Fatalf("the run record does not list the video: %s", recJSON)
	}
	for _, a := range vids {
		p := filepath.Join(runsDir, res.RunID, filepath.FromSlash(a.Path))
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) <= 10*1024 {
			t.Fatalf("%s is %d bytes, want more than 10 KiB", p, len(data))
		}
		if string(data[4:8]) != "ftyp" {
			t.Fatalf("%s does not start with an MP4 ftyp box: % x", p, data[:12])
		}
		if int64(len(data)) != a.Size {
			t.Fatalf("artifact size %d, file %d", a.Size, len(data))
		}
	}
	if l := leftovers(); l != "" {
		t.Fatalf("device still holds %s after the video run", l)
	}

	_, res2, rec2 := runWith(false)
	for _, a := range res2.Tests[0].Artifacts {
		if a.Kind == "video" {
			t.Fatalf("video artifact with privacy.video false: %+v", a)
		}
	}
	if strings.Contains(rec2, `"kind":"video"`) {
		t.Fatal("run record lists a video with privacy.video false")
	}
	if l := leftovers(); l != "" {
		t.Fatalf("device still holds %s after the no-video run", l)
	}
}
