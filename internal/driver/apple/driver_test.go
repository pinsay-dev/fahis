package apple

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func pngOf(w, h int) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// script answers the lookup routes the driver uses.
type script struct {
	found     map[string][]string // "using|value" -> element ids
	rects     map[string]Rect
	value     string          // answer of attribute/value
	nullValue map[string]bool // element ids whose value attribute is null

	focus       string                          // element holding the focus; set by a click
	redirect    map[string]string               // element id -> element that takes the focus when it is clicked
	types       map[string]string               // element id -> type attribute
	placeholder map[string]string               // element id -> placeholderValue attribute
	vals        map[string]string               // when non-nil: stateful values; Clear empties, SetValue appends
	mangle      func(n int, text string) string // when set: what the n-th SetValue (from 1) really types
	keepOnClear string                          // when set: what Clear leaves in a stateful field
	typed       int                             // SetValue calls seen
	hook        func(method, path string)
}

func elemID(p string) string {
	rest := strings.TrimPrefix(p, "/element/")
	id, _, _ := strings.Cut(rest, "/")
	return id
}

func (s *script) handler(w http.ResponseWriter, r *http.Request) bool {
	p := strings.TrimPrefix(r.URL.Path, "/session/"+fakeSession)
	ok := func(v any) bool { writeJSON(w, 200, map[string]any{"value": v}); return true }
	if s.hook != nil {
		s.hook(r.Method, p)
	}
	switch {
	case r.Method == "GET" && p == "/element/active" && s.focus != "":
		return ok(map[string]string{"ELEMENT": s.focus})
	case r.Method == "GET" && strings.HasSuffix(p, "/attribute/type"):
		if t, has := s.types[elemID(p)]; has {
			return ok(t)
		}
		return ok(nil)
	case r.Method == "GET" && strings.HasSuffix(p, "/attribute/placeholderValue"):
		if t, has := s.placeholder[elemID(p)]; has {
			return ok(t)
		}
		return ok(nil)
	case r.Method == "GET" && s.vals != nil && strings.HasSuffix(p, "/attribute/value"):
		if v, has := s.vals[elemID(p)]; has {
			return ok(v)
		}
		return ok(nil)
	case r.Method == "POST" && s.vals != nil && strings.HasSuffix(p, "/value"):
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		text, _ := body["text"].(string)
		s.typed++
		if s.mangle != nil {
			text = s.mangle(s.typed, text)
		}
		s.vals[elemID(p)] += text
		return ok(nil)
	case r.Method == "POST" && s.vals != nil && strings.HasSuffix(p, "/clear"):
		s.vals[elemID(p)] = s.keepOnClear
		return ok(nil)
	case r.Method == "POST" && strings.HasSuffix(p, "/click"):
		id := elemID(p)
		s.focus = id
		if to, has := s.redirect[id]; has {
			s.focus = to
		}
		return ok(nil)
	case r.Method == "POST" && p == "/elements":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		out := []any{}
		for _, id := range s.found[body["using"]+"|"+body["value"]] {
			out = append(out, map[string]string{"ELEMENT": id})
		}
		return ok(out)
	case r.Method == "GET" && strings.HasPrefix(p, "/element/") && strings.HasSuffix(p, "/rect"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/element/"), "/rect")
		rt := s.rects[id]
		return ok(map[string]any{"x": rt.X, "y": rt.Y, "width": rt.Width, "height": rt.Height})
	case r.Method == "GET" && strings.HasSuffix(p, "/attribute/value"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/element/"), "/attribute/value")
		if s.nullValue[id] {
			return ok(nil)
		}
		return ok(s.value)
	case r.Method == "POST" && strings.HasPrefix(p, "/element/") && (strings.HasSuffix(p, "/click") ||
		strings.HasSuffix(p, "/clear") || strings.HasSuffix(p, "/value")):
		return ok(nil)
	}
	return false
}

// newTestDriver returns a driver with scale 2 (786 px over 393 points) on a fake WDA.
func newTestDriver(t *testing.T, p driver.Platform, apps *Apps) (*Driver, *fakeWDA, *script) {
	t.Helper()
	f := newFakeWDA(t)
	f.png = pngOf(786, 1704)
	s := &script{found: map[string][]string{}, rects: map[string]Rect{}}
	f.override = s.handler
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	d, err := New(t.Context(), f.session(), Options{Platform: p, BundleID: "dev.pinsay.fahis.demo", Apps: apps,
		Now: func() time.Time { now = now.Add(time.Second); return now }})
	if err != nil {
		t.Fatal(err)
	}
	return d, f, s
}

func handleFor(c, id, label string, b driver.Bounds) string {
	return encodeHandle(&driver.RawNode{Class: c, ResourceID: id, AccessibilityLabel: label, Bounds: b})
}

func countPaths(f *fakeWDA, suffix string) int {
	n := 0
	for _, r := range f.requests() {
		if strings.HasSuffix(r.Path, suffix) {
			n++
		}
	}
	return n
}

func TestNewScaleAndErrors(t *testing.T) {
	d, _, _ := newTestDriver(t, driver.IOS, nil)
	if d.Scale() != 2 {
		t.Fatalf("Scale = %v", d.Scale())
	}
	f := newFakeWDA(t)
	f.png = pngOf(1179, 2556) // 3.0x of 393
	if d, err := New(t.Context(), f.session(), Options{Platform: driver.IOS}); err != nil || d.Scale() != 3 {
		t.Fatalf("scale 3: %v %v", d, err)
	}
	f.png = pngOf(5000, 100) // 12.72x
	if _, err := New(t.Context(), f.session(), Options{Platform: driver.IOS}); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("scale range: %v", err)
	}
	f.png = []byte("\x89PNG fake")
	if _, err := New(t.Context(), f.session(), Options{Platform: driver.IOS}); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("not a png: %v", err)
	}
	c, err := NewClient(f.srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(t.Context(), c, Options{Platform: driver.IOS}); errcode.CodeOf(err) != errcode.SessionNotFound {
		t.Fatalf("no session: %v", err)
	}
	if _, err := New(t.Context(), f.session(), Options{Platform: driver.Android}); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("platform: %v", err)
	}
}

