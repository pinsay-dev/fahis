// Package parity holds qa's device-free acceptance tests for the Fahis/Maestro parity work
// (work folder 2026-12-04-fahis-maestro-parity, REQUEST items 1-5). They drive the public runner API
// (runner.Run with a scripted target.Opener) and the built `fahis` binary, never a device, so they run in
// `go test ./...` on every OS. Test titles: `parity item<N> — <criterion>`.
package parity

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

const (
	appID     = "dev.qa.parity"
	systemPkg = "com.android.systemui"
)

func bptr(b bool) *bool { return &b }

// el is one scripted element of a screen.
type el struct {
	id, text, label string
	pkg             string // "" = appID
	class           string // "" = android.widget.TextView
	bounds          driver.Bounds
	scrollable      bool
	editable        bool
}

// row returns an element in row i (0-based) of a 1080x2400 screen, 120 px high.
func row(i int, id, text string) el {
	return el{id: id, text: text, bounds: driver.Bounds{40, 200 + i*120, 1040, 300 + i*120}}
}

// device is a scripted device. scene gets the state (observations so far, actions executed so far) and returns
// the elements on screen.
type device struct {
	mu       sync.Mutex
	scene    func(st state) []el
	caps     driver.Capabilities
	observes int
	executed []driver.ResolvedAction
	// hook, when set, decides the result of each Execute (n is 1-based).
	hook   func(ctx context.Context, n int, ra driver.ResolvedAction) (driver.ActionResult, error)
	closed int
	shots  int
	// front, when set, names the app in front for each observation ("" = the app under test).
	front func(st state) string
}

type state struct {
	observes int
	executed []driver.ResolvedAction
}

// swipes counts executed swipes.
func (s state) swipes() int {
	n := 0
	for _, ra := range s.executed {
		if ra.Kind == driver.KindSwipe {
			n++
		}
	}
	return n
}

// taps counts executed taps on the element with resource id id.
func (s state) taps(id string) int {
	n := 0
	for _, ra := range s.executed {
		if ra.Kind == driver.KindTap && ra.Locator.ResourceID == id {
			n++
		}
	}
	return n
}

func allCaps() driver.Capabilities {
	c := driver.Capabilities{}
	for _, name := range []driver.CapabilityName{
		driver.CapTree, driver.CapTap, driver.CapLongPress, driver.CapFill, driver.CapUnicodeInput,
		driver.CapPhysicalSwipe, driver.CapDPad, driver.CapAppReset, driver.CapScreenshot,
	} {
		c[name] = driver.Supported()
	}
	for _, name := range []driver.CapabilityName{
		driver.CapDeepLink, driver.CapKeyPress, driver.CapMediaPush, driver.CapPermissions,
	} {
		c[name] = driver.Supported()
	}
	c[driver.CapLayoutDirection] = driver.Unsupported("fake has no direction")
	return c
}

// onePixelPNG is a valid 1x1 PNG served as every screenshot.
var onePixelPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xff, 0xff, 0x3f,
	0x00, 0x05, 0xfe, 0x02, 0xfe, 0xa7, 0x35, 0x81, 0x84, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
	0x44, 0xae, 0x42, 0x60, 0x82,
}

func (d *device) Capabilities(context.Context) (driver.Capabilities, error) { return d.caps, nil }

func (d *device) Observe(context.Context, driver.ObserveOptions) (driver.RawObservation, error) {
	d.mu.Lock()
	d.observes++
	st := state{observes: d.observes, executed: append([]driver.ResolvedAction(nil), d.executed...)}
	d.mu.Unlock()
	var kids []*driver.RawNode
	for i, e := range d.scene(st) {
		pkg, cls := e.pkg, e.class
		if pkg == "" {
			pkg = appID
		}
		if cls == "" {
			cls = "android.widget.TextView"
			if e.editable {
				cls = "android.widget.EditText"
			}
		}
		kids = append(kids, &driver.RawNode{
			Class: cls, Package: pkg, ResourceID: e.id, Text: e.text, AccessibilityLabel: e.label, Bounds: e.bounds,
			Index: i, Enabled: true, Displayed: bptr(true), Clickable: true, Focusable: true,
			Scrollable: e.scrollable, Editable: e.editable,
		})
	}
	inFront := appID
	if d.front != nil {
		if f := d.front(st); f != "" {
			inFront = f
		}
	}
	root := &driver.RawNode{Class: "android.widget.FrameLayout", Package: inFront, Enabled: true, Displayed: bptr(true),
		Bounds: driver.Bounds{0, 0, 1080, 2400}, Children: kids}
	return driver.RawObservation{
		Platform: driver.Android, AppID: inFront, Context: driver.ContextNative, Window: "Main",
		Viewport: driver.Viewport{Width: 1080, Height: 2400, Unit: "px"}, Root: root, CapturedAt: time.Now().UTC(),
	}, nil
}

