package apple

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/png" // registers the PNG decoder for image.DecodeConfig
	"maps"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/pinsay-dev/fahis/internal/action"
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
	Apps     AppOps          // may be nil: launch and terminate are then unsupported
	Remote   bool            // true: the device is a TestingBot iPhone (the remote capability table)
	Launched bool            // true: creating c's session has just launched the app (Client.CreateSession)
	Now      func() time.Time
}

// AppOps is what the driver needs to manage the app under test: simctl on a simulator (*Apps), Appium mobile:
// scripts on a TestingBot iPhone (*RemoteApps).
type AppOps interface {
	Launch(ctx context.Context, id driver.AppID) error
	LaunchWithArguments(ctx context.Context, id driver.AppID, args []string) error
	Terminate(ctx context.Context, id driver.AppID) error
	OpenURL(ctx context.Context, bundleID, url string) error
	Reset(ctx context.Context, id driver.AppID) error
}

// Driver implements driver.Driver for an iOS or tvOS simulator through WebDriverAgent.
type Driver struct {
	c      *Client
	opts   Options
	scale  float64
	caps   driver.Capabilities
	width  int
	height int

	approvedMu sync.Mutex
	approved   map[string]bool // link schemes approved by approveLinkScheme

	// keyboardLeft is set when hide_keyboard left a keyboard on screen (no Done or Hide key): taps and long-presses
	// then check the keyboard's frame first (requireKeyboardClear), until a check finds no keyboard.
	keyboardLeft atomic.Bool

	launchAsked atomic.Bool // app(): the launch the action asked for was handed to the app manager

	// pidMu guards pidBase and crash: the app under test's process id learned while it was in front (0 = not yet),
	// and the latched crash detail ("" = none). Both are cleared when the driver itself starts or stops the app.
	pidMu   sync.Mutex
	pidBase int
	crash   string
}

var _ driver.Driver = (*Driver)(nil)

// SnapshotMaxDepth is the WDA snapshotMaxDepth Fahis sets on every session. WDA's default (50) cuts React Native
// and Expo screens: a system photo picker presented over one kept only its toolbar container. 62 is the deepest
// XCTest returns: above it, WDA's source of a tree that deep fails with a stale-element error (measured on iOS
// 27.2, 2026-12-04).
const SnapshotMaxDepth = 62

// New returns a driver on c, which must have a session. It measures the screenshot-pixel to point scale once.
func New(ctx context.Context, c *Client, opts Options) (*Driver, error) {
	if opts.Platform != driver.IOS && opts.Platform != driver.TVOS {
		return nil, errcode.New(errcode.InvalidInput, "Apple driver platform must be ios or tvos")
	}
	if c == nil || c.SessionID() == "" {
		return nil, errcode.New(errcode.SessionNotFound, "no WDA session; call CreateSession first")
	}
	if opts.Remote && opts.Platform != driver.IOS {
		return nil, errcode.New(errcode.InvalidInput, "TestingBot supports iOS only")
	}
	if a, ok := opts.Apps.(*Apps); ok && a == nil {
		opts.Apps = nil // a nil *Apps is "no app manager", not a non-nil interface
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	d := &Driver{c: c, opts: opts}
	if err := d.setUp(ctx, func() error { return c.SetSnapshotMaxDepth(ctx, SnapshotMaxDepth) }); errors.Is(err, driver.ErrAppCrashed) {
		return nil, err
	} else if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "cannot set the WDA snapshot depth", err)
	}
	var png []byte
	if err := d.setUp(ctx, func() (err error) { png, err = c.Screenshot(ctx); return err }); err != nil {
		return nil, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(png))
	if err != nil {
		return nil, errcode.New(errcode.DriverError, "WDA screenshot is not a PNG image")
	}
	var w float64
	if err := d.setUp(ctx, func() (err error) { w, _, err = c.WindowSize(ctx); return err }); err != nil {
		return nil, err
	}
	scale := math.Round(float64(cfg.Width)/w*100) / 100
	if !(scale > 0 && scale <= 4) || math.IsNaN(scale) {
		return nil, errcode.New(errcode.DriverError, "WDA screenshot and window sizes give an invalid pixel scale")
	}
	caps := capabilitiesFor(opts.Platform, opts.Apps != nil, opts.Remote)
	if err := caps.Validate(); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "invalid capability table", err)
	}
	d.scale, d.caps, d.width, d.height = scale, caps, cfg.Width, cfg.Height
	return d, nil
}

// setUp does one of New's calls. A hub, or the WebDriverAgent that has just launched the app (Options.Launched), refuses it when the app is not running (crashedErr): the app crashed while the
// session was set up, often one an earlier test of the session left dying; when the app runs by now the call is done
// again. None of these calls acts on the app.
func (d *Driver) setUp(ctx context.Context, call func() error) error {
	err := call()
	if err == nil {
		return nil
	}
	remote := d.c.Remote()
	err, started := d.crashedErr(ctx, err, remote || d.opts.Launched)
	switch {
	case started:
		return call()
	case errors.Is(err, driver.ErrAppCrashed) && !remote:
		return errcode.Wrap(errcode.PreconditionFailed, driver.AppCrashedMessage+" (it ended right after the setup launch)", driver.ErrAppCrashed)
	case errors.Is(err, driver.ErrAppCrashed):
		return errcode.Wrap(errcode.PreconditionFailed, driver.AppCrashedMessage+" (it ended while the session was being set up; "+
			"a test that ran before in the same session may have caused it)", driver.ErrAppCrashed)
	}
	return err
}

// Scale returns screenshot pixels per WDA point.
func (d *Driver) Scale() float64 { return d.scale }

// capabilitiesFor builds the table. simulator is true when the driver has a simctl app manager (Options.Apps): the
// simctl-based operations need a simulator, key presses and clearing need only WDA. remote is true for a TestingBot
// iPhone (iOS only): the simulator table with the overrides of remoteCapabilities.
func capabilitiesFor(p driver.Platform, simulator, remote bool) driver.Capabilities {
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
	caps := driver.Capabilities{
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
		driver.CapAppReset:          simOnly(simulator),
		driver.CapDeepLink:          simOnly(simulator),
		driver.CapKeyPress:          driver.Supported(),
		driver.CapMediaPush:         simOnly(simulator),
		driver.CapPermissions:       simOnly(simulator),
	}
	if remote {
		remoteCapabilities(caps)
	}
	return caps
}