func TestCapabilityTables(t *testing.T) {
	S, L, U := driver.StatusSupported, driver.StatusLimited, driver.StatusUnsupported
	want := map[driver.Platform]map[driver.CapabilityName]driver.CapabilityStatus{
		driver.IOS: {driver.CapTree: S, driver.CapTap: S, driver.CapLongPress: S, driver.CapFill: S, driver.CapUnicodeInput: S,
			driver.CapPhysicalSwipe: S, driver.CapScreenshot: S, driver.CapFocus: L, driver.CapAppInstall: S,
			driver.CapAppReset: U, driver.CapDPad: U, driver.CapLogicalNavigation: U, driver.CapLayoutDirection: U,
			driver.CapDOM: U, driver.CapVideo: S,
			driver.CapDeepLink: U, driver.CapKeyPress: S, driver.CapMediaPush: U, driver.CapPermissions: U},
		driver.TVOS: {driver.CapTree: S, driver.CapDPad: S, driver.CapLogicalNavigation: S, driver.CapFocus: S,
			driver.CapScreenshot: S, driver.CapFill: S, driver.CapUnicodeInput: L, driver.CapTap: U, driver.CapLongPress: U,
			driver.CapPhysicalSwipe: U, driver.CapAppInstall: S, driver.CapAppReset: U, driver.CapLayoutDirection: U,
			driver.CapDOM: U, driver.CapVideo: S,
			driver.CapDeepLink: U, driver.CapKeyPress: U, driver.CapMediaPush: U, driver.CapPermissions: U},
	}
	for p, rows := range want {
		d, _, _ := newTestDriver(t, p, nil)
		caps, err := d.Capabilities(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err := caps.Validate(); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		if len(rows) != len(driver.AllCapabilities()) {
			t.Fatalf("%s: table covers %d of %d capabilities", p, len(rows), len(driver.AllCapabilities()))
		}
		for _, n := range driver.AllCapabilities() {
			if got := caps.Get(n).Status; got != rows[n] {
				t.Errorf("%s %s = %s, want %s", p, n, got, rows[n])
			}
		}
		delete(caps, driver.CapTree) // the returned table is a copy
		if again, _ := d.Capabilities(t.Context()); again.Get(driver.CapTree).Status != S {
			t.Errorf("%s: Capabilities leaks its table", p)
		}
	}
}

const sampleXML = `<XCUIElementTypeApplication type="XCUIElementTypeApplication" name="Demo" label="Demo" enabled="true" visible="true" x="0" y="0" width="393" height="852">
<XCUIElementTypeButton type="XCUIElementTypeButton" name="nav-login" label="Login" enabled="true" visible="true" x="10" y="100" width="100" height="40"/>
<XCUIElementTypeStaticText type="XCUIElementTypeStaticText" name="Hi" label="Hi" enabled="true" visible="true" x="0" y="0" width="10" height="10"/>
</XCUIElementTypeApplication>`

func TestObserveHandles(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	f.sourceXML = sampleXML
	obs, err := d.Observe(t.Context(), driver.ObserveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if obs.Platform != driver.IOS || obs.AppID != "dev.pinsay.fahis.demo" || obs.Window != obs.AppID || obs.Context != driver.ContextNative ||
		obs.Viewport != (driver.Viewport{Width: 786, Height: 1704, Unit: "px"}) || obs.NodeCount != 3 || obs.CapturedAt.IsZero() {
		t.Fatalf("obs = %+v", obs)
	}
	var walk func(n *driver.RawNode)
	walk = func(n *driver.RawNode) {
		if n.Handle == "" {
			t.Errorf("node %s has no handle", n.Class)
		}
		if h, err := decodeHandle(n.Handle); err != nil || h.C != n.Class || h.B != n.Bounds {
			t.Errorf("handle of %s = %+v, %v", n.Class, h, err)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(obs.Root)
	btn := obs.Root.Children[0]
	if btn.Bounds != (driver.Bounds{20, 200, 220, 280}) {
		t.Fatalf("button bounds = %v", btn.Bounds)
	}
	h, _ := decodeHandle(btn.Handle)
	if h.I != "nav-login" || h.L != "" && h.L != "Login" {
		t.Fatalf("button handle = %+v", h)
	}
}

func TestScreenshot(t *testing.T) {
	d, _, _ := newTestDriver(t, driver.IOS, nil)
	img, err := d.Screenshot(t.Context())
	if err != nil || img.Width != 786 || img.Height != 1704 || !bytes.HasPrefix(img.PNG, []byte("\x89PNG")) {
		t.Fatalf("Screenshot = %d x %d, %v", img.Width, img.Height, err)
	}
}

func TestTapByIdentifier(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	s.found["accessibility id|nav-login"] = []string{"e5"}
	s.rects["e5"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	res, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap,
		Handle: handleFor("XCUIElementTypeButton", "nav-login", "Login", driver.Bounds{20, 200, 220, 280})})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != driver.OutcomeConfirmed || res.UsedCoordinates || res.DispatchedAt.IsZero() || res.Duration <= 0 {
		t.Fatalf("res = %+v", res)
	}
	if countPaths(f, "/element/e5/click") != 1 || countPaths(f, "/actions") != 0 {
		t.Fatalf("requests = %+v", f.requests())
	}
}

func TestLookupByLabelPredicateEscapesQuote(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	label := `it's a \ test`
	pred := `type == 'XCUIElementTypeButton' AND label == 'it\'s a \\ test'`
	s.found["predicate string|"+pred] = []string{"e7"}
	s.rects["e7"] = Rect{X: 1, Y: 1, Width: 50, Height: 20}
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap,
		Handle: handleFor("XCUIElementTypeButton", "", label, driver.Bounds{2, 2, 102, 42})})
	if err != nil {
		t.Fatal(err)
	}
	if countPaths(f, "/element/e7/click") != 1 {
		t.Fatalf("requests = %+v", f.requests())
	}
}

func TestLookupMatchCounts(t *testing.T) {
	b := driver.Bounds{20, 200, 220, 280}
	h := handleFor("XCUIElementTypeButton", "x", "", b)
	same := Rect{X: 10, Y: 100, Width: 100, Height: 40}
	other := Rect{X: 100, Y: 300, Width: 100, Height: 40}
	cases := []struct {
		name  string
		ids   []string
		rects map[string]Rect
		types map[string]string
		code  errcode.Code
	}{
		{"zero results", nil, nil, nil, errcode.StaleReference},
		{"one result, moved", []string{"a"}, map[string]Rect{"a": other}, nil, errcode.StaleReference},
		{"two results, one matches", []string{"a", "b"}, map[string]Rect{"a": other, "b": same}, nil, ""},
		{"two results, both match", []string{"a", "b"}, map[string]Rect{"a": same, "b": same}, nil, errcode.AmbiguousSelector},
		{"two match, types tell them apart", []string{"a", "b"}, map[string]Rect{"a": same, "b": same},
			map[string]string{"a": "XCUIElementTypeOther", "b": "XCUIElementTypeButton"}, ""},
		{"two match, same type", []string{"a", "b"}, map[string]Rect{"a": same, "b": same},
			map[string]string{"a": "XCUIElementTypeButton", "b": "XCUIElementTypeButton"}, errcode.AmbiguousSelector},
		{"tolerance 2px edge", []string{"a"}, map[string]Rect{"a": {X: 11, Y: 100, Width: 100, Height: 40}}, nil, ""},
		{"tolerance 3px edge", []string{"a"}, map[string]Rect{"a": {X: 11.5, Y: 100, Width: 100, Height: 40}}, nil, errcode.StaleReference},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, f, s := newTestDriver(t, driver.IOS, nil)
			s.found["accessibility id|x"] = c.ids
			s.rects = c.rects
			s.types = c.types
			_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Handle: h})
			if errcode.CodeOf(err) != c.code {
				t.Fatalf("err = %v, want %q", err, c.code)
			}
			if c.name == "two match, types tell them apart" && countPaths(f, "/element/b/click") != 1 {
				t.Fatalf("click did not go to b: %v", f.requests())
			}
		})
	}
}

