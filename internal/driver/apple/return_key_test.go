package apple

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
)

func keyboardElements(t *testing.T, file string) []distiller.Element {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", "keyboard", file))
	if err != nil {
		t.Fatal(err)
	}
	root, n, err := ParseSource(src, SourceOptions{Scale: 3, Platform: driver.IOS})
	if err != nil {
		t.Fatal(err)
	}
	decorate(root)
	res, err := distiller.Distill(&driver.RawObservation{Platform: driver.IOS, Context: driver.ContextNative, Root: root, NodeCount: n,
		Viewport: driver.Viewport{Width: root.Bounds.Width(), Height: root.Bounds.Height(), Unit: "px"}}, distiller.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return res.Elements
}

// TestReturnKeyLeftOutByIOS uses trees of real iPhones with the app in Arabic and the Go key on screen. In
// ios27_rtl_return_missing.xml iOS lists the "more" key twice and no Go key; in ios26_rtl_return.xml it lists Go.
func TestReturnKeyLeftOutByIOS(t *testing.T) {
	const missing, listed = "ios27_rtl_return_missing.xml", "ios26_rtl_return.xml"
	byID := func(id string) selector.Selector { return selector.Selector{Atom: selector.Atom{AccessibilityID: id}} }
	inside := byID("Go")
	inside.Within = &selector.Atom{AccessibilityID: "form"}
	for _, tc := range []struct {
		name, file string
		sel        selector.Selector
		hint       bool
	}{
		{"Go", missing, byID("Go"), true},
		{"Done", missing, byID("Done"), true},
		{"Search", missing, byID("Search"), true},
		{"Send", missing, byID("Send"), true},
		{"Return", missing, byID("Return"), true},
		{"another id", missing, byID("checkout"), false},
		{"inside an app element", missing, inside, false},
		{"the keyboard has another Return key", listed, byID("Done"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := selector.Resolve(tc.sel, keyboardElements(t, tc.file))
			if errcode.CodeOf(err) != errcode.ElementNotFound {
				t.Fatalf("err = %v, want ELEMENT_NOT_FOUND", err)
			}
			if !strings.Contains(err.Error(), "selector matched 0 elements") {
				t.Fatalf("message = %q", err)
			}
			if got := strings.Contains(err.Error(), "press_key"); got != tc.hint {
				t.Fatalf("message = %q, names press_key: %v, want %v", err, got, tc.hint)
			}
		})
	}
	if _, err := selector.Resolve(byID("Go"), keyboardElements(t, listed)); err != nil {
		t.Fatalf("a listed Go key must resolve: %v", err)
	}
}
