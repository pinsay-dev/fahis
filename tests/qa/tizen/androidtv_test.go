//go:build !windows

package qatizen

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/testsupport/avdguard"
)

// TestQATizenAndroidTVMediaKeys — SPEC AC 8 (android-tv half): the new media key names are refused with
// UNSUPPORTED_CAPABILITY on an android-tv target (PLAN § Phase 1a Keys: android refuses them).
//
// It needs a running Fahis Android TV emulator named by FAHIS_E2E_TV_SERIAL (the e2e suite's variable); the AVD
// guard refuses any AVD that is not on the Fahis allowlist, Pixel_8 always, before any other adb command.
// Without the variable it skips.
func TestQATizenAndroidTVMediaKeys(t *testing.T) {
	t.Run("tizen AC8 — an android-tv target refuses the TV media keys with UNSUPPORTED_CAPABILITY", func(t *testing.T) {
		serial := strings.TrimSpace(os.Getenv("FAHIS_E2E_TV_SERIAL"))
		if serial == "" {
			t.Skip("FAHIS_E2E_TV_SERIAL not set: no Fahis Android TV emulator")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		adbPath, err := android.FindADB(os.Getenv, runtime.GOOS, home)
		if err != nil {
			t.Fatalf("FindADB: %v", err)
		}
		avdguard.RequireSerial(t, adbPath, serial) // never Pixel_8

		const app = "dev.pinsay.fahis.demo"
		files := map[string]string{}
		for _, k := range mediaKeys {
			files["tests/"+strings.ToLower(k.Name)+".fahis.yaml"] = "schemaVersion: 1\nname: " + k.Name + "\nstatus: validated\n" +
				"platforms: [android-tv]\napp:\n  android-tv: " + app + "\nsetup:\n  reset: none\n  launch: false\nsteps:\n" +
				"  - id: key\n    press_dpad: {key: " + k.Name + "}\n" +
				"  - id: still-there\n    assert:\n      predicate: {kind: exists, selector: {role: container}}\n"
		}
		dir := project(t, map[string]any{"tv": map[string]any{"platform": "android-tv", "app": app, "device": serial}},
			map[string]any{"allowedApps": []string{app}}, files)
		// The developer's environment (adb, the SDK), with qa's own FAHIS_HOME.
		var e []string
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "FAHIS_HOME=") && !strings.HasPrefix(kv, "FAHIS_LANG=") {
				e = append(e, kv)
			}
		}
		e = append(e, "FAHIS_HOME="+t.TempDir(), "FAHIS_LANG=en")
		for _, k := range mediaKeys {
			r := fahisEnv(t, dir, e, 3*time.Minute, "run", "tests/"+strings.ToLower(k.Name)+".fahis.yaml", "--target", "tv", "--report", "json")
			if r.Code == 0 || !strings.Contains(r.Out, "UNSUPPORTED_CAPABILITY") || !strings.Contains(r.Out, k.Name) {
				t.Errorf("%s on android-tv: exit %d (want UNSUPPORTED_CAPABILITY naming the key)\n%s", k.Name, r.Code, r.Out)
			}
		}
	})
}