// remoteCapabilities overrides the iOS simulator table for a TestingBot real iPhone (PLAN § B2).
func remoteCapabilities(caps driver.Capabilities) {
	caps[driver.CapDeepLink] = driver.Supported()
	caps[driver.CapAppReset] = driver.Supported()
	caps[driver.CapKeyPress] = driver.Limited("home does not leave the app on TestingBot real iPhones")
	caps[driver.CapUnicodeInput] = driver.Limited("set_value with read-back verification")
	caps[driver.CapAppInstall] = driver.Unsupported("TestingBot installs the app at session start; no installs during a session")
	caps[driver.CapMediaPush] = driver.Unsupported("pushing files is not available on TestingBot real iPhones")
	caps[driver.CapPermissions] = driver.Unsupported("permission changes need a simulator; TestingBot grants nothing at runtime on real iPhones")
	caps[driver.CapVideo] = driver.Unsupported("local screen recording is not available on TestingBot; testingbot.cloudVideo records in TestingBot's cloud")
}

func simOnly(simulator bool) driver.Capability {
	if simulator {
		return driver.Supported()
	}
	return driver.Unsupported("needs a simulator")
}

// Capabilities returns a copy of the capability table.
func (d *Driver) Capabilities(context.Context) (driver.Capabilities, error) {
	out := make(driver.Capabilities, len(d.caps))
	maps.Copy(out, d.caps)
	return out, nil
}

// Observe reads the WDA source into a RawObservation with a handle on every node.
func (d *Driver) Observe(ctx context.Context, _ driver.ObserveOptions) (driver.RawObservation, error) {
	src, appID, crash, err := d.source(ctx)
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
		AppID:      appID,
		AppCrash:   crash,
		Context:    driver.ContextNative,
		Window:     appID,
		Viewport:   driver.Viewport{Width: d.width, Height: d.height, Unit: "px"},
		Root:       root,
		NodeCount:  n,
		CapturedAt: d.opts.Now().UTC(),
	}, nil
}

// source reads the tree of the app in front and names it, with the crash checkCrash finds. The session's own /source describes the session's app,
// which is gone after a terminate and blocks after home, so the front app is asked first (session-less
// activeAppInfo): the session's app in front reads the session source as before; another app (SpringBoard, a system
// dialog) reads the session-less source, and the observation names that app. A failing activeAppInfo falls back to the
// session source. A session source that says its app is gone while that app is still named in front is asked again,
// front app first (errSourceGone). A hub names no front app and reads no screen after a crash: that is crashedErr's
// error, or one more read when the app has started.
func (d *Driver) source(ctx context.Context) ([]byte, string, string, error) {
	src, app, crash, err := d.readFront(ctx)
	if err == nil {
		return src, app, crash, nil
	}
	err, started := d.crashedErr(ctx, err, d.c.Remote())
	if started {
		return d.readFront(ctx)
	}
	return nil, "", "", err
}

// readFront is readSource, asked again while it says errSourceGone; that error never leaves it. All the reads after the
// first share sourceGoneWait, so one that stalls ends with it.
func (d *Driver) readFront(ctx context.Context) ([]byte, string, string, error) {
	src, app, crash, err := d.readSource(ctx)
	var gone errSourceGone
	if !errors.As(err, &gone) {
		return src, app, crash, err
	}
	again, cancel := context.WithTimeout(ctx, sourceGoneWait)
	defer cancel()
	for range sourceGoneReads {
		if !waitSourceGone(again, sourceGonePoll) {
			break
		}
		src, app, crash, err = d.readSource(again)
		if err != nil && again.Err() != nil && ctx.Err() == nil {
			break // the limit ended this read
		}
		if !errors.As(err, &gone) {
			return src, app, crash, err
		}
	}
	switch {
	case ctx.Err() != nil:
		return nil, "", "", ctx.Err()
	case gone.crash != "":
		return nil, "", "", appCrashed(gone.crash)
	}
	return nil, "", "", errcode.Wrap(errcode.DriverError, "WebDriverAgent names the app under test in front but cannot read its screen", gone.error)
}

func (d *Driver) readSource(ctx context.Context) ([]byte, string, string, error) {
	own := d.opts.BundleID
	front, pid, ferr := d.c.ActiveApp(ctx)
	var crash string
	if ferr == nil {
		crash = d.checkCrash(ctx, front, pid)
	} else {
		d.pidMu.Lock()
		crash = d.crash // the front app is unknown: a latched crash is still reported
		d.pidMu.Unlock()
	}
	if ferr == nil && front != "" && own != "" && front != own {
		src, err := d.c.FrontSource(ctx)
		if err != nil {
			return nil, "", "", err
		}
		return src, front, crash, nil
	}
	src, err := d.c.Source(ctx)
	if err == nil {
		return src, own, crash, nil
	}
	if ferr == nil && front != "" && sourceGone(err) && !(d.c.Remote() && AppNotRunning(err)) {
		return nil, "", "", errSourceGone{err, crash}
	}
	return nil, "", "", err
}

// errSourceGone is readSource's error when the session source says the app is gone while WebDriverAgent still names it
// in front. For a moment after a crash both are true and the session-less source is already the home screen, so that
// tree is never taken for the app's: the front app is asked again until the two agree, for at most sourceGoneWait
// (a slow hub) or sourceGoneReads more reads.
type errSourceGone struct {
	error
	crash string // what checkCrash knows already: reported when the source stays gone
}

func (e errSourceGone) Unwrap() error { return e.error }

const (
	sourceGonePoll  = 100 * time.Millisecond
	sourceGoneReads = 50
)

var sourceGoneWait = 5 * time.Second // tests shorten it

// waitSourceGone waits d, or until ctx ends (false). Tests replace it, so none sleeps for it.
var waitSourceGone = waitFor

func waitFor(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}

// startingAppWait is how long an app Fahis has not seen in front may take to start before "not running" is a crash.
const startingAppWait = time.Second