func TestLookupSingleMatchReadsNoType(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	s.found["accessibility id|x"] = []string{"a"}
	s.rects["a"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	var typeReads int
	s.hook = func(method, path string) {
		if strings.HasSuffix(path, "/attribute/type") {
			typeReads++
		}
	}
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap,
		Handle: handleFor("XCUIElementTypeButton", "x", "", driver.Bounds{20, 200, 220, 280})})
	if err != nil {
		t.Fatal(err)
	}
	if typeReads != 0 || countPaths(f, "/attribute/type") != 0 {
		t.Fatalf("type reads = %d", typeReads)
	}
}

func TestLookupChecksTwentyResults(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	var ids []string
	for i := range 20 {
		id := "n" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		ids = append(ids, id)
		s.rects[id] = Rect{X: 500, Y: 500, Width: 1, Height: 1}
	}
	s.found["accessibility id|x"] = ids
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap,
		Handle: handleFor("XCUIElementTypeButton", "x", "", driver.Bounds{20, 200, 220, 280})})
	if errcode.CodeOf(err) != errcode.StaleReference {
		t.Fatalf("err = %v", err)
	}
	if n := countPaths(f, "/rect"); n != 20 {
		t.Fatalf("rect calls = %d", n)
	}
}

func TestCoordinateTap(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	res, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Point: [2]int{200, 400}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.UsedCoordinates || res.Outcome != driver.OutcomeConfirmed {
		t.Fatalf("res = %+v", res)
	}
	body := f.last().Body
	if !strings.Contains(body, `"x":100`) || !strings.Contains(body, `"y":200`) {
		t.Fatalf("actions body = %s", body)
	}
}

func TestHandleWithoutLookupKeysUsesBoundsCentre(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	res, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap,
		Handle: handleFor("XCUIElementTypeOther", "", "", driver.Bounds{100, 200, 300, 400})})
	if err != nil || !res.UsedCoordinates {
		t.Fatalf("res = %+v, %v", res, err)
	}
	if body := f.last().Body; !strings.Contains(body, `"x":100`) || !strings.Contains(body, `"y":150`) {
		t.Fatalf("body = %s", body)
	}
}

func TestBadHandleIsInvalidInput(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	n := len(f.requests())
	for _, k := range []driver.ActionKind{driver.KindTap, driver.KindLongPress, driver.KindFill} {
		_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: k, Handle: "nope"})
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v", k, err)
		}
	}
	if len(f.requests()) != n {
		t.Fatal("a bad handle reached WDA")
	}
}

func TestLongPressAndSwipe(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	s.found["accessibility id|x"] = []string{"e1"}
	s.rects["e1"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLongPress,
		Handle: handleFor("XCUIElementTypeButton", "x", "", driver.Bounds{20, 200, 220, 280})}); err != nil {
		t.Fatal(err)
	}
	if body := f.last().Body; !strings.Contains(body, `"duration":800`) || !strings.Contains(body, `"x":60`) || !strings.Contains(body, `"y":120`) {
		t.Fatalf("long press body = %s", body)
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLongPress, Point: [2]int{20, 40}, DurationMs: 1500}); err != nil {
		t.Fatal(err)
	}
	if body := f.last().Body; !strings.Contains(body, `"duration":1500`) || !strings.Contains(body, `"x":10`) {
		t.Fatalf("long press body = %s", body)
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindSwipe, From: [2]int{200, 800}, To: [2]int{200, 200}}); err != nil {
		t.Fatal(err)
	}
	body := f.last().Body
	for _, w := range []string{`"duration":300`, `"y":400`, `"y":100`} {
		if !strings.Contains(body, w) {
			t.Fatalf("swipe body missing %s: %s", w, body)
		}
	}
}

func TestTVOSRejectsTouchBeforeAnyRequest(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.TVOS, nil)
	n := len(f.requests())
	for _, a := range []driver.ResolvedAction{
		{Kind: driver.KindTap, Point: [2]int{10, 10}},
		{Kind: driver.KindTap, Handle: handleFor("XCUIElementTypeButton", "x", "", driver.Bounds{0, 0, 10, 10})},
		{Kind: driver.KindLongPress, Point: [2]int{10, 10}},
		{Kind: driver.KindSwipe, From: [2]int{0, 0}, To: [2]int{10, 10}},
	} {
		if _, err := d.Execute(t.Context(), a); errcode.CodeOf(err) != errcode.UnsupportedCapability {
			t.Errorf("%s: err = %v", a.Kind, err)
		}
	}
	if len(f.requests()) != n {
		t.Fatalf("requests sent: %+v", f.requests()[n:])
	}
}

func fillAction(h string, text string) driver.ResolvedAction {
	return driver.ResolvedAction{Kind: driver.KindFill, Handle: h, Text: text, Replace: true}
}

