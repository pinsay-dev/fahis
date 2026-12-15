package apple

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/redact"
)

// sensitiveWrapperXML is a sensitive-id wrapper with its own value over a TextField that repeats its identity in the same
// frame, optionally with an anonymous layer between them.
func sensitiveWrapperXML(layer bool) []byte {
	inner := `<XCUIElementTypeTextField type="XCUIElementTypeTextField" name="private-field" label="Private" value="" enabled="true" visible="true" accessible="true" x="20" y="100" width="300" height="44" index="0" traits=""/>`
	if layer {
		inner = `<XCUIElementTypeOther type="XCUIElementTypeOther" enabled="true" visible="true" accessible="false" x="20" y="100" width="300" height="44" index="0" traits="">` + inner + `</XCUIElementTypeOther>`
	}
	return []byte(`<AppiumAUT><XCUIElementTypeApplication type="XCUIElementTypeApplication" name="App" label="App" enabled="true" visible="true" accessible="false" x="0" y="0" width="393" height="852" index="0">` +
		`<XCUIElementTypeOther type="XCUIElementTypeOther" name="private-field" label="Private" value="confidential note" enabled="true" visible="true" accessible="false" x="20" y="100" width="300" height="44" index="0" traits="">` +
		inner + `</XCUIElementTypeOther></XCUIElementTypeApplication></AppiumAUT>`)
}

// TestSensitiveWrapperTextStaysRedacted runs ParseSource, Distill and redaction end to end: the wrapper's own text never reaches
// the snapshot elements, with or without an anonymous layer above the same-identity control.
func TestSensitiveWrapperTextStaysRedacted(t *testing.T) {
	ids := []string{"private-field"}
	for _, layer := range []bool{false, true} {
		root, n, err := ParseSource(sensitiveWrapperXML(layer), SourceOptions{Scale: 3, Platform: driver.IOS})
		if err != nil {
			t.Fatalf("layer=%v: %v", layer, err)
		}
		obs := &driver.RawObservation{
			Platform: driver.IOS, AppID: "dev.example", Context: driver.ContextNative,
			Viewport: driver.Viewport{Width: 1179, Height: 2556, Unit: "px"},
			Root:     root, NodeCount: n, CapturedAt: time.Unix(0, 0).UTC(),
		}
		res, err := distiller.Distill(obs, distiller.Options{SensitiveIDs: ids})
		if err != nil {
			t.Fatalf("layer=%v: Distill: %v", layer, err)
		}
		if _, err := redact.Elements(res.Elements, redact.Policy{SensitiveIDs: ids}); err != nil {
			t.Fatalf("layer=%v: redact: %v", layer, err)
		}
		b, err := json.Marshal(res.Elements)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "confidential note") {
			t.Errorf("layer=%v: the sensitive wrapper's text reached the elements: %s", layer, b)
		}
	}
}

const appOpen = `<AppiumAUT><XCUIElementTypeApplication type="XCUIElementTypeApplication" name="App" label="App" enabled="true" visible="true" accessible="false" x="0" y="0" width="393" height="852" index="0">`
const appClose = `</XCUIElementTypeApplication></AppiumAUT>`

// node is one XCUIElement of class cls with extra attributes, in the frame every case here shares.
func node(cls, attrs, children string) string {
	return `<XCUIElementType` + cls + ` type="XCUIElementType` + cls + `"` + attrs + ` enabled="true" accessible="false" x="20" y="100" width="300" height="44" index="0" traits="">` +
		children + `</XCUIElementType` + cls + `>`
}

// TestWrapperRuleGuards pins the guards of clearWrappers and anonymousLayer: when each applies, the outer sensitive-id node
// keeps its identity (and stays Sensitive after Distill and redaction).
func TestWrapperRuleGuards(t *testing.T) {
	const id = ` name="private-field" label="Private"`
	cases := []struct {
		name string
		xml  string
	}{
		{"wrapper with a placeholder", node("Other", id+` placeholderValue="hint" visible="true"`, node("TextField", id+` visible="true"`, ""))},
		{"hidden same-identity child", node("Other", id+` visible="true"`, node("TextField", id+` visible="false"`, ""))},
		{"Button layer is not looked through", node("Other", id+` visible="true"`, node("Button", ` visible="true"`, node("TextField", id+` visible="true"`, "")))},
		{"hidden layer is not looked through", node("Other", id+` visible="true"`, node("Other", ` visible="false"`, node("TextField", id+` visible="true"`, "")))},
	}
	ids := []string{"private-field"}
	for _, c := range cases {
		root, n, err := ParseSource([]byte(appOpen+c.xml+appClose), SourceOptions{Scale: 3, Platform: driver.IOS})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		outer := root.Children[0]
		if outer.ResourceID != "private-field" {
			t.Errorf("%s: outer node lost its identity (%q)", c.name, outer.ResourceID)
			continue
		}
		obs := &driver.RawObservation{
			Platform: driver.IOS, AppID: "dev.example", Context: driver.ContextNative,
			Viewport: driver.Viewport{Width: 1179, Height: 2556, Unit: "px"},
			Root:     root, NodeCount: n, CapturedAt: time.Unix(0, 0).UTC(),
		}
		res, err := distiller.Distill(obs, distiller.Options{SensitiveIDs: ids})
		if err != nil {
			t.Fatalf("%s: Distill: %v", c.name, err)
		}
		if _, err := redact.Elements(res.Elements, redact.Policy{SensitiveIDs: ids}); err != nil {
			t.Fatalf("%s: redact: %v", c.name, err)
		}
		sensitive := false
		for _, e := range res.Elements {
			if e.Sensitive && e.Bounds == outer.Bounds {
				sensitive = true
			}
		}
		if !sensitive {
			t.Errorf("%s: no Sensitive element at the wrapper's frame %v", c.name, outer.Bounds)
		}
	}
}
