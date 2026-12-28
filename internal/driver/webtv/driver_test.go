package webtv

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// probeTable answers the probe calls; missing lists methods answered with -32601.
func probeTable(missing map[string]bool, fillResult string) func(string, json.RawMessage) cdpReply {
	return func(m string, p json.RawMessage) cdpReply {
		if missing[m] {
			return cdpReply{code: -32601, msg: "'" + m + "' wasn't found"}
		}
		switch m {
		case "Runtime.evaluate":
			var in struct{ Expression string }
			_ = json.Unmarshal(p, &in)
			if in.Expression == "1+1" {
				return cdpReply{result: map[string]any{"result": map[string]any{"type": "number", "value": 2}}}
			}
			return cdpReply{result: map[string]any{"result": map[string]any{"type": "string", "value": fillResult}}}
		case "Input.dispatchKeyEvent", "Page.captureScreenshot":
			if strings.Contains(string(p), "fahisProbe") {
				return cdpReply{code: -32602, msg: "invalid params"}
			}
			if m == "Page.captureScreenshot" {
				return cdpReply{result: map[string]any{"data": base64.StdEncoding.EncodeToString(tinyPNG())}}
			}
			return cdpReply{result: map[string]any{}}
		}
		return cdpReply{code: -32601, msg: "unknown"}
	}
}

func newTestDriver(t *testing.T, missing map[string]bool, back BackKey, fillResult string) (*Driver, *fakeCDP) {
	t.Helper()
	f := newFakeCDP(t, probeTable(missing, fillResult))
	c := dialFake(t, f)
	d, err := New(context.Background(), c, Options{Platform: driver.Tizen, AppID: "demo-web", Back: back})
	if err != nil {
		t.Fatal(err)
	}
	return d, f
}

func press(d *Driver, key string, repeat int) error {
	_, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: key, Repeat: repeat})
	return err
}

func TestNewRejectsPlatform(t *testing.T) {
	f := newFakeCDP(t, probeTable(nil, ""))
	c := dialFake(t, f)
	if _, err := New(context.Background(), c, Options{Platform: driver.Android}); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("got %v", err)
	}
}

func TestProbeFull(t *testing.T) {
	d, _ := newTestDriver(t, nil, TizenBack, "")
	caps, _ := d.Capabilities(context.Background())
	if err := caps.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []driver.CapabilityName{driver.CapTree, driver.CapDOM, driver.CapFocus, driver.CapLayoutDirection, driver.CapFill, driver.CapDPad, driver.CapScreenshot} {
		if caps.Get(n).Status != driver.StatusSupported {
			t.Errorf("%s: %+v", n, caps.Get(n))
		}
	}
	if caps.Get(driver.CapKeyPress).Status != driver.StatusLimited {
		t.Errorf("key_press: %+v", caps.Get(driver.CapKeyPress))
	}
	if caps.Get(driver.CapUnicodeInput).Status != driver.StatusLimited {
		t.Errorf("unicode: %+v", caps.Get(driver.CapUnicodeInput))
	}
	for _, n := range []driver.CapabilityName{driver.CapTap, driver.CapLongPress, driver.CapPhysicalSwipe, driver.CapLogicalNavigation, driver.CapVideo, driver.CapAppInstall, driver.CapAppReset} {
		if caps.Get(n).Status != driver.StatusUnsupported {
			t.Errorf("%s: %+v", n, caps.Get(n))
		}
	}
}

func TestInputMissing(t *testing.T) {
	d, _ := newTestDriver(t, map[string]bool{"Input.dispatchKeyEvent": true}, TizenBack, "")
	caps, _ := d.Capabilities(context.Background())
	if caps.Get(driver.CapDPad).Status != driver.StatusUnsupported {
		t.Fatalf("dpad %+v", caps.Get(driver.CapDPad))
	}
	if caps.Get(driver.CapKeyPress).Status != driver.StatusUnsupported {
		t.Fatalf("key_press %+v", caps.Get(driver.CapKeyPress))
	}
	if err := caps.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := press(d, "UP", 0); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("got %v", err)
	}
}

