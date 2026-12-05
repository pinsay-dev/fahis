package distiller

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func boolPtr(b bool) *bool { return &b }

func testViewport() driver.Viewport {
	return driver.Viewport{Width: 1080, Height: 2400, Unit: "px"}
}

func TestRoleForRules(t *testing.T) {
	tests := []struct {
		name       string
		platform   driver.Platform
		node       *driver.RawNode
		parentRole Role
		want       Role
	}{
		// Rule 1: Editable or EditText / AutoCompleteTextView -> input
		{
			name:     "rule1_editable",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.view.View", Editable: true},
			want:     RoleInput,
		},
		{
			name:     "rule1_edittext_fqn",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.EditText"},
			want:     RoleInput,
		},
		{
			name:     "rule1_autocomplete_simple",
			platform: driver.AndroidTV,
			node:     &driver.RawNode{Class: "AutoCompleteTextView"},
			want:     RoleInput,
		},
		// Rule 2: CheckBox or (Checkable && CheckedTextView) -> checkbox
		{
			name:     "rule2_checkbox",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.CheckBox"},
			want:     RoleCheckbox,
		},
		{
			name:     "rule2_checked_text_view",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.CheckedTextView", Checkable: true},
			want:     RoleCheckbox,
		},
		// Rule 3: RadioButton -> radio
		{
			name:     "rule3_radiobutton",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.RadioButton"},
			want:     RoleRadio,
		},
		// Rule 4: Switch/SwitchCompat/SwitchMaterial/ToggleButton -> switch
		{
			name:     "rule4_switch",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.Switch"},
			want:     RoleSwitch,
		},
		{
			name:     "rule4_switchcompat",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "androidx.appcompat.widget.SwitchCompat"},
			want:     RoleSwitch,
		},
		{
			name:     "rule4_switchmaterial",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "com.google.android.material.switchmaterial.SwitchMaterial"},
			want:     RoleSwitch,
		},
		{
			name:     "rule4_togglebutton",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "ToggleButton"},
			want:     RoleSwitch,
		},
		// Rule 5: Button/ImageButton/MaterialButton/FloatingActionButton -> button
		{
			name:     "rule5_button",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.Button"},
			want:     RoleButton,
		},
		{
			name:     "rule5_imagebutton",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.ImageButton"},
			want:     RoleButton,
		},
		{
			name:     "rule5_materialbutton",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "com.google.android.material.button.MaterialButton"},
			want:     RoleButton,
		},
		{
			name:     "rule5_fab",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "FloatingActionButton"},
			want:     RoleButton,
		},
		// Rule 6: Heading -> heading
		{
			name:     "rule6_heading",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.TextView", Heading: true, Text: "Title"},
			want:     RoleHeading,
		},
		// Rule 7: ListView/RecyclerView/GridView -> list
		{
			name:     "rule7_listview",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.ListView", Scrollable: true},
			want:     RoleList,
		},
		{
			name:     "rule7_recyclerview",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "androidx.recyclerview.widget.RecyclerView"},
			want:     RoleList,
		},
		{
			name:     "rule7_gridview",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "GridView"},
			want:     RoleList,
		},
		// Rule 8: Scrollable -> scroll_container
		{
			name:     "rule8_scrollable",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.ScrollView", Scrollable: true},
			want:     RoleScrollContainer,
		},
		// Rule 9: parentRole == list -> list_item
		{
			name:       "rule9_list_item",
			platform:   driver.Android,
			node:       &driver.RawNode{Class: "android.widget.LinearLayout", Text: "Row 1"},
			parentRole: RoleList,
			want:       RoleListItem,
		},
		// Rule 10: ImageView: clickable -> button, else image
		{
			name:     "rule10_imageview_clickable",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.ImageView", Clickable: true},
			want:     RoleButton,
		},
		{
			name:     "rule10_imageview_non_clickable",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.ImageView"},
			want:     RoleImage,
		},
		// Rule 11: Checkable -> checkbox
		{
			name:     "rule11_checkable",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.view.View", Checkable: true},
			want:     RoleCheckbox,
		},
		// Rule 12: Clickable or LongClickable -> button
		{
			name:     "rule12_clickable",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.FrameLayout", Clickable: true},
			want:     RoleButton,
		},
		{
			name:     "rule12_long_clickable",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.TextView", LongClickable: true, Text: "Copy"},
			want:     RoleButton,
		},
		// Rule 13: Text != "" -> text
		{
			name:     "rule13_text",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.TextView", Text: "Hello"},
			want:     RoleText,
		},
		// Rule 14: otherwise container
		{
			name:     "rule14_container",
			platform: driver.Android,
			node:     &driver.RawNode{Class: "android.widget.FrameLayout"},
			want:     RoleContainer,
		},
		// Other platforms -> unknown
		{
			name:     "ios_button",
			platform: driver.IOS,
			node:     &driver.RawNode{Class: "XCUIElementTypeButton", Clickable: true},
			want:     RoleButton,
		},
		{
			name:     "tizen_button",
			platform: driver.Tizen,
			node:     &driver.RawNode{Class: "button", Clickable: true},
			want:     RoleButton,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := roleFor(tc.platform, tc.node, tc.parentRole)
			if got != tc.want {
				t.Fatalf("roleFor(%q, %+v, %q) = %q, want %q", tc.platform, tc.node, tc.parentRole, got, tc.want)
			}
		})
	}
}