func TestFillVerified(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	s.found["accessibility id|unicode-input"] = []string{"e3"}
	s.rects["e3"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	s.value = "مرحبا بالعالم 123"
	h := handleFor("XCUIElementTypeTextField", "unicode-input", "", driver.Bounds{20, 200, 220, 280})
	res, err := d.Execute(t.Context(), fillAction(h, "مرحبا بالعالم 123"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != driver.OutcomeConfirmed || res.Verification != driver.VerificationVerified || res.InputMode != "set_text" {
		t.Fatalf("res = %+v", res)
	}
	var order []string
	for _, r := range f.requests() {
		for _, step := range []string{"/click", "/clear", "/value"} {
			if r.Method == "POST" && strings.HasSuffix(r.Path, step) && strings.Contains(r.Path, "/element/e") {
				order = append(order, step)
			}
		}
	}
	if strings.Join(order, "") != "/click/clear/value" {
		t.Fatalf("order = %v", order)
	}
	if countPaths(f, "/element/e3/clear") != 1 {
		t.Fatal("Clear must target the focused element")
	}
}

func TestFillWithoutReplaceDoesNotClear(t *testing.T) {
	d, f, s, h := fillRig(t)
	s.vals["e3"] = "ab"
	a := fillAction(h, "c")
	a.Replace = false
	res, err := d.Execute(t.Context(), a)
	if err != nil || res.Verification != driver.VerificationVerified || s.vals["e3"] != "abc" {
		t.Fatalf("res = %+v, %v, field %q", res, err, s.vals["e3"])
	}
	if countPaths(f, "/clear") != 0 {
		t.Fatal("cleared without Replace")
	}
}

func TestFillNFCEquivalentIsVerified(t *testing.T) {
	d, _, s := newTestDriver(t, driver.IOS, nil)
	s.found["accessibility id|f"] = []string{"e3"}
	s.rects["e3"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	s.value = "é" // decomposed
	res, err := d.Execute(t.Context(), fillAction(handleFor("XCUIElementTypeTextField", "f", "", driver.Bounds{20, 200, 220, 280}), "é"))
	if err != nil || res.Verification != driver.VerificationVerified {
		t.Fatalf("res = %+v, %v", res, err)
	}
}

// dropRepeat types text with its first doubled letter typed once ("Anna" -> "Ana"), as WDA did on a React Native
// field of a just-installed app at its default typing speed (T21 probe).
func dropRepeat(text string) string {
	for i := 1; i < len(text); i++ {
		if text[i] == text[i-1] {
			return text[:i] + text[i+1:]
		}
	}
	return text
}

// valueBodies returns the bodies of the SetValue requests, in order.
func valueBodies(f *fakeWDA) []string {
	var out []string
	for _, r := range f.requests() {
		if r.Method == "POST" && strings.HasSuffix(r.Path, "/value") && strings.Contains(r.Path, "/element/") {
			out = append(out, r.Body)
		}
	}
	return out
}

func TestFillRetypesSlowerAfterADroppedCharacter(t *testing.T) {
	d, f, s, h := fillRig(t)
	s.vals["e3"] = "Name" // empty React Native field: its value is the placeholder
	s.placeholder = map[string]string{"e3": "Name"}
	s.mangle = func(n int, text string) string {
		if n == 1 {
			return dropRepeat(text)
		}
		return text
	}
	a := fillAction(h, "Anna")
	a.Replace = false
	res, err := d.Execute(t.Context(), a)
	if err != nil || res.Outcome != driver.OutcomeConfirmed || res.Verification != driver.VerificationVerified {
		t.Fatalf("res = %+v, %v", res, err)
	}
	if s.vals["e3"] != "Anna" {
		t.Fatalf("field = %q", s.vals["e3"])
	}
	bodies := valueBodies(f)
	if len(bodies) != 2 || bodies[0] != `{"text":"Anna"}` || bodies[1] != `{"frequency":15,"text":"Anna"}` {
		t.Fatalf("SetValue bodies = %q", bodies)
	}
	if countPaths(f, "/clear") != 1 {
		t.Fatal("the retype must clear the field once")
	}
}

func TestFillRetypeKeepsTheInitialContentOfAnAppend(t *testing.T) {
	d, f, s, h := fillRig(t)
	s.vals["e3"] = "ab"
	s.mangle = func(n int, text string) string {
		if n == 1 {
			return "c" // "cc" lost a character
		}
		return text
	}
	a := fillAction(h, "cc")
	a.Replace = false
	res, err := d.Execute(t.Context(), a)
	if err != nil || res.Verification != driver.VerificationVerified || s.vals["e3"] != "abcc" {
		t.Fatalf("res = %+v, %v, field %q", res, err, s.vals["e3"])
	}
	if b := valueBodies(f); len(b) != 2 || b[1] != `{"frequency":15,"text":"abcc"}` {
		t.Fatalf("SetValue bodies = %q", b)
	}
}

func TestFillMismatchAfterTheRetypeFails(t *testing.T) {
	d, f, s, h := fillRig(t)
	s.mangle = func(_ int, text string) string { return dropRepeat(text) }
	_, err := d.Execute(t.Context(), fillAction(h, "Anna"))
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.InputVerificationUnavailable || e.Outcome != errcode.Failed {
		t.Fatalf("err = %#v", err)
	}
	if !strings.Contains(e.Message, "also after one slower retype") || strings.Contains(e.Error(), "Anna") {
		t.Fatalf("message = %q", e.Error())
	}
	if n := len(valueBodies(f)); n != 2 {
		t.Fatalf("SetValue calls = %d, want 2 (one retype only)", n)
	}
}

func TestFillNoRetypeIntoAFieldTheClearDidNotEmpty(t *testing.T) {
	d, f, s, h := fillRig(t)
	s.mangle = func(_ int, text string) string { return dropRepeat(text) }
	s.keepOnClear = "x"
	_, err := d.Execute(t.Context(), fillAction(h, "Anna"))
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.InputVerificationUnavailable || e.Outcome != errcode.Failed ||
		!strings.Contains(e.Message, "could not be cleared") {
		t.Fatalf("err = %#v", err)
	}
	if n := len(valueBodies(f)); n != 1 {
		t.Fatalf("SetValue calls = %d, want 1 (no retype)", n)
	}
}

func TestFillUnreadableAfterTheRetypeIsUnavailable(t *testing.T) {
	d, f, s, h := fillRig(t)
	s.mangle = func(_ int, text string) string { return dropRepeat(text) }
	inner := f.override // the retype (second SetValue) leaves a field whose value reads null
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/value") && s.typed == 1 {
			s.typed++
			delete(s.vals, "e3")
			writeJSON(w, 200, map[string]any{"value": nil})
			return true
		}
		return inner(w, r)
	}
	res, err := d.Execute(t.Context(), fillAction(h, "Anna"))
	if err != nil || res.Verification != driver.VerificationUnavailable {
		t.Fatalf("res = %+v, %v", res, err)
	}
}

func TestFillSecureAndSecretAreUnverified(t *testing.T) {
	for name, a := range map[string]driver.ResolvedAction{
		"secure class": fillAction(handleFor("XCUIElementTypeSecureTextField", "pw", "", driver.Bounds{20, 200, 220, 280}), "hunter2"),
		"secret flag": func() driver.ResolvedAction {
			x := fillAction(handleFor("XCUIElementTypeTextField", "pw", "", driver.Bounds{20, 200, 220, 280}), "hunter2")
			x.Secret = true
			return x
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			d, f, s := newTestDriver(t, driver.IOS, nil)
			s.found["accessibility id|pw"] = []string{"e3"}
			s.rects["e3"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
			res, err := d.Execute(t.Context(), a)
			if err != nil || res.Verification != driver.VerificationUnavailable || res.Outcome != driver.OutcomeConfirmed {
				t.Fatalf("res = %+v, %v", res, err)
			}
			if countPaths(f, "/attribute/value") != 0 {
				t.Fatal("secret field was read back")
			}
		})
	}
}

func TestFillErrorsNeverContainTheText(t *testing.T) {
	const secret = "s3cr3t-مرحبا"
	d, f, s := newTestDriver(t, driver.IOS, nil)
	s.found["accessibility id|pw"] = []string{"e3"}
	s.rects["e3"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	h := handleFor("XCUIElementTypeTextField", "pw", "", driver.Bounds{20, 200, 220, 280})
	a := fillAction(h, secret)
	a.Secret = true
	// WDA failing on the value call echoes the text back in its message.
	inner := f.override
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/value") {
			writeJSON(w, 500, map[string]any{"value": map[string]any{"error": "unknown error", "message": "cannot type " + secret}})
			return true
		}
		return inner(w, r)
	}
	_, err := d.Execute(t.Context(), a)
	if err == nil {
		t.Fatal("want an error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaks the text: %v", err)
	}
	for _, bad := range []driver.ResolvedAction{
		func() driver.ResolvedAction { x := a; x.InputMode = "ime"; return x }(),
		func() driver.ResolvedAction { x := a; x.InputMode = "bogus"; return x }(),
		func() driver.ResolvedAction { x := a; x.Handle = ""; return x }(),
		func() driver.ResolvedAction { x := a; x.Handle = "wda1:" + secret; return x }(),
	} {
		if _, err := d.Execute(t.Context(), bad); err == nil || strings.Contains(err.Error(), secret) {
			t.Fatalf("err = %v", err)
		}
	}
}

func TestFillInputModes(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	s.found["accessibility id|f"] = []string{"e3"}
	s.rects["e3"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	s.value = "x"
	h := handleFor("XCUIElementTypeTextField", "f", "", driver.Bounds{20, 200, 220, 280})
	for _, m := range []string{"", "auto", "set_text"} {
		a := fillAction(h, "x")
		a.InputMode = m
		if res, err := d.Execute(t.Context(), a); err != nil || res.InputMode != "set_text" {
			t.Fatalf("mode %q: %+v, %v", m, res, err)
		}
	}
	n := len(f.requests())
	a := fillAction(h, "x")
	a.InputMode = "ime"
	if _, err := d.Execute(t.Context(), a); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("ime: %v", err)
	}
	if len(f.requests()) != n {
		t.Fatal("ime reached WDA")
	}
}

func TestPressKeys(t *testing.T) {
	tv := map[string]string{"UP": "up", "DOWN": "down", "LEFT": "left", "RIGHT": "right", "SELECT": "select", "BACK": "menu", "HOME": "home"}
	for key, button := range tv {
		d, f, _ := newTestDriver(t, driver.TVOS, nil)
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: key}); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if got := f.last().Body; got != `{"name":"`+button+`"}` {
			t.Errorf("%s body = %s", key, got)
		}
	}
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "HOME"}); err != nil {
		t.Fatal(err)
	}
	if r := f.requests(); len(r) < 2 || r[len(r)-2].Path != "/wda/homescreen" || r[len(r)-2].Method != "POST" ||
		r[len(r)-1].Path != "/wda/activeAppInfo" {
		t.Fatalf("ios HOME requests = %+v", r)
	}
	n := len(f.requests())
	for _, key := range []string{"UP", "SELECT", "BACK", "SEARCH", ""} {
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: key}); errcode.CodeOf(err) != errcode.UnsupportedCapability {
			t.Errorf("ios %q: %v", key, err)
		}
	}
	if len(f.requests()) != n {
		t.Fatal("unsupported ios key reached WDA")
	}
	dt, _, _ := newTestDriver(t, driver.TVOS, nil)
	if _, err := dt.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "ENTER"}); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("tvos ENTER: %v", err)
	}
}

