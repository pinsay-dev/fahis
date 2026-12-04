//go:build darwin

package apple

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

const (
	demoBundle = "dev.pinsay.fahis.demo"
	arabicText = "مرحبا بالعالم 123"
)

// demoApp returns the Flutter demo's simulator build, building it when it is missing.
func demoApp(ctx context.Context, t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "examples", "demo-app"))
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "build", "ios", "iphonesimulator", "Runner.app")
	if _, err := os.Stat(app); err == nil {
		return app
	}
	cmd := exec.CommandContext(ctx, "flutter", "build", "ios", "--simulator", "--debug")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("flutter build ios: %v\n%s", err, tailLines(out, 20))
	}
	return app
}

type liveEnv struct {
	t *testing.T
	d *Driver
}

// find observes and distills until an element with the identifier is on screen and has held the same bounds in
// two consecutive observations (a Flutter page transition moves elements for a moment).
func (e liveEnv) find(ctx context.Context, id string) distiller.Element {
	e.t.Helper()
	var last []distiller.Element
	var prev *distiller.Element
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(400 * time.Millisecond) {
		obs, err := e.d.Observe(ctx, driver.ObserveOptions{})
		if err != nil {
			e.t.Fatal(err)
		}
		res, err := distiller.Distill(&obs, distiller.Options{})
		if err != nil {
			e.t.Fatal(err)
		}
		last = res.Elements
		for _, el := range last {
			if (el.ResourceID == id || el.AccessibilityID == id) && el.Handle != "" {
				if prev != nil && prev.Bounds == el.Bounds {
					return el
				}
				prev = &el
				break
			}
		}
	}
	var ids []string
	for _, el := range last {
		ids = append(ids, el.ResourceID+"|"+el.AccessibilityID+"|"+el.Name)
	}
	e.t.Fatalf("element %q not found; saw %q", id, ids)
	return distiller.Element{}
}

func (e liveEnv) do(ctx context.Context, a driver.ResolvedAction) driver.ActionResult {
	e.t.Helper()
	res, err := e.d.Execute(ctx, a)
	if err != nil {
		e.t.Fatalf("%s: %v", a.Kind, err)
	}
	return res
}

// sequence opens the Unicode screen, fills Arabic text, checks the echo and goes back.
func (e liveEnv) sequence(ctx context.Context) {
	e.t.Helper()
	nav := e.find(ctx, "nav-unicode")
	if r := e.do(ctx, driver.ResolvedAction{Kind: driver.KindTap, Handle: nav.Handle}); r.Outcome != driver.OutcomeConfirmed || r.UsedCoordinates {
		e.t.Fatalf("tap result = %+v", r)
	}
	in := e.find(ctx, "unicode-input")
	r := e.do(ctx, driver.ResolvedAction{Kind: driver.KindFill, Handle: in.Handle, Text: arabicText, Replace: true})
	if r.Outcome != driver.OutcomeConfirmed || r.Verification != driver.VerificationVerified || r.InputMode != "set_text" {
		e.t.Fatalf("fill result = %+v", r)
	}
	echo := e.find(ctx, "unicode-echo")
	if got := echo.Text + "|" + echo.Name; !strings.Contains(got, arabicText) {
		e.t.Fatalf("echo = %q, want it to contain %q", got, arabicText)
	}
	back := e.find(ctx, "back")
	e.do(ctx, driver.ResolvedAction{Kind: driver.KindTap, Handle: back.Handle})
	e.find(ctx, "nav-unicode") // the home screen is back
}

func TestLiveAppleDriverIOS(t *testing.T) {
	if os.Getenv("FAHIS_APPLE_LIVE") != "1" {
		t.Skip("set FAHIS_APPLE_LIVE=1 to run against a real simulator")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Minute)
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
		t.Skipf("simulator %s does not exist; run TestLiveSimulatorWDALifecycle first", liveSimName)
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

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(home, "Library", "Caches", "fahis-test")
	proj, err := EnsureWDASource(ctx, nil, WDASource, cache)
	if err != nil {
		t.Fatal(err)
	}
	b := WDABuild{Run: g, Sim: Simctl{Run: g}, ProjectDir: proj, DerivedData: filepath.Join(cache, "wda", WDASource.Version, "dd-ios")}
	if err := b.BuildForTesting(ctx, driver.IOS, udid); err != nil {
		t.Fatal(err)
	}
	port, err := FreePort(8100, 8199)
	if err != nil {
		t.Fatal(err)
	}
	g.checkUDID(ctx, udid)
	w, err := StartWDA(ctx, b, driver.IOS, udid, port, filepath.Join(cache, "wda-driver-live.log"), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Stop(); err != nil {
			t.Errorf("Stop: %v", err)
		}
	}()

	c, err := NewClient(w.BaseURL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateSession(ctx, demoBundle); err != nil {
		t.Fatal(err)
	}
	d, err := New(ctx, c, Options{Platform: driver.IOS, BundleID: demoBundle, Apps: apps})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := d.Close(context.Background()); err != nil {
			t.Errorf("Close: %v", err)
		}
	}()
	t.Logf("scale %.2f", d.Scale())
	env := liveEnv{t: t, d: d}
	for i := 1; i <= 2; i++ {
		start := time.Now()
		env.sequence(ctx)
		t.Logf("sequence %d (Arabic fill verified): %s", i, time.Since(start).Round(time.Millisecond))
	}
}

