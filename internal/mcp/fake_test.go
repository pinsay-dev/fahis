package mcp

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

func bptr(b bool) *bool { return &b }

// fakeDriver serves scripted observations and a flat-colour screenshot.
type fakeDriver struct {
	mu       sync.Mutex
	scene    func() driver.RawObservation
	executed []driver.ResolvedAction
	closed   int
	closeErr error
	shotW    int
	shotH    int
	shotErr  error
	// shotPNG, when set, is returned verbatim as the screenshot.
	shotPNG []byte
	// onShot runs inside Screenshot (tests change the scene mid-capture).
	onShot func()
	// onExecute runs inside Execute (tests mutate the scene).
	onExecute func(driver.ResolvedAction)
	// outcome overrides the confirmed outcome of Execute when set.
	outcome string
	// executeErr, when set, is returned by Execute with the result.
	executeErr error
	// observeErr, when set, is returned by Observe.
	observeErr error
}

func (f *fakeDriver) Capabilities(context.Context) (driver.Capabilities, error) {
	return driver.Capabilities{
		driver.CapTree:       driver.Supported(),
		driver.CapDPad:       driver.Supported(),
		driver.CapTap:        driver.Supported(),
		driver.CapFill:       driver.Supported(),
		driver.CapFocus:      driver.Supported(),
		driver.CapScreenshot: driver.Supported(),
		driver.CapVideo:      driver.Unsupported("not supported by the fake"),
	}, nil
}

func (f *fakeDriver) Observe(context.Context, driver.ObserveOptions) (driver.RawObservation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.observeErr != nil {
		return driver.RawObservation{}, f.observeErr
	}
	return f.scene(), nil
}

func (f *fakeDriver) Execute(_ context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
	f.mu.Lock()
	f.executed = append(f.executed, ra)
	hook, outcome, err := f.onExecute, f.outcome, f.executeErr
	f.mu.Unlock()
	if hook != nil {
		hook(ra)
	}
	if outcome == "" {
		outcome = driver.OutcomeConfirmed
	}
	return driver.ActionResult{Outcome: outcome, DispatchedAt: time.Now().UTC(), Duration: time.Millisecond}, err
}