func TestDistillEmptyWrapperReparentingAndGrouping(t *testing.T) {
	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: testViewport(),
		Root: &driver.RawNode{
			Class:      "android.widget.FrameLayout",
			ResourceID: "dev.pinsay.fahis.demo:id/root_group",
			Bounds:     driver.Bounds{0, 0, 1080, 2400},
			Enabled:    true,
			Children: []*driver.RawNode{
				{
					// Empty wrapper with no attributes and no ResourceID: must be pruned.
					Class:   "android.widget.LinearLayout",
					Bounds:  driver.Bounds{0, 0, 1080, 1200},
					Enabled: true,
					Children: []*driver.RawNode{
						{
							Class:      "android.widget.TextView",
							ResourceID: "dev.pinsay.fahis.demo:id/title",
							Text:       "Welcome",
							Bounds:     driver.Bounds{40, 100, 500, 180},
							Enabled:    true,
						},
						{
							Class:      "android.widget.Button",
							ResourceID: "dev.pinsay.fahis.demo:id/go",
							Text:       "Go",
							Clickable:  true,
							Bounds:     driver.Bounds{40, 220, 300, 320},
							Enabled:    true,
						},
					},
				},
			},
		},
	}

	res, err := Distill(obs, Options{})
	if err != nil {
		t.Fatalf("Distill failed: %v", err)
	}
	// Root is kept as a grouping container (ResourceID + at least one kept descendant).
	// Empty LinearLayout wrapper is pruned.
	// Title and Go button are re-parented directly to root (index 0).
	if len(res.Elements) != 3 {
		t.Fatalf("got %d elements, want 3: %+v", len(res.Elements), res.Elements)
	}

	if res.Elements[0].AccessibilityID != "root_group" || res.Elements[0].ParentIndex != -1 {
		t.Fatalf("element 0 = %+v, want root_group with ParentIndex -1", res.Elements[0])
	}
	if res.Elements[1].AccessibilityID != "title" || res.Elements[1].ParentIndex != 0 {
		t.Fatalf("element 1 = %+v, want title with ParentIndex 0", res.Elements[1])
	}
	if res.Elements[2].AccessibilityID != "go" || res.Elements[2].ParentIndex != 0 {
		t.Fatalf("element 2 = %+v, want go with ParentIndex 0", res.Elements[2])
	}
	if res.Elements[1].Identity.SiblingIndex != 0 || res.Elements[2].Identity.SiblingIndex != 1 {
		t.Fatalf("sibling indices = (%d, %d), want (0, 1)", res.Elements[1].Identity.SiblingIndex, res.Elements[2].Identity.SiblingIndex)
	}
	if !slices.Equal(res.Elements[1].Identity.AncestorPath, []string{"container|root_group"}) {
		t.Fatalf("ancestor path = %v, want [container|root_group]", res.Elements[1].Identity.AncestorPath)
	}

	// Assert invariant for every element: ParentIndex < own index and parent is kept (in bounds or -1).
	for i, el := range res.Elements {
		if el.ParentIndex >= i || el.ParentIndex < -1 {
			t.Fatalf("element %d has invalid ParentIndex %d", i, el.ParentIndex)
		}
	}
}