func TestScreenshotMissing(t *testing.T) {
	d, _ := newTestDriver(t, map[string]bool{"Page.captureScreenshot": true}, TizenBack, "")
	caps, _ := d.Capabilities(context.Background())
	if caps.Get(driver.CapScreenshot).Status != driver.StatusUnsupported {
		t.Fatalf("%+v", caps.Get(driver.CapScreenshot))
	}
	if _, err := d.Screenshot(context.Background()); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("got %v", err)
	}
}

func TestRuntimeMissing(t *testing.T) {
	d, _ := newTestDriver(t, map[string]bool{"Runtime.evaluate": true}, TizenBack, "")
	caps, _ := d.Capabilities(context.Background())
	if err := caps.Validate(); err != nil {
		t.Fatal(err)
	}
	if caps.Get(driver.CapTree).Status != driver.StatusUnsupported || caps.Get(driver.CapUnicodeInput).Status != driver.StatusUnsupported {
		t.Fatalf("%+v", caps)
	}
	if _, err := d.Observe(context.Background(), driver.ObserveOptions{}); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("observe: %v", err)
	}
}

func TestBackNotConfigured(t *testing.T) {
	d, _ := newTestDriver(t, nil, BackKey{}, "")
	caps, _ := d.Capabilities(context.Background())
	if caps.Get(driver.CapDPad).Status != driver.StatusLimited {
		t.Fatalf("%+v", caps.Get(driver.CapDPad))
	}
	if err := press(d, "BACK", 0); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("back: %v", err)
	}
	if err := press(d, "UP", 0); err != nil {
		t.Fatalf("limited dpad should still press: %v", err)
	}
}

func TestHomeUnsupported(t *testing.T) {
	d, f := newTestDriver(t, nil, TizenBack, "")
	for _, k := range []string{"HOME", "SEARCH"} {
		n := len(f.methods())
		if err := press(d, k, 0); errcode.CodeOf(err) != errcode.UnsupportedCapability {
			t.Fatalf("%s: got %v", k, err)
		}
		if len(f.methods()) != n {
			t.Fatalf("%s dispatched events", k)
		}
	}
}

func TestMediaKeysRefusedOnWebOS(t *testing.T) {
	f := newFakeCDP(t, probeTable(nil, ""))
	c := dialFake(t, f)
	d, err := New(context.Background(), c, Options{Platform: driver.WebOS, AppID: "demo-web", Back: WebOSBack})
	if err != nil {
		t.Fatal(err)
	}
	n := len(keyEvents(f))
	if err := press(d, "MEDIA_PLAY", 0); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("got %v", err)
	}
	if len(keyEvents(f)) != n {
		t.Fatal("MEDIA_PLAY dispatched events")
	}
}

func TestKeyboardKeysRefusedOnWebOS(t *testing.T) {
	f := newFakeCDP(t, probeTable(nil, ""))
	c := dialFake(t, f)
	d, err := New(context.Background(), c, Options{Platform: driver.WebOS, AppID: "demo-web", Back: WebOSBack})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"IME_DONE", "IME_CANCEL"} {
		n := len(f.methods())
		err := press(d, k, 0)
		if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), k) || !strings.Contains(err.Error(), "Samsung TV keyboard") {
			t.Fatalf("%s: got %v", k, err)
		}
		if len(f.methods()) != n || len(keyEvents(f)) != 0 {
			t.Fatalf("%s sent a key event", k)
		}
	}
}

func TestRepeatBounds(t *testing.T) {
	d, _ := newTestDriver(t, nil, TizenBack, "")
	for _, r := range []int{-1, 21} {
		if err := press(d, "UP", r); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("repeat %d: %v", r, err)
		}
	}
}