func (d *device) Execute(ctx context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
	d.mu.Lock()
	d.executed = append(d.executed, ra)
	n := len(d.executed)
	hook := d.hook
	d.mu.Unlock()
	if hook != nil {
		return hook(ctx, n, ra)
	}
	return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC()}, nil
}

func (d *device) Screenshot(context.Context) (driver.Image, error) {
	d.mu.Lock()
	d.shots++
	d.mu.Unlock()
	return driver.Image{PNG: onePixelPNG}, nil
}

func (d *device) Close(context.Context) error {
	d.mu.Lock()
	d.closed++
	d.mu.Unlock()
	return nil
}

func (d *device) actions() []driver.ResolvedAction {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]driver.ResolvedAction(nil), d.executed...)
}

// opener opens a new session on a device from newDev for every Open (one per test attempt).
type opener struct {
	mu      sync.Mutex
	newDev  func(open int) *device
	devices []*device
	events  []string
}

func (o *opener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	d := o.newDev(len(o.devices) + 1)
	if d.caps == nil {
		d.caps = allCaps()
	}
	o.devices = append(o.devices, d)
	o.events = append(o.events, "open")
	return &target.Opened{
		Session:      session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: d.caps, Platform: driver.Android, AppID: appID,
		ClearData: func(context.Context) error { o.record("clear"); return nil },
		Launch:    func(context.Context) error { o.record("launch"); return nil },
	}, nil
}

func (o *opener) record(e string) {
	o.mu.Lock()
	o.events = append(o.events, e)
	o.mu.Unlock()
}

func (o *opener) device(i int) *device {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.devices[i]
}

func screen(els ...el) func(state) []el { return func(state) []el { return els } }

func newOpener(scene func(state) []el) *opener {
	return &opener{newDev: func(int) *device { return &device{scene: scene} }}
}

func options(t *testing.T, op target.Opener) runner.Options {
	t.Helper()
	home := t.TempDir()
	cfg := config.Defaults()
	cfg.Targets = map[string]config.Target{"dev": {Platform: "android", Device: "fake", App: appID}}
	cfg.AllowedApps = []string{appID}
	cfg.ArtifactsDir = filepath.Join(home, "artifacts")
	return runner.Options{Config: cfg, Opener: op, Home: home, RunsDir: filepath.Join(home, "runs"),
		Timeout: 30 * time.Second, Log: testWriter{t}}
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}

// head is a validated Android test header; extra is more top-level YAML placed before steps.
func head(extra string) string {
	return "schemaVersion: 1\nname: qa\nstatus: validated\nplatforms: [android]\napp:\n  android: " + appID + "\n" +
		"defaults:\n  waitTimeoutMs: 400\n  pollMs: 50\n  actionTimeoutMs: 600\n" + extra + "steps:\n"
}

// write writes body to dir/name (creating folders) and returns the path.
func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// runFiles runs the files in one run and returns the result.
func runFiles(t *testing.T, o runner.Options, files ...string) *runner.RunResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	res, err := runner.Run(ctx, files, o)
	if err != nil {
		t.Fatalf("runner.Run: %v", err)
	}
	return res
}

// runSteps writes one test (head(extra) + steps) and runs it; the run must return exactly one test.
func runSteps(t *testing.T, o runner.Options, extra, steps string) *runner.TestResult {
	t.Helper()
	p := write(t, t.TempDir(), "qa.fahis.yaml", head(extra)+steps)
	res := runFiles(t, o, p)
	if len(res.Tests) != 1 {
		t.Fatalf("got %d test results, want 1", len(res.Tests))
	}
	return &res.Tests[0]
}

func last(tr *runner.TestResult) runner.Attempt {
	if len(tr.Attempts) == 0 {
		return runner.Attempt{}
	}
	return tr.Attempts[len(tr.Attempts)-1]
}

