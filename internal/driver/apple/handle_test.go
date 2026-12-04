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