func keyEvents(f *fakeCDP) []map[string]any {
	var out []map[string]any
	for _, c := range f.methods() {
		if c.Method != "Input.dispatchKeyEvent" || strings.Contains(string(c.Params), "fahisProbe") {
			continue
		}
		var m map[string]any
		_ = json.Unmarshal(c.Params, &m)
		out = append(out, m)
	}
	return out
}

func TestKeySequences(t *testing.T) {
	cases := []struct {
		key, cdpKey string
		code        int
		text        string
	}{
		{"UP", "ArrowUp", 38, ""}, {"DOWN", "ArrowDown", 40, ""}, {"LEFT", "ArrowLeft", 37, ""}, {"RIGHT", "ArrowRight", 39, ""},
		{"SELECT", "Enter", 13, "\r"}, {"BACK", "XF86Back", 10009, ""},
		{"MEDIA_PLAY", "MediaPlay", 415, ""}, {"MEDIA_PAUSE", "MediaPause", 19, ""}, {"MEDIA_PLAY_PAUSE", "MediaPlayPause", 10252, ""},
		{"MEDIA_STOP", "MediaStop", 413, ""}, {"MEDIA_FAST_FORWARD", "MediaFastForward", 417, ""}, {"MEDIA_REWIND", "MediaRewind", 412, ""},
		{"MEDIA_NEXT", "MediaTrackNext", 10233, ""}, {"MEDIA_PREVIOUS", "MediaTrackPrevious", 10232, ""},
		{"IME_DONE", "Unidentified", 65376, ""}, {"IME_CANCEL", "Unidentified", 65385, ""},
		{"RED", "ColorF0Red", 403, ""}, {"GREEN", "ColorF1Green", 404, ""}, {"YELLOW", "ColorF2Yellow", 405, ""}, {"BLUE", "ColorF3Blue", 406, ""},
		{"ENTER", "Enter", 13, "\r"}, {"DEL", "Backspace", 8, ""}, {"TAB", "Tab", 9, ""},
	}
	for _, c := range cases {
		t.Run(c.key, func(t *testing.T) {
			d, f := newTestDriver(t, nil, TizenBack, "")
			res, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: c.key, Repeat: 3})
			if err != nil || res.Outcome != driver.OutcomeConfirmed {
				t.Fatalf("%v %+v", err, res)
			}
			ev := keyEvents(f)
			if len(ev) != 6 {
				t.Fatalf("events %d", len(ev))
			}
			for i, e := range ev {
				wantType := []string{"keyDown", "keyUp"}[i%2]
				if e["type"] != wantType || e["key"] != c.cdpKey || e["code"] != c.cdpKey ||
					int(e["windowsVirtualKeyCode"].(float64)) != c.code {
					t.Fatalf("event %d: %v", i, e)
				}
				if _, ok := e["nativeVirtualKeyCode"]; ok {
					t.Errorf("%s sends nativeVirtualKeyCode: Chrome on macOS hides the page", c.key)
				}
				txt, has := e["text"]
				if wantType == "keyDown" && c.text != "" {
					if !has || txt != c.text || e["unmodifiedText"] != c.text {
						t.Fatalf("event %d text: %v", i, e)
					}
				} else if has {
					t.Fatalf("event %d unexpected text: %v", i, e)
				}
			}
		})
	}
}

func fill(d *Driver, mode, handle string) (driver.ActionResult, error) {
	return d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindFill, Handle: handle, Text: "secret-value", Replace: true, InputMode: mode})
}

