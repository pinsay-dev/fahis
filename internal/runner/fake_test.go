package runner

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

const testApp = "dev.test.app"

// The end check is off in this package's tests unless a test turns it on with withEndCheck.
func init() { endCrashWindow = -1 }

func bptr(b bool) *bool { return &b }

// node is a scripted element: an accessibility id, a text and its bounds.
type node struct {
	id, text string
	label    string // accessibility label (the element's name)
	class    string // UIA2 class; empty is android.widget.Button
	bounds   driver.Bounds
	focused  *bool // reported focus; nil is not reported
	kids     []node
}

// raw builds the node and its children as UIA2 nodes; i is its index among its siblings.
func (nd node) raw(i int) *driver.RawNode {
	cls := nd.class
	if cls == "" {
		cls = "android.widget.Button"
	}
	var kids []*driver.RawNode
	for j, k := range nd.kids {
		kids = append(kids, k.raw(j))
	}
	return &driver.RawNode{
		Class: cls, Package: testApp, ResourceID: nd.id, Text: nd.text, AccessibilityLabel: nd.label, Bounds: nd.bounds,
		Index: i, DrawingOrder: i + 1, Enabled: true, Displayed: bptr(true), Clickable: true, Focusable: true,
		Focused: nd.focused, Children: kids,
	}
}

// fakeDriver serves observations from scene(n), n being the 1-based count of Observe calls on this driver, and
// counts Execute calls. executeHook may fail or change the outcome of a dispatch.
type fakeDriver struct {
	mu          sync.Mutex
	scene       func(n int) []node
	caps        driver.Capabilities
	observes    int
	observeOpts []driver.ObserveOptions // the options of each Observe call, in order
	executed    []driver.ResolvedAction
	executeHook func(n int, ra driver.ResolvedAction) (driver.ActionResult, error)
	// executeCtx, when set, replaces executeHook and sees the call's context.
	executeCtx func(ctx context.Context, ra driver.ResolvedAction) (driver.ActionResult, error)
	// observeErrAfter, when set, is returned by every Observe after the first Execute.
	observeErrAfter error
	closeErr        error
	closed          int
	closeCtxErr     error  // the context error Close saw
	screenshot      []byte // returned by Screenshot
	shots           int    // Screenshot calls
	// appAt, when set, is the AppID of observation n (default testApp).
	appAt func(n int) string
	// platform is the observations' platform (default Android).
	platform driver.Platform
}

func defaultCaps() driver.Capabilities {
	return driver.Capabilities{
		driver.CapTree: driver.Supported(), driver.CapTap: driver.Supported(), driver.CapFill: driver.Supported(),
		driver.CapDPad: driver.Supported(), driver.CapAppReset: driver.Supported(),
		driver.CapLayoutDirection: driver.Unsupported("fake has no direction"),
	}
}

func (f *fakeDriver) Capabilities(context.Context) (driver.Capabilities, error) { return f.caps, nil }

func (f *fakeDriver) Observe(_ context.Context, opts driver.ObserveOptions) (driver.RawObservation, error) {
	f.mu.Lock()
	f.observes++
	f.observeOpts = append(f.observeOpts, opts)
	n := f.observes
	failErr := f.observeErrAfter
	if len(f.executed) == 0 {
		failErr = nil
	}
	f.mu.Unlock()
	if failErr != nil {
		return driver.RawObservation{}, failErr
	}
	var kids []*driver.RawNode
	for i, nd := range f.scene(n) {
		kids = append(kids, nd.raw(i))
	}
	root := &driver.RawNode{Class: "android.widget.FrameLayout", Package: testApp, Enabled: true, Displayed: bptr(true),
		Bounds: driver.Bounds{0, 0, 1080, 2400}, Children: kids}
	app := testApp
	if f.appAt != nil {
		app = f.appAt(n)
	}
	platform := driver.Android
	if f.platform != "" {
		platform = f.platform
	}
	return driver.RawObservation{
		Platform: platform, AppID: app, Context: driver.ContextNative, Window: "Main",
		Viewport: driver.Viewport{Width: 1080, Height: 2400, Unit: "px"}, Root: root, CapturedAt: time.Now().UTC(),
	}, nil
}

func (f *fakeDriver) Execute(ctx context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
	f.mu.Lock()
	f.executed = append(f.executed, ra)
	n := len(f.executed)
	hook, ctxHook := f.executeHook, f.executeCtx
	f.mu.Unlock()
	if ctxHook != nil {
		return ctxHook(ctx, ra)
	}
	if hook != nil {
		return hook(n, ra)
	}
	return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC()}, nil
}

