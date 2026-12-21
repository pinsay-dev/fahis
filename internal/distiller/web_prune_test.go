package distiller

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func webText(id, text string, b driver.Bounds, shown bool, kids ...*driver.RawNode) *driver.RawNode {
	return &driver.RawNode{Class: "web:div", ResourceID: id, Text: text, Bounds: b, Enabled: true, Displayed: &shown,
		Focused: boolPtr(false), Children: kids}
}

func distillWeb(t *testing.T, platform driver.Platform, sensitive []string, kids ...*driver.RawNode) Result {
	t.Helper()
	root := webText("", "", driver.Bounds{0, 0, 1280, 720}, true, kids...)
	res, err := Distill(&driver.RawObservation{Platform: platform, Root: root,
		Viewport: driver.Viewport{Width: 1280, Height: 720, Unit: "px"}}, Options{SensitiveIDs: sensitive})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func byID(els []Element, id string) *Element {
	for i := range els {
		if els[i].ResourceID == id {
			return &els[i]
		}
	}
	return nil
}

// A zero-height web box whose contents overflow is on screen through its contents.
func TestWebZeroHeightWrapperKeepsItsContents(t *testing.T) {
	for _, p := range []driver.Platform{driver.Tizen, driver.WebOS} {
		bar := webText("top-bar", "Top bar", driver.Bounds{0, 0, 1280, 60}, true)
		res := distillWeb(t, p, nil, webText("wrapper", "own text", driver.Bounds{0, 0, 1280, 0}, false, bar))
		if e := byID(res.Elements, "top-bar"); e == nil || !e.Visible || e.Text != "Top bar" {
			t.Fatalf("%s: top-bar = %+v", p, e)
		}
		// The wrapper stays as a container (within, sensitive IDs), but it is not itself visible and shows no text.
		w := byID(res.Elements, "wrapper")
		if w == nil || w.Visible || w.Text != "" || w.Identity.Text != "" {
			t.Fatalf("%s: wrapper = %+v", p, w)
		}
		if got := byID(res.Elements, "top-bar").ParentIndex; res.Elements[got].ResourceID != "wrapper" {
			t.Fatalf("%s: top-bar's parent is %q", p, res.Elements[got].ResourceID)
		}
	}
}

func TestWebOffscreenParentKeepsOnscreenChild(t *testing.T) {
	child := webText("child", "Child", driver.Bounds{10, 10, 50, 50}, true)
	res := distillWeb(t, driver.Tizen, nil, webText("", "off", driver.Bounds{2000, 0, 2100, 50}, true, child))
	if byID(res.Elements, "child") == nil {
		t.Fatal("child dropped")
	}
	for _, e := range res.Elements {
		if e.Text == "off" {
			t.Fatalf("off-screen text kept: %+v", e)
		}
	}
}

func TestWebHiddenSubtreeStaysPruned(t *testing.T) {
	inner := webText("inner", "Inner", driver.Bounds{0, 0, 100, 20}, false)
	res := distillWeb(t, driver.Tizen, []string{"panel"}, webText("panel", "", driver.Bounds{0, 0, 100, 0}, false, inner))
	if len(res.Elements) != 0 {
		t.Fatalf("elements = %+v", res.Elements)
	}
	if len(res.Warnings) != 1 || res.Warnings[0] != "hidden_pruned:2" {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}

// Native trees keep the old rule: a hidden node hides its subtree.
func TestNativeHiddenNodeStillPrunesSubtree(t *testing.T) {
	child := webText("child", "Child", driver.Bounds{0, 0, 100, 20}, true)
	res := distillWeb(t, driver.Android, nil, webText("wrapper", "", driver.Bounds{0, 0, 100, 0}, false, child))
	if byID(res.Elements, "child") != nil {
		t.Fatal("android: child of a hidden node kept")
	}
}

func TestWebFocusClassNestedKeepsTheDeepest(t *testing.T) {
	card := webText("card", "Card", driver.Bounds{0, 0, 100, 100}, true)
	card.Focused = boolPtr(true)
	row := webText("row", "", driver.Bounds{0, 0, 1280, 100}, true, card)
	row.Focused = boolPtr(true)
	if got := focusedIDs(t, driver.Tizen, row); len(got) != 1 || got[0] != "card" {
		t.Fatalf("focused = %v, want [card]", got)
	}
}