func TestPressKeyRepeat(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.TVOS, nil)
	for rep, want := range map[int]int{0: 1, 1: 1, 3: 3, 20: 20} {
		before := countPaths(f, "/wda/pressButton")
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "DOWN", Repeat: rep}); err != nil {
			t.Fatalf("repeat %d: %v", rep, err)
		}
		if got := countPaths(f, "/wda/pressButton") - before; got != want {
			t.Errorf("repeat %d sent %d presses, want %d", rep, got, want)
		}
	}
	before := countPaths(f, "/wda/pressButton")
	for _, rep := range []int{21, -1} {
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "DOWN", Repeat: rep}); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("repeat %d: %v", rep, err)
		}
	}
	if countPaths(f, "/wda/pressButton") != before {
		t.Fatal("invalid repeat pressed buttons")
	}
}

func TestLaunchTerminate(t *testing.T) {
	apps, r := newApps("x.y")
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: "com.apple.Preferences"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTerminate}); err != nil {
		t.Fatal(err)
	}
	c := r.got()
	if len(c) != 2 || c[0].Args[1] != "launch" || c[0].Args[3] != "com.apple.Preferences" ||
		c[1].Args[1] != "terminate" || c[1].Args[3] != "dev.pinsay.fahis.demo" {
		t.Fatalf("calls = %+v", c)
	}
	nd, _, _ := newTestDriver(t, driver.IOS, nil)
	if _, err := nd.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLaunch}); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("nil Apps: %v", err)
	}
}

func TestUnknownKindUnsupported(t *testing.T) {
	d, _, _ := newTestDriver(t, driver.IOS, nil)
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: "teleport"}); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("err = %v", err)
	}
}

func TestErrorsPassThroughUnchanged(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	f.failWith(500, "unknown error", "boom")
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Point: [2]int{2, 2}})
	e, ok := errcode.As(err)
	if !ok || e.Outcome != errcode.Unknown && e.Outcome != errcode.Failed {
		t.Fatalf("err = %#v", err)
	}
}

func TestCloseIgnoresGoneSession(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	if err := d.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if countPaths(f, "/session/"+fakeSession) == 0 && f.last().Method != "DELETE" {
		t.Fatalf("no DELETE: %+v", f.requests())
	}
	if err := d.Close(t.Context()); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestObserveMarksWrapperOfVisibleChildrenDisplayed(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	f.sourceXML = `<XCUIElementTypeApplication visible="true" x="0" y="0" width="393" height="852">
<XCUIElementTypeOther visible="false" x="0" y="0" width="393" height="852">
<XCUIElementTypeButton name="a" visible="true" x="0" y="0" width="10" height="10"/></XCUIElementTypeOther>
<XCUIElementTypeOther visible="false" x="0" y="0" width="393" height="852">
<XCUIElementTypeButton name="b" visible="false" x="0" y="0" width="10" height="10"/></XCUIElementTypeOther>
</XCUIElementTypeApplication>`
	obs, err := d.Observe(t.Context(), driver.ObserveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	shown := func(n *driver.RawNode) bool { return n.Displayed != nil && *n.Displayed }
	w1, w2 := obs.Root.Children[0], obs.Root.Children[1]
	if !shown(w1) || !shown(w1.Children[0]) {
		t.Fatal("wrapper of a visible child must be displayed")
	}
	if shown(w2) || shown(w2.Children[0]) {
		t.Fatal("a wrapper with only hidden children stays hidden")
	}
}

// fillRig is an iOS driver with one text field e3 (handle bounds {20,200,220,280} at scale 2).
func fillRig(t *testing.T) (*Driver, *fakeWDA, *script, string) {
	t.Helper()
	d, f, s := newTestDriver(t, driver.IOS, nil)
	s.found["accessibility id|f"] = []string{"e3"}
	s.rects["e3"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	s.vals = map[string]string{}
	h := handleFor("XCUIElementTypeTextField", "f", "", driver.Bounds{20, 200, 220, 280})
	return d, f, s, h
}

// rejectRoute makes requests whose path ends in suffix fail with a definite rejection (client outcome not_started).
func rejectRoute(f *fakeWDA, method, suffix string) {
	inner := f.override
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == method && strings.HasSuffix(r.URL.Path, suffix) {
			writeJSON(w, 400, map[string]any{"value": map[string]any{"error": "invalid argument", "message": "no"}})
			return true
		}
		return inner(w, r)
	}
}

func TestFillFailureOutcomeAtEachStage(t *testing.T) {
	for _, tc := range []struct {
		name, method, suffix string
		want                 errcode.Outcome
	}{
		{"click keeps the client's outcome", "POST", "/click", errcode.NotStarted},
		{"clear after click is unknown", "POST", "/clear", errcode.Unknown},
		{"set after clear is unknown", "POST", "/value", errcode.Unknown},
		{"active element read after click is unknown", "GET", "/element/active", errcode.Unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, f, _, h := fillRig(t)
			rejectRoute(f, tc.method, tc.suffix)
			_, err := d.Execute(t.Context(), fillAction(h, "abc"))
			e, ok := errcode.As(err)
			if !ok || e.Outcome != tc.want {
				t.Fatalf("err = %#v, want outcome %s", err, tc.want)
			}
		})
	}
	t.Run("read-back failure after set is unavailable, not an error", func(t *testing.T) {
		d, f, _, h := fillRig(t)
		rejectRoute(f, "GET", "/attribute/value")
		res, err := d.Execute(t.Context(), fillAction(h, "abc"))
		if err != nil || res.Outcome != driver.OutcomeConfirmed || res.Verification != driver.VerificationUnavailable {
			t.Fatalf("res = %+v, %v", res, err)
		}
	})
	t.Run("a failed outcome from the failing call is kept", func(t *testing.T) {
		p := progress{dispatched: true}
		e, _ := errcode.As(p.after(errcode.New(errcode.PreconditionFailed, "x").WithOutcome(errcode.Failed)))
		if e.Outcome != errcode.Failed {
			t.Fatal("failed was rewritten")
		}
	})
}

func TestRepeatedKeySecondPressFailureIsUnknown(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.TVOS, nil)
	calls := 0
	inner := f.override
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/wda/pressButton") {
			calls++
			if calls == 2 {
				writeJSON(w, 400, map[string]any{"value": map[string]any{"error": "invalid argument", "message": "no"}})
				return true
			}
			writeJSON(w, 200, map[string]any{"value": nil})
			return true
		}
		return inner(w, r)
	}
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "DOWN", Repeat: 3})
	e, ok := errcode.As(err)
	if !ok || e.Outcome != errcode.Unknown || calls != 2 {
		t.Fatalf("err = %#v, calls = %d", err, calls)
	}
	// The first press failing keeps the client's outcome.
	calls = 1
	_, err = d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "DOWN", Repeat: 1})
	if e, ok := errcode.As(err); !ok || e.Outcome != errcode.NotStarted {
		t.Fatalf("first press: %#v", err)
	}
}

