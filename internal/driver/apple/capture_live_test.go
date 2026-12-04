//go:build darwin

package apple

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
)

var focusedRE = regexp.MustCompile(`name="([^"]*)"[^>]*focused="true"`)

const (
	tvosSimName    = "fahis-tvos-27"
	tvosDemoBundle = "dev.pinsay.fahis.demotvos"
)

func captureDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "testdata", "apple", "real"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// scrubCheck fails when a capture holds anything that is not demo content: the home folder, the user name or
// the host name.
func scrubCheck(t *testing.T, name string, src []byte) {
	t.Helper()
	text := string(src)
	bad := []string{"/Users/", "/private/var", "@"}
	if u := os.Getenv("USER"); len(u) > 2 {
		bad = append(bad, u)
	}
	if h, err := os.Hostname(); err == nil && len(h) > 2 {
		bad = append(bad, strings.SplitN(h, ".", 2)[0])
	}
	for _, b := range bad {
		if strings.Contains(strings.ToLower(text), strings.ToLower(b)) {
			t.Fatalf("%s holds %q; scrub it before saving", name, b)
		}
	}
}

func saveCapture(t *testing.T, dir, name string, src []byte, must ...string) {
	t.Helper()
	text := string(src)
	for _, m := range must {
		if !strings.Contains(text, m) {
			t.Fatalf("%s: expected %q in the source", name, m)
		}
	}
	scrubCheck(t, name, src)
	if err := os.WriteFile(filepath.Join(dir, name), src, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("captured %s (%d bytes)", name, len(src))
}

// stableSource waits for the element id to hold its bounds for two observations, then returns the raw source.
func (e liveEnv) stableSource(ctx context.Context, c *Client, id string) []byte {
	e.t.Helper()
	e.find(ctx, id)
	src, err := c.Source(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return src
}

func (e liveEnv) tapID(ctx context.Context, id string) {
	e.t.Helper()
	el := e.find(ctx, id)
	if r := e.do(ctx, driver.ResolvedAction{Kind: driver.KindTap, Handle: el.Handle}); r.Outcome != driver.OutcomeConfirmed {
		e.t.Fatalf("tap %s = %+v", id, r)
	}
}

func fahisSimUDID(ctx context.Context, t *testing.T, sim Simctl, name string, p driver.Platform) string {
	t.Helper()
	devs, err := sim.Devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range devs {
		if d.Name == name && d.Available && d.Platform == p {
			return d.UDID
		}
	}
	return ""
}

// startDriver builds and starts WDA on the simulator and returns a driver on the bundle, and a cleanup.
func startDriver(ctx context.Context, t *testing.T, g guardRunner, p driver.Platform, udid, bundle string, apps *Apps) (*Driver, *Client) {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(home, "Library", "Caches", "fahis-test")
	proj, err := EnsureWDASource(ctx, nil, WDASource, cache)
	if err != nil {
		t.Fatal(err)
	}
	b := WDABuild{Run: g, Sim: Simctl{Run: g}, ProjectDir: proj, DerivedData: filepath.Join(cache, "wda", WDASource.Version, "dd-"+string(p))}
	if err := b.BuildForTesting(ctx, p, udid); err != nil {
		t.Fatal(err)
	}
	port, err := FreePort(8100, 8199)
	if err != nil {
		t.Fatal(err)
	}
	g.checkUDID(ctx, udid)
	w, err := StartWDA(ctx, b, p, udid, port, filepath.Join(cache, "wda-capture-"+string(p)+".log"), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Stop(); err != nil {
			t.Errorf("Stop: %v", err)
		}
	})
	c, err := NewClient(w.BaseURL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateSession(ctx, bundle); err != nil {
		t.Fatal(err)
	}
	d, err := New(ctx, c, Options{Platform: p, BundleID: bundle, Apps: apps})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close(context.Background()) })
	return d, c
}

func TestLiveCaptureIOS(t *testing.T) {
	if os.Getenv("FAHIS_APPLE_CAPTURE") != "1" {
		t.Skip("set FAHIS_APPLE_CAPTURE=1 to capture real WDA fixtures")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	g := guardRunner{t: t, inner: ExecRunner{}}
	sim := Simctl{Run: g}
	udid := fahisSimUDID(ctx, t, sim, liveSimName, driver.IOS)
	if udid == "" {
		t.Skipf("simulator %s does not exist", liveSimName)
	}
	if err := sim.Boot(ctx, udid); err != nil {
		t.Fatal(err)
	}
	apps := &Apps{Sim: sim, Run: g, UDID: udid}
	if err := apps.Install(ctx, driver.AppArtifact{Path: demoApp(ctx, t), ID: demoBundle}); err != nil {
		t.Fatal(err)
	}
	if err := apps.Terminate(ctx, demoBundle); err != nil {
		t.Fatal(err)
	}
	if err := apps.Launch(ctx, demoBundle); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = apps.Terminate(context.Background(), demoBundle) }()

	d, c := startDriver(ctx, t, g, driver.IOS, udid, demoBundle, apps)
	t.Logf("scale %.2f", d.Scale())
	env := liveEnv{t: t, d: d}
	dir := captureDir(t)

	// The demo starts in Arabic: the toggle button reads "EN".
	home := func(lang string, must ...string) {
		saveCapture(t, dir, "ios_demo_home_"+lang+".xml", env.stableSource(ctx, c, "nav-login"), must...)
	}
	form := func(lang string, must ...string) {
		env.tapID(ctx, "nav-login")
		saveCapture(t, dir, "ios_demo_form_"+lang+".xml", env.stableSource(ctx, c, "login-submit"), must...)
		env.tapID(ctx, "back")
		env.find(ctx, "nav-login")
	}
	home("ar", "تسجيل الدخول")
	form("ar")
	env.tapID(ctx, "lang-toggle")
	time.Sleep(time.Second)
	home("en", "Login")
	form("en")
	env.tapID(ctx, "lang-toggle") // back to Arabic for the next run
}