func TestDistillHiddenSubtreePruning(t *testing.T) {
	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: testViewport(),
		Root: &driver.RawNode{
			Class:   "android.widget.FrameLayout",
			Bounds:  driver.Bounds{0, 0, 1080, 2400},
			Enabled: true,
			Children: []*driver.RawNode{
				{
					Class:     "android.widget.Button",
					Text:      "Visible",
					Clickable: true,
					Bounds:    driver.Bounds{10, 10, 200, 100},
					Enabled:   true,
				},
				{
					Class:     "android.widget.LinearLayout",
					Displayed: boolPtr(false),
					Bounds:    driver.Bounds{10, 200, 400, 500},
					Children: []*driver.RawNode{
						{
							Class:     "android.widget.Button",
							Text:      "Hidden 1",
							Clickable: true,
							Bounds:    driver.Bounds{10, 200, 200, 300},
						},
						{
							Class:  "android.widget.TextView",
							Text:   "Hidden 2",
							Bounds: driver.Bounds{10, 310, 200, 400},
						},
					},
				},
			},
		},
	}

	res, err := Distill(obs, Options{})
	if err != nil {
		t.Fatalf("Distill failed: %v", err)
	}
	if len(res.Elements) != 1 || res.Elements[0].Text != "Visible" {
		t.Fatalf("got elements %+v, want only Visible", res.Elements)
	}
	if !slices.Equal(res.Warnings, []string{"hidden_pruned:2"}) {
		t.Fatalf("got warnings %v, want [hidden_pruned:2]", res.Warnings)
	}
}

func TestDistillOffscreenPruning(t *testing.T) {
	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: testViewport(),
		Root: &driver.RawNode{
			Class:   "android.widget.FrameLayout",
			Bounds:  driver.Bounds{0, 0, 1080, 2400},
			Enabled: true,
			Children: []*driver.RawNode{
				{
					Class:     "android.widget.Button",
					Text:      "Onscreen",
					Clickable: true,
					Bounds:    driver.Bounds{10, 10, 200, 100},
					Enabled:   true,
				},
				{
					// Zero area bounds
					Class:     "android.widget.Button",
					Text:      "Zero",
					Clickable: true,
					Bounds:    driver.Bounds{10, 10, 10, 100},
				},
				{
					// Outside viewport
					Class:     "android.widget.Button",
					Text:      "Below",
					Clickable: true,
					Bounds:    driver.Bounds{10, 2400, 200, 2500},
				},
			},
		},
	}

	res, err := Distill(obs, Options{})
	if err != nil {
		t.Fatalf("Distill failed: %v", err)
	}
	if len(res.Elements) != 1 || res.Elements[0].Text != "Onscreen" {
		t.Fatalf("got elements %+v, want only Onscreen", res.Elements)
	}
	if !slices.Equal(res.Warnings, []string{"offscreen_pruned:2"}) {
		t.Fatalf("got warnings %v, want [offscreen_pruned:2]", res.Warnings)
	}
}