func TestLaunchSubprocessErrorIsUnknown(t *testing.T) {
	apps, r := newApps("x.y")
	inner := r.reply
	r.reply = func(name string, args []string) ([]byte, []byte, error) {
		if len(args) > 1 && args[1] == "launch" {
			return nil, []byte("boom"), errors.New("exit status 1")
		}
		return inner(name, args)
	}
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: "com.apple.Preferences"})
	e, ok := errcode.As(err)
	if !ok || e.Outcome != errcode.Unknown {
		t.Fatalf("err = %#v", err)
	}
}

func TestFillIgnoresFocusOnUnrelatedField(t *testing.T) {
	d, f, s, h := fillRig(t)
	s.redirect = map[string]string{"e3": "e7"}
	s.types = map[string]string{"e7": "XCUIElementTypeTextField"}
	s.rects["e7"] = Rect{X: 10, Y: 300, Width: 100, Height: 40} // elsewhere on screen
	s.vals["e7"] = "other field content"
	_, err := d.Execute(t.Context(), fillAction(h, "abc"))
	if errcode.CodeOf(err) != errcode.PreconditionFailed {
		t.Fatalf("err = %v", err)
	}
	if e, _ := errcode.As(err); e.Outcome != errcode.Failed {
		t.Fatalf("outcome = %s", e.Outcome)
	}
	for _, r := range f.requests() {
		if strings.Contains(r.Path, "/element/e7/") && (r.Method == "POST" || strings.HasSuffix(r.Path, "/attribute/value")) {
			t.Fatalf("unrelated field was touched: %s %s", r.Method, r.Path)
		}
		if strings.HasSuffix(r.Path, "/clear") || strings.HasSuffix(r.Path, "/value") {
			t.Fatalf("something was cleared or typed: %s", r.Path)
		}
	}
	if s.vals["e7"] != "other field content" {
		t.Fatal("unrelated field changed")
	}
	// A focused element of the right place but not an editable class is refused too.
	s.types["e7"] = "XCUIElementTypeButton"
	s.rects["e7"] = s.rects["e3"]
	if _, err := d.Execute(t.Context(), fillAction(h, "abc")); errcode.CodeOf(err) != errcode.PreconditionFailed {
		t.Fatalf("button: %v", err)
	}
}

func TestFillUsesPlacedEditableTwinAsOneTarget(t *testing.T) {
	d, f, s, h := fillRig(t)
	s.redirect = map[string]string{"e3": "e7"}
	s.types = map[string]string{"e7": "XCUIElementTypeTextField"}
	s.rects["e7"] = Rect{X: 10.5, Y: 100, Width: 100, Height: 40} // within 2 px of the handle bounds
	s.vals["e7"] = "old"
	s.nullValue = map[string]bool{"e3": true}
	// Focus moves between Clear and read-back; the read-back must still come from e7.
	s.hook = func(method, path string) {
		if method == "POST" && strings.HasSuffix(path, "/clear") {
			s.focus = "e9"
		}
	}
	res, err := d.Execute(t.Context(), fillAction(h, "مرحبا"))
	if err != nil || res.Verification != driver.VerificationVerified {
		t.Fatalf("res = %+v, %v", res, err)
	}
	for _, r := range f.requests() {
		if strings.Contains(r.Path, "/element/e9/") || (strings.Contains(r.Path, "/element/e3/") && (strings.HasSuffix(r.Path, "/clear") ||
			strings.HasSuffix(r.Path, "/value") || strings.HasSuffix(r.Path, "/attribute/value"))) {
			t.Fatalf("not the single target: %s %s", r.Method, r.Path)
		}
	}
	if countPaths(f, "/element/active") != 1 {
		t.Fatal("focus must be resolved once")
	}
	if s.vals["e7"] != "مرحبا" {
		t.Fatalf("e7 = %q", s.vals["e7"])
	}
}

func TestFillUnreadableValueIsUnavailable(t *testing.T) {
	d, _, s, h := fillRig(t)
	s.vals = nil
	s.nullValue = map[string]bool{"e3": true}
	res, err := d.Execute(t.Context(), fillAction(h, ""))
	if err != nil || res.Outcome != driver.OutcomeConfirmed || res.Verification != driver.VerificationUnavailable {
		t.Fatalf("null: %+v, %v", res, err)
	}
	d, _, s, h = fillRig(t)
	s.vals = nil
	s.nullValue = nil
	s.value = ""
	res, err = d.Execute(t.Context(), fillAction(h, ""))
	if err != nil || res.Verification != driver.VerificationVerified {
		t.Fatalf("readable empty: %+v, %v", res, err)
	}
	d, _, s, h = fillRig(t)
	s.vals = nil
	s.nullValue = map[string]bool{"e3": true}
	res, _ = d.Execute(t.Context(), fillAction(h, "abc"))
	if res.Verification != driver.VerificationUnavailable {
		t.Fatalf("nonempty on unreadable: %+v", res)
	}
}