func TestFill(t *testing.T) {
	d, _ := newTestDriver(t, nil, TizenBack, `{"found":true,"editable":true,"match":true}`)
	if _, err := fill(d, "ime", "1"); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("ime: %v", err)
	}
	if _, err := fill(d, "auto", ""); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("empty handle: %v", err)
	}
	res, err := fill(d, "auto", "1/2")
	if err != nil || res.Verification != driver.VerificationVerified || res.InputMode != "set_text" || res.Outcome != driver.OutcomeConfirmed {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestFillOutcomes(t *testing.T) {
	cases := []struct {
		name, result string
		code         errcode.Code
		ver          string
	}{
		{"not found", `{"found":false}`, errcode.StaleReference, ""},
		{"not editable", `{"found":true,"editable":false}`, errcode.PreconditionFailed, ""},
		{"mismatch", `{"found":true,"editable":true,"match":false}`, "", driver.VerificationMismatch},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, _ := newTestDriver(t, nil, TizenBack, c.result)
			res, err := fill(d, "set_text", "1")
			if c.code != "" {
				if errcode.CodeOf(err) != c.code {
					t.Fatalf("got %v", err)
				}
				return
			}
			if err != nil || res.Verification != c.ver {
				t.Fatalf("%v %+v", err, res)
			}
		})
	}
}

func erase(d *Driver, handle string, chars int) (driver.ActionResult, error) {
	return d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: handle, Chars: chars})
}

func scriptExpressions(f *fakeCDP) []string {
	var out []string
	for _, c := range f.methods() {
		var in struct{ Expression string }
		if c.Method == "Runtime.evaluate" && json.Unmarshal(c.Params, &in) == nil && in.Expression != "1+1" {
			out = append(out, in.Expression)
		}
	}
	return out
}

func TestEraseText(t *testing.T) {
	cases := []struct {
		chars int
		want  string
	}{{2, `"chars":2`}, {0, `"chars":0`}}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			d, f := newTestDriver(t, nil, TizenBack, `{"found":true,"editable":true,"match":true}`)
			res, err := erase(d, "1/0", c.chars)
			if err != nil || res.Outcome != driver.OutcomeConfirmed || res.Verification != driver.VerificationVerified {
				t.Fatalf("%v %+v", err, res)
			}
			expr := scriptExpressions(f)
			if len(expr) != 1 {
				t.Fatalf("script calls %d", len(expr))
			}
			if !strings.Contains(expr[0], c.want) || !strings.Contains(expr[0], `"handle":"1/0"`) {
				t.Fatalf("expression lacks %s and the handle: %s", c.want, expr[0])
			}
		})
	}
}

func TestEraseTextOutcomes(t *testing.T) {
	cases := []struct {
		name, result string
		code         errcode.Code
		ver          string
	}{
		{"not found", `{"found":false}`, errcode.StaleReference, ""},
		{"not editable", `{"found":true,"editable":false}`, errcode.PreconditionFailed, ""},
		{"mismatch", `{"found":true,"editable":true,"match":false}`, "", driver.VerificationMismatch},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, _ := newTestDriver(t, nil, TizenBack, c.result)
			res, err := erase(d, "1", 1)
			if c.code != "" {
				if errcode.CodeOf(err) != c.code {
					t.Fatalf("got %v", err)
				}
				return
			}
			if err != nil || res.Verification != c.ver {
				t.Fatalf("%v %+v", err, res)
			}
		})
	}
	d, f := newTestDriver(t, nil, TizenBack, `{"found":true,"editable":true,"match":true}`)
	if _, err := erase(d, "", 1); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("empty handle: %v", err)
	}
	if expr := scriptExpressions(f); len(expr) != 0 {
		t.Fatalf("empty handle evaluated %d scripts", len(expr))
	}
	if _, err := erase(d, "1", -1); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("negative chars: %v", err)
	}
}

func TestFillScriptNeverReceivesValueInErrors(t *testing.T) {
	d, _ := newTestDriver(t, nil, TizenBack, `{"found":false}`)
	_, err := fill(d, "set_text", "1")
	if err == nil || strings.Contains(fmt.Sprint(err), "secret-value") {
		t.Fatalf("err %v", err)
	}
}

// exceptionTable answers every Runtime.evaluate with a script exception carrying desc.
func exceptionTable(desc string) func(string, json.RawMessage) cdpReply {
	base := probeTable(nil, "")
	return func(m string, p json.RawMessage) cdpReply {
		var in struct{ Expression string }
		_ = json.Unmarshal(p, &in)
		if m == "Runtime.evaluate" && in.Expression != "1+1" {
			return cdpReply{result: map[string]any{
				"result": map[string]any{"type": "object"},
				"exceptionDetails": map[string]any{
					"text":      "Uncaught",
					"exception": map[string]any{"description": desc},
				},
			}}
		}
		return base(m, p)
	}
}

