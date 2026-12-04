package apple

import (
	"bytes"
	"context"
	"image"
	_ "image/png" // registers the PNG decoder for image.DecodeConfig
	"maps"
	"math"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	maxLookupChecked = 20
	boundsTolerance  = 2
	maxKeyRepeat     = 20
	secureFieldClass = typeNS + "SecureTextField"
)

// Options configures a Driver.
type Options struct {
	Platform driver.Platform // driver.IOS or driver.TVOS
	BundleID string          // foreground app expected; RawObservation.AppID and .Window
	Apps     *Apps           // may be nil: launch and terminate are then unsupported
	Now      func() time.Time
}

// Driver implements driver.Driver for an iOS or tvOS simulator through WebDriverAgent.
type Driver struct {
	c      *Client
	opts   Options
	scale  float64
	caps   driver.Capabilities
	width  int
	height int
}

var _ driver.Driver = (*Driver)(nil)

// New returns a driver on c, which must have a session. It measures the screenshot-pixel to point scale once.
func New(ctx context.Context, c *Client, opts Options) (*Driver, error) {
	if opts.Platform != driver.IOS && opts.Platform != driver.TVOS {
		return nil, errcode.New(errcode.InvalidInput, "Apple driver platform must be ios or tvos")
	}
	if c == nil || c.SessionID() == "" {
		return nil, errcode.New(errcode.SessionNotFound, "no WDA session; call CreateSession first")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	png, err := c.Screenshot(ctx)
	if err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(png))
	if err != nil {
		return nil, errcode.New(errcode.DriverError, "WDA screenshot is not a PNG image")
	}
	w, _, err := c.WindowSize(ctx)
	if err != nil {
		return nil, err
	}
	scale := math.Round(float64(cfg.Width)/w*100) / 100
	if !(scale > 0 && scale <= 4) || math.IsNaN(scale) {
		return nil, errcode.New(errcode.DriverError, "WDA screenshot and window sizes give an invalid pixel scale")
	}
	caps := capabilitiesFor(opts.Platform)
	if err := caps.Validate(); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "invalid capability table", err)
	}
	return &Driver{c: c, opts: opts, scale: scale, caps: caps, width: cfg.Width, height: cfg.Height}, nil
}

// Scale returns screenshot pixels per WDA point.
func (d *Driver) Scale() float64 { return d.scale }

func capabilitiesFor(p driver.Platform) driver.Capabilities {
	if p == driver.TVOS {
		touch := driver.Unsupported("touch is not available on tvOS")
		return driver.Capabilities{
			driver.CapTree:              driver.Supported(),
			driver.CapTap:               touch,
			driver.CapLongPress:         touch,
			driver.CapFill:              driver.Supported(),
			driver.CapUnicodeInput:      driver.Limited("unqualified until a tvOS live pass"),
			driver.CapPhysicalSwipe:     touch,
			driver.CapLogicalNavigation: driver.Supported(),
			driver.CapDPad:              driver.Supported(),
			driver.CapFocus:             driver.Supported(),
			driver.CapScreenshot:        driver.Supported(),
			driver.CapVideo:             driver.Supported(),
			driver.CapLayoutDirection:   driver.Unsupported("WDA source has no layout direction"),
			driver.CapDOM:               driver.Unsupported("no DOM on tvOS"),
			driver.CapAppInstall:        driver.Supported(),
			driver.CapAppReset:          driver.Unsupported("not tested; never terminate-and-relaunch labelled clear-data"),
			driver.CapDeepLink:          driver.Unsupported("not implemented for Apple yet"),
			driver.CapKeyPress:          driver.Unsupported("not implemented for Apple yet"),
			driver.CapMediaPush:         driver.Unsupported("not implemented for Apple yet"),
			driver.CapPermissions:       driver.Unsupported("not implemented for Apple yet"),
		}
	}
	return driver.Capabilities{
		driver.CapTree:              driver.Supported(),
		driver.CapTap:               driver.Supported(),
		driver.CapLongPress:         driver.Supported(),
		driver.CapFill:              driver.Supported(),
		driver.CapUnicodeInput:      driver.Supported(),
		driver.CapPhysicalSwipe:     driver.Supported(),
		driver.CapLogicalNavigation: driver.Unsupported("iOS has no logical navigation keys"),
		driver.CapDPad:              driver.Unsupported("iOS has no D-pad"),
		driver.CapFocus:             driver.Limited("focus reported only for some elements"),
		driver.CapScreenshot:        driver.Supported(),
		driver.CapVideo:             driver.Supported(),
		driver.CapLayoutDirection:   driver.Unsupported("WDA source has no layout direction"),
		driver.CapDOM:               driver.Unsupported("WebView DOM not inspected in schema 1"),
		driver.CapAppInstall:        driver.Supported(),
		driver.CapAppReset:          driver.Unsupported("not tested; never terminate-and-relaunch labelled clear-data"),
		driver.CapDeepLink:          driver.Unsupported("not implemented for Apple yet"),
		driver.CapKeyPress:          driver.Unsupported("not implemented for Apple yet"),
		driver.CapMediaPush:         driver.Unsupported("not implemented for Apple yet"),
		driver.CapPermissions:       driver.Unsupported("not implemented for Apple yet"),
	}
}

