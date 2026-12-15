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