// waitStartingApp waits d, or until ctx ends (false). Tests replace it, so none sleeps for it.
var waitStartingApp = waitFor

// crashedErr turns a hub's refusal to read because the app is not running (AppNotRunning) into the crash's
// PRECONDITION_FAILED error (driver.ErrAppCrashed), once the app's state confirms it. The end of a process Fahis saw is
// latched like checkCrash does; an app not seen yet may still be starting, so its state must hold for startingAppWait and
// nothing is latched. started reports that the app runs by now: the screen can be read again. Any other error, and a
// refusal whose state is unknown, is returned as it is. A local WebDriverAgent also refuses after simctl terminated the
// app, so there it is never a crash (own false; checkCrash finds those), except while New sets up a session that has just
// launched the app itself: nothing else stopped it.
func (d *Driver) crashedErr(ctx context.Context, err error, own bool) (_ error, started bool) {
	if !AppNotRunning(err) || !own || d.opts.BundleID == "" {
		return err, false
	}
	d.pidMu.Lock()
	base, detail := d.pidBase, d.crash
	d.pidMu.Unlock()
	if detail == "" {
		state, serr := d.c.AppState(ctx, d.opts.BundleID)
		if serr == nil && state == AppStateNotRunning && base == 0 {
			if !waitStartingApp(ctx, startingAppWait) {
				return err, false
			}
			state, serr = d.c.AppState(ctx, d.opts.BundleID)
		}
		switch {
		case serr != nil:
			return err, false
		case state != AppStateNotRunning:
			return err, true
		case base == 0:
			detail = "it ended before Fahis saw it in front"
		default:
			if detail = d.latchEnded(base); detail == "" {
				return err, false
			}
		}
	}
	return appCrashed(detail), false
}

// appCrashed is the error of a crash after which no screen can be read.
func appCrashed(detail string) error {
	return errcode.Wrap(errcode.PreconditionFailed, driver.AppCrashedMessage+" ("+detail+"); its screen cannot be read", driver.ErrAppCrashed)
}

// latchEnded latches the end of process base and returns the crash detail; "" when resetPID ran meanwhile.
func (d *Driver) latchEnded(base int) string {
	d.pidMu.Lock()
	defer d.pidMu.Unlock()
	if d.pidBase == base { // otherwise resetPID ran (d.crash is ""), or another observation latched this crash first
		d.crash, d.pidBase = fmt.Sprintf("process %d ended", base), 0
	}
	return d.crash
}

// checkCrash compares the app under test's process with the one learned while it was in front (front and pid are
// this observation's front app): the same app in front with another pid, or another app in front while WDA says the
// app is not running, is a crash (ASR-02: iOS crashes were never reported, so an absence check passed on the home
// screen). A crash stays reported until resetPID. Nothing is reported before the app was seen in front, nor when WDA
// names no pid or cannot tell the app's state.
func (d *Driver) checkCrash(ctx context.Context, front string, pid int) string {
	own := d.opts.BundleID
	if own == "" {
		return ""
	}
	d.pidMu.Lock()
	base, latched := d.pidBase, d.crash
	if latched == "" && front == own && pid > 0 && base == 0 {
		d.pidBase = pid
	}
	d.pidMu.Unlock()
	if latched != "" || front == "" || base == 0 {
		return latched // a latched crash is reported also when WDA names no front app
	}
	var detail string
	switch {
	case front == own && pid > 0 && pid != base:
		detail = fmt.Sprintf("process %d ended; iOS started the app again as process %d", base, pid)
	case front != own:
		if state, err := d.c.AppState(ctx, own); err != nil || state != AppStateNotRunning {
			return ""
		}
		detail = fmt.Sprintf("process %d ended", base)
	default:
		return ""
	}
	d.pidMu.Lock()
	defer d.pidMu.Unlock()
	if d.pidBase != base { // resetPID ran meanwhile (d.crash is ""), or another observation latched this crash first
		return d.crash
	}
	d.crash, d.pidBase = detail, 0
	return detail
}

// AppUnderTestInFront reports whether WDA says the app under test runs in the foreground (apps/state 4). With
// SpringBoard named in front, that tells a system alert over the app from the home screen (the runner's launch check).
func (d *Driver) AppUnderTestInFront(ctx context.Context) (bool, error) {
	if d.opts.BundleID == "" {
		return false, nil
	}
	state, err := d.c.AppState(ctx, d.opts.BundleID)
	return state == AppStateRunningForeground, err
}

// AppUnderTestNotRunning reports whether WDA says the app under test's process does not run (apps/state 1). The runner
// asks it after a launch that did not answer: an app that died while starting. A launch is "terminate, then launch": when
// the app manager says the launch command itself was never sent (the terminate before it did not answer), "not running"
// is no crash and the answer is an UNSUPPORTED_CAPABILITY error (the runner's probe stops on it).
func (d *Driver) AppUnderTestNotRunning(ctx context.Context) (bool, error) {
	if d.opts.BundleID == "" {
		return false, errcode.New(errcode.UnsupportedCapability, "no app under test")
	}
	if !d.launchAsked.Load() {
		return false, errcode.New(errcode.UnsupportedCapability, "the launch command was not sent")
	}
	if ls, ok := d.opts.Apps.(interface{ LaunchSent() bool }); ok && !ls.LaunchSent() {
		return false, errcode.New(errcode.UnsupportedCapability, "the launch command was not sent")
	}
	state, err := d.c.AppState(ctx, d.opts.BundleID)
	return err == nil && state == AppStateNotRunning, err
}

// ForgetLaunch drops the evidence of earlier launches: the runner calls it before each launch it will probe
// (AppUnderTestNotRunning), so a launch that never reaches the driver is not judged by the one before it.
func (d *Driver) ForgetLaunch() { d.launchAsked.Store(false) }

// resetPID forgets the app's pid and any latched crash: the driver itself started, stopped or reset the app.
func (d *Driver) resetPID() {
	d.pidMu.Lock()
	d.pidBase, d.crash = 0, ""
	d.pidMu.Unlock()
}