// Capabilities returns a copy of the capability table.
func (d *Driver) Capabilities(context.Context) (driver.Capabilities, error) {
	out := make(driver.Capabilities, len(d.caps))
	maps.Copy(out, d.caps)
	return out, nil
}

// Observe reads the WDA source into a RawObservation with a handle on every node.
func (d *Driver) Observe(ctx context.Context, _ driver.ObserveOptions) (driver.RawObservation, error) {
	src, err := d.c.Source(ctx)
	if err != nil {
		return driver.RawObservation{}, err
	}
	root, n, err := ParseSource(src, SourceOptions{Scale: d.scale, Platform: d.opts.Platform})
	if err != nil {
		return driver.RawObservation{}, err
	}
	decorate(root)
	return driver.RawObservation{
		Platform:   d.opts.Platform,
		AppID:      d.opts.BundleID,
		Context:    driver.ContextNative,
		Window:     d.opts.BundleID,
		Viewport:   driver.Viewport{Width: d.width, Height: d.height, Unit: "px"},
		Root:       root,
		NodeCount:  n,
		CapturedAt: d.opts.Now().UTC(),
	}, nil
}

// decorate puts a handle on every node and reports whether n or a descendant is displayed. XCUITest (Flutter apps
// especially) reports visible="false" on wrapper elements whose children are visible; a distiller that prunes
// hidden subtrees would then drop real controls, so such a wrapper is marked displayed. Recursion is bounded by
// ParseSource's depth limit.
func decorate(n *driver.RawNode) bool {
	n.Handle = encodeHandle(n)
	below := false
	for _, c := range n.Children {
		if decorate(c) {
			below = true
		}
	}
	if n.Displayed != nil && !*n.Displayed && below {
		t := true
		n.Displayed = &t
	}
	return below || (n.Displayed != nil && *n.Displayed)
}

// Screenshot returns the current screen as a PNG.
func (d *Driver) Screenshot(ctx context.Context) (driver.Image, error) {
	png, err := d.c.Screenshot(ctx)
	if err != nil {
		return driver.Image{}, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(png))
	if err != nil {
		return driver.Image{}, errcode.New(errcode.DriverError, "WDA screenshot is not a PNG image")
	}
	return driver.Image{PNG: png, Width: cfg.Width, Height: cfg.Height}, nil
}

// Close deletes the WDA session; one that is already gone is fine.
func (d *Driver) Close(ctx context.Context) error {
	err := d.c.DeleteSession(ctx)
	if errcode.CodeOf(err) == errcode.SessionNotFound {
		return nil
	}
	return err
}

func unsupported(msg string) error { return errcode.New(errcode.UnsupportedCapability, msg) }