func TestDistillSparseTreeWarning(t *testing.T) {
	children := make([]*driver.RawNode, 0, 21)
	for i := 0; i < 20; i++ {
		children = append(children, &driver.RawNode{
			Class:  "android.view.View",
			Bounds: driver.Bounds{0, 0, 1080, 2400},
		})
	}
	children = append(children, &driver.RawNode{
		Class:  "android.widget.TextView",
		Text:   "Only one",
		Bounds: driver.Bounds{0, 0, 200, 100},
	})

	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: testViewport(),
		Root: &driver.RawNode{
			Class:    "android.widget.FrameLayout",
			Bounds:   driver.Bounds{0, 0, 1080, 2400},
			Children: children,
		},
	}

	res, err := Distill(obs, Options{})
	if err != nil {
		t.Fatalf("Distill failed: %v", err)
	}
	if len(res.Elements) != 1 {
		t.Fatalf("got %d elements, want 1", len(res.Elements))
	}
	if !slices.Equal(res.Warnings, []string{"sparse_tree"}) {
		t.Fatalf("got warnings %v, want [sparse_tree]", res.Warnings)
	}
}

func TestDistillArabicTruncationOnRuneBoundary(t *testing.T) {
	// "مرحبا " is 11 bytes (5 Arabic letters * 2 bytes + 1 space byte).
	// Repeat 280 times -> 3080 bytes (> 3000 bytes).
	longArabic := strings.Repeat("مرحبا ", 280)
	if len(longArabic) <= 3000 {
		t.Fatalf("test string length = %d, want > 3000", len(longArabic))
	}

	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: testViewport(),
		Root: &driver.RawNode{
			Class:   "android.widget.TextView",
			Text:    longArabic,
			Bounds:  driver.Bounds{0, 0, 1080, 200},
			Enabled: true,
		},
	}

	res, err := Distill(obs, Options{})
	if err != nil {
		t.Fatalf("Distill failed: %v", err)
	}
	if len(res.Elements) != 1 {
		t.Fatalf("got %d elements, want 1", len(res.Elements))
	}
	el := res.Elements[0]
	if !el.Truncated {
		t.Fatalf("expected Truncated=true")
	}
	if len(el.Text) > defaultMaxFieldBytes {
		t.Fatalf("len(el.Text) = %d, want <= %d", len(el.Text), defaultMaxFieldBytes)
	}
	if !utf8.ValidString(el.Text) {
		t.Fatalf("truncated text is not valid UTF-8")
	}
	if !strings.HasPrefix(longArabic, el.Text) {
		t.Fatalf("truncated text is not a prefix of original")
	}
	// Ensure we cut at the last rune boundary <= 1024 (next rune would exceed 1024).
	_, nextSize := utf8.DecodeRuneInString(longArabic[len(el.Text):])
	if len(el.Text)+nextSize <= defaultMaxFieldBytes {
		t.Fatalf("truncation stopped too early: len=%d, nextRuneSize=%d, max=%d", len(el.Text), nextSize, defaultMaxFieldBytes)
	}
	if el.FullText != longArabic {
		t.Fatalf("FullText does not match original string")
	}
	if el.Identity.Text != longArabic {
		t.Fatalf("Identity.Text does not match original string")
	}
}

func TestDistillErrors(t *testing.T) {
	t.Run("nil_observation", func(t *testing.T) {
		_, err := Distill(nil, Options{})
		if errcode.CodeOf(err) != errcode.DriverError {
			t.Fatalf("got code %q, want %q", errcode.CodeOf(err), errcode.DriverError)
		}
	})

	t.Run("nil_root", func(t *testing.T) {
		_, err := Distill(&driver.RawObservation{}, Options{})
		if errcode.CodeOf(err) != errcode.DriverError {
			t.Fatalf("got code %q, want %q", errcode.CodeOf(err), errcode.DriverError)
		}
	})

	t.Run("exceeds_node_limit", func(t *testing.T) {
		root := &driver.RawNode{Class: "android.widget.FrameLayout", Bounds: driver.Bounds{0, 0, 100, 100}}
		for i := 0; i < 5; i++ {
			root.Children = append(root.Children, &driver.RawNode{Class: "android.view.View", Bounds: driver.Bounds{0, 0, 10, 10}})
		}
		_, err := Distill(&driver.RawObservation{
			Platform: driver.Android,
			Viewport: testViewport(),
			Root:     root,
		}, Options{MaxNodes: 5}) // 6 total nodes > 5
		if errcode.CodeOf(err) != errcode.DriverError {
			t.Fatalf("got code %q, want %q", errcode.CodeOf(err), errcode.DriverError)
		}
	})
}

