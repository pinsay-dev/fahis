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
		if w == nil || w.Visible || w.Text != "" || w.Identity.Text != "" || w.Role != RoleContainer {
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

func TestWebHiddenContainerDropsFocusAndRole(t *testing.T) {
	hiddenPanel := webText("hidden-panel", "Hidden text", driver.Bounds{0, 0, 100, 20}, false,
		webText("badge", "Live", driver.Bounds{0, 0, 100, 20}, true))
	hiddenPanel.Focused = boolPtr(true)
	card2 := webText("card-2", "Series", driver.Bounds{0, 0, 100, 20}, true)
	card2.Focused = boolPtr(true)

	res := distillWeb(t, driver.Tizen, nil, hiddenPanel, card2)
	panel := byID(res.Elements, "hidden-panel")
	if panel == nil || panel.Visible || panel.Role != RoleContainer || panel.Text != "" || panel.Focused == nil || *panel.Focused {
		t.Fatalf("hidden-panel = %+v", panel)
	}

	root := webText("", "", driver.Bounds{0, 0, 1000, 1000}, true, hiddenPanel, card2)
	if got := focusedIDs(t, driver.Tizen, root); len(got) != 1 || got[0] != "card-2" {
		t.Fatalf("focused = %v, want [card-2]", got)
	}
}

func TestWebHiddenContainerIsNotScrollable(t *testing.T) {
	hiddenPanel := webText("hidden-panel", "", driver.Bounds{0, 0, 100, 20}, false,
		webText("badge", "Live", driver.Bounds{0, 0, 100, 20}, true))
	hiddenPanel.Scrollable = true

	res := distillWeb(t, driver.Tizen, nil, hiddenPanel)
	panel := byID(res.Elements, "hidden-panel")
	if panel == nil || panel.Visible {
		t.Fatalf("hidden-panel = %+v", panel)
	}
	for _, a := range panel.Actions {
		if a == "swipe" || a == "navigate" {
			t.Fatalf("hidden container actions = %v", panel.Actions)
		}
	}
}

func TestWebAnonymousHiddenParentNotEmitted(t *testing.T) {
	parent := webText("", "Invisible parent", driver.Bounds{0, 0, 100, 20}, false,
		webText("visible-child", "Visible child", driver.Bounds{0, 0, 100, 20}, true))
	parent.Focused = boolPtr(true)
	res := distillWeb(t, driver.Tizen, nil, parent)
	if len(res.Elements) != 1 || res.Elements[0].ResourceID != "visible-child" {
		t.Fatalf("elements = %+v", res.Elements)
	}
	found := false
	for _, w := range res.Warnings {
		if w == "hidden_pruned:1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("warnings = %v, want hidden_pruned:1", res.Warnings)
	}
}

func TestWebHiddenSensitiveLabelAncestorKeptAsContainer(t *testing.T) {
	parent := webText("", "secret", driver.Bounds{0, 0, 100, 20}, false,
		webText("num", "4242", driver.Bounds{0, 0, 100, 20}, true))
	parent.AccessibilityLabel = "Credit Card"
	parent.Focused = boolPtr(true)
	res := distillWeb(t, driver.Tizen, nil, parent)

	ancIdx := -1
	for i, e := range res.Elements {
		if e.Name == "Credit Card" {
			ancIdx = i
			if e.Visible || e.Role != RoleContainer || e.Text != "" || e.Focused == nil || *e.Focused {
				t.Fatalf("hidden ancestor = %+v", e)
			}
		}
	}
	if ancIdx < 0 {
		t.Fatalf("hidden ancestor dropped: %+v", res.Elements)
	}
	numIdx := -1
	for i, e := range res.Elements {
		if e.ResourceID == "num" {
			numIdx = i
		}
	}
	if numIdx < 0 || res.Elements[numIdx].ParentIndex != ancIdx {
		t.Fatalf("num parent = %d, want %d (elements %+v)", func() int {
			if numIdx < 0 {
				return -1
			}
			return res.Elements[numIdx].ParentIndex
		}(), ancIdx, res.Elements)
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
