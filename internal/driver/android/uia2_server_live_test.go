//go:build live

package android

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/testsupport/avdguard"
)

func TestUIA2Live(t *testing.T) {
	serial := strings.TrimSpace(os.Getenv("FAHIS_E2E_SERIAL"))
	if serial == "" {
		t.Skip("FAHIS_E2E_SERIAL not set")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	adbPath, err := FindADB(os.Getenv, runtime.GOOS, home)
	if err != nil {
		t.Fatalf("FindADB: %v", err)
	}
	avdguard.RequireSerial(t, adbPath, serial)
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatalf("LoadLock: %v", err)
	}

	srv := &UIA2Server{
		ADB:      NewADB(adbPath, nil),
		Serial:   serial,
		Lock:     lock,
		CacheDir: t.TempDir(),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	if _, _, err := srv.EnsureAPKs(ctx); err != nil {
		t.Fatalf("EnsureAPKs: %v", err)
	}
	if notes, err := srv.EnsureInstalled(ctx); err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	} else {
		for _, n := range notes {
			t.Logf("note: %s", n)
		}
	}

	uia2, stop, err := srv.Start(ctx)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		if err := stop(context.Background()); err != nil {
			t.Errorf("stop: %v", err)
		}
	}()

	rc, err := uia2.Source(ctx)
	if err != nil {
		t.Fatalf("Source: %v", err)
	}
	defer rc.Close()

	data, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("ReadAll(Source): %v", err)
	}
	preview := string(data)
	if len(preview) > 300 {
		preview = preview[:300]
	}
	t.Logf("UIA2 source (first %d bytes):\n%s", len(preview), preview)
	if !strings.HasPrefix(strings.TrimSpace(preview), "<?xml") {
		t.Fatalf("expected XML starting with <?xml, got %q", preview)
	}
}

// TestUIA2LiveReplacesOtherHelper installs another build of the helper (FAHIS_E2E_UIA2_OTHER_DIR: a folder with
// appium-uiautomator2-server-v*.apk and appium-uiautomator2-server-debug-androidTest.apk, e.g. the apks/ folder of
// appium-uiautomator2-driver 8.7.3, v10.7.6), then EnsureInstalled must replace it with the pinned one, say so,
// and the pinned server must start.
func TestUIA2LiveReplacesOtherHelper(t *testing.T) {
	serial := strings.TrimSpace(os.Getenv("FAHIS_E2E_SERIAL"))
	if serial == "" {
		t.Skip("FAHIS_E2E_SERIAL not set")
	}
	dir := strings.TrimSpace(os.Getenv("FAHIS_E2E_UIA2_OTHER_DIR"))
	if dir == "" {
		t.Skip("FAHIS_E2E_UIA2_OTHER_DIR not set")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	adbPath, err := FindADB(os.Getenv, runtime.GOOS, home)
	if err != nil {
		t.Fatalf("FindADB: %v", err)
	}
	avdguard.RequireSerial(t, adbPath, serial)
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatalf("LoadLock: %v", err)
	}
	servers, _ := filepath.Glob(filepath.Join(dir, "appium-uiautomator2-server-v*.apk"))
	otherTest := filepath.Join(dir, "appium-uiautomator2-server-debug-androidTest.apk")
	if len(servers) != 1 {
		t.Fatalf("want one appium-uiautomator2-server-v*.apk in %s, got %v", dir, servers)
	}
	if _, err := os.Stat(otherTest); err != nil {
		t.Fatalf("other test APK: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	adb := NewADB(adbPath, nil)
	// Make the device hold the other build only.
	_ = adb.Uninstall(ctx, serial, UIA2TestPackage)
	_ = adb.Uninstall(ctx, serial, UIA2ServerPackage)
	if err := adb.Install(ctx, serial, servers[0], true, true); err != nil {
		t.Fatalf("install other server: %v", err)
	}
	if err := adb.Install(ctx, serial, otherTest, true, true); err != nil {
		t.Fatalf("install other test APK: %v", err)
	}

	srv := &UIA2Server{ADB: adb, Serial: serial, Lock: lock, CacheDir: t.TempDir()}
	notes, err := srv.EnsureInstalled(ctx)
	if err != nil {
		t.Fatalf("EnsureInstalled over another helper: %v", err)
	}
	if len(notes) == 0 {
		t.Fatalf("EnsureInstalled replaced another helper without a note")
	}
	for _, n := range notes {
		t.Logf("note: %s", n)
	}
	if ok, err := srv.Installed(ctx); err != nil || !ok {
		t.Fatalf("Installed after replace = %v, %v; want true", ok, err)
	}
	uia2, stop, err := srv.Start(ctx)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		if err := stop(context.Background()); err != nil {
			t.Errorf("stop: %v", err)
		}
	}()
	if err := uia2.Status(ctx); err != nil {
		t.Fatalf("Status: %v", err)
	}
}
