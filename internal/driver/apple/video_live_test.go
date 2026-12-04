//go:build darwin

package apple

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func TestVideoLiveSimulator(t *testing.T) {
	if os.Getenv("FAHIS_APPLE_LIVE") != "1" {
		t.Skip("set FAHIS_APPLE_LIVE=1 to run against a real simulator")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	g := guardRunner{t: t, inner: ExecRunner{}}
	sim := Simctl{Run: g}

	devs, err := sim.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var udid, state string
	for _, d := range devs {
		if d.Name == liveSimName && d.Available && d.Platform == driver.IOS {
			udid, state = d.UDID, d.State
		}
	}
	if udid == "" {
		types, err := sim.DeviceTypes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		dt, ok := firstDeviceType(types, driver.IOS)
		if !ok {
			t.Fatal("no iPhone device type")
		}
		if udid, err = sim.Create(ctx, liveSimName, dt, "com.apple.CoreSimulator.SimRuntime.iOS-27-2"); err != nil {
			t.Fatal(err)
		}
		state = "Shutdown"
		t.Logf("created %s (%s)", liveSimName, udid)
	}
	t.Logf("simulator %s = %s (%s)", liveSimName, udid, state)

	if state != "Booted" {
		if err := sim.Boot(ctx, udid); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := sim.Shutdown(context.Background(), udid); err != nil {
				t.Errorf("Shutdown: %v", err)
			}
		}()
	}

	rec, err := NewSimVideoRecorder(sim, udid).Start(ctx, "live")
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = rec.Stop(context.Background(), filepath.Join(t.TempDir(), "abandoned.mp4"))
		}
	}()
	if err := sim.Launch(ctx, udid, "com.apple.Preferences"); err != nil {
		t.Logf("launch Settings: %v (recording the current screen instead)", err)
	}
	time.Sleep(3 * time.Second)

	dst := filepath.Join(t.TempDir(), "live.mp4")
	stopped = true
	if err := rec.Stop(ctx, dst); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(b) <= 10<<10 || string(b[4:8]) != "ftyp" {
		t.Fatalf("video: %d bytes, bytes 4-8 = %q", len(b), b[4:min(8, len(b))])
	}
	if fi, _ := os.Stat(dst); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", fi.Mode())
	}
	t.Logf("video: %d bytes, ftyp ok", len(b))
}