func (d *Driver) require(n driver.CapabilityName) error {
	if c := d.caps.Get(n); c.Status == driver.StatusUnsupported {
		return unsupported(string(n) + " is not supported on " + string(d.opts.Platform) + ": " + c.Reason)
	}
	return nil
}

func (d *Driver) points(px [2]int) (float64, float64) {
	return float64(px[0]) / d.scale, float64(px[1]) / d.scale
}

// Execute dispatches one resolved action.
func (d *Driver) Execute(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	start := d.opts.Now()
	res := driver.ActionResult{DispatchedAt: start.UTC()}
	var err error
	switch a.Kind {
	case driver.KindTap, driver.KindLongPress:
		err = d.touch(ctx, a, &res)
	case driver.KindFill:
		err = d.fill(ctx, a, &res)
	case driver.KindSwipe:
		err = d.swipe(ctx, a)
	case driver.KindPressKey:
		err = d.pressKey(ctx, a)
	case driver.KindLaunch, driver.KindTerminate:
		err = d.app(ctx, a)
	default:
		err = unsupported("action kind " + string(a.Kind) + " is not supported")
	}
	if err != nil {
		return driver.ActionResult{}, err
	}
	res.Duration = d.opts.Now().Sub(start)
	if res.Outcome == "" {
		res.Outcome = driver.OutcomeConfirmed
	}
	return res, nil
}

func (d *Driver) touch(ctx context.Context, a driver.ResolvedAction, res *driver.ActionResult) error {
	capName := driver.CapTap
	if a.Kind == driver.KindLongPress {
		capName = driver.CapLongPress
	}
	if err := d.require(capName); err != nil {
		return err
	}
	ms := a.DurationMs
	if ms <= 0 {
		ms = 800
	}
	if a.Handle != "" {
		h, err := decodeHandle(a.Handle)
		if err != nil {
			return err
		}
		if h.I != "" || h.L != "" {
			id, rect, err := d.lookup(ctx, h)
			if err != nil {
				return err
			}
			if a.Kind == driver.KindTap {
				return d.c.Click(ctx, id)
			}
			return d.c.PerformActions(ctx, LongPress(rect.X+rect.Width/2, rect.Y+rect.Height/2, ms))
		}
		a.Point[0], a.Point[1] = h.B.Center()
	}
	res.UsedCoordinates = true
	x, y := d.points(a.Point)
	if a.Kind == driver.KindTap {
		return d.c.PerformActions(ctx, Tap(x, y))
	}
	return d.c.PerformActions(ctx, LongPress(x, y, ms))
}

func predicateEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s)
}

// lookup finds the one element the handle describes: identifier first, else class and label, then keeps the
// candidates whose frame matches the observed bounds.
func (d *Driver) lookup(ctx context.Context, h handleData) (string, Rect, error) {
	var ids []string
	var err error
	if h.I != "" {
		ids, err = d.c.FindElements(ctx, "accessibility id", h.I)
	} else {
		pred := "type == '" + predicateEscape(h.C) + "' AND label == '" + predicateEscape(h.L) + "'"
		ids, err = d.c.FindElements(ctx, "predicate string", pred)
	}
	if err != nil {
		return "", Rect{}, err
	}
	if len(ids) > maxLookupChecked {
		return "", Rect{}, errcode.New(errcode.AmbiguousSelector, "too many elements match the handle to tell which one was observed")
	}
	var found []string
	var rect Rect
	for _, id := range ids {
		r, err := d.c.Rect(ctx, id)
		if err != nil {
			return "", Rect{}, err
		}
		if d.matches(r, h.B) {
			found = append(found, id)
			rect = r
		}
	}
	switch len(found) {
	case 1:
		return found[0], rect, nil
	case 0:
		return "", Rect{}, errcode.New(errcode.StaleReference, "no element matches the handle in the current screen")
	}
	return "", Rect{}, errcode.New(errcode.AmbiguousSelector, "more than one element matches the handle")
}