// key presses a remote key and waits for the focus engine to settle.
func (e liveEnv) key(ctx context.Context, k string) {
	e.t.Helper()
	e.do(ctx, driver.ResolvedAction{Kind: driver.KindPressKey, Key: k})
	time.Sleep(700 * time.Millisecond)
}

// label returns the text and name of the element with the identifier.
func (e liveEnv) label(ctx context.Context, id string) string {
	e.t.Helper()
	e.find(ctx, id)
	obs, err := e.d.Observe(ctx, driver.ObserveOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	res, err := distiller.Distill(&obs, distiller.Options{})
	if err != nil {
		e.t.Fatal(err)
	}
	for _, el := range res.Elements {
		if el.ResourceID == id || el.AccessibilityID == id {
			return el.Text + "|" + el.Name
		}
	}
	return ""
}

// focused returns the identifier of the element WDA reports as focused.
func (e liveEnv) focused(ctx context.Context, c *Client) string {
	e.t.Helper()
	src, err := c.Source(ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	m := focusedRE.FindSubmatch(src)
	if m == nil {
		return ""
	}
	return string(m[1])
}

// labelNumber returns the number in s, accepting Latin and Arabic-Indic digits.
func labelNumber(s string) (int, bool) {
	n, ok := 0, false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			n, ok = n*10+int(r-'0'), true
		case r >= '\u0660' && r <= '\u0669':
			n, ok = n*10+int(r-'\u0660'), true
		case ok:
			return n, ok
		}
	}
	return n, ok
}

// tvosFocusSelectBack checks, on the Arabic (right-to-left) tvOS demo right after launch, that focus starts on
// card-1, LEFT moves it to card-2, SELECT shows card 2 in selected-label and BACK raises back-count by exactly one.
func (e liveEnv) tvosFocusSelectBack(ctx context.Context, c *Client) {
	e.t.Helper()
	e.find(ctx, "card-1")
	if f := e.focused(ctx, c); f != "card-1" {
		e.t.Fatalf("initial focus = %q, want card-1", f)
	}
	e.key(ctx, "LEFT")
	if f := e.focused(ctx, c); f != "card-2" {
		e.t.Fatalf("focus after LEFT (Arabic, RTL) = %q, want card-2", f)
	}
	e.key(ctx, "SELECT")
	sel := e.label(ctx, "selected-label")
	if n, ok := labelNumber(sel); !ok || n != 2 {
		e.t.Fatalf("selected-label = %q after LEFT, SELECT; want card 2", sel)
	}
	before, ok1 := labelNumber(e.label(ctx, "back-count"))
	e.key(ctx, "BACK")
	after, ok2 := labelNumber(e.label(ctx, "back-count"))
	if !ok1 || !ok2 || after != before+1 {
		e.t.Fatalf("back-count %d -> %d (readable %v, %v); want +1", before, after, ok1, ok2)
	}
	e.t.Logf("tvOS focus check: selected-label=%q back-count %d -> %d", sel, before, after)
}

func TestLiveAppleDriverTVOS(t *testing.T) {
	if os.Getenv("FAHIS_APPLE_LIVE") != "1" {
		t.Skip("set FAHIS_APPLE_LIVE=1 to run against a real simulator")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	g := guardRunner{t: t, inner: ExecRunner{}}
	rts, err := Simctl{Run: g}.Runtimes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := newestRuntime(rts, driver.TVOS); !ok {
		t.Skip("no tvOS simulator runtime is installed")
	}
	env, c := setupTVOS(ctx, t, g)
	env.tvosFocusSelectBack(ctx, c)
}
