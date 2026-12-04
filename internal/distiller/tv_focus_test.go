package distiller

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func tvTree() *driver.RawNode {
	box := driver.Bounds{0, 0, 1000, 1000}
	return &driver.RawNode{
		Class: "android.widget.FrameLayout", ResourceID: "host", Bounds: box, Enabled: true, Focusable: true, Focused: boolPtr(true),
		Children: []*driver.RawNode{
			{Class: "android.widget.Button", ResourceID: "card-1", AccessibilityLabel: "Card 1", Bounds: driver.Bounds{0, 0, 100, 100},
				Enabled: true, Focusable: true, Clickable: true, Focused: boolPtr(false)},
			{Class: "android.widget.Button", ResourceID: "card-2", AccessibilityLabel: "Card 2", Bounds: driver.Bounds{100, 0, 200, 100},
				Enabled: true, Focusable: true, Clickable: true, Focused: boolPtr(true)},
		},
	}
}

func focusedIDs(t *testing.T, platform driver.Platform, root *driver.RawNode) []string {
	t.Helper()
	res, err := Distill(&driver.RawObservation{Platform: platform, Root: root, Viewport: driver.Viewport{Width: 1000, Height: 1000, Unit: "px"}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range res.Elements {
		if e.Focused != nil && *e.Focused {
			out = append(out, e.ResourceID)
		}
	}
	return out
}

func TestTVFocusPathKeepsOnlyTheDeepestFocusedElement(t *testing.T) {
	got := focusedIDs(t, driver.AndroidTV, tvTree())
	if len(got) != 1 || got[0] != "card-2" {
		t.Fatalf("android-tv focused = %v, want [card-2]", got)
	}
	// With nothing deeper focused the host stays the focus subject.
	root := tvTree()
	root.Children[1].Focused = boolPtr(false)
	if got := focusedIDs(t, driver.AndroidTV, root); len(got) != 1 || got[0] != "host" {
		t.Fatalf("android-tv focused = %v, want [host]", got)
	}
	// Two siblings keep both: that is a real conflict the tool reports.
	root = tvTree()
	root.Children[0].Focused = boolPtr(true)
	if got := focusedIDs(t, driver.AndroidTV, root); len(got) != 2 {
		t.Fatalf("android-tv sibling focus = %v, want both siblings", got)
	}
}

func TestPhoneFocusIsUnchanged(t *testing.T) {
	got := focusedIDs(t, driver.Android, tvTree())
	if len(got) != 2 || got[0] != "host" || got[1] != "card-2" {
		t.Fatalf("android focused = %v, want [host card-2]", got)
	}
}