func (f *fakeDriver) Screenshot(context.Context) (driver.Image, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shots++
	return driver.Image{PNG: f.screenshot}, nil
}

func (f *fakeDriver) Close(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	f.closeCtxErr = ctx.Err()
	return f.closeErr
}

func (f *fakeDriver) executeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.executed)
}

// fakeOpener opens a session on a new fakeDriver per Open (setup runs before each attempt). newDrv gets the
// 1-based number of the Open call.
type fakeOpener struct {
	mu        sync.Mutex
	newDrv    func(open int) *fakeDriver
	err       error
	drivers   []*fakeDriver
	opens     []target.Options
	events    []string
	clearData bool     // provide ClearData and Launch
	locale    bool     // provide SetLocale and Launch
	warnings  []string // returned as Opened.Warnings
}

func (o *fakeOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.opens = append(o.opens, opt)
	o.events = append(o.events, "open")
	if o.err != nil {
		return nil, o.err
	}
	d := o.newDrv(len(o.opens))
	if d.caps == nil {
		d.caps = defaultCaps()
	}
	o.drivers = append(o.drivers, d)
	op := &target.Opened{
		Session:      session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: d.caps, Platform: cmp.Or(d.platform, driver.Android), AppID: testApp,
		Warnings: o.warnings,
	}
	if o.clearData {
		op.ClearData = func(context.Context) error { o.record("clear"); return nil }
		op.Launch = func(context.Context) error { o.record("launch"); return nil }
	}
	if o.locale {
		op.SetLocale = func(_ context.Context, l string) error { o.record("locale:" + l); return nil }
		op.Launch = func(context.Context) error { o.record("launch"); return nil }
	}
	return op, nil
}

func (o *fakeOpener) record(e string) {
	o.mu.Lock()
	o.events = append(o.events, e)
	o.mu.Unlock()
}

func (o *fakeOpener) openCount() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.opens)
}

func (o *fakeOpener) driverAt(i int) *fakeDriver {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.drivers[i]
}

// staticScene is the same elements for every observation.
func staticScene(nodes ...node) func(int) []node { return func(int) []node { return nodes } }

var (
	titleNode = node{id: "title", text: "Welcome", bounds: driver.Bounds{80, 200, 1000, 300}}
	goNode    = node{id: "go", text: "Go", bounds: driver.Bounds{80, 800, 1000, 900}}
)

func newOpener(scene func(int) []node) *fakeOpener {
	return &fakeOpener{newDrv: func(int) *fakeDriver { return &fakeDriver{scene: scene} }}
}

func testOptions(op target.Opener) Options {
	return Options{
		Config: config.Config{
			Targets:          map[string]config.Target{"dev": {Platform: "android", Device: "fake", App: testApp}},
			AllowedApps:      []string{testApp},
			AllowedSecretEnv: []string{"FAHIS_TEST_PASSWORD"},
		},
		Opener: op,
		Home:   "/tmp/fahis-test-home",
	}
}

const header = "schemaVersion: 1\nname: t\nstatus: validated\nplatforms: [android]\napp:\n  android: " + testApp + "\ndefaults:\n  waitTimeoutMs: 200\n  pollMs: 50\n  actionTimeoutMs: 300\n"

const assertTitle = `  - id: check
    assert:
      predicate:
        kind: text
        selector: {accessibilityId: title}
        expected: Welcome
        match: exact
`

const tapGo = `  - id: go
    tap:
      target: {selector: {accessibilityId: go}}
`

const stopApp = "finally:\n  - id: stop\n    terminate:\n      appId: \"$app\"\n"

// writeTest writes a validated test: the header plus extra top-level YAML (setup, requires, tags) plus steps.
func writeTest(t *testing.T, dir, file, extra, steps string) string {
	t.Helper()
	body := header + extra + "steps:\n" + steps
	p := filepath.Join(dir, file)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func runOne(t *testing.T, o Options, path string) *TestResult {
	t.Helper()
	res, err := Run(context.Background(), []string{path}, o)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Tests) != 1 {
		t.Fatalf("got %d test results, want 1: %+v", len(res.Tests), res.Tests)
	}
	return &res.Tests[0]
}

func lastAttempt(tr *TestResult) Attempt { return tr.Attempts[len(tr.Attempts)-1] }

func stepByID(a Attempt, id string) *StepResult {
	for i := range a.Steps {
		if a.Steps[i].ID == id {
			return &a.Steps[i]
		}
	}
	return nil
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func codeOf(err error) errcode.Code { return errcode.CodeOf(err) }

type configTarget = config.Target

func mkWrite(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(body), 0o644)
}
