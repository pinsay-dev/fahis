//go:build e2e

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/target"
)

func defaultIME(t *testing.T, ctx context.Context, adb *android.ADB, serial string) string {
	t.Helper()
	out, err := adb.Shell(ctx, serial, "settings", "get", "secure", "default_input_method")
	if err != nil {
		t.Fatalf("read default IME: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func TestTargetOpenNativeDemo(t *testing.T) {
	adb, home := setupADB(t)
	serial := requireSerial(t, adb)

	fahisHome := t.TempDir()
	// Reuse the e2e UIA2 APK cache so the locked drivers are not downloaded again.
	if err := os.Symlink(uia2CacheDir(t, home), filepath.Join(fahisHome, "cache")); err != nil {
		t.Fatalf("symlink cache: %v", err)
	}
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatalf("LoadLock: %v", err)
	}
	cfg := config.Config{
		Targets:     map[string]config.Target{"demo": {Platform: "android", Device: serial, App: nativeDemoPkg}},
		AllowedApps: []string{nativeDemoPkg},
	}
	base := target.Options{
		Config: cfg,
		Home:   fahisHome,
		Lock:   lock,
		IMEAPK: filepath.Join(repoRoot(t), "android", "unicode-ime", "build", "fahis-ime.apk"),
	}
	if p := os.Getenv("FAHIS_E2E_IME_APK"); p != "" {
		base.IMEAPK = p
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	loginBtn := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/login"}}
	before := defaultIME(t, ctx, adb, serial)

	// Normal session: IME up, app launched, login form observed, Close restores the IME.
	o := base
	o.SessionID, o.Launch = "sess_target_full", true
	opened, err := target.Android{}.Open(ctx, o)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if opened.Serial != serial || string(opened.AppID) != nativeDemoPkg || opened.Platform != "android" {
		t.Fatalf("opened = %+v", opened)
	}
	if len(opened.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", opened.Warnings)
	}
	if during := defaultIME(t, ctx, adb, serial); during == before {
		t.Fatalf("default IME unchanged during a normal session: %s", during)
	}
	snap, _ := waitForElement(t, ctx, opened.Session, loginBtn, 20*time.Second)
	if len(snap.Elements) < 2 {
		t.Fatalf("observe returned %d elements, want the login form", len(snap.Elements))
	}
	if err := opened.Session.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if after := defaultIME(t, ctx, adb, serial); after != before {
		t.Fatalf("default IME after Close = %q, want %q", after, before)
	}

	// Read-only session: no IME, no launch, observe works; no action is attempted.
	ro := base
	ro.SessionID, ro.ReadOnly, ro.Launch = "sess_target_ro", true, false
	opened, err = target.Android{}.Open(ctx, ro)
	if err != nil {
		t.Fatalf("read-only Open: %v", err)
	}
	if during := defaultIME(t, ctx, adb, serial); during != before {
		t.Fatalf("read-only session changed the default IME: %q -> %q", before, during)
	}
	if _, err := opened.Session.Observe(ctx); err != nil {
		t.Fatalf("read-only Observe: %v", err)
	}
	if err := opened.Session.Close(ctx); err != nil {
		t.Fatalf("read-only Close: %v", err)
	}
	if after := defaultIME(t, ctx, adb, serial); after != before {
		t.Fatalf("default IME after read-only Close = %q, want %q", after, before)
	}
}