func TestExceptionDetailObserveOnly(t *testing.T) {
	f := newFakeCDP(t, exceptionTable("TypeError: boom-detail "+strings.Repeat("x", 400)))
	d, err := New(context.Background(), dialFake(t, f), Options{Platform: driver.Tizen, AppID: "demo-web", Back: TizenBack})
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Observe(context.Background(), driver.ObserveOptions{})
	if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "Uncaught") || !strings.Contains(err.Error(), "boom-detail") {
		t.Fatalf("observe err %v", err)
	}
	if strings.Count(err.Error(), "x") > 200 {
		t.Fatalf("description not truncated: %d bytes", len(err.Error()))
	}
	_, err = fill(d, "set_text", "1")
	if errcode.CodeOf(err) != errcode.UncertainOutcome || strings.Contains(err.Error(), "boom-detail") || strings.Contains(err.Error(), "Uncaught") {
		t.Fatalf("fill err leaks detail: %v", err)
	}
}

func TestTouchRefusalNamesDPad(t *testing.T) {
	d, _ := newTestDriver(t, nil, TizenBack, "")
	caps, _ := d.Capabilities(context.Background())
	for _, n := range []driver.CapabilityName{driver.CapTap, driver.CapLongPress} {
		if !strings.Contains(caps.Get(n).Reason, "press_dpad") {
			t.Errorf("%s reason does not name press_dpad: %q", n, caps.Get(n).Reason)
		}
	}
}

func TestUnsupportedKinds(t *testing.T) {
	d, _ := newTestDriver(t, nil, TizenBack, "")
	for _, k := range []driver.ActionKind{driver.KindTap, driver.KindLongPress, driver.KindSwipe, driver.KindLaunch, driver.KindTerminate} {
		if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: k}); errcode.CodeOf(err) != errcode.UnsupportedCapability {
			t.Fatalf("%s: %v", k, err)
		}
	}
}

func TestScreenshotDecode(t *testing.T) {
	d, _ := newTestDriver(t, nil, TizenBack, "")
	img, err := d.Screenshot(context.Background())
	if err != nil || img.Width != 2 || img.Height != 3 || len(img.PNG) == 0 {
		t.Fatalf("%v %+v", err, img)
	}
}

func TestCloseIdempotent(t *testing.T) {
	d, _ := newTestDriver(t, nil, TizenBack, "")
	if err := d.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = d.Close(context.Background())
}

func TestScriptsVersionHeader(t *testing.T) {
	for name, s := range map[string]string{"observe": observeScript, "fill": fillScript} {
		if !strings.HasPrefix(s, "// fahis-dom-script v1\n") {
			t.Errorf("%s header", name)
		}
	}
}

func TestObserveFocusRule(t *testing.T) {
	for _, want := range []string{"el !== document.documentElement", "!(el === document.body && !el.hasAttribute('tabindex'))"} {
		if !strings.Contains(observeScript, want) {
			t.Errorf("observe script lacks %s", want)
		}
	}
}

func tinyPNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 3)))
	return b.Bytes()
}

func TestMapKeyColorKeysOnWebOS(t *testing.T) {
	want := map[string]keySpec{
		"RED": {"ColorF0Red", 403, ""}, "GREEN": {"ColorF1Green", 404, ""},
		"YELLOW": {"ColorF2Yellow", 405, ""}, "BLUE": {"ColorF3Blue", 406, ""},
	}
	for name, w := range want {
		for _, p := range []driver.Platform{driver.Tizen, driver.WebOS} {
			got, err := mapKey(name, p, WebOSBack)
			if err != nil || got != w {
				t.Errorf("%s on %s: %+v, %v; want %+v", name, p, got, err, w)
			}
		}
	}
}
