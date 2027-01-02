package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// A --var declared only by tests the --tag leaves out changes nothing in the run: it is refused, like a --var that no
// test declares. One that a kept test declares still works.
func TestVarOnlyDeclaredByTestsTheTagLeavesOut(t *testing.T) {
	dir := t.TempDir()
	kept := writeTest(t, dir, "a.fahis.yaml", "tags: [smoke]\n", assertTitle)
	left := writeTest(t, dir, "b.fahis.yaml", "tags: [regression]\nvariables:\n  who: declared\n",
		strings.Replace(fillVar, "accessibilityId: go", "accessibilityId: field", 1))
	files := []string{kept, left}

	op := newOpener(staticScene(titleNode, goNode))
	o := testOptions(op)
	o.Tags, o.Vars = []string{"smoke"}, map[string]string{"who": "override"}
	_, err := Run(context.Background(), files, o)
	if codeOf(err) != errcode.InvalidInput || !contains(err.Error(), "--var who: no selected test declares it") {
		t.Fatalf("err = %v, want INVALID_INPUT naming --var who", err)
	}
	if op.openCount() != 0 {
		t.Fatal("a device was opened")
	}

	// The tags keep a test that declares it, beside one that does not: the run goes on with the value.
	for _, tags := range [][]string{{"regression"}, {"smoke", "regression"}} {
		field := node{id: "field", class: "android.widget.EditText", bounds: driver.Bounds{80, 300, 1000, 400}}
		op = newOpener(staticScene(titleNode, field))
		o = testOptions(op)
		o.Tags, o.Vars = tags, map[string]string{"who": "override"}
		if _, err := Run(context.Background(), files, o); err != nil {
			t.Fatalf("tags %v: %v", tags, err)
		}
		var typed []string
		for _, d := range op.drivers {
			for _, ra := range d.executed {
				if ra.Text != "" {
					typed = append(typed, ra.Text)
				}
			}
		}
		if len(typed) != 1 || typed[0] != "override" {
			t.Fatalf("tags %v: typed %q, want the --var value once", tags, typed)
		}
	}
}