func (f *fakeDriver) Screenshot(context.Context) (driver.Image, error) {
	f.mu.Lock()
	hook, w, h, err, raw := f.onShot, f.shotW, f.shotH, f.shotErr, f.shotPNG
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	if raw != nil {
		return driver.Image{PNG: raw}, nil
	}
	if err != nil {
		return driver.Image{}, err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 120, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return driver.Image{PNG: buf.Bytes(), Width: w, Height: h}, nil
}

func (f *fakeDriver) Close(context.Context) error {
	f.mu.Lock()
	f.closed++
	err := f.closeErr
	f.mu.Unlock()
	return err
}

func (f *fakeDriver) setScene(s func() driver.RawObservation) {
	f.mu.Lock()
	f.scene = s
	f.mu.Unlock()
}

func (f *fakeDriver) closedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

// fakeOpener opens sessions on fresh fakeDrivers (or fails).
type fakeOpener struct {
	mu      sync.Mutex
	drivers []*fakeDriver
	newDrv  func() *fakeDriver
	err     error
	opts    []target.Options
	events  []string // "locale:<l>" and "launch", in call order
	noAppID bool     // the opened target has no app id
}

func (o *fakeOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.opts = append(o.opts, opt)
	if o.err != nil {
		return nil, o.err
	}
	d := o.newDrv()
	o.drivers = append(o.drivers, d)
	caps, _ := d.Capabilities(context.Background())
	appID := driver.AppID("dev.pinsay.fahis.demo")
	if o.noAppID {
		appID = ""
	}
	return &target.Opened{
		Session:      session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: caps,
		Platform:     driver.Android,
		AppID:        appID,
		Warnings:     []string{"unicode IME not available: fake"},
		SetLocale: func(_ context.Context, l string) error {
			o.mu.Lock()
			o.events = append(o.events, "locale:"+l)
			o.mu.Unlock()
			return nil
		},
		Launch: func(context.Context) error {
			o.mu.Lock()
			o.events = append(o.events, "launch")
			o.mu.Unlock()
			return nil
		},
	}, nil
}

func (o *fakeOpener) last() *fakeDriver {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.drivers[len(o.drivers)-1]
}

func rawBase(root *driver.RawNode) driver.RawObservation {
	return driver.RawObservation{
		Platform: driver.Android, AppID: "dev.pinsay.fahis.demo", Context: driver.ContextNative, Window: "MainActivity",
		Viewport: driver.Viewport{Width: 1080, Height: 2400, Unit: "px", Insets: [4]int{0, 72, 0, 96}},
		Locale:   "ar-SA", LayoutDirection: "rtl",
		Root:       root,
		CapturedAt: time.Now().UTC(),
	}
}

func rawRoot(children ...*driver.RawNode) *driver.RawNode {
	return &driver.RawNode{
		Class: "android.widget.FrameLayout", Package: "dev.pinsay.fahis.demo", Enabled: true, Displayed: bptr(true),
		Bounds: driver.Bounds{0, 0, 1080, 2400}, Children: children,
	}
}

func rawButton(i int, text string, b driver.Bounds, focused bool) *driver.RawNode {
	return &driver.RawNode{
		Class: "android.widget.Button", Package: "dev.pinsay.fahis.demo", ResourceID: fmt.Sprintf("app:id/btn%d", i),
		Text: text, Bounds: b, Index: i, Enabled: true, Displayed: bptr(true), Clickable: true, Focusable: true,
		Focused: bptr(focused),
	}
}

// listScene is n buttons stacked in rows (each its own resource id), the button at focus (if >= 0) focused.
func listScene(n, focus int) func() driver.RawObservation {
	return func() driver.RawObservation {
		var kids []*driver.RawNode
		for i := 0; i < n; i++ {
			kids = append(kids, rawButton(i, fmt.Sprintf("Item %d", i), driver.Bounds{0, i * 8, 1080, i*8 + 8}, i == focus))
		}
		return rawBase(rawRoot(kids...))
	}
}

// loginBounds is the password field of loginScene.
var loginBounds = driver.Bounds{80, 600, 1000, 700}

// loginScene has a title, a password field (sensitive) and a Sign in button; sensitiveShift moves the
// password field down (a layout change during a capture).
func loginScene(shift int) func() driver.RawObservation {
	return func() driver.RawObservation {
		b := loginBounds
		b[1] += shift
		b[3] += shift
		title := &driver.RawNode{Class: "android.widget.TextView", Package: "dev.pinsay.fahis.demo", Text: "Welcome",
			Bounds: driver.Bounds{80, 200, 1000, 300}, Enabled: true, Displayed: bptr(true), Heading: true}
		pass := &driver.RawNode{Class: "android.widget.EditText", Package: "dev.pinsay.fahis.demo", ResourceID: "app:id/pass",
			Text: "hunter2", Bounds: b, Index: 1, Enabled: true, Displayed: bptr(true), Editable: true, Password: true,
			Focusable: true, Clickable: true}
		btn := rawButton(2, "Sign in", driver.Bounds{80, 800, 1000, 900}, true)
		return rawBase(rawRoot(title, pass, btn))
	}
}

func newFakeOpener(scene func() driver.RawObservation) *fakeOpener {
	return &fakeOpener{newDrv: func() *fakeDriver {
		return &fakeDriver{scene: scene, shotW: 540, shotH: 1200}
	}}
}

var errUnreachable = errcode.New(errcode.PrerequisiteMissing, "device is not connected")

func (f *fakeDriver) executeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.executed)
}

// formScene is a title, a text field and two buttons.
func formScene() func() driver.RawObservation {
	return func() driver.RawObservation {
		title := &driver.RawNode{Class: "android.widget.TextView", Package: "dev.pinsay.fahis.demo", Text: "Welcome",
			Bounds: driver.Bounds{80, 200, 1000, 300}, Enabled: true, Displayed: bptr(true), Heading: true}
		name := &driver.RawNode{Class: "android.widget.EditText", Package: "dev.pinsay.fahis.demo", ResourceID: "app:id/name",
			Bounds: driver.Bounds{80, 400, 1000, 500}, Index: 1, Enabled: true, Displayed: bptr(true), Editable: true,
			Focusable: true, Clickable: true}
		return rawBase(rawRoot(title, name,
			rawButton(2, "Next", driver.Bounds{80, 800, 1000, 900}, false),
			rawButton(3, "Back", driver.Bounds{80, 1000, 1000, 1100}, false)))
	}
}
