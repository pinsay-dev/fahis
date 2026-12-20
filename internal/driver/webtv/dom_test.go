package webtv

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func nodeJSON(over map[string]any) map[string]any {
	n := map[string]any{"parent": 0, "handle": "0", "role": "", "tag": "div", "id": "", "label": "", "text": "",
		"placeholder": "", "x": 0, "y": 0, "w": 10, "h": 10, "displayed": true, "enabled": true, "focusable": false,
		"focused": false, "editable": false, "password": false, "checkable": false, "checked": false,
		"selected": false, "heading": false, "clickable": false, "scrollable": false, "dir": "rtl",
		"cw": 0, "ch": 0, "sw": 0, "sh": 0}
	for k, v := range over {
		n[k] = v
	}
	return n
}

func payload(t *testing.T, over map[string]any, nodes ...map[string]any) string {
	t.Helper()
	root := nodeJSON(map[string]any{"parent": -1, "handle": "", "tag": "html", "w": 1280, "h": 720})
	p := map[string]any{"v": 1, "url": "file:///x/index.html", "lang": "ar", "dir": "rtl", "dpr": 1.0,
		"vw": 1280, "vh": 720, "truncated": false, "nodes": append([]map[string]any{root}, nodes...)}
	for k, v := range over {
		p[k] = v
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var testOpts = Options{Platform: driver.Tizen, AppID: "demo-web"}

func TestParseObservationGood(t *testing.T) {
	s := payload(t, nil,
		nodeJSON(map[string]any{"handle": "0", "tag": "button", "role": "button", "id": "card-1", "label": "بطاقة", "text": "بطاقة 1",
			"x": 100, "y": -5, "w": 50, "h": 20, "focused": true, "clickable": true, "focusable": true}),
		nodeJSON(map[string]any{"handle": "1", "tag": "input", "role": "textbox", "id": "pin", "password": true, "editable": true,
			"text": "", "placeholder": "PIN", "checkable": true, "checked": true, "cw": 5, "sw": 9}),
	)
	now := time.Date(2026, 12, 3, 1, 2, 3, 0, time.FixedZone("x", 3600))
	obs, ov, err := parseObservation(s, testOpts, now)
	if err != nil {
		t.Fatal(err)
	}
	if obs.Platform != driver.Tizen || obs.AppID != "demo-web" || obs.Context != driver.ContextWeb || obs.Window != "file:///x/index.html" ||
		obs.Locale != "ar" || obs.LayoutDirection != "rtl" || obs.NodeCount != 3 ||
		obs.Viewport != (driver.Viewport{Width: 1280, Height: 720, Unit: "px"}) || !obs.CapturedAt.Equal(now) || obs.CapturedAt.Location() != time.UTC {
		t.Fatalf("obs %+v", obs)
	}
	if len(obs.Root.Children) != 2 || obs.Root.Class != "web:html" {
		t.Fatalf("root %+v", obs.Root)
	}
	b := obs.Root.Children[0]
	if b.Class != "web:button" || b.ResourceID != "card-1" || b.AccessibilityLabel != "بطاقة" || b.Text != "بطاقة 1" ||
		b.Bounds != (driver.Bounds{100, 0, 150, 15}) || !*b.Focused || *b.Displayed != true || b.Checked != nil || b.Index != 0 ||
		b.Handle != "0" || b.Package != "demo-web" || b.LayoutDirection != "rtl" {
		t.Fatalf("button %+v", b)
	}
	p := obs.Root.Children[1]
	if !p.Password || !p.Editable || p.Text != "" || p.Hint != "PIN" || p.Index != 1 || p.Checked == nil || !*p.Checked {
		t.Fatalf("pin %+v", p)
	}
	if o := ov["1"]; o.ClientWidth != 5 || o.ScrollWidth != 9 {
		t.Fatalf("overflow %+v", o)
	}
}

func TestParseObservationClassFallsBackToTag(t *testing.T) {
	obs, _, err := parseObservation(payload(t, nil), testOpts, time.Now())
	if err != nil || obs.Root.Class != "web:html" {
		t.Fatalf("%v %+v", err, obs.Root)
	}
}

func TestParseObservationDPR2(t *testing.T) {
	obs, _, err := parseObservation(payload(t, map[string]any{"dpr": 2.0, "vw": 640, "vh": 360}), testOpts, time.Now())
	if err != nil || obs.Viewport.Width != 1280 || obs.Viewport.Height != 720 {
		t.Fatalf("%v %+v", err, obs.Viewport)
	}
}

func TestParseObservationUnknownDirection(t *testing.T) {
	obs, _, err := parseObservation(payload(t, map[string]any{"dir": "weird"}), testOpts, time.Now())
	if err != nil || obs.LayoutDirection != "" {
		t.Fatalf("%v %q", err, obs.LayoutDirection)
	}
}

func TestParseObservationErrors(t *testing.T) {
	good := payload(t, nil, nodeJSON(nil))
	cases := []struct {
		name string
		in   string
		code errcode.Code
	}{
		{"duplicate member", strings.Replace(good, `"v":1`, `"v":1,"v":1`, 1), errcode.DriverError},
		{"unknown member", strings.Replace(good, `"v":1`, `"v":1,"extra":true`, 1), errcode.DriverError},
		{"version 2", payload(t, map[string]any{"v": 2}), errcode.DriverError},
		{"truncated", payload(t, map[string]any{"truncated": true}), errcode.ResourceLimit},
		{"no nodes", payload(t, map[string]any{"nodes": []any{}}), errcode.DriverError},
		{"bad parent forward", payload(t, nil, nodeJSON(map[string]any{"parent": 5})), errcode.DriverError},
		{"bad parent self", payload(t, nil, nodeJSON(map[string]any{"parent": 1})), errcode.DriverError},
		{"second root", payload(t, nil, nodeJSON(map[string]any{"parent": -1})), errcode.DriverError},
		{"negative size", payload(t, nil, nodeJSON(map[string]any{"w": -1})), errcode.DriverError},
		{"not json", "nope", errcode.DriverError},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := parseObservation(c.in, testOpts, time.Now())
			if errcode.CodeOf(err) != c.code || err == nil {
				t.Fatalf("got %v want %s", err, c.code)
			}
		})
	}
}

func TestParseObservationForeignDocument(t *testing.T) {
	opts := Options{Platform: driver.Tizen, AppID: "demo-web", Page: PageMatcher{Prefix: "http://127.0.0.1:8080/app/"}}
	child := nodeJSON(map[string]any{"handle": "0", "tag": "button"})
	in, _, err := parseObservation(payload(t, map[string]any{"url": "http://127.0.0.1:8080/app/index.html"}, child), opts, time.Now())
	if err != nil || in.AppID != "demo-web" || in.Root.Package != "demo-web" || len(in.Warnings) != 0 {
		t.Fatalf("%v %+v", err, in)
	}
	out, _, err := parseObservation(payload(t, map[string]any{"url": "http://127.0.0.1:8080/other/?q=1#f"}, child), opts, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	const want = "web:http://127.0.0.1:8080/other/"
	if out.AppID != want || out.Root.Package != want || out.Root.Children[0].Package != want {
		t.Fatalf("%+v", out)
	}
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "left the target's document") || strings.Contains(out.Warnings[0], "q=1") {
		t.Fatalf("%v", out.Warnings)
	}
	zero, _, err := parseObservation(payload(t, map[string]any{"url": "http://elsewhere/"}, child), testOpts, time.Now())
	if err != nil || zero.AppID != "demo-web" {
		t.Fatalf("%v %+v", err, zero)
	}
}
