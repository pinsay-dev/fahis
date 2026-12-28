//go:build !windows

package webtv

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
)

type liveEnv struct {
	t   *testing.T
	ctx context.Context
	d   *Driver
}

func startLive(t *testing.T, query string) *liveEnv {
	t.Helper()
	chrome := os.Getenv("FAHIS_CHROME")
	if chrome == "" {
		t.Skip("FAHIS_CHROME not set")
	}
	abs, err := filepath.Abs("../../../examples/demo-web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	page := url.URL{Scheme: "file", Path: abs, RawQuery: query}
	dir, err := os.MkdirTemp("", "fahis-webtv-live-")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(chrome, "--headless=new", "--remote-debugging-port=0", "--user-data-dir="+dir,
		"--window-size=1280,720", "--force-device-scale-factor=1", "--no-first-run", "--no-default-browser-check",
		"--disable-gpu", page.String())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Chrome's helper processes keep writing to the profile for a moment: kill the group, then retry the removal.
	t.Cleanup(func() {
		exited := make(chan struct{})
		go func() { _ = cmd.Wait(); close(exited) }()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-exited
		for i := 0; i < 50; i++ {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})

	var port string
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		b, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
		if err == nil {
			if lines := strings.Split(string(b), "\n"); len(lines) > 0 && lines[0] != "" {
				port = strings.TrimSpace(lines[0])
				break
			}
		}
	}
	if port == "" {
		t.Fatal("DevToolsActivePort not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	var wsURL string
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		wsURL, err = PageWebSocketURL(ctx, "http://127.0.0.1:"+port, "file://")
		if err == nil {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	c, err := Dial(ctx, wsURL)
	if err != nil {
		t.Fatal(err)
	}
	d, err := New(ctx, c, Options{Platform: driver.Tizen, AppID: "demo-web", Back: TizenBack, PageWS: wsURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close(ctx) })
	e := &liveEnv{t: t, ctx: ctx, d: d}
	e.waitLoaded(c)
	return e
}

// waitLoaded waits for document.readyState "complete", then for the app's load-time focus on card-1.
func (e *liveEnv) waitLoaded(c *Client) {
	e.t.Helper()
	state := "no answer"
	deadline := time.Now().Add(15 * time.Second)
	for {
		var res struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		err := c.Call(e.ctx, "Runtime.evaluate", map[string]any{"expression": "document.readyState", "returnByValue": true}, &res)
		if err == nil {
			state = res.Result.Value
			if state == "complete" {
				break
			}
		} else {
			state = "error: " + err.Error()
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("page not loaded: readyState %s", state)
		}
		time.Sleep(50 * time.Millisecond)
	}
	last := "not observed"
	deadline = time.Now().Add(15 * time.Second)
	for {
		obs, err := e.d.Observe(e.ctx, driver.ObserveOptions{})
		if err == nil {
			res, derr := distiller.Distill(&obs, distiller.Options{SensitiveIDs: nil})
			if derr == nil {
				last = "card-1 not found"
				if i, rerr := selector.Resolve(selector.Selector{Atom: selector.Atom{ResourceID: "card-1"}}, res.Elements); rerr == nil {
					last = "card-1 not focused"
					if focused(res.Elements[i]) {
						return
					}
				}
			} else {
				last = "distill: " + derr.Error()
			}
		} else {
			last = "observe: " + err.Error()
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("page not ready: %s", last)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// observe returns the raw observation and the distilled elements.
func (e *liveEnv) observe() (driver.RawObservation, []distiller.Element) {
	e.t.Helper()
	obs, err := e.d.Observe(e.ctx, driver.ObserveOptions{})
	if err != nil {
		e.t.Fatal(err)
	}
	res, err := distiller.Distill(&obs, distiller.Options{SensitiveIDs: nil})
	if err != nil {
		e.t.Fatal(err)
	}
	return obs, res.Elements
}

func (e *liveEnv) find(els []distiller.Element, id string) distiller.Element {
	e.t.Helper()
	i, err := selector.Resolve(selector.Selector{Atom: selector.Atom{ResourceID: id}}, els)
	if err != nil {
		e.t.Fatalf("%s: %v", id, err)
	}
	return els[i]
}

func (e *liveEnv) press(key string) {
	e.t.Helper()
	if _, err := e.d.Execute(e.ctx, driver.ResolvedAction{Kind: driver.KindPressKey, Key: key}); err != nil {
		e.t.Fatalf("press %s: %v", key, err)
	}
}

func focused(el distiller.Element) bool { return el.Focused != nil && *el.Focused }

func TestLiveRTL(t *testing.T) {
	e := startLive(t, "")
	obs, els := e.observe()
	if obs.LayoutDirection != "rtl" || obs.Locale != "ar" {
		t.Fatalf("dir %q locale %q", obs.LayoutDirection, obs.Locale)
	}
	c1, c2 := e.find(els, "card-1"), e.find(els, "card-2")
	if !focused(c1) {
		t.Fatal("card-1 not focused")
	}
	if c1.Bounds[0] < c2.Bounds[2] {
		t.Fatalf("card-1 %v not right of card-2 %v", c1.Bounds, c2.Bounds)
	}

	e.press("LEFT")
	_, els = e.observe()
	if !focused(e.find(els, "card-2")) {
		t.Fatal("LEFT did not focus card-2")
	}
	e.press("SELECT")
	_, els = e.observe()
	if got := e.find(els, "selected").Text; got != "card-2" {
		t.Fatalf("selected %q", got)
	}
	e.press("BACK")
	_, els = e.observe()
	if got := e.find(els, "back-status").Text; got != "back:10009:1" {
		t.Fatalf("back-status %q", got)
	}

	const text = "مرحبا Fahis ١٢٣"
	name := e.find(els, "name-input")
	res, err := e.d.Execute(e.ctx, driver.ResolvedAction{Kind: driver.KindFill, Handle: name.Handle, Text: text, Replace: true, InputMode: "auto"})
	if err != nil || res.Verification != driver.VerificationVerified {
		t.Fatalf("fill: %v %+v", err, res)
	}
	obs, els = e.observe()
	if got := e.find(els, "echo").Text; got != text {
		t.Fatalf("echo %q", got)
	}
	if !e.find(els, "pin-input").Sensitive {
		t.Fatal("pin-input not sensitive")
	}
	// Verbatim input text: no trim, no collapse of tabs, NBSP or newlines.
	verbatim := map[string]string{"name-input": "  a\tb\u00a0c  ", "notes": "سطر ١\n  line 2\t"}
	for id, want := range verbatim {
		h := e.find(els, id).Handle
		res, err := e.d.Execute(e.ctx, driver.ResolvedAction{Kind: driver.KindFill, Handle: h, Text: want, Replace: true, InputMode: "auto"})
		if err != nil || res.Verification != driver.VerificationVerified {
			t.Fatalf("fill %s: %v %+v", id, err, res)
		}
		_, els = e.observe()
		if got := e.find(els, id).Text; got != want {
			t.Fatalf("%s text %q, want %q", id, got, want)
		}
	}
	// Horizontal keys keep the caret in a textarea: fill focuses notes, LEFT must leave focus there.
	notes := e.find(els, "notes")
	if _, err := e.d.Execute(e.ctx, driver.ResolvedAction{Kind: driver.KindFill, Handle: notes.Handle, Text: "x", Replace: true, InputMode: "auto"}); err != nil {
		t.Fatal(err)
	}
	e.press("LEFT")
	_, els = e.observe()
	if !focused(e.find(els, "notes")) {
		t.Fatal("LEFT moved focus out of notes")
	}
	img, err := e.d.Screenshot(e.ctx)
	if err != nil || img.Width != 1280 || img.Width != obs.Viewport.Width || img.Height != obs.Viewport.Height {
		t.Fatalf("screenshot %v %dx%d, viewport %dx%d", err, img.Width, img.Height, obs.Viewport.Width, obs.Viewport.Height)
	}
}

func TestLiveLTROverflow(t *testing.T) {
	e := startLive(t, "lang=en&defects=overflow")
	obs, _ := e.observe()
	if obs.LayoutDirection != "ltr" {
		t.Fatalf("dir %q", obs.LayoutDirection)
	}
	e.press("RIGHT")
	obs, els := e.observe()
	if !focused(e.find(els, "card-2")) {
		t.Fatal("RIGHT did not focus card-2")
	}
	var handle string
	var walk func(n *driver.RawNode)
	walk = func(n *driver.RawNode) {
		if n == nil {
			return
		}
		if n.ResourceID == "overflow-box" {
			handle = n.Handle
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(obs.Root)
	if handle == "" {
		t.Fatal("overflow-box not in raw observation")
	}
	o, ok := e.d.Overflow(handle)
	if !ok || o.ScrollWidth <= o.ClientWidth {
		t.Fatalf("overflow %+v ok=%v", o, ok)
	}
	_, err := e.d.Execute(e.ctx, driver.ResolvedAction{Kind: driver.KindPressKey, Key: "HOME"})
	if errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("HOME: %v", err)
	}
}

// Chrome on macOS passes a key the page leaves unhandled on to macOS. With nativeVirtualKeyCode it took it for a Mac key and hid the page.
func TestLiveKeysKeepThePageVisible(t *testing.T) {
	e := startLive(t, "")
	eval := func(script string) string {
		t.Helper()
		got, _, err := evalScript(e.ctx, e.d.client, script, map[string]any{}, true)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// The demo page handles most keys itself: keep them from its handlers, so that nobody calls preventDefault.
	eval("function () { window.addEventListener('keydown', function (ev) { ev.stopImmediatePropagation(); }, true); return ''; }")
	const visibility = "function () { return document.visibilityState; }"
	for _, k := range []string{"RIGHT", "LEFT", "DOWN", "UP", "BACK", "RED"} {
		e.press(k)
		if got := eval(visibility); got != "visible" {
			t.Fatalf("after %s: visibilityState %q", k, got)
		}
	}
	time.Sleep(500 * time.Millisecond) // a late change would show here
	if got := eval(visibility); got != "visible" {
		t.Fatalf("after the last key: visibilityState %q", got)
	}
}

// TestLiveMeasureRound presses LEFT and RIGHT five times each on the whole demo page: the page answers at once, so no
// time may be over 100 ms. The order matters: the demo page is right to left, so RIGHT from the first card goes to a
// text field, whose blinking cursor is a page that changes by itself.
func TestLiveMeasureRound(t *testing.T) {
	e := startLive(t, "")
	got, err := e.d.MeasureRound(e.ctx, RoundOptions{Keys: []string{"LEFT", "RIGHT"}, Presses: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	for _, k := range got {
		if k.NoResponse != 0 || len(k.Ms) != 5 {
			t.Fatalf("%s: %+v", k.Key, k)
		}
		for _, ms := range k.Ms {
			if ms <= 0 || ms > 100 {
				t.Errorf("%s: %.1f ms, want 0 to 100 (all: %v)", k.Key, ms, k.Ms)
			}
		}
	}
}

// Keys are LEFT, RIGHT in this order, as in TestLiveMeasureRound: the demo page is right to left.
// TestLiveWaitingKeyIsCounted makes the page busy for 300 ms whenever Fahis marks the moment before a key, so the key waits
// for the page. The page notes how long each key really waited (now and then one is handled just before the page gets
// busy, and only its frame waits), and the time of each press must hold that wait, for the whole page and for an element.
func TestLiveWaitingKeyIsCounted(t *testing.T) {
	e := startLive(t, "")
	run := func(script string) string {
		t.Helper()
		s, _, err := evalScript(e.ctx, e.d.client, script, map[string]any{}, true)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	run(`function () {
  var mark = console.timeStamp, busy = new MessageChannel(); // a message comes sooner than a timer
  busy.port1.onmessage = function () { var end = performance.now() + 300; while (performance.now() < end) {} };
  window.addEventListener('keydown', function (e) { window.__waits.push(performance.now() - e.timeStamp); }, true);
  console.timeStamp = function (m) {
    mark.call(console, m);
    busy.port2.postMessage(0);
  };
  return '';
}`)
	for _, c := range []struct {
		name string
		el   func(context.Context) (string, error)
	}{
		{"whole page", nil},
		{"element", func(context.Context) (string, error) { return "", nil }}, // the handle of document.documentElement
	} {
		run(`function () { window.__waits = []; return ''; }`)
		got, err := e.d.MeasureRound(e.ctx, RoundOptions{Keys: []string{"LEFT", "RIGHT"}, Presses: 5, Element: c.el})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var waits []float64
		if err := json.Unmarshal([]byte(run(`function () { return JSON.stringify(window.__waits); }`)), &waits); err != nil || len(waits) != 12 {
			t.Fatalf("%s: the page noted %v, want 12 keys (%v)", c.name, waits, err)
		}
		long := 0
		for ki, k := range got {
			if k.NoResponse != 0 || len(k.Ms) != 5 {
				t.Fatalf("%s %s: %+v", c.name, k.Key, k)
			}
			for i, ms := range k.Ms {
				wait := waits[2+2*i+ki] // the first press of each key is not recorded
				if wait > 200 {
					long++
				}
				if ms < wait-1 || ms > 500 {
					t.Errorf("%s %s: %.1f ms, but the key waited %.1f ms", c.name, k.Key, ms, wait)
				}
			}
		}
		if long < 5 {
			t.Errorf("%s: only %d of 10 keys waited for the page: %v", c.name, long, waits)
		}
	}
}

// TestLiveSlowCPU slows the page 4 times, takes it back, and slows it again: the second measure can only reach 1.25 if the
// first slowdown was undone.
func TestLiveSlowCPU(t *testing.T) {
	e := startLive(t, "")
	for i := 0; i < 2; i++ {
		measured, restore, err := e.d.SlowCPU(e.ctx, 4)
		if err != nil {
			t.Fatalf("slowdown %d: %v", i+1, err)
		}
		if measured < 1.25 {
			t.Errorf("slowdown %d: measured %.2f, want at least 1.25", i+1, measured)
		}
		for j := 0; j < 2; j++ {
			if err := restore(); err != nil {
				t.Fatalf("restore %d of slowdown %d: %v", j+1, i+1, err)
			}
		}
	}
}

// TestLiveChangeIsReportedWithItsFrame changes the element between the watcher's frame and its check, so the check sees a
// change the screen does not show yet. The watcher must report it one frame later: Fahis then ends the trace, which must
// hold that frame.
func TestLiveChangeIsReportedWithItsFrame(t *testing.T) {
	e := startLive(t, "")
	run := func(script string, args map[string]any) string {
		t.Helper()
		s, _, err := evalScript(e.ctx, e.d.client, script, args, true)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	run(watchScript, map[string]any{"op": "arm", "handle": "", "maxNodes": watchMaxNodes})
	run(watchScript, map[string]any{"op": "ready"})
	run(`function (a) {
  var read = (0, eval)('(' + a.src + ')'), early = new MessageChannel(), late = new MessageChannel();
  window.__early = '';
  early.port1.onmessage = function () { document.getElementById('card-1').style.opacity = '0.5'; late.port2.postMessage(0); };
  late.port1.onmessage = function () { window.__early = read({ op: 'read' }); };
  window.dispatchEvent(new KeyboardEvent('keydown'));
  window.requestAnimationFrame(function () { early.port2.postMessage(0); });
  document.body.setAttribute('data-x', '1');
  return '';
}`, map[string]any{"src": watchScript})
	last := ""
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && !strings.Contains(last, `"changed":true`); time.Sleep(20 * time.Millisecond) {
		last = run(watchScript, map[string]any{"op": "read"})
	}
	early := run(`function () { return window.__early; }`, map[string]any{})
	run(watchScript, map[string]any{"op": "stop"})
	if !strings.Contains(early, `"changed":false`) {
		t.Errorf("before the frame of the change: %s, want changed false", early)
	}
	if !strings.Contains(last, `"changed":true`) {
		t.Errorf("after it: %s, want changed true", last)
	}
}

// A key can put something inside the watched element that Fahis cannot watch: the change is refused, not timed.
func TestLiveChangeThatCannotBeWatchedIsRefused(t *testing.T) {
	e := startLive(t, "")
	for _, c := range []struct{ name, change, want string }{
		{"canvas", `var w = document.createElement('div'); w.appendChild(document.createElement('canvas')); document.body.appendChild(w);`, `"error":"blocked:canvas"`},
		{"big", `for (var i = 0; i < 600; i++) { document.body.appendChild(document.createElement('i')); }`, `"error":"big"`},
	} {
		run := func(script string, args map[string]any) string {
			t.Helper()
			s, _, err := evalScript(e.ctx, e.d.client, script, args, true)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		run(watchScript, map[string]any{"op": "arm", "handle": "", "maxNodes": watchMaxNodes})
		if got := run(watchScript, map[string]any{"op": "ready"}); !strings.Contains(got, `"error":""`) {
			t.Fatalf("%s: before the key: %s", c.name, got)
		}
		run(`function () { window.dispatchEvent(new KeyboardEvent('keydown')); `+c.change+` return ''; }`, map[string]any{})
		got := ""
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && !strings.Contains(got, `"changed":true`) && !strings.Contains(got, c.want); time.Sleep(20 * time.Millisecond) {
			got = run(watchScript, map[string]any{"op": "read"})
		}
		run(watchScript, map[string]any{"op": "stop"})
		run(`function () { var c = document.querySelector('canvas'); if (c) { c.parentNode.parentNode.removeChild(c.parentNode); } return ''; }`, map[string]any{})
		if !strings.Contains(got, c.want) || strings.Contains(got, `"changed":true`) {
			t.Errorf("%s: %s, want %s and no change", c.name, got, c.want)
		}
	}
}