func TestDistillBidiAndMixedOmittedForSensitive(t *testing.T) {
	mixedBidi := "\u200FOrder طلب 12"
	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: testViewport(),
		Root: &driver.RawNode{
			Class:  "android.widget.FrameLayout",
			Bounds: driver.Bounds{0, 0, 1080, 2400},
			Children: []*driver.RawNode{
				{
					Class:    "android.widget.EditText",
					Editable: true,
					Password: true,
					Text:     mixedBidi,
					Bounds:   driver.Bounds{0, 0, 500, 100},
				},
				{
					Class:  "android.widget.TextView",
					Text:   mixedBidi,
					Bounds: driver.Bounds{0, 120, 500, 220},
				},
			},
		},
	}

	res, err := Distill(obs, Options{})
	if err != nil {
		t.Fatalf("Distill failed: %v", err)
	}
	if len(res.Elements) != 2 {
		t.Fatalf("got %d elements, want 2", len(res.Elements))
	}

	sens := res.Elements[0]
	if !sens.Sensitive || sens.HasBidiControls || sens.MixedScript {
		t.Fatalf("sensitive element should omit bidi/mixed flags: %+v", sens)
	}

	plain := res.Elements[1]
	if plain.Sensitive || !plain.HasBidiControls || !plain.MixedScript {
		t.Fatalf("non-sensitive element should set bidi/mixed flags: %+v", plain)
	}
}

func TestDistillElementFieldsAndActions(t *testing.T) {
	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: testViewport(),
		Root: &driver.RawNode{
			Class:  "android.widget.FrameLayout",
			Bounds: driver.Bounds{0, 0, 1080, 2400},
			Children: []*driver.RawNode{
				{
					Class:           "android.widget.EditText",
					ResourceID:      "dev.pinsay.fahis.demo:id/email",
					Hint:            "Email",
					Bounds:          driver.Bounds{10, 10, 500, 100},
					Enabled:         true,
					Focusable:       true,
					Focused:         boolPtr(true),
					Clickable:       true,
					LongClickable:   true,
					Editable:        true,
					Scrollable:      true,
					Checked:         boolPtr(true), // not Checkable -> must be nil
					LayoutDirection: "rtl",
					Handle:          "h_email",
				},
				{
					Class:           "android.widget.CheckBox",
					ResourceID:      "plain_id",
					Checkable:       true,
					Checked:         boolPtr(true),
					Selected:        boolPtr(false),
					LayoutDirection: "unknown", // must omit both LayoutDirection and DirectionSource
					Bounds:          driver.Bounds{10, 120, 200, 200},
					Enabled:         true,
				},
			},
		},
	}

	res, err := Distill(obs, Options{})
	if err != nil {
		t.Fatalf("Distill failed: %v", err)
	}
	if len(res.Elements) != 2 {
		t.Fatalf("got %d elements, want 2", len(res.Elements))
	}

	e0 := res.Elements[0]
	if e0.AccessibilityID != "email" || e0.ResourceID != "dev.pinsay.fahis.demo:id/email" {
		t.Fatalf("IDs mismatch: %+v", e0)
	}
	if e0.Name != "Email" {
		t.Fatalf("Name = %q, want Email", e0.Name)
	}
	if e0.Checked != nil {
		t.Fatalf("non-checkable node should have nil Checked, got %v", *e0.Checked)
	}
	if e0.Focusable == nil || !*e0.Focusable {
		t.Fatalf("Focusable should be true")
	}
	if e0.Focused == nil || !*e0.Focused {
		t.Fatalf("Focused should be true")
	}
	if e0.LayoutDirection != "rtl" || e0.DirectionSource != "platform" {
		t.Fatalf("direction = (%q, %q), want (rtl, platform)", e0.LayoutDirection, e0.DirectionSource)
	}
	if e0.Handle != "h_email" {
		t.Fatalf("Handle = %q, want h_email", e0.Handle)
	}
	wantActions := []string{"tap", "long_press", "fill", "swipe", "navigate"}
	if !slices.Equal(e0.Actions, wantActions) {
		t.Fatalf("Actions = %v, want %v", e0.Actions, wantActions)
	}

	e1 := res.Elements[1]
	if e1.AccessibilityID != "plain_id" {
		t.Fatalf("AccessibilityID = %q, want plain_id", e1.AccessibilityID)
	}
	if e1.Checked == nil || !*e1.Checked {
		t.Fatalf("Checkable node should keep Checked=true")
	}
	if e1.Selected == nil || *e1.Selected {
		t.Fatalf("Selected should be false")
	}
	if e1.LayoutDirection != "" || e1.DirectionSource != "" {
		t.Fatalf("unknown direction should omit both, got (%q, %q)", e1.LayoutDirection, e1.DirectionSource)
	}
	if e1.Actions == nil || len(e1.Actions) != 0 {
		t.Fatalf("Actions should be empty non-nil slice, got %#v", e1.Actions)
	}
}