func TestFillAppendAndReplaceExpectations(t *testing.T) {
	const initial = "مرحبا "
	const text = "عالم é"
	for _, tc := range []struct {
		name    string
		replace bool
		want    string
	}{{"replace", true, text}, {"append", false, initial + text}} {
		t.Run(tc.name, func(t *testing.T) {
			d, _, s, h := fillRig(t)
			s.vals["e3"] = initial
			a := fillAction(h, text)
			a.Replace = tc.replace
			res, err := d.Execute(t.Context(), a)
			if err != nil || res.Verification != driver.VerificationVerified || res.Outcome != driver.OutcomeConfirmed {
				t.Fatalf("res = %+v, %v", res, err)
			}
			if s.vals["e3"] != tc.want {
				t.Fatalf("field = %q, want %q", s.vals["e3"], tc.want)
			}
		})
	}
	t.Run("placeholder is not content", func(t *testing.T) {
		d, _, s, h := fillRig(t)
		s.vals["e3"] = "اكتب هنا"
		s.placeholder = map[string]string{"e3": "اكتب هنا"}
		s.hook = func(method, path string) {
			if method == "POST" && strings.HasSuffix(path, "/value") {
				s.vals["e3"] = "" // typing replaces the placeholder
			}
		}
		a := fillAction(h, "abc")
		a.Replace = false
		res, err := d.Execute(t.Context(), a)
		if err != nil || res.Verification != driver.VerificationVerified {
			t.Fatalf("res = %+v, %v", res, err)
		}
	})
	t.Run("unreadable initial value is unavailable", func(t *testing.T) {
		d, _, s, h := fillRig(t)
		s.vals = nil
		s.nullValue = map[string]bool{"e3": true}
		a := fillAction(h, "abc")
		a.Replace = false
		res, err := d.Execute(t.Context(), a)
		if err != nil || res.Verification != driver.VerificationUnavailable || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("res = %+v, %v", res, err)
		}
	})
}

func TestLookupOverCapIsAmbiguousBeforeAnyMutation(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	var ids []string
	for i := range 21 {
		id := fmt.Sprintf("m%d", i)
		ids = append(ids, id)
		s.rects[id] = Rect{X: 10, Y: 100, Width: 100, Height: 40} // 1st and 21st match the handle
		if i != 0 && i != 20 {
			s.rects[id] = Rect{X: 200, Y: 100, Width: 10, Height: 10}
		}
	}
	s.found["accessibility id|dup"] = ids
	h := handleFor("XCUIElementTypeButton", "dup", "", driver.Bounds{20, 200, 220, 280})
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Handle: h})
	if errcode.CodeOf(err) != errcode.AmbiguousSelector {
		t.Fatalf("err = %v", err)
	}
	if countPaths(f, "/rect") != 0 || countPaths(f, "/click") != 0 {
		t.Fatal("rect or click request sent before the ambiguity was reported")
	}
}

func TestPxRectEqualsParseSource(t *testing.T) {
	for _, tc := range []struct{ x, y, w, h float64 }{
		{10.5, 20, 100, 50}, {-5, -7.3, 40, 30}, {-50, 10, 20, 20}, {0, 0, 393, 852}, {5.25, 5.25, 0, 0}, {10, 10, -3, -4},
	} {
		xml := fmt.Sprintf(`<XCUIElementTypeApplication visible="true" x="%v" y="%v" width="%v" height="%v"/>`, tc.x, tc.y, tc.w, tc.h)
		root, _, err := ParseSource([]byte(xml), SourceOptions{Scale: 3, Platform: driver.IOS})
		if err != nil {
			t.Fatal(err)
		}
		if got := pxRect(tc.x, tc.y, tc.w, tc.h, 3); got != [4]int(root.Bounds) {
			t.Errorf("%+v: pxRect = %v, ParseSource = %v", tc, got, root.Bounds)
		}
	}
}

func TestPartlyOffscreenElementMatchesItsHandle(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil) // scale 2
	f.sourceXML = `<XCUIElementTypeApplication visible="true" x="0" y="0" width="393" height="852">
<XCUIElementTypeButton name="edge" visible="true" x="-5" y="10" width="60" height="30"/></XCUIElementTypeApplication>`
	obs, err := d.Observe(t.Context(), driver.ObserveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	btn := obs.Root.Children[0]
	if btn.Bounds[0] != 0 {
		t.Fatalf("bounds = %v", btn.Bounds)
	}
	s.found["accessibility id|edge"] = []string{"e3"}
	s.rects["e3"] = Rect{X: -5, Y: 10, Width: 60, Height: 30}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Handle: btn.Handle}); err != nil {
		t.Fatalf("err = %v", err)
	}
	if countPaths(f, "/e3/click") != 1 {
		t.Fatal("no click")
	}
}

const springboardXML = `<XCUIElementTypeApplication type="XCUIElementTypeApplication" name="Home screen" label="Home screen" enabled="true" visible="true" x="0" y="0" width="393" height="852">
<XCUIElementTypeIcon type="XCUIElementTypeIcon" name="Safari" label="Safari" enabled="true" visible="true" x="10" y="100" width="60" height="60"/>
</XCUIElementTypeApplication>`

// sessionSourceError makes only the session's own GET /source answer with the W3C error name.
func (f *fakeWDA) sessionSourceError(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/session/"+fakeSession+"/source" {
			return false
		}
		writeJSON(w, 400, map[string]any{"value": map[string]any{"error": name, "message": "x", "stacktrace": ""}})
		return true
	}
}

func sourcePaths(f *fakeWDA) []string {
	var out []string
	for _, r := range f.requests() {
		if strings.HasSuffix(r.Path, "/source") || strings.HasSuffix(r.Path, "/activeAppInfo") {
			out = append(out, r.Method+" "+strings.TrimPrefix(r.Path, "/session/"+fakeSession))
		}
	}
	return out
}