// sourceGone reports the errors WDA gives for the session's app having stopped: its refusal that names the app as not
// running, a stale element reference or its unnamed server error.
func sourceGone(err error) bool {
	if AppNotRunning(err) {
		return true
	}
	ec, ok := errcode.As(err)
	if !ok {
		return false
	}
	return ec.Code == errcode.StaleReference || (ec.Code == errcode.DriverError && strings.HasSuffix(ec.Message, ": server error"))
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
	case driver.KindHideKeyboard:
		err = d.hideKeyboard(ctx, &res)
	case driver.KindLaunch, driver.KindTerminate:
		err = d.app(ctx, a)
	case driver.KindOpenLink:
		err = d.openLink(ctx, a, &res)
	case driver.KindEraseText:
		err = d.eraseText(ctx, a)
	case driver.KindClearState:
		err = d.clearState(ctx, a)
	case driver.KindAddMedia:
		err = d.addMedia(ctx, a)
	default:
		err = unsupported("action kind " + string(a.Kind) + " is not supported")
	}
	switch a.Kind {
	case driver.KindLaunch, driver.KindTerminate, driver.KindClearState, driver.KindOpenLink:
		if a.TargetApp == "" || string(a.TargetApp) == d.opts.BundleID {
			d.resetPID() // the driver itself (re)started or stopped the app: its next process is not a crash
		}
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
	op := "tap"
	if a.Kind == driver.KindLongPress {
		op = "long-press"
	}
	if a.Handle != "" {
		h, err := decodeHandle(a.Handle)
		if err != nil {
			return err
		}
		cx, cy := h.B.Center()
		if err := d.requireKeyboardClear(ctx, op, [2]int{cx, cy}); err != nil {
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
		a.Point[0], a.Point[1] = cx, cy
	} else if err := d.requireKeyboardClear(ctx, op, a.Point); err != nil {
		return err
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

// lookup finds the one element the handle describes: identifier first, else class and label (or placeholder, or class alone), then keeps the
// candidates whose frame matches the observed bounds; several such candidates are told apart by their type
// (a SwiftUI wrapper repeats its control's identifier and frame).
func (d *Driver) lookup(ctx context.Context, h handleData) (string, Rect, error) {
	var ids []string
	var err error
	if h.I != "" {
		ids, err = d.c.FindElements(ctx, "accessibility id", h.I)
	} else {
		pred := "type == '" + predicateEscape(h.C) + "'"
		switch {
		case h.L != "":
			pred += " AND label == '" + predicateEscape(h.L) + "'"
		case h.P != "":
			pred += " AND placeholderValue == '" + predicateEscape(h.P) + "'"
		}
		ids, err = d.c.FindElements(ctx, "predicate string", pred)
	}
	if err != nil {
		return "", Rect{}, err
	}
	if len(ids) > maxLookupChecked {
		return "", Rect{}, errcode.New(errcode.AmbiguousSelector, "too many elements match the handle to tell which one was observed")
	}
	type candidate struct {
		id string
		r  Rect
	}
	var found []candidate
	for _, id := range ids {
		r, err := d.c.Rect(ctx, id)
		if err != nil {
			return "", Rect{}, err
		}
		if d.matches(r, h.B) {
			found = append(found, candidate{id, r})
		}
	}
	switch {
	case len(found) == 1:
		return found[0].id, found[0].r, nil
	case len(found) == 0:
		return "", Rect{}, errcode.New(errcode.StaleReference, "no element matches the handle in the current screen")
	case h.C != "":
		var same []candidate
		for _, c := range found {
			typ, _, err := d.c.Attribute(ctx, c.id, "type")
			if err != nil {
				return "", Rect{}, err
			}
			if typ == h.C {
				same = append(same, c)
			}
		}
		if len(same) == 1 {
			return same[0].id, same[0].r, nil
		}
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
	retype := a.Text // what a retype after a dropped character types into the cleared field
	expectedKnown := true
	if !a.Replace && !secret {
		// Typing appends: the expected result is the initial content plus the text. A placeholder is not content.
		initial, ok := d.readValue(ctx, target)
		if ph, pok := d.readAttr(ctx, target, "placeholderValue"); ok && pok && ph == initial {
			initial = ""
		}
		expected = norm.NFC.String(initial + a.Text)
		retype = initial + a.Text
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
	// One retype, slower: a React Native field in a just-installed app drops a repeated character at WDA's default
	// typing speed about 7 times in 10 ("Anna" reads back "Ana"); at 15 keys per second it never did (T21 probe).
	// The retype goes only into a field read back empty (or showing just its placeholder) after the clear.
	mismatch := func(why string) error {
		return errcode.New(errcode.InputVerificationUnavailable, why).WithOutcome(errcode.Failed)
	}
	if err := p.mutate(func() error { return d.c.Clear(ctx, target) }); err != nil {
		return err
	}
	cleared, ok := d.readValue(ctx, target)
	if ph, pok := d.readAttr(ctx, target, "placeholderValue"); ok && pok && ph == cleared {
		cleared = ""
	}
	if !ok || cleared != "" {
		return mismatch("the entered text did not verify and the field could not be cleared for a retype")
	}
	if err := p.mutate(func() error { return d.c.SetValueAt(ctx, target, retype, retypeFrequency) }); err != nil {
		return err
	}
	got, ok = d.readValue(ctx, target)
	if !ok {
		res.Verification = driver.VerificationUnavailable
		return nil
	}
	if norm.NFC.String(got) == expected {
		res.Verification = driver.VerificationVerified
		return nil
	}
	return mismatch("the entered text did not verify, also after one slower retype")
}

// retypeFrequency is the typing speed (keys per second) of fill's one retype after a mismatch.
const retypeFrequency = 15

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
	var typed string // iOS: the character WDA types for the key
	if d.opts.Platform == driver.TVOS {
		if err := d.require(driver.CapDPad); err != nil {
			return err
		}
		button = tvosKeys[a.Key]
		if button == "" {
			return unsupported("key " + clip(a.Key, 32) + " is not supported on " + string(d.opts.Platform))
		}
	} else {
		if err := d.require(driver.CapKeyPress); err != nil {
			return err
		}
		switch a.Key {
		case "HOME":
		case "ENTER":
			typed = "\n"
		case "DEL":
			typed = "\b"
		case "TAB":
			typed = "\t"
		case "BACK", "SEARCH":
			return unsupported("press_key " + strings.ToLower(a.Key) + " has no iOS equivalent")
		default:
			return unsupported("key " + clip(a.Key, 32) + " is not supported on " + string(d.opts.Platform))
		}
	}
	n := a.Repeat
	if n == 0 {
		n = 1
	}
	if n < 0 || n > maxKeyRepeat {
		return errcode.New(errcode.InvalidInput, "key repeat must be between 1 and 20")
	}
	if d.opts.Platform == driver.IOS && d.c.Remote() && a.Key == "DEL" {
		return d.remoteBackspace(ctx, n)
	}
	var p progress
	for range n {
		err := p.mutate(func() error {
			switch {
			case button != "":
				return d.c.PressButton(ctx, d.opts.Platform, button)
			case typed != "":
				return d.c.Keys(ctx, []string{typed})
			}
			return d.c.Homescreen(ctx)
		})
		if err != nil {
			return err
		}
		if button == "" && typed == "" {
			d.waitLeftApp(ctx)
		}
	}
	return nil
}

// remoteBackspace presses backspace n times in the focused text field of a TestingBot iPhone. mobile: keys ignores
// delete keys there, so the field's value endpoint types them, at the cursor, as in eraseText. All of them go in one
// request, so an error never hides how far a loop got. That endpoint needs an element: without a focused text field
// it fails before anything is sent and never picks a field.
func (d *Driver) remoteBackspace(ctx context.Context, n int) error {
	noField := errcode.New(errcode.PreconditionFailed, "press_key backspace needs a focused text field on a TestingBot iPhone; tap or fill the field first, or use erase_text")
	active, err := d.c.ActiveElement(ctx)
	if errcode.CodeOf(err) == errcode.ElementNotFound {
		return noField
	}
	if err != nil {
		return err
	}
	class, ok, err := d.c.Attribute(ctx, active, "type")
	if err != nil {
		return err
	}
	if !ok || !editableClasses[class] {
		return noField
	}
	return d.c.SetValue(ctx, active, strings.Repeat("\b", n))
}

// dismissKeyNames are the keys hide_keyboard asks WDA to tap to hide the keyboard; never Return (it can submit a
// form or add a line).
var dismissKeyNames = []string{"Done", "done", "Hide keyboard"}

const keyboardStaysMsg = driver.WarnKeyboardStillShown + "; no Done or Hide keyboard key"

// keyboardStaysWarning is hide_keyboard's warning when no safe key hides the keyboard: the step passes (as upstream
// hideKeyboard: close it if it can, never leave the screen) and a later tap under the keyboard is refused.
const keyboardStaysWarning = keyboardStaysMsg + " (Return is never pressed); a later tap or long-press under the keyboard fails with PRECONDITION_FAILED"

// keyboardKeyFailedWarning is hide_keyboard's warning when the bar above the keyboard has a Done or Hide key but the
// keyboard is still shown after it was tapped.
const keyboardKeyFailedWarning = driver.WarnKeyboardStillShown + "; the Done or Hide key above it did not hide it (Return is never pressed); a later tap or long-press under the keyboard fails with PRECONDITION_FAILED"

// keyboardHideWait bounds the wait for the keyboard to go away after its Done key was tapped (it slides out); tests
// shorten it.
var keyboardHideWait = 3 * time.Second

const keyboardHidePoll = 200 * time.Millisecond

// waitKeyboardHide waits between two looks at the keyboard, or until ctx ends (false). Tests replace it.
var waitKeyboardHide = waitFor

// hideKeyNames and doneKeyNames are the labels (any letter case) of a key in the bar above the keyboard that
// hide_keyboard taps, in this order of preference. Other labels are left alone: such a button may submit.
var (
	hideKeyNames = []string{"Hide keyboard", "إخفاء لوحة المفاتيح"}
	doneKeyNames = []string{"Done", "تم"}
)

// keyboardBarKey returns the one Done or Hide button of the bar an app attaches to the keyboard (SwiftUI's keyboard
// toolbar, UIKit's inputAccessoryView), or nil. WDA's keyboard dismiss does not see it: the bar is outside the Keyboard
// element, in the keyboard's host window. That window comes after the app's own, and holds, two levels down, a host
// with the bar and, right under it, a hidden empty placeholder in the keyboard's place (iOS 17 to 27). Only that
// structure counts, never a label or a position alone: a page's own Done button, even one right on the keyboard, can
// submit.
func keyboardBarKey(root *driver.RawNode, keyboards []driver.Bounds) *driver.RawNode {
	var keys []*driver.RawNode
	windows := 0
	for _, w := range root.Children {
		if w.Class != typeNS+"Window" {
			continue
		}
		if windows++; windows == 1 {
			continue // the app's own window
		}
		for _, layer := range w.Children {
			for _, host := range layer.Children {
				for _, k := range keyboards {
					i := slices.IndexFunc(host.Children, func(n *driver.RawNode) bool { return keyboardPlaceholder(n, k) })
					if i < 0 {
						continue
					}
					for _, bar := range host.Children {
						if keyboardBar(bar, host.Children[i], k) {
							keys = appendButtons(keys, bar)
						}
					}
					break
				}
			}
		}
	}
	for _, names := range [][]string{hideKeyNames, doneKeyNames} {
		var found []*driver.RawNode
		for _, k := range keys {
			if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, strings.TrimSpace(k.AccessibilityLabel)) }) {
				found = append(found, k)
			}
		}
		if len(found) == 1 {
			return found[0]
		}
		if len(found) > 1 {
			return nil
		}
	}
	return nil
}

// keyboardPlaceholder reports whether n is the hidden empty layer that holds keyboard k's place: it covers k and starts
// at most half a keyboard above it (iOS 26 rounds the keyboard's top off, so it starts 17 points higher).
func keyboardPlaceholder(n *driver.RawNode, k driver.Bounds) bool {
	return n.Class == typeNS+"Other" && len(n.Children) == 0 && n.Displayed != nil && !*n.Displayed &&
		n.Bounds[0] <= k[0]+boundsTolerance && n.Bounds[2] >= k[2]-boundsTolerance &&
		n.Bounds[1] <= k[1]+boundsTolerance && n.Bounds[1] >= k[1]-(k[3]-k[1])/2 && n.Bounds[3] >= k[3]-boundsTolerance
}

// keyboardBar reports whether n sits right on the placeholder and is lower than keyboard k, as a bar is and a page is not.
func keyboardBar(n, placeholder *driver.RawNode, k driver.Bounds) bool {
	gap, height := placeholder.Bounds[1]-n.Bounds[3], n.Bounds[3]-n.Bounds[1]
	return n != placeholder && gap >= -boundsTolerance && gap <= boundsTolerance && height > 0 && height < k[3]-k[1]
}

// appendButtons adds the shown, enabled buttons under n.
func appendButtons(out []*driver.RawNode, n *driver.RawNode) []*driver.RawNode {
	if n.Class == typeNS+"Button" && n.Enabled && n.Displayed != nil && *n.Displayed &&
		n.Bounds[2] > n.Bounds[0] && n.Bounds[3] > n.Bounds[1] {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = appendButtons(out, c)
	}
	return out
}

// shownKeyboards returns the frames (screenshot pixels) of the XCUIElementTypeKeyboard elements that are on screen:
// displayed (WDA visible), with a frame of positive width and height whose top is above the root's bottom. A
// hardware keyboard leaves a Keyboard node that is not visible or has an empty or off-screen frame; it does not count.
func shownKeyboards(root *driver.RawNode) []driver.Bounds {
	var out []driver.Bounds
	var walk func(n *driver.RawNode)
	walk = func(n *driver.RawNode) {
		if n.Class == typeNS+"Keyboard" && n.Displayed != nil && *n.Displayed &&
			n.Bounds[2] > n.Bounds[0] && n.Bounds[3] > n.Bounds[1] && n.Bounds[1] < root.Bounds[3] {
			out = append(out, n.Bounds)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	return out
}

// keyboardFrames reads the screen and returns its tree and the shown keyboards' frames (shownKeyboards).
func (d *Driver) keyboardFrames(ctx context.Context) (*driver.RawNode, []driver.Bounds, error) {
	src, _, _, err := d.source(ctx)
	if err != nil {
		return nil, nil, err
	}
	root, _, err := ParseSource(src, SourceOptions{Scale: d.scale, Platform: d.opts.Platform})
	if err != nil {
		return nil, nil, err
	}
	return root, shownKeyboards(root), nil
}

// keyboardShown reports whether an on-screen keyboard is shown (keyboardFrames).
func (d *Driver) keyboardShown(ctx context.Context) (bool, error) {
	_, f, err := d.keyboardFrames(ctx)
	return len(f) > 0, err
}

// hideKeyboard hides a shown keyboard with the Done or Hide key of the bar above it (keyboardBarKey), else through
// WDA's keyboard dismiss, and does nothing when none is shown (D2). When neither exists the keyboard stays: the step
// passes with keyboardStaysWarning and arms the tap-under-keyboard guard (requireKeyboardClear). Return is never
// pressed: it can submit a form or add a line.
func (d *Driver) hideKeyboard(ctx context.Context, res *driver.ActionResult) error {
	if d.opts.Platform == driver.TVOS {
		return unsupported("hide_keyboard is not supported on tvOS")
	}
	if err := d.require(driver.CapKeyPress); err != nil {
		return err
	}
	root, keyboards, err := d.keyboardFrames(ctx)
	if err != nil {
		return err
	}
	if len(keyboards) == 0 {
		d.keyboardLeft.Store(false)
		return nil
	}
	var p progress
	// The bar's key first: WDA's dismiss cannot see it, and fails only after several seconds on a real iPhone. Once it
	// was tapped no second key is.
	if key := keyboardBarKey(root, keyboards); key != nil {
		tapped, shown, err := d.tapKeyboardKey(ctx, &p, key)
		if err != nil {
			return err
		}
		if tapped {
			d.keyboardLeft.Store(shown)
			if shown {
				res.Warnings = append(res.Warnings, keyboardKeyFailedWarning)
			}
			return nil
		}
	}
	_ = p.mutate(func() error { return d.c.DismissKeyboard(ctx, dismissKeyNames) })
	// Observe again after a dismiss error too: the keyboard may have gone away, or never been really there.
	shown, err := d.keyboardShown(ctx)
	if err != nil {
		return p.after(err)
	}
	d.keyboardLeft.Store(shown)
	if shown {
		res.Warnings = append(res.Warnings, keyboardStaysWarning)
	}
	return nil
}

// tapKeyboardKey taps a key keyboardBarKey found, once, and reports whether it was tapped and whether a keyboard is
// still shown after it had keyboardHideWait to go away. A key that is not found again is not tapped; after a tap that
// fails, what is on screen decides, but a timed-out tap with the keyboard still shown stays ACTION_TIMEOUT.
func (d *Driver) tapKeyboardKey(ctx context.Context, p *progress, key *driver.RawNode) (tapped, shown bool, err error) {
	id, _, err := d.lookup(ctx, handleData{C: key.Class, I: key.ResourceID, L: key.AccessibilityLabel, B: key.Bounds})
	if err != nil {
		if ctx.Err() != nil || errcode.CodeOf(err) == errcode.ActionTimeout {
			return false, true, err
		}
		return false, true, nil
	}
	clickErr := p.mutate(func() error { return d.c.Click(ctx, id) })
	deadline := time.Now().Add(keyboardHideWait)
	for {
		shown, err := d.keyboardShown(ctx)
		if err != nil || !shown {
			return true, shown, p.after(err)
		}
		if !time.Now().Before(deadline) {
			if errcode.CodeOf(clickErr) == errcode.ActionTimeout {
				return true, true, clickErr // the tap may still take effect
			}
			return true, true, nil
		}
		if !waitKeyboardHide(ctx, keyboardHidePoll) {
			return true, true, p.after(errcode.Wrap(errcode.ActionTimeout, "hide_keyboard ended while the keyboard was still shown", ctx.Err()))
		}
	}
}

// requireKeyboardClear refuses a tap or long-press at pt (screenshot pixels) while hide_keyboard has left a keyboard
// on screen and pt is inside its frame: the touch would reach a key, not the target (Android's T13 guard). The check
// runs only after such a hide_keyboard; a check that finds no keyboard ends it. A source that cannot be read fails
// the touch with that error before anything is dispatched; the guard stays armed.
func (d *Driver) requireKeyboardClear(ctx context.Context, op string, pt [2]int) error {
	if !d.keyboardLeft.Load() {
		return nil
	}
	_, frames, err := d.keyboardFrames(ctx)
	if err != nil {
		return err
	}
	if len(frames) == 0 {
		d.keyboardLeft.Store(false)
		return nil
	}
	for _, r := range frames {
		if pt[0] >= r[0] && pt[0] < r[2] && pt[1] >= r[1] && pt[1] < r[3] {
			return errcode.New(errcode.PreconditionFailed, fmt.Sprintf(
				"%s target is covered by the on-screen keyboard at its tap point; nothing was dispatched (hide_keyboard could not hide it and never presses Return)", op)).
				WithOutcome(errcode.NotStarted)
		}
	}
	return nil
}

// homeLeaveWait bounds waitLeftApp; the poll is how often it asks which app is in front.
const (
	homeLeaveWait = 3 * time.Second
	homeLeavePoll = 100 * time.Millisecond
)

// waitLeftApp returns once WDA reports another app than the session's in front, or after homeLeaveWait. WDA still
// names the session's app for a moment after the home button, and the session's /source of an app that is
// backgrounding blocks until the client times out, so the home action is not over before the app has left.
func (d *Driver) waitLeftApp(ctx context.Context) {
	if d.opts.BundleID == "" {
		return
	}
	deadline := time.Now().Add(homeLeaveWait)
	for time.Now().Before(deadline) {
		if front, err := d.c.ActiveBundleID(ctx); err != nil || (front != "" && front != d.opts.BundleID) {
			return
		}
		select {
		case <-time.After(homeLeavePoll):
		case <-ctx.Done():
			return
		}
	}
}

const clearStateMsg = "clear_state is not supported on Apple"

// simctlFailure keeps the rejections that happened before simctl ran and marks anything later uncertain.
func simctlFailure(err error) error {
	switch errcode.CodeOf(err) {
	case errcode.InvalidInput, errcode.PolicyDenied:
		return err
	}
	return (&progress{dispatched: true}).after(err)
}

func (d *Driver) openLink(ctx context.Context, a driver.ResolvedAction, res *driver.ActionResult) error {
	if err := d.require(driver.CapDeepLink); err != nil {
		return err
	}
	if a.URL == "" || strings.HasPrefix(a.URL, "-") || strings.ContainsRune(a.URL, 0) {
		return errcode.New(errcode.InvalidInput, "open_link needs a URL")
	}
	if _, ok := d.opts.Apps.(*Apps); !ok {
		if d.opts.Apps == nil {
			return unsupported("no app manager is configured for open_link")
		}
		return simctlFailure(d.opts.Apps.OpenURL(ctx, d.opts.BundleID, a.URL)) // no scheme pre-approval: no "Open in" alert
	}
	d.approveLinkScheme(ctx, a.URL, res)
	return simctlFailure(d.opts.Apps.OpenURL(ctx, d.opts.BundleID, a.URL))
}

// approveLinkScheme pre-approves the link's scheme for the app under test when that app declares it, so a new
// simulator opens the link without SpringBoard's "Open in <app>?" prompt (a foreign app Fahis never taps). Only the
// app under test's own schemes are approved, once per scheme per driver; http and https are never approved. A
// failure is a warning: the link still opens, and the prompt (if any) shows as before.
func (d *Driver) approveLinkScheme(ctx context.Context, link string, res *driver.ActionResult) {
	u, err := url.Parse(link)
	apps, ok := d.opts.Apps.(*Apps)
	if err != nil || d.opts.BundleID == "" || !ok {
		return
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "" || scheme == "http" || scheme == "https" || !linkSchemeRE.MatchString(scheme) {
		return
	}
	d.approvedMu.Lock()
	done := d.approved[scheme]
	d.approvedMu.Unlock()
	if done {
		return
	}
	sim, udid := apps.Sim, apps.UDID
	schemes, err := sim.AppURLSchemes(ctx, udid, d.opts.BundleID)
	if err == nil && !slices.Contains(schemes, scheme) {
		return // not the app under test's scheme: never approved for another app
	}
	if err == nil {
		err = sim.ApproveScheme(ctx, udid, scheme, d.opts.BundleID)
	}
	if err != nil {
		res.Warnings = append(res.Warnings, "the link scheme "+scheme+
			" could not be pre-approved for the app under test; iOS may ask to open the link")
		return
	}
	d.approvedMu.Lock()
	if d.approved == nil {
		d.approved = map[string]bool{}
	}
	d.approved[scheme] = true
	d.approvedMu.Unlock()
}

func (d *Driver) addMedia(ctx context.Context, a driver.ResolvedAction) error {
	if err := d.require(driver.CapMediaPush); err != nil {
		return err
	}
	apps, ok := d.opts.Apps.(*Apps)
	if !ok {
		return unsupported("pushing files is not available on TestingBot real iPhones")
	}
	if len(a.Files) == 0 || len(a.Files) > 10 {
		return errcode.New(errcode.InvalidInput, "add_media needs 1 to 10 files")
	}
	staged, cleanup, err := action.StageMedia(ctx, a.MediaRoot, a.Files)
	defer cleanup()
	if err != nil {
		return err
	}
	return simctlFailure(apps.Sim.AddMedia(ctx, apps.UDID, staged))
}

// eraseText clears the target field (Chars 0) or taps it and sends Chars backspaces in one keys request.
func (d *Driver) eraseText(ctx context.Context, a driver.ResolvedAction) error {
	if err := d.require(driver.CapFill); err != nil {
		return err
	}
	if a.Chars < 0 || a.Chars > 1000 {
		return errcode.New(errcode.InvalidInput, "erase_text chars must be between 0 and 1000")
	}
	if a.Handle == "" {
		return errcode.New(errcode.InvalidInput, "erase_text needs an element handle")
	}
	h, err := decodeHandle(a.Handle)
	if err != nil {
		return err
	}
	id, _, err := d.lookup(ctx, h)
	if err != nil {
		return err
	}
	if a.Chars == 0 {
		var p progress
		return p.mutate(func() error { return d.c.Clear(ctx, id) })
	}
	before, _, err := d.c.Attribute(ctx, id, "value")
	if err != nil {
		return err
	}
	placeholder, _, _ := d.c.Attribute(ctx, id, "placeholderValue")
	var p progress
	if d.c.Remote() {
		// TestingBot real iPhones: mobile: keys ignores delete keys; the element's value endpoint types them (T21 probe).
		if err := p.mutate(func() error { return d.c.SetValue(ctx, id, strings.Repeat("\b", a.Chars)) }); err != nil {
			return err
		}
	} else {
		if err := p.mutate(func() error { return d.c.Click(ctx, id) }); err != nil {
			return err
		}
		keys := make([]string, a.Chars)
		for i := range keys {
			keys[i] = "\b"
		}
		if err := p.mutate(func() error { return d.c.Keys(ctx, keys) }); err != nil {
			return err
		}
	}
	after, _, err := d.c.Attribute(ctx, id, "value")
	if err != nil {
		return p.after(err)
	}
	if before != "" && before != placeholder && after == before {
		return errcode.New(errcode.DriverError, fmt.Sprintf("erase_text sent %d deletes but the field's text did not change", a.Chars))
	}
	return nil
}

// privacyServices maps a launch permission to its simctl privacy service.
var privacyServices = map[string]string{"location": "location", "camera": "camera", "microphone": "microphone",
	"photos": "photos", "contacts": "contacts", "calendar": "calendar"}

// applyPermissions validates every permission first, so a refused one changes nothing, then runs simctl privacy
// grant|revoke|reset in sorted permission order.
func (d *Driver) applyPermissions(ctx context.Context, bundleID string, perms map[string]string) error {
	if err := d.require(driver.CapPermissions); err != nil {
		return err
	}
	apps, ok := d.opts.Apps.(*Apps)
	if !ok {
		return unsupported("permission changes need a simulator; TestingBot grants nothing at runtime on real iPhones")
	}
	names := slices.Sorted(maps.Keys(perms))
	for _, n := range names {
		if n == "notifications" {
			return unsupported("the notifications permission is not supported on Apple simulators")
		}
		if _, ok := privacyServices[n]; !ok {
			return errcode.New(errcode.InvalidInput, "permission name is not valid")
		}
		if v := perms[n]; v != "allow" && v != "deny" && v != "unset" {
			return errcode.New(errcode.InvalidInput, "permission value must be allow, deny or unset")
		}
	}
	if err := checkBundleID(bundleID); err != nil {
		return err
	}
	dispatched := false
	for _, n := range names {
		action := "grant"
		switch perms[n] {
		case "deny":
			action = "revoke"
		case "unset":
			action = "reset"
		}
		err := apps.Sim.Privacy(ctx, apps.UDID, action, privacyServices[n], bundleID)
		if err != nil {
			if dispatched {
				return (&progress{dispatched: true}).after(err)
			}
			return simctlFailure(err)
		}
		dispatched = true
	}
	return nil
}

// clearState is the clear_state action: refused unless the capability table supports app_reset (TestingBot), then
// the app is removed and reinstalled by Apps.Reset.
func (d *Driver) clearState(ctx context.Context, a driver.ResolvedAction) error {
	if d.caps.Get(driver.CapAppReset).Status == driver.StatusUnsupported || d.opts.Apps == nil {
		return unsupported(clearStateMsg)
	}
	id := a.TargetApp
	if id == "" {
		id = driver.AppID(d.opts.BundleID)
	}
	return resetFailure(d.opts.Apps.Reset(ctx, id))
}

func resetFailure(err error) error {
	switch errcode.CodeOf(err) {
	case errcode.InvalidInput, errcode.PolicyDenied, errcode.UnsupportedCapability:
		return err
	}
	return (&progress{dispatched: true}).after(err)
}

func (d *Driver) app(ctx context.Context, a driver.ResolvedAction) error {
	if a.Kind == driver.KindLaunch {
		d.launchAsked.Store(false) // a mark of an earlier or internal (reset) launch must not count
	}
	if a.Kind == driver.KindLaunch && a.ClearState && d.caps.Get(driver.CapAppReset).Status == driver.StatusUnsupported {
		return unsupported(clearStateMsg)
	}
	if d.opts.Apps == nil {
		return unsupported("no app manager is configured for launch and terminate")
	}
	id := a.TargetApp
	if id == "" {
		id = driver.AppID(d.opts.BundleID)
	}
	if a.Kind == driver.KindLaunch && a.ClearState {
		if err := resetFailure(d.opts.Apps.Reset(ctx, id)); err != nil {
			return err
		}
	}
	if a.Kind == driver.KindLaunch && len(a.Permissions) > 0 {
		if err := d.applyPermissions(ctx, string(id), a.Permissions); err != nil {
			return err
		}
	}
	var err error
	if a.Kind == driver.KindLaunch {
		d.launchAsked.Store(true)
		if len(a.Arguments) > 0 {
			err = d.opts.Apps.LaunchWithArguments(ctx, id, launchArgv(a.Arguments))
		} else {
			err = d.opts.Apps.Launch(ctx, id)
		}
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

// launchArgv turns launch arguments into process arguments "-key value" in sorted key order, the form
// UserDefaults' argument domain and ProcessInfo.arguments read: integers in decimal, booleans true or false.
func launchArgv(args map[string]driver.LaunchArg) []string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, 2*len(keys))
	for _, k := range keys {
		v := args[k]
		val := v.Str
		switch v.Kind {
		case driver.LaunchArgInt:
			val = strconv.FormatInt(v.Int, 10)
		case driver.LaunchArgBool:
			val = strconv.FormatBool(v.Bool)
		}
		out = append(out, "-"+k, val)
	}
	return out
}
