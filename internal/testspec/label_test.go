package testspec

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func TestLabelSelectorExpandsAndValidates(t *testing.T) {
	doc := t308Head + "variables: {who: x}\nsteps:\n" +
		"  - id: s\n    tap: {target: {selector: {label: {value: \"${who}\"}}}}\n" + t308Assert
	test, err := Parse([]byte(doc), "m")
	if err != nil {
		t.Fatal(err)
	}
	steps, _, err := test.Expand(driver.Android)
	if err != nil {
		t.Fatal(err)
	}
	l := steps[0].Action.Target.Selector.Label
	if l == nil || l.Value != "x" {
		t.Fatalf("label = %+v, want value x", l)
	}
	if err := schemaCheck(t, compileAt(t, ""), []byte(doc), "t"); err != nil {
		t.Fatalf("schema: %v", err)
	}
}

func TestLabelSelectorInheritsDefaultsMatch(t *testing.T) {
	doc := t308Head + "defaults: {match: exact}\nsteps:\n" +
		"  - id: s\n    tap: {target: {selector: {label: {value: x}}}}\n" + t308Assert
	test, err := Parse([]byte(doc), "m")
	if err != nil {
		t.Fatal(err)
	}
	steps, _, err := test.Expand(driver.Android)
	if err != nil {
		t.Fatal(err)
	}
	if l := steps[0].Action.Target.Selector.Label; l == nil || l.Match != "exact" {
		t.Fatalf("label = %+v, want match exact", l)
	}
}