// setupTVOS creates the fahis tvOS simulator when it is missing, boots it, builds and installs the tvOS demo, launches
// it and starts WDA and a driver. It skips when there is no tvOS runtime or no examples/demo-tvos.
func setupTVOS(ctx context.Context, t *testing.T, g guardRunner) (liveEnv, *Client) {
	t.Helper()
	if _, err := os.Stat(filepath.Join("..", "..", "..", "examples", "demo-tvos")); err != nil {
		t.Skip("examples/demo-tvos is not on this branch")
	}
	sim := Simctl{Run: g}
	rts, err := sim.Runtimes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rt, ok := newestRuntime(rts, driver.TVOS)
	if !ok {
		t.Skip("tvOS unqualified: no runtime")
	}
	udid := fahisSimUDID(ctx, t, sim, tvosSimName, driver.TVOS)
	if udid == "" {
		types, err := sim.DeviceTypes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		dt, ok := firstDeviceType(types, driver.TVOS)
		if !ok {
			t.Skip("tvOS unqualified: no Apple TV device type")
		}
		if udid, err = sim.Create(ctx, tvosSimName, dt, rt.Identifier); err != nil {
			t.Fatal(err)
		}
		t.Logf("created %s (%s) with %s on %s", tvosSimName, udid, dt, rt.Identifier)
	}
	if err := sim.Boot(ctx, udid); err != nil {
		t.Fatal(err)
	}

	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	dd := filepath.Join(home, "Library", "Caches", "fahis-test", "demotvos-dd")
	g.checkUDID(ctx, udid)
	cmd := exec.CommandContext(ctx, "xcodebuild", "-project", filepath.Join(root, "examples", "demo-tvos", "DemoTVOS.xcodeproj"),
		"-scheme", "DemoTVOS", "-destination", "id="+udid, "-derivedDataPath", dd, "build")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("xcodebuild demo-tvos: %v\n%s", err, tailLines(out, 25))
	}
	app := filepath.Join(dd, "Build", "Products", "Debug-appletvsimulator", "DemoTVOS.app")
	apps := &Apps{Sim: sim, Run: g, UDID: udid}
	if err := apps.Install(ctx, driver.AppArtifact{Path: app, ID: tvosDemoBundle}); err != nil {
		t.Fatal(err)
	}
	_ = apps.Terminate(ctx, tvosDemoBundle)
	if err := apps.Launch(ctx, tvosDemoBundle); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = apps.Terminate(context.Background(), tvosDemoBundle) })

	d, c := startDriver(ctx, t, g, driver.TVOS, udid, tvosDemoBundle, apps)
	t.Logf("scale %.2f", d.Scale())
	return liveEnv{t: t, d: d}, c
}

func TestLiveCaptureTVOS(t *testing.T) {
	if os.Getenv("FAHIS_APPLE_CAPTURE") != "1" {
		t.Skip("set FAHIS_APPLE_CAPTURE=1 to capture real WDA fixtures")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()
	g := guardRunner{t: t, inner: ExecRunner{}}
	env, c := setupTVOS(ctx, t, g)
	dir := captureDir(t)

	saveCapture(t, dir, "tvos_demo_cards_ar.xml", env.stableSource(ctx, c, "card-1"), "بطاقة")
	env.tvosFocusSelectBack(ctx, c)

	// Move the focus to the language toggle with the remote (tvOS has no touch) and select it.
	for i := 0; i < 6 && env.focused(ctx, c) != "lang-toggle"; i++ {
		env.key(ctx, "UP")
		if env.focused(ctx, c) != "lang-toggle" {
			env.key(ctx, "LEFT")
		}
	}
	if f := env.focused(ctx, c); f != "lang-toggle" {
		t.Fatalf("could not focus lang-toggle; focused = %q", f)
	}
	env.key(ctx, "SELECT")
	time.Sleep(time.Second)
	saveCapture(t, dir, "tvos_demo_cards_en.xml", env.stableSource(ctx, c, "card-1"), "Card")
}
