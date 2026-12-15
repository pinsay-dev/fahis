package apple

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
)

// Fields as WDA 16.16.0 reports them on iOS 26.5 (live probe, 2026-12-15, a React Native sign-up form): an empty
// secure field has value = placeholderValue; a typed one has bullets; an empty plain field also shows its placeholder.
const (
	secureEmptyField = `<XCUIElementTypeSecureTextField type="XCUIElementTypeSecureTextField" value="Password" label="" enabled="true" visible="true" accessible="true" x="21" y="224" width="360" height="44" index="0" placeholderValue="Password" traits=""/>`
	secureTypedField = `<XCUIElementTypeSecureTextField type="XCUIElementTypeSecureTextField" value="••••••••" label="" enabled="true" visible="true" accessible="true" x="21" y="224" width="360" height="44" index="0" placeholderValue="Password" traits=""/>`
	plainEmptyField  = `<XCUIElementTypeTextField type="XCUIElementTypeTextField" value="Email" label="" enabled="true" visible="true" accessible="true" x="21" y="167" width="360" height="44" index="0" placeholderValue="Email" traits=""/>`
)

func parseField(t *testing.T, field string) *driver.RawNode {
	t.Helper()
	src := `<?xml version="1.0" encoding="UTF-8"?>
<XCUIElementTypeApplication type="XCUIElementTypeApplication" name="Tiny Todo" label="Tiny Todo" enabled="true" visible="true" accessible="false" x="0" y="0" width="402" height="874" index="0">
  ` + field + `
</XCUIElementTypeApplication>`
	root, _, err := ParseSource([]byte(src), SourceOptions{Scale: 3, Platform: driver.IOS})
	if err != nil {
		t.Fatal(err)
	}
	return root.Children[0]
}

func TestParseSecureFieldPlaceholderIsNotAValue(t *testing.T) {
	for _, tc := range []struct{ name, field, wantText string }{
		{"empty secure field", secureEmptyField, ""},
		{"typed secure field", secureTypedField, "••••••••"},
		{"empty plain field unchanged", plainEmptyField, "Email"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := parseField(t, tc.field)
			if n.Text != tc.wantText || n.Hint == "" {
				t.Fatalf("Text = %q (want %q), Hint = %q", n.Text, tc.wantText, n.Hint)
			}
		})
	}
}

func distillRedactApple(t *testing.T, field string) []distiller.Element {
	t.Helper()
	root := parseField(t, field)
	obs := &driver.RawObservation{
		Platform: driver.IOS,
		AppID:    "com.example.tinytodo",
		Context:  driver.ContextNative,
		Viewport: driver.Viewport{Width: 1206, Height: 2622, Unit: "px"},
		Root:     &driver.RawNode{Class: typeNS + "Application", Bounds: driver.Bounds{0, 0, 1206, 2622}, Children: []*driver.RawNode{root}},
	}
	res, err := distiller.Distill(obs, distiller.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := redact.Elements(res.Elements, redact.Policy{}); err != nil {
		t.Fatal(err)
	}
	return res.Elements
}

func TestSecureFieldPlaceholderLabelResolves(t *testing.T) {
	els := distillRedactApple(t, secureEmptyField)
	idx, err := selector.Resolve(selector.Selector{Atom: selector.Atom{Label: &selector.TextMatch{Value: "Password"}}}, els)
	if err != nil {
		t.Fatalf("label Password: %v (elements %+v)", err, els)
	}
	if !els[idx].Sensitive || els[idx].Name != "Password" {
		t.Fatalf("element = %+v", els[idx])
	}
}

func TestSecureFieldTypedValueStillRedactedApple(t *testing.T) {
	for _, e := range distillRedactApple(t, secureTypedField) {
		if strings.Contains(e.Text+e.Name+e.FullText, "••") {
			t.Fatalf("typed value kept: %+v", e)
		}
	}
}