func (d *Driver) matches(r Rect, b driver.Bounds) bool {
	got := pxRect(r.X, r.Y, r.Width, r.Height, d.scale)
	for i := range got {
		if diff := got[i] - b[i]; diff > boundsTolerance || diff < -boundsTolerance {
			return false
		}
	}
	return true
}

func (d *Driver) fill(ctx context.Context, a driver.ResolvedAction, res *driver.ActionResult) error {
	if err := d.require(driver.CapFill); err != nil {
		return err
	}
	switch a.InputMode {
	case "", "auto", "set_text":
	case "ime":
		return unsupported("input mode ime is not supported on Apple platforms")
	default:
		return errcode.New(errcode.InvalidInput, "input mode is not valid")
	}
	if a.Handle == "" {
		return errcode.New(errcode.InvalidInput, "fill needs an element handle")
	}
	h, err := decodeHandle(a.Handle)
	if err != nil {
		return err
	}
	if h.I == "" && h.L == "" {
		return errcode.New(errcode.InvalidInput, "fill target has no identifier or label to find it by")
	}
	id, _, err := d.lookup(ctx, h)
	if err != nil {
		return err
	}
	var p progress
	if err := p.mutate(func() error { return d.c.Click(ctx, id) }); err != nil {
		return err
	}
	target, targetSecure, err := d.fillTarget(ctx, id, h.B)
	if err != nil {
		return p.after(err)
	}
	secret := a.Secret || h.C == secureFieldClass || targetSecure
	if a.Replace {
		if err := p.mutate(func() error { return d.c.Clear(ctx, target) }); err != nil {
			return err
		}
	}
	expected := norm.NFC.String(a.Text)
	expectedKnown := true
	if !a.Replace && !secret {
		// Typing appends: the expected result is the initial content plus the text. A placeholder is not content.
		initial, ok := d.readValue(ctx, target)
		if ph, pok := d.readAttr(ctx, target, "placeholderValue"); ok && pok && ph == initial {
			initial = ""
		}
		expected = norm.NFC.String(initial + a.Text)
		expectedKnown = ok
	}
	if err := p.mutate(func() error { return d.c.SetValue(ctx, target, a.Text) }); err != nil {
		return err
	}
	res.InputMode = "set_text"
	if secret || !expectedKnown {
		res.Verification = driver.VerificationUnavailable
		return nil
	}
	got, ok := d.readValue(ctx, target)
	if !ok {
		res.Verification = driver.VerificationUnavailable
		return nil
	}
	if norm.NFC.String(got) == expected {
		res.Verification = driver.VerificationVerified
		return nil
	}
	res.Verification = driver.VerificationMismatch
	res.Outcome = driver.OutcomeFailed
	return nil
}

func (d *Driver) readAttr(ctx context.Context, id, name string) (string, bool) {
	v, ok, err := d.c.Attribute(ctx, id, name)
	return v, ok && err == nil
}

func (d *Driver) readValue(ctx context.Context, id string) (string, bool) {
	return d.readAttr(ctx, id, "value")
}

var editableClasses = map[string]bool{
	typeNS + "TextField": true, typeNS + "SecureTextField": true, typeNS + "SearchField": true, typeNS + "TextView": true,
}