func TestDistillKeepsEdgeToEdgeBottomElement(t *testing.T) {
	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: driver.Viewport{Width: 1080, Height: 2400, Unit: "px"},
		Root: &driver.RawNode{
			Class:   "android.widget.FrameLayout",
			Bounds:  driver.Bounds{0, 0, 1080, 2400},
			Enabled: true,
			Children: []*driver.RawNode{
				{
					Class:   "android.widget.TextView",
					Text:    "terms",
					Bounds:  driver.Bounds{42, 2247, 1038, 2295},
					Enabled: true,
				},
			},
		},
	}
	res, err := Distill(obs, Options{})
	if err != nil {
		t.Fatalf("Distill failed: %v", err)
	}
	found := false
	for _, el := range res.Elements {
		if el.Text == "terms" {
			found = true
		}
	}
	if !found {
		t.Fatalf("terms element missing: %+v", res.Elements)
	}
	for _, w := range res.Warnings {
		if strings.HasPrefix(w, "offscreen_pruned") {
			t.Fatalf("unexpected warning %q", w)
		}
	}
}

// T329: TreePath/DrawingPath cover the raw tree, pruned containers included.
func TestDistillTreeAndDrawingPaths(t *testing.T) {
	btn := func(id string, ord int) *driver.RawNode {
		return &driver.RawNode{Class: "android.widget.Button", ResourceID: id, Clickable: true, Enabled: true,
			Bounds: driver.Bounds{0, 0, 100, 100}, DrawingOrder: ord}
	}
	wrap := &driver.RawNode{Class: "android.widget.FrameLayout", Bounds: driver.Bounds{0, 0, 200, 200}, DrawingOrder: 4,
		Children: []*driver.RawNode{btn("a", 1), btn("b", 2)}}
	root := &driver.RawNode{Class: "android.widget.FrameLayout", Bounds: driver.Bounds{0, 0, 200, 200}, Children: []*driver.RawNode{wrap}}
	res, err := Distill(&driver.RawObservation{Platform: driver.Android, Root: root,
		Viewport: driver.Viewport{Width: 200, Height: 200}}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var a, b Element
	for _, e := range res.Elements {
		switch e.ResourceID {
		case "a":
			a = e
		case "b":
			b = e
		}
	}
	if fmt.Sprint(a.TreePath) != "[0 0]" || fmt.Sprint(a.DrawingPath) != "[4 1]" || fmt.Sprint(b.TreePath) != "[0 1]" || fmt.Sprint(b.DrawingPath) != "[4 2]" {
		t.Fatalf("a=%v/%v b=%v/%v", a.TreePath, a.DrawingPath, b.TreePath, b.DrawingPath)
	}
}

// TestDistillKeepsSingleChildIDContainers is the AntennaPod "Add podcast" shape (oss benchmark F6): appbar >
// toolbar > one title. Each id'd container holds exactly one kept element and must stay in the tree, with the
// title's parent chain title -> toolbar -> appbar. An id-less wrapper and an id'd node with nothing kept below it
// are still pruned.
func TestDistillKeepsSingleChildIDContainers(t *testing.T) {
	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: testViewport(),
		Root: &driver.RawNode{
			Class: "android.widget.FrameLayout", Bounds: driver.Bounds{0, 0, 1080, 2400}, Enabled: true,
			Children: []*driver.RawNode{
				{
					Class: "android.widget.LinearLayout", ResourceID: "app:id/appbar",
					Bounds: driver.Bounds{0, 63, 1080, 210}, Enabled: true,
					Children: []*driver.RawNode{{
						Class: "android.view.ViewGroup", ResourceID: "app:id/toolbar",
						Bounds: driver.Bounds{0, 63, 1080, 210}, Enabled: true,
						Children: []*driver.RawNode{{
							Class: "android.widget.TextView", Text: "Add podcast",
							Bounds: driver.Bounds{42, 100, 500, 170}, Enabled: true,
						}},
					}},
				},
				{
					Class: "android.widget.FrameLayout", ResourceID: "app:id/spacer",
					Bounds: driver.Bounds{0, 300, 1080, 400}, Enabled: true,
					Children: []*driver.RawNode{{Class: "android.view.View", Bounds: driver.Bounds{0, 300, 100, 400}, Enabled: true}},
				},
			},
		},
	}
	res, err := Distill(obs, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range res.Elements {
		got = append(got, fmt.Sprintf("%s|%s|%d", e.AccessibilityID, e.Text, e.ParentIndex))
	}
	want := []string{"appbar||-1", "toolbar||0", "|Add podcast|1"}
	if !slices.Equal(got, want) {
		t.Fatalf("elements = %v, want %v", got, want)
	}
	if !slices.Equal(res.Elements[2].Identity.AncestorPath, []string{"container|appbar", "container|toolbar"}) {
		t.Fatalf("ancestor path = %v", res.Elements[2].Identity.AncestorPath)
	}
}

// TestDistillKeepsSingleChildIDContainersAllPlatforms: the one-kept-element rule has no platform condition. An
// iOS identifier wrapper (WDA "Other") and a TV web element with a DOM id, each holding one kept element, stay in
// the tree as the element's parent (review fix1 finding 3).
func TestDistillKeepsSingleChildIDContainersAllPlatforms(t *testing.T) {
	yes := true
	cases := []struct {
		name     string
		platform driver.Platform
		ctx      string // driver.ContextWeb or ""
		wrapper  string // wrapper class
		leaf     string // leaf class
	}{
		{"ios", driver.IOS, "", "Other", "StaticText"},
		{"tizen web", driver.Tizen, driver.ContextWeb, "web:div", "web:span"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			obs := &driver.RawObservation{
				Platform: tc.platform, Context: tc.ctx,
				Viewport: driver.Viewport{Width: 1280, Height: 2400, Unit: "px"},
				Root: &driver.RawNode{Class: tc.wrapper, Enabled: true, Displayed: &yes, Bounds: driver.Bounds{0, 0, 1280, 2400},
					Children: []*driver.RawNode{{
						Class: tc.wrapper, ResourceID: "field_wrap", Enabled: true, Displayed: &yes,
						Bounds: driver.Bounds{0, 100, 1280, 300},
						Children: []*driver.RawNode{{
							Class: tc.leaf, Text: "Welcome", Enabled: true, Displayed: &yes,
							Bounds: driver.Bounds{20, 120, 600, 200},
						}},
					}}},
			}
			res, err := Distill(obs, Options{})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, e := range res.Elements {
				got = append(got, fmt.Sprintf("%s|%s|%d", e.ResourceID, e.Text, e.ParentIndex))
			}
			if want := []string{"field_wrap||-1", "|Welcome|0"}; !slices.Equal(got, want) {
				t.Fatalf("elements = %v, want %v", got, want)
			}
		})
	}
}
