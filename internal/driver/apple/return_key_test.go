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
// ios27_rtl_en_return_missing.xml is an app in English laid out right to left: there the space key has no id of its own.
func TestReturnKeyLeftOutByIOS(t *testing.T) {
	const missing, missingEn, listed = "ios27_rtl_return_missing.xml", "ios27_rtl_en_return_missing.xml", "ios26_rtl_return.xml"
	byID := func(id string) selector.Selector { return selector.Selector{Atom: selector.Atom{AccessibilityID: id}} }
	inside := byID("Go")
	inside.Within = &selector.Atom{AccessibilityID: "form"}
	with := func(set func(*selector.Selector)) selector.Selector { s := byID("Search"); set(&s); return s }
	no := false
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
		{"app in English", missingEn, byID("Go"), true},
		{"with role button", missing, with(func(s *selector.Selector) { s.Role = string(distiller.RoleButton) }), true},
		{"with role input", missing, with(func(s *selector.Selector) { s.Role = string(distiller.RoleInput) }), false},
		{"with a label", missing, with(func(s *selector.Selector) { s.Label = &selector.TextMatch{Value: "Find"} }), false},
		{"with a state", missing, with(func(s *selector.Selector) { s.State = &selector.State{Enabled: &no} }), false},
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

// TestReturnKeyHintOnlyForKeyboardKeys: two app buttons with the id "more" and one frame are not the iPhone keyboard.
func TestReturnKeyHintOnlyForKeyboardKeys(t *testing.T) {
	for _, class := range []string{typeNS + "Button", "android.widget.Button", "web:button", ""} {
		el := func(id string, x int) distiller.Element {
			return distiller.Element{Role: distiller.RoleButton, AccessibilityID: id, Visible: true, Enabled: true, ParentIndex: -1,
				Bounds: driver.Bounds{x, 0, x + 10, 10}, Identity: distiller.Identity{Class: class}}
		}
		_, err := selector.Resolve(selector.Selector{Atom: selector.Atom{AccessibilityID: "Done"}}, []distiller.Element{el("more", 0), el("space", 20), el("more", 0)})
		if errcode.CodeOf(err) != errcode.ElementNotFound || strings.Contains(err.Error(), "press_key") {
			t.Errorf("class %q: err = %v, want ELEMENT_NOT_FOUND without the keyboard hint", class, err)
		}
	}
}
