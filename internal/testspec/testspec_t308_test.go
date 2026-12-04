package testspec

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const t308Head = "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\n"
const t308Assert = "  - id: z\n    assert: {predicate: {kind: exists, selector: {accessibilityId: x}}}\n"

func TestSwipeUntilParse(t *testing.T) {
	doc := t308Head + "defaults: {match: ar}\nvariables: {v: Goal}\ncaptures: [c]\nsteps:\n" +
		"  - id: s\n    swipe:\n      direction: up\n      target: {selector: {accessibilityId: list}}\n      until: {selector: {text: {value: \"${v} ${c}\"}}, fully: false}\n      maxSwipes: 7\n" + t308Assert
	test, err := Parse([]byte(doc), "m")
	if err != nil {
		t.Fatal(err)
	}
	steps, _, err := test.Expand(driver.Android)
	if err != nil {
		t.Fatal(err)
	}
	a := steps[0].Action
	if a.Until == nil || a.Until.Selector.Text.Value != "Goal ${c}" || a.Until.Selector.Text.Match != "ar" ||
		a.Until.Fully == nil || *a.Until.Fully || a.MaxSwipes == nil || *a.MaxSwipes != 7 {
		t.Fatalf("action = %+v until %+v", a, a.Until)
	}
	if !steps[0].Captures {
		t.Fatal("a capture in until does not mark the step")
	}
	x, err := ExpandCaptures(steps[0], map[string]string{"c": "Blue"})
	if err != nil || x.Action.Until.Selector.Text.Value != "Goal Blue" {
		t.Fatalf("expanded = %+v, %v", x.Action.Until, err)
	}
	if steps[0].Action.Until.Selector.Text.Value != "Goal ${c}" {
		t.Fatal("ExpandCaptures changed its input")
	}
}

func TestSwipeUntilParseErrors(t *testing.T) {
	for name, body := range map[string]string{
		"maxSwipes alone":   "  - id: s\n    swipe: {direction: up, maxSwipes: 3}\n",
		"maxSwipes 51":      "  - id: s\n    swipe: {direction: up, until: {selector: {accessibilityId: g}}, maxSwipes: 51}\n",
		"until on tap":      "  - id: s\n    tap: {target: {selector: {accessibilityId: a}}, until: {selector: {accessibilityId: g}}}\n",
		"until no selector": "  - id: s\n    swipe: {direction: up, until: {fully: true}}\n",
		"until ref":         "  - id: s\n    swipe: {direction: up, until: {selector: {accessibilityId: g}}, target: {ref: e1}}\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(t308Head+"steps:\n"+body+t308Assert), "m")
			if errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("err = %v, want INVALID_INPUT", err)
			}
		})
	}
}

// TestSwipeUntilSchema: the schema and the parser agree on shapes. "maxSwipes without until" is the parser's
// rule alone (the schema generator has no dependentRequired).
func TestSwipeUntilSchema(t *testing.T) {
	schema := compileAt(t, "")
	for name, c := range map[string]struct {
		body string
		ok   bool
	}{
		"until":             {"swipe: {direction: up, until: {selector: {accessibilityId: g}}}", true},
		"until full":        {"swipe: {direction: up, until: {selector: {accessibilityId: g}, fully: false}, maxSwipes: 50}", true},
		"maxSwipes 51":      {"swipe: {direction: up, until: {selector: {accessibilityId: g}}, maxSwipes: 51}", false},
		"until no selector": {"swipe: {direction: up, until: {fully: true}}", false},
		"until unknown":     {"swipe: {direction: up, until: {selector: {accessibilityId: g}, bogus: 1}}", false},
	} {
		t.Run(name, func(t *testing.T) {
			doc := t308Head + "steps:\n  - id: s\n    " + c.body + "\n" + t308Assert
			if err := schemaCheck(t, schema, []byte(doc), "t"); (err == nil) != c.ok {
				t.Fatalf("schema err = %v, want ok=%v", err, c.ok)
			}
			if _, err := Parse([]byte(doc), "m"); (err == nil) != c.ok {
				t.Fatalf("parser err = %v, want ok=%v", err, c.ok)
			}
		})
	}
}
