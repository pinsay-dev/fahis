package mcp

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// focusNode is a node of a focused-element scene: web:* classes on tizen, android.* on android-tv.
func focusNode(p driver.Platform, id, text string, b driver.Bounds, focused bool, kids ...*driver.RawNode) *driver.RawNode {
	class := "android.view.View"
	if text != "" {
		class = "android.widget.TextView"
	}
	if p == driver.Tizen {
		class = "web:div"
		if text != "" {
			class = "web:p"
		}
	}
	return &driver.RawNode{
		Class: class, Package: "dev.pinsay.fahis.demo", ResourceID: id, Text: text, Bounds: b,
		Enabled: true, Displayed: bptr(true), Focusable: focused, Focused: bptr(focused), Children: kids,
	}
}

// focusScene is a focused card with children and a sibling card with its own text.
func focusScene(p driver.Platform, cardKids ...*driver.RawNode) func() driver.RawObservation {
	return func() driver.RawObservation {
		card := focusNode(p, "card1", "", driver.Bounds{0, 0, 1000, 400}, true, cardKids...)
		other := focusNode(p, "card2", "", driver.Bounds{0, 500, 1000, 900}, false,
			focusNode(p, "other-title", "Other card", driver.Bounds{10, 510, 900, 560}, false))
		obs := rawBase(rawRoot(card, other))
		obs.Platform = p
		if p == driver.Tizen {
			obs.Context = driver.ContextWeb
			obs.Root.Class = "web:html"
		}
		return obs
	}
}

func focusedOut(t *testing.T, h *harness) (texts []string, hasTexts bool, element map[string]any) {
	t.Helper()
	id, _ := h.start(nil)
	var out struct {
		Element map[string]any `json:"element"`
		Texts   *[]string      `json:"texts"`
	}
	if err := json.Unmarshal(h.mustOK("get_focused_element", map[string]any{"sessionId": id}), &out); err != nil {
		t.Fatal(err)
	}
	if out.Texts != nil {
		texts, hasTexts = *out.Texts, true
	}
	return texts, hasTexts, out.Element
}

func TestGetFocusedElementTexts(t *testing.T) {
	for _, p := range []driver.Platform{driver.Tizen, driver.AndroidTV} {
		t.Run(string(p), func(t *testing.T) {
			title := focusNode(p, "title", "Title", driver.Bounds{10, 10, 900, 60}, false)
			sub := focusNode(p, "sub", "Subtitle", driver.Bounds{10, 70, 900, 120}, false)
			h := newHarness(t, focusScene(p, title, sub), nil)
			texts, ok, el := focusedOut(t, h)
			if !ok || !reflect.DeepEqual(texts, []string{"Title", "Subtitle"}) {
				t.Fatalf("texts = %v (present %v)", texts, ok)
			}
			if _, has := el["text"]; has {
				t.Fatalf("element.text present: %v", el)
			}
		})
		t.Run(string(p)+" password", func(t *testing.T) {
			title := focusNode(p, "title", "Title", driver.Bounds{10, 10, 900, 60}, false)
			pw := focusNode(p, "pass", "hunter2", driver.Bounds{10, 70, 900, 120}, false)
			pw.Password = true
			h := newHarness(t, focusScene(p, title, pw), nil)
			texts, _, _ := focusedOut(t, h)
			if !reflect.DeepEqual(texts, []string{"Title"}) {
				t.Fatalf("texts = %v", texts)
			}
		})
		t.Run(string(p)+" none", func(t *testing.T) {
			h := newHarness(t, focusScene(p, focusNode(p, "empty", "", driver.Bounds{10, 10, 900, 60}, false)), nil)
			texts, ok, _ := focusedOut(t, h)
			if !ok || texts == nil || len(texts) != 0 {
				t.Fatalf("texts = %#v (present %v), want []", texts, ok)
			}
		})
		t.Run(string(p)+" capped", func(t *testing.T) {
			var kids []*driver.RawNode
			for i := 0; i < 30; i++ {
				kids = append(kids, focusNode(p, fmt.Sprintf("t%d", i), fmt.Sprintf("Text %d", i), driver.Bounds{10, 10 + i*10, 900, 18 + i*10}, false))
			}
			h := newHarness(t, focusScene(p, kids...), nil)
			texts, _, _ := focusedOut(t, h)
			if len(texts) != 20 || texts[0] != "Text 0" || texts[19] != "Text 19" {
				t.Fatalf("texts = %v", texts)
			}
		})
	}
}
