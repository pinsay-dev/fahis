package distiller

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Regression tests for REVIEW-p1-core-gpt.md findings 3 and 7.

// chain returns the top and bottom of a parent-child chain of depth visible clickable nodes.
func chain(depth int) (top, bottom *driver.RawNode) {
	for i := 0; i < depth; i++ {
		n := &driver.RawNode{Class: "android.view.View", Clickable: true, Enabled: true, Bounds: driver.Bounds{0, 0, 100, 100}}
		if top == nil {
			top = n
		} else {
			bottom.Children = []*driver.RawNode{n}
		}
		bottom = n
	}
	return top, bottom
}

func distillRoot(root *driver.RawNode) (Result, error) {
	return Distill(&driver.RawObservation{Platform: driver.Android, Viewport: testViewport(), Root: root}, Options{})
}

func wantResourceLimit(t *testing.T, res Result, err error, limit string) {
	t.Helper()
	if errcode.CodeOf(err) != errcode.ResourceLimit {
		t.Fatalf("code = %q (err %v), want %q", errcode.CodeOf(err), err, errcode.ResourceLimit)
	}
	if !strings.Contains(err.Error(), limit) {
		t.Fatalf("error %q does not name the limit %q", err, limit)
	}
	if len(res.Elements) != 0 {
		t.Fatalf("got %d elements, want none (no truncation)", len(res.Elements))
	}
}

func TestDistillDepthLimitRetained(t *testing.T) {
	top, _ := chain(MaxDepth)
	res, err := distillRoot(top)
	if err != nil {
		t.Fatalf("depth %d: %v", MaxDepth, err)
	}
	if len(res.Elements) != MaxDepth || len(res.Elements[MaxDepth-1].Identity.AncestorPath) != MaxDepth-1 {
		t.Fatalf("depth %d: %d elements, deepest path %d", MaxDepth, len(res.Elements), len(res.Elements[len(res.Elements)-1].Identity.AncestorPath))
	}

	top, _ = chain(MaxDepth + 1)
	res, err = distillRoot(top)
	wantResourceLimit(t, res, err, fmt.Sprintf("MaxDepth %d", MaxDepth))
}

func TestDistillDepthLimitPruned(t *testing.T) {
	for _, tc := range []struct {
		name string
		mod  func(n *driver.RawNode)
	}{
		{"hidden", func(n *driver.RawNode) { hidden := false; n.Displayed = &hidden }},
		{"offscreen", func(n *driver.RawNode) { n.Bounds = driver.Bounds{5000, 5000, 5100, 5100} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sub, _ := chain(MaxDepth)
			tc.mod(sub)
			root := &driver.RawNode{Class: "android.widget.FrameLayout", Enabled: true, Bounds: driver.Bounds{0, 0, 1080, 2400},
				Children: []*driver.RawNode{sub}}
			res, err := distillRoot(root)
			wantResourceLimit(t, res, err, fmt.Sprintf("MaxDepth %d", MaxDepth))
		})
	}
}

func TestDistillPathEntriesLimit(t *testing.T) {
	// A chain of 200 kept nodes contributes 0+1+...+199 = 19,900 entries; each kept leaf under it adds 200.
	build := func(leaves int) *driver.RawNode {
		top, bottom := chain(200)
		for i := 0; i < leaves; i++ {
			bottom.Children = append(bottom.Children, &driver.RawNode{Class: "android.widget.TextView", Text: "x",
				Enabled: true, Bounds: driver.Bounds{0, 0, 10, 10}})
		}
		return top
	}
	res, err := distillRoot(build(9900)) // 19,900 + 1,980,000 = 1,999,900
	if err != nil {
		t.Fatalf("under the budget: %v", err)
	}
	if len(res.Elements) != 200+9900 {
		t.Fatalf("got %d elements, want %d", len(res.Elements), 200+9900)
	}
	res, err = distillRoot(build(10100)) // 19,900 + 2,020,000 > MaxPathEntries
	wantResourceLimit(t, res, err, fmt.Sprintf("MaxPathEntries %d", MaxPathEntries))
}

func TestDistillKeepsPrivacyAncestors(t *testing.T) {
	child := func() []*driver.RawNode {
		return []*driver.RawNode{{Class: "android.widget.TextView", Text: "inside", Enabled: true, Bounds: driver.Bounds{0, 0, 100, 100}}}
	}
	cases := []struct {
		name string
		node *driver.RawNode
		ids  []string
	}{
		{"password", &driver.RawNode{Class: "android.widget.FrameLayout", Password: true}, nil},
		{"sensitive_resource_id", &driver.RawNode{Class: "android.widget.FrameLayout", ResourceID: "app:id/private_section"},
			[]string{"app:id/private_section"}},
		{"sensitive_accessibility_id", &driver.RawNode{Class: "android.widget.FrameLayout", ResourceID: "app:id/private_section"},
			[]string{"private_section"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.node.Enabled = true
			tc.node.Bounds = driver.Bounds{0, 0, 1080, 2400}
			tc.node.Children = child()
			res, err := Distill(&driver.RawObservation{Platform: driver.Android, Viewport: testViewport(), Root: tc.node},
				Options{SensitiveIDs: tc.ids})
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Elements) != 2 || res.Elements[1].ParentIndex != 0 {
				t.Fatalf("elements = %+v, want wrapper kept as the child's parent", res.Elements)
			}
		})
	}
	// Without the configured ID an id'd wrapper that holds a kept element is still kept (as a container, not
	// sensitive); with nothing kept below it, it is pruned.
	n := &driver.RawNode{Class: "android.widget.FrameLayout", ResourceID: "app:id/private_section", Enabled: true,
		Bounds: driver.Bounds{0, 0, 1080, 2400}, Children: child()}
	res, err := Distill(&driver.RawObservation{Platform: driver.Android, Viewport: testViewport(), Root: n}, Options{})
	if err != nil || len(res.Elements) != 2 || res.Elements[0].Sensitive {
		t.Fatalf("unconfigured wrapper with a kept child: %+v, err %v; want 2 elements, wrapper not sensitive", res.Elements, err)
	}
	empty := &driver.RawNode{Class: "android.widget.FrameLayout", ResourceID: "app:id/private_section", Enabled: true,
		Bounds:   driver.Bounds{0, 0, 1080, 2400},
		Children: []*driver.RawNode{{Class: "android.view.View", Enabled: true, Bounds: driver.Bounds{0, 0, 100, 100}}}}
	res, err = Distill(&driver.RawObservation{Platform: driver.Android, Viewport: testViewport(), Root: empty}, Options{})
	if err != nil || len(res.Elements) != 0 {
		t.Fatalf("unconfigured wrapper with nothing kept: %d elements, err %v; want 0", len(res.Elements), err)
	}
}
