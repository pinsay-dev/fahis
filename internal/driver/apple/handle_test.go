package apple

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestHandleRoundTrip(t *testing.T) {
	n := &driver.RawNode{Class: "XCUIElementTypeButton", ResourceID: "nav-login", AccessibilityLabel: "تسجيل 'الدخول'", Bounds: driver.Bounds{1, 2, 30, 40}}
	h := encodeHandle(n)
	if !strings.HasPrefix(h, "wda1:") {
		t.Fatalf("handle = %q", h)
	}
	d, err := decodeHandle(h)
	if err != nil {
		t.Fatal(err)
	}
	if d.C != n.Class || d.I != n.ResourceID || d.L != n.AccessibilityLabel || d.B != n.Bounds {
		t.Fatalf("decoded = %+v", d)
	}
}

func TestHandleSizeRule(t *testing.T) {
	n := &driver.RawNode{Class: "XCUIElementTypeStaticText", AccessibilityLabel: strings.Repeat("a", 3000)}
	if h := encodeHandle(n); h != "" {
		t.Fatalf("oversize handle kept: %d bytes", len(h))
	}
	// A handle at exactly the limit is kept: find a label length whose handle is <= 2048.
	var kept string
	for l := 1600; l > 0; l-- {
		n.AccessibilityLabel = strings.Repeat("a", l)
		if h := encodeHandle(n); h != "" {
			kept = h
			break
		}
	}
	if kept == "" || len(kept) > 2048 || len(kept) < 2040 {
		t.Fatalf("kept handle length = %d", len(kept))
	}
}

func TestDecodeHandleStrict(t *testing.T) {
	enc := func(s string) string { return "wda1:" + base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for name, h := range map[string]string{
		"empty":         "",
		"prefix":        "wda2:" + base64.RawURLEncoding.EncodeToString([]byte(`{}`)),
		"no prefix":     base64.RawURLEncoding.EncodeToString([]byte(`{}`)),
		"not base64":    "wda1:!!!",
		"padded base64": "wda1:" + base64.URLEncoding.EncodeToString([]byte(`{"c":"x"}`)) + "=",
		"not json":      enc("nope"),
		"unknown field": enc(`{"c":"a","z":1}`),
		"trailing":      enc(`{"c":"a"} {}`),
		"wrong type":    enc(`{"c":1}`),
		"too long":      "wda1:" + strings.Repeat("A", 3000),
		"null":          enc(`null`),
		"empty object":  enc(`{}`),
		"two bounds":    enc(`{"c":"XCUIElementTypeButton","i":"a","l":"","b":[1,2]}`),
		"five bounds":   enc(`{"c":"XCUIElementTypeButton","i":"a","l":"","b":[1,2,3,4,5]}`),
		"duplicate c":   enc(`{"c":"XCUIElementTypeButton","c":"XCUIElementTypeButton","i":"a","l":"","b":[1,2,3,4]}`),
		"case C vs c":   enc(`{"c":"XCUIElementTypeButton","C":"XCUIElementTypeButton","i":"a","l":"","b":[1,2,3,4]}`),
		"negative":      enc(`{"c":"XCUIElementTypeButton","i":"a","l":"","b":[-1,2,3,4]}`),
		"empty class":   enc(`{"c":"","i":"a","l":"","b":[1,2,3,4]}`),
		"other class":   enc(`{"c":"Button","i":"a","l":"","b":[1,2,3,4]}`),
		"missing l":     enc(`{"c":"XCUIElementTypeButton","i":"a","b":[1,2,3,4]}`),
		"null member":   enc(`{"c":"XCUIElementTypeButton","i":null,"l":"","b":[1,2,3,4]}`),
		"inverted x":    enc(`{"c":"XCUIElementTypeButton","i":"a","l":"","b":[5,2,3,4]}`),
		"inverted y":    enc(`{"c":"XCUIElementTypeButton","i":"a","l":"","b":[1,9,3,4]}`),
		"fractional":    enc(`{"c":"XCUIElementTypeButton","i":"a","l":"","b":[1.5,2,3,4]}`),
		"bounds object": enc(`{"c":"XCUIElementTypeButton","i":"a","l":"","b":{}}`),
	} {
		_, err := decodeHandle(h)
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestInvalidHandlesSendNoWDARequestAndLeakNothing(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	n := len(f.requests())
	enc := func(s string) string { return "wda1:" + base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, h := range []string{enc(`null`), enc(`{}`), enc(`{"c":"XCUIElementTypeButton","i":"a","l":"SECRETLABEL","b":[1,2]}`),
		enc(`{"c":"XCUIElementTypeButton","c":"SECRETLABEL","i":"a","l":"","b":[1,2,3,4]}`)} {
		for _, k := range []driver.ActionKind{driver.KindTap, driver.KindLongPress, driver.KindFill} {
			_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: k, Handle: h, Text: "x", Replace: true})
			if errcode.CodeOf(err) != errcode.InvalidInput || strings.Contains(err.Error(), "SECRETLABEL") {
				t.Fatalf("%s %q: %v", k, h, err)
			}
		}
	}
	if len(f.requests()) != n {
		t.Fatal("an invalid handle reached WDA")
	}
}

func TestHandlePlaceholderRoundTripAndRule(t *testing.T) {
	b := driver.Bounds{1, 2, 30, 40}
	d, err := decodeHandle(encodeHandle(&driver.RawNode{Class: "XCUIElementTypeTextField", Hint: "Name", Bounds: b}))
	if err != nil || d.P != "Name" {
		t.Fatalf("decoded = %+v, %v", d, err)
	}
	for _, n := range []*driver.RawNode{
		{Class: "XCUIElementTypeTextField", ResourceID: "id", Hint: "Name", Bounds: b},
		{Class: "XCUIElementTypeTextField", AccessibilityLabel: "Name", Hint: "Name", Bounds: b},
	} {
		if d, err := decodeHandle(encodeHandle(n)); err != nil || d.P != "" {
			t.Fatalf("p kept with id or label: %+v, %v", d, err)
		}
	}
}

func TestDecodeHandleWithoutPlaceholder(t *testing.T) {
	enc := func(s string) string { return "wda1:" + base64.RawURLEncoding.EncodeToString([]byte(s)) }
	d, err := decodeHandle(enc(`{"c":"XCUIElementTypeTextField","i":"","l":"","b":[1,2,3,4]}`))
	if err != nil || d.P != "" {
		t.Fatalf("old handle: %+v, %v", d, err)
	}
	for name, h := range map[string]string{
		"p number":    enc(`{"c":"XCUIElementTypeTextField","i":"","l":"","p":1,"b":[1,2,3,4]}`),
		"duplicate p": enc(`{"c":"XCUIElementTypeTextField","i":"","l":"","p":"a","p":"a","b":[1,2,3,4]}`),
		"case P vs p": enc(`{"c":"XCUIElementTypeTextField","i":"","l":"","p":"a","P":"a","b":[1,2,3,4]}`),
	} {
		if _, err := decodeHandle(h); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
