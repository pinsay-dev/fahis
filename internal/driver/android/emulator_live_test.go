//go:build live

package android

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/testsupport/avdguard"
)

func TestEmulatorLive(t *testing.T) {
	avdguard.RequireAVD(t, "fahis-api-34")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	adbPath, err := FindADB(os.Getenv, runtime.GOOS, home)
	if err != nil {
		t.Fatalf("FindADB: %v", err)
	}
	sdkRoot := filepath.Dir(filepath.Dir(adbPath))

	store := session.OwnershipStore{Dir: t.TempDir()}
	emu := &Emulator{
		SDKRoot: sdkRoot,
		ADB:     NewADB(adbPath, nil),
		Store:   store,
	}

	ctx := context.Background()
	dev, err := emu.StartAVD(ctx, "fahis-api-34", false, 240*time.Second)
	if err != nil {
		t.Fatalf("StartAVD(fahis-api-34): %v", err)
	}
	t.Logf("started fahis-api-34 headless: %s", dev.ID)

	stopped := false
	t.Cleanup(func() {
		if !stopped {
			_ = emu.StopDevice(context.Background(), string(dev.ID), false)
		}
	})

	if err := emu.StopDevice(ctx, string(dev.ID), false); err != nil {
		t.Fatalf("StopDevice(%s): %v", dev.ID, err)
	}
	stopped = true

	records, err := store.List()
	if err != nil {
		t.Fatalf("store.List: %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("expected no ownership records after StopDevice, got %+v", records)
	}
}