// fillTarget returns the one element the fill acts on after the click: the looked-up element when it holds the
// focus, else the focused element when it is an editable field lying within the handle's observed bounds (Flutter
// exposes a twin element for the identifier and focuses the real field). Anything else is refused before typing.
func (d *Driver) fillTarget(ctx context.Context, id string, b driver.Bounds) (string, bool, error) {
	active, err := d.c.ActiveElement(ctx)
	if err != nil {
		return "", false, err
	}
	if active == id {
		// The type read only decides whether the value must stay unread; a failed read keeps the old behaviour.
		class, ok, err := d.c.Attribute(ctx, id, "type")
		return id, err == nil && ok && class == secureFieldClass, nil
	}
	notTarget := func() (string, bool, error) {
		return "", false, errcode.New(errcode.PreconditionFailed, "focused element is not the target field").WithOutcome(errcode.Failed)
	}
	class, ok, err := d.c.Attribute(ctx, active, "type")
	if err != nil {
		return "", false, err
	}
	if !ok || !editableClasses[class] {
		return notTarget()
	}
	r, err := d.c.Rect(ctx, active)
	if err != nil {
		return "", false, err
	}
	got := pxRect(r.X, r.Y, r.Width, r.Height, d.scale)
	if got[0] < b[0]-boundsTolerance || got[1] < b[1]-boundsTolerance ||
		got[2] > b[2]+boundsTolerance || got[3] > b[3]+boundsTolerance {
		return notTarget()
	}
	return active, class == secureFieldClass, nil
}

// progress tracks whether a mutating request of one action has been sent, so that a later error never claims
// the action did not start.
type progress struct{ dispatched bool }

// after marks err as uncertain when something was already dispatched, unless the failing call reported failed.
func (p *progress) after(err error) error {
	if err == nil || !p.dispatched {
		return err
	}
	e, ok := errcode.As(err)
	if !ok {
		return errcode.Wrap(errcode.DriverError, "driver call failed after a request was sent", err).WithOutcome(errcode.Unknown)
	}
	if e.Outcome == errcode.Failed {
		return err
	}
	return e.WithOutcome(errcode.Unknown)
}

// mutate runs one mutating request. The first one keeps the client's own outcome; once any request was sent, a
// failing one is uncertain.
func (p *progress) mutate(fn func() error) error {
	err := p.after(fn())
	p.dispatched = true
	return err
}

func (d *Driver) swipe(ctx context.Context, a driver.ResolvedAction) error {
	if err := d.require(driver.CapPhysicalSwipe); err != nil {
		return err
	}
	ms := a.DurationMs
	if ms <= 0 {
		ms = 300
	}
	x1, y1 := d.points(a.From)
	x2, y2 := d.points(a.To)
	return d.c.PerformActions(ctx, Swipe(x1, y1, x2, y2, ms))
}

var tvosKeys = map[string]string{"UP": "up", "DOWN": "down", "LEFT": "left", "RIGHT": "right",
	"SELECT": "select", "BACK": "menu", "HOME": "home"}

func (d *Driver) pressKey(ctx context.Context, a driver.ResolvedAction) error {
	var button string
	if d.opts.Platform == driver.TVOS {
		if err := d.require(driver.CapDPad); err != nil {
			return err
		}
		button = tvosKeys[a.Key]
	} else if a.Key == "HOME" {
		button = "home"
	}
	if button == "" {
		return unsupported("key " + clip(a.Key, 32) + " is not supported on " + string(d.opts.Platform))
	}
	n := a.Repeat
	if n == 0 {
		n = 1
	}
	if n < 0 || n > maxKeyRepeat {
		return errcode.New(errcode.InvalidInput, "key repeat must be between 1 and 20")
	}
	var p progress
	for range n {
		if err := p.mutate(func() error { return d.c.PressButton(ctx, d.opts.Platform, button) }); err != nil {
			return err
		}
	}
	return nil
}

func (d *Driver) app(ctx context.Context, a driver.ResolvedAction) error {
	if d.opts.Apps == nil {
		return unsupported("no app manager is configured for launch and terminate")
	}
	id := a.TargetApp
	if id == "" {
		id = driver.AppID(d.opts.BundleID)
	}
	var err error
	if a.Kind == driver.KindLaunch {
		err = d.opts.Apps.Launch(ctx, id)
	} else {
		err = d.opts.Apps.Terminate(ctx, id)
	}
	switch errcode.CodeOf(err) {
	case errcode.InvalidInput, errcode.PolicyDenied:
		return err // rejected before simctl ran
	}
	// The simctl subprocess may have run whatever it reported.
	return (&progress{dispatched: true}).after(err)
}
