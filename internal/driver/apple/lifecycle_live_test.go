//go:build darwin

package apple

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
)

const liveSimName = "fahis-ios-27-2"

// guardRunner runs host programs only when every simulator they name belongs to Fahis, so a mistake can never
// touch a user's simulator. Commands naming a UDID are checked against the live name list first.
type guardRunner struct {
	t     *testing.T
	inner Runner
}

func (g guardRunner) Run(ctx context.Context, name string, args []string, stdin io.Reader) ([]byte, []byte, error) {
	g.t.Helper()
	for i, a := range args {
		a = strings.TrimPrefix(a, "id=")
		switch {
		case udidRE.MatchString(a):
			g.checkUDID(ctx, a)
		case name == "xcrun" && len(args) > 1 && args[1] == "create" && i == 2:
			if !strings.HasPrefix(a, OwnedPrefix) {
				g.t.Fatalf("refusing to create simulator %q", a)
			}
		case a == "all" || a == "unavailable":
			g.t.Fatalf("refusing bulk simctl argument %q", a)
		}
	}
	return g.inner.Run(ctx, name, args, stdin)
}

func (g guardRunner) checkUDID(ctx context.Context, udid string) {
	g.t.Helper()
	devs, err := Simctl{Run: g.inner}.Devices(ctx)
	if err != nil {
		g.t.Fatal(err)
	}
	for _, d := range devs {
		if d.UDID == udid {
			if !strings.HasPrefix(d.Name, OwnedPrefix) {
				g.t.Fatalf("refusing to touch simulator %q (%s): not Fahis-owned", d.Name, udid)
			}
			return
		}
	}
	g.t.Fatalf("simulator %s is unknown", udid)
}

func TestLiveSimulatorWDALifecycle(t *testing.T) {
	if os.Getenv("FAHIS_APPLE_LIVE") != "1" {
		t.Skip("set FAHIS_APPLE_LIVE=1 to run against a real simulator")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Minute)
	defer cancel()
	g := guardRunner{t: t, inner: ExecRunner{}}
	sim := Simctl{Run: g}

	devs, err := sim.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var udid string
	for _, d := range devs {
		if d.Name == liveSimName && d.Available && d.Platform == driver.IOS {
			udid = d.UDID
		}
	}
	if udid == "" {
		types, err := sim.DeviceTypes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		dt := typePrefix + "iPhone-17"
		found := false
		for _, ty := range types {
			found = found || ty == dt
		}
		if !found {
			if dt, found = firstDeviceType(types, driver.IOS); !found {
				t.Fatal("no iPhone device type")
			}
		}
		if udid, err = sim.Create(ctx, liveSimName, dt, "com.apple.CoreSimulator.SimRuntime.iOS-27-2"); err != nil {
			t.Fatal(err)
		}
		t.Logf("created %s (%s) with %s", liveSimName, udid, dt)
	}
	t.Logf("simulator %s = %s", liveSimName, udid)

	start := time.Now()
	if err := sim.Boot(ctx, udid); err != nil {
		t.Fatal(err)
	}
	t.Logf("boot: %s", time.Since(start).Round(time.Second))

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(home, "Library", "Caches", "fahis-test")
	proj, err := EnsureWDASource(ctx, nil, WDASource, cache)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("WDA source: %s", proj)

	b := WDABuild{Run: g, Sim: Simctl{Run: g}, ProjectDir: proj, DerivedData: filepath.Join(cache, "wda", WDASource.Version, "dd-ios")}
	start = time.Now()
	if err := b.BuildForTesting(ctx, driver.IOS, udid); err != nil {
		t.Fatal(err)
	}
	t.Logf("build-for-testing: %s", time.Since(start).Round(time.Second))

	port, err := FreePort(8100, 8199)
	if err != nil {
		t.Fatal(err)
	}
	g.checkUDID(ctx, udid)
	start = time.Now()
	w, err := StartWDA(ctx, b, driver.IOS, udid, port, filepath.Join(cache, "wda-live.log"), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Stop(); err != nil {
			t.Errorf("Stop: %v", err)
		}
		if err := w.Stop(); err != nil {
			t.Errorf("second Stop: %v", err)
		}
	}()
	t.Logf("WDA ready on %s after %s", w.BaseURL(), time.Since(start).Round(time.Second))
	// evidence for the ownership proof: the listener line and the owning process's command line
	lsofOut, _, lerr := ExecRunner{}.Run(ctx, "lsof", []string{"-nP", "-a", "-iTCP:" + strconv.Itoa(port), "-sTCP:LISTEN", "-Fpn"}, nil)
	t.Logf("lsof -nP -a -iTCP:%d -sTCP:LISTEN -Fpn: %q (%v)", port, lsofOut, lerr)
	for _, l := range strings.Split(string(lsofOut), "\n") {
		if strings.HasPrefix(l, "p") {
			psOut, _, perr := ExecRunner{}.Run(ctx, "ps", []string{"-o", "command=", "-p", l[1:]}, nil)
			t.Logf("ps -o command= -p %s: %q (%v)", l[1:], strings.ReplaceAll(string(psOut), os.Getenv("HOME"), "~"), perr)
		}
	}

	c, err := NewClient(w.BaseURL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.Status(ctx)
	if err != nil || !st.Ready {
		t.Fatalf("Status = %+v, %v", st, err)
	}
	t.Logf("WDA status: ready=%v version=%q message=%q", st.Ready, st.Version, st.Message)
	sid, err := c.CreateSession(ctx, "com.apple.Preferences")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("session %s", sid)
	src, err := c.Source(ctx)
	if err != nil || len(src) == 0 {
		t.Fatalf("Source = %d bytes, %v", len(src), err)
	}
	root, n, err := ParseSource(src, SourceOptions{Scale: 1, Platform: driver.IOS})
	if err != nil || root == nil || n == 0 {
		t.Fatalf("ParseSource = %v, %d, %v", root, n, err)
	}
	t.Logf("source: %d bytes, %d elements", len(src), n)
	if err := c.DeleteSession(ctx); err != nil {
		t.Fatal(err)
	}
}