func TestObserveFrontApp(t *testing.T) {
	t.Run("own app in front reads the session source", func(t *testing.T) {
		d, f, _ := newTestDriver(t, driver.IOS, nil)
		f.sourceXML, f.frontXML, f.activeBundle = sampleXML, springboardXML, "dev.pinsay.fahis.demo"
		obs, err := d.Observe(t.Context(), driver.ObserveOptions{})
		if err != nil || obs.AppID != "dev.pinsay.fahis.demo" || obs.NodeCount != 3 {
			t.Fatalf("obs = %+v, %v", obs, err)
		}
	})
	t.Run("another app in front reads the front tree and names it", func(t *testing.T) {
		d, f, _ := newTestDriver(t, driver.IOS, nil)
		f.sourceXML, f.frontXML, f.activeBundle = sampleXML, springboardXML, "com.apple.springboard"
		f.sessionSourceError("unknown error") // the session's app is gone: its source must not be asked at all
		obs, err := d.Observe(t.Context(), driver.ObserveOptions{})
		if err != nil || obs.AppID != "com.apple.springboard" || obs.Window != "com.apple.springboard" || obs.NodeCount != 2 {
			t.Fatalf("obs = %+v, %v", obs, err)
		}
		if got := strings.Join(sourcePaths(f), ","); got != "GET /wda/activeAppInfo,GET /source" {
			t.Fatalf("requests = %s", got)
		}
	})
	for _, name := range []string{"stale element reference", "unknown error"} {
		t.Run("session source "+name+" falls back to the front tree", func(t *testing.T) {
			d, f, _ := newTestDriver(t, driver.IOS, nil)
			f.frontXML, f.activeBundle = springboardXML, "dev.pinsay.fahis.demo"
			f.sessionSourceError(name)
			obs, err := d.Observe(t.Context(), driver.ObserveOptions{})
			if err != nil || obs.AppID != "dev.pinsay.fahis.demo" || obs.NodeCount != 2 {
				t.Fatalf("obs = %+v, %v", obs, err)
			}
		})
	}
	t.Run("other source errors keep today's behaviour", func(t *testing.T) {
		d, f, _ := newTestDriver(t, driver.IOS, nil)
		f.frontXML, f.activeBundle = springboardXML, "dev.pinsay.fahis.demo"
		f.sessionSourceError("invalid session id")
		if _, err := d.Observe(t.Context(), driver.ObserveOptions{}); errcode.CodeOf(err) != errcode.SessionNotFound {
			t.Fatalf("err = %v, want SESSION_NOT_FOUND", err)
		}
	})
	t.Run("activeAppInfo failing falls back to the session source", func(t *testing.T) {
		d, f, _ := newTestDriver(t, driver.IOS, nil)
		f.sourceXML, f.frontXML = sampleXML, springboardXML // activeBundle "" = unknown route
		obs, err := d.Observe(t.Context(), driver.ObserveOptions{})
		if err != nil || obs.AppID != "dev.pinsay.fahis.demo" || obs.NodeCount != 3 {
			t.Fatalf("obs = %+v, %v", obs, err)
		}
	})
}

func TestParseSourceMarksScrollIndicators(t *testing.T) {
	const xml = `<XCUIElementTypeApplication type="XCUIElementTypeApplication" name="Demo" enabled="true" visible="true" x="0" y="0" width="393" height="852">
<XCUIElementTypeScrollView type="XCUIElementTypeScrollView" name="sv" enabled="true" visible="true" accessible="false" x="0" y="0" width="393" height="852" traits="">
<XCUIElementTypeOther type="XCUIElementTypeOther" value="0%" name="شريط التمرير العمودي" label="شريط التمرير العمودي" enabled="true" visible="true" accessible="false" x="-24" y="62" width="30" height="750" traits="Adjustable"/>
<XCUIElementTypeOther type="XCUIElementTypeOther" value="5" name="stepper" label="stepper" enabled="true" visible="true" accessible="true" x="0" y="0" width="30" height="30" traits="Adjustable"/>
</XCUIElementTypeScrollView>
<XCUIElementTypeOther type="XCUIElementTypeOther" value="1%" name="loose" label="loose" enabled="true" visible="true" accessible="false" x="0" y="0" width="30" height="30" traits="Adjustable"/>
</XCUIElementTypeApplication>`
	root, _, err := ParseSource([]byte(xml), SourceOptions{Scale: 1, Platform: driver.IOS})
	if err != nil {
		t.Fatal(err)
	}
	sv := root.Children[0]
	if !sv.Children[0].ScrollIndicator {
		t.Error("the Adjustable Other inside a scroll view is not marked")
	}
	if sv.Children[1].ScrollIndicator {
		t.Error("an accessible Adjustable element (the app's own) is marked")
	}
	if root.Children[1].ScrollIndicator || sv.ScrollIndicator {
		t.Error("an Adjustable Other outside a scroll view, or the scroll view, is marked")
	}
}

func TestHomeWaitsUntilTheAppHasLeft(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	var asked atomic.Int32
	f.mu.Lock()
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/wda/activeAppInfo" {
			return false
		}
		bundle := "dev.pinsay.fahis.demo" // the first two answers still name the app, as WDA does right after home
		if asked.Add(1) > 2 {
			bundle = "com.apple.springboard"
		}
		writeJSON(w, 200, map[string]any{"value": map[string]any{"bundleId": bundle}})
		return true
	}
	f.mu.Unlock()
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "HOME"}); err != nil {
		t.Fatal(err)
	}
	if asked.Load() != 3 {
		t.Fatalf("asked which app is in front %d times, want 3", asked.Load())
	}
}

func TestNewSetsSnapshotDepth(t *testing.T) {
	f := newFakeWDA(t)
	f.png = pngOf(786, 1704)
	c := f.session()
	skip := len(f.requests())
	if _, err := New(t.Context(), c, Options{Platform: driver.IOS}); err != nil {
		t.Fatal(err)
	}
	reqs := f.requests()[skip:]
	if len(reqs) < 2 {
		t.Fatalf("requests = %+v", reqs)
	}
	checkReq(t, reqs[0], "POST", "/session/"+fakeSession+"/appium/settings", "", `{"settings":{"snapshotMaxDepth":62}}`)
	checkReq(t, reqs[1], "GET", "/screenshot", "", "")

	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/appium/settings") {
			writeJSON(w, 500, map[string]any{"value": map[string]any{"error": "unknown error", "message": "boom"}})
			return true
		}
		return false
	}
	_, err := New(t.Context(), c, Options{Platform: driver.IOS})
	wantCode(t, err, errcode.DriverError)
	if !strings.Contains(err.Error(), "snapshot depth") {
		t.Fatalf("message = %v", err)
	}
}

func placeholderHandle(placeholder string) string {
	return encodeHandle(&driver.RawNode{Class: "XCUIElementTypeTextField", Hint: placeholder, Bounds: driver.Bounds{20, 200, 220, 280}})
}

func TestFillFindsFieldByPlaceholder(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	s.found["predicate string|type == 'XCUIElementTypeTextField' AND placeholderValue == 'Na\\'me'"] = []string{"e9"}
	s.rects["e9"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	s.value = "Ann"
	if _, err := d.Execute(t.Context(), fillAction(placeholderHandle("Na'me"), "Ann")); err != nil {
		t.Fatal(err)
	}
	if countPaths(f, "/element/e9/click") != 1 || countPaths(f, "/element/e9/value") != 1 {
		t.Fatalf("requests = %+v", f.requests())
	}
}

func TestFillFindsFieldByTypeAloneAndBounds(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	s.found["predicate string|type == 'XCUIElementTypeTextField'"] = []string{"a", "b"}
	s.rects["a"] = Rect{X: 100, Y: 300, Width: 100, Height: 40}
	s.rects["b"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	s.value = "x"
	if _, err := d.Execute(t.Context(), fillAction(placeholderHandle(""), "x")); err != nil {
		t.Fatal(err)
	}
	if countPaths(f, "/element/b/click") != 1 || countPaths(f, "/element/a/click") != 0 {
		t.Fatalf("requests = %+v", f.requests())
	}
}
