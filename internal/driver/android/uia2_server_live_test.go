//go:build live

package android

import (
	"context"
	"io"
	"os"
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
	if err := srv.EnsureInstalled(ctx); err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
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