func step(tr *runner.TestResult, id string) *runner.StepResult {
	a := last(tr)
	for i := range a.Steps {
		if a.Steps[i].ID == id {
			return &a.Steps[i]
		}
	}
	return nil
}

// stepJSON returns the step's result as a JSON object, so fields added by the build (reason, iterations,
// stopReason, swipes, check.match, check.detail) are read by their JSON names (PLAN § C, T300, T307, T308).
func stepJSON(t *testing.T, tr *runner.TestResult, id string) map[string]any {
	t.Helper()
	sr := step(tr, id)
	if sr == nil {
		t.Fatalf("no step %q in %s", id, dump(tr))
	}
	raw, err := json.Marshal(sr)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func dump(v any) string {
	raw, _ := json.MarshalIndent(v, "", "  ")
	return string(raw)
}

// mustPass fails the test unless tr passed.
func mustPass(t *testing.T, tr *runner.TestResult) {
	t.Helper()
	if tr.Result != runner.Passed {
		t.Fatalf("result %s, want passed:\n%s", tr.Result, dump(tr))
	}
}

// mustFailAt fails the test unless tr failed at step id with code.
func mustFailAt(t *testing.T, tr *runner.TestResult, id, code string) *runner.StepResult {
	t.Helper()
	if tr.Result != runner.Failed {
		t.Fatalf("result %s, want failed at %s (%s):\n%s", tr.Result, id, code, dump(tr))
	}
	sr := step(tr, id)
	if sr == nil || sr.Status != runner.StepFailed || sr.ErrorCode != code {
		t.Fatalf("step %s = %+v, want failed %s:\n%s", id, sr, code, dump(tr))
	}
	return sr
}

// refusal returns why the test (head(extra)+steps) is refused before any device work: the parse error or the
// validation issues, exactly what `fahis validate` reports. "" means it was accepted.
func refusal(t *testing.T, extra, steps string) string {
	t.Helper()
	return refusalOf(t, head(extra)+steps)
}

// refusalOf is refusal for a whole test file body.
func refusalOf(t *testing.T, body string) string {
	t.Helper()
	p := write(t, t.TempDir(), "qa.fahis.yaml", body)
	tt, err := testspec.ParseFile(p, "")
	if err != nil {
		return err.Error()
	}
	var msgs []string
	for _, is := range tt.Validate(true) {
		msgs = append(msgs, is.String())
	}
	return strings.Join(msgs, "; ")
}

// mustBeInvalid fails unless the test is refused with a message containing want.
func mustBeInvalid(t *testing.T, extra, steps, want string) {
	t.Helper()
	msg := refusal(t, extra, steps)
	if msg == "" {
		t.Fatalf("accepted, want a refusal containing %q:\n%s", want, steps)
	}
	if !strings.Contains(msg, want) {
		t.Errorf("refusal %q does not contain %q", msg, want)
	}
	if unknownKey(msg) {
		t.Errorf("refused only as an unknown key (feature not parsed?): %s", msg)
	}
}

// unknownKey reports whether msg is the strict parser's unknown-member refusal, which says nothing about the
// feature's own validation.
func unknownKey(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "unknown field") || strings.Contains(m, "unknown key") || strings.Contains(m, "unknown member") || strings.Contains(m, "unknown step key") ||
		strings.Contains(m, "not allowed here") || strings.Contains(m, "unexpected key")
}

// mustBeValid fails unless the test is accepted.
func mustBeValid(t *testing.T, extra, steps string) {
	t.Helper()
	if msg := refusal(t, extra, steps); msg != "" {
		t.Fatalf("refused: %s\n%s", msg, steps)
	}
}

// runFilesErr is runFiles that returns the run's refusal instead of failing.
func runFilesErr(t *testing.T, o runner.Options, files ...string) (*runner.RunResult, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return runner.Run(ctx, files, o)
}

func jsonRoundTrip(in, out any) error {
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// withPrivacy sets privacy.<key> through JSON (keys added by T313 compile before it lands).
func withPrivacy(t *testing.T, cfg config.Config, key, value string) config.Config {
	t.Helper()
	var m map[string]any
	if err := jsonRoundTrip(cfg, &m); err != nil {
		t.Fatal(err)
	}
	p, _ := m["privacy"].(map[string]any)
	if p == nil {
		p = map[string]any{}
	}
	p[key] = value
	m["privacy"] = p
	var out config.Config
	if err := jsonRoundTrip(m, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
