package testspec

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile("../../schemas/test.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("schema.json", doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// TestSchemaAgreesWithParser checks that every valid fixture satisfies schemas/test.v1.schema.json and that
// every fixture the parser rejects for a shape reason (unknown field, missing required, wrong type) does not.
func TestSchemaAgreesWithParser(t *testing.T) {
	schema := compileSchema(t)
	for _, fx := range fixtures {
		if fx.schema == "-" {
			continue
		}
		t.Run(fx.name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(fixtureDir, fx.name+".fahis.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			js, _, err := yamlToJSON(data, fx.name)
			if err != nil {
				t.Fatal(err)
			}
			v, err := jsonschema.UnmarshalJSON(bytes.NewReader(js))
			if err != nil {
				t.Fatal(err)
			}
			verr := schema.Validate(v)
			switch fx.schema {
			case "valid":
				if verr != nil {
					t.Fatalf("schema rejects a valid fixture: %v", verr)
				}
			case "invalid":
				if verr == nil {
					t.Fatal("schema accepts a fixture rejected for its shape")
				}
			}
		})
	}
}

func TestSchemaIsValidJSON(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/test.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(raw) {
		t.Fatal("schema is not valid JSON")
	}
}

// TestSchemaPredicateSelectorMatrix feeds the same predicate/selector YAML to the schema and to Parse: both
// must accept every valid case and reject every invalid one.
func TestSchemaPredicateSelectorMatrix(t *testing.T) {
	schema := compileSchema(t)
	const sel = "{accessibilityId: x}"
	const oth = "{accessibilityId: y}"
	type tc struct {
		name, pred string
		valid      bool
	}
	cases := []tc{}
	add := func(name, pred string, valid bool) { cases = append(cases, tc{name, pred, valid}) }
	noArg := []string{"exists", "absent", "visible", "enabled", "focused", "no_bidi_controls"}
	for _, k := range noArg {
		add(k+"/valid", "{kind: "+k+", selector: "+sel+"}", true)
		add(k+"/irrelevant", "{kind: "+k+", selector: "+sel+", tolerancePx: 1}", false)
		add(k+"/missing-selector", "{kind: "+k+"}", false)
		add(k+"/wrong-expected-type", "{kind: "+k+", selector: "+sel+", expected: 1}", false)
	}
	add("count/valid", "{kind: count, selector: "+sel+", expected: 2}", true)
	add("count/irrelevant", "{kind: count, selector: "+sel+", expected: 2, other: "+oth+"}", false)
	add("count/missing", "{kind: count, selector: "+sel+"}", false)
	add("count/wrong-type", "{kind: count, selector: "+sel+", expected: two}", false)
	add("text/valid", "{kind: text, selector: "+sel+", expected: hi}", true)
	add("text/irrelevant", "{kind: text, selector: "+sel+", expected: hi, tolerancePx: 1}", false)
	add("text/missing", "{kind: text, selector: "+sel+"}", false)
	add("text/wrong-type", "{kind: text, selector: "+sel+", expected: 3}", false)
	add("layout_direction/valid", "{kind: layout_direction, selector: "+sel+", expected: rtl}", true)
	add("layout_direction/irrelevant", "{kind: layout_direction, selector: "+sel+", expected: rtl, match: exact}", false)
	add("layout_direction/missing", "{kind: layout_direction, selector: "+sel+"}", false)
	add("layout_direction/wrong-type", "{kind: layout_direction, selector: "+sel+", expected: 1}", false)
	add("within_bounds/valid", "{kind: within_bounds, selector: "+sel+", other: "+oth+"}", true)
	add("within_bounds/irrelevant", "{kind: within_bounds, selector: "+sel+", other: "+oth+", expected: 1}", false)
	add("within_bounds/missing", "{kind: within_bounds, selector: "+sel+"}", false)
	add("within_bounds/wrong-type", "{kind: within_bounds, selector: "+sel+", other: "+oth+", tolerancePx: big}", false)
	add("relation/valid", "{kind: relation, selector: "+sel+", other: "+oth+", relation: left_of}", true)
	add("relation/irrelevant", "{kind: relation, selector: "+sel+", other: "+oth+", relation: left_of, expected: 1}", false)
	add("relation/missing", "{kind: relation, selector: "+sel+", other: "+oth+"}", false)
	add("relation/wrong-type", "{kind: relation, selector: "+sel+", other: "+oth+", relation: 3}", false)
	add("relation/direction-on-left_of", "{kind: relation, selector: "+sel+", other: "+oth+", relation: left_of, direction: ltr}", false)
	add("aligned_start/valid", "{kind: relation, selector: "+sel+", other: "+oth+", relation: aligned_start, direction: rtl}", true)
	add("aligned_start/missing-direction", "{kind: relation, selector: "+sel+", other: "+oth+", relation: aligned_start}", false)
	add("aligned_start/wrong-type", "{kind: relation, selector: "+sel+", other: "+oth+", relation: aligned_start, direction: 1}", false)
	add("no_overflow/valid", "{kind: no_overflow, selector: "+sel+", tolerancePx: 2}", true)
	add("no_overflow/irrelevant", "{kind: no_overflow, selector: "+sel+", other: "+oth+"}", false)
	add("no_overflow/missing", "{kind: no_overflow}", false)
	add("no_overflow/wrong-type", "{kind: no_overflow, selector: "+sel+", tolerancePx: big}", false)
	add("visual_match/valid", "{kind: visual_match, selector: "+sel+", baseline: home}", true)
	add("visual_match/irrelevant", "{kind: visual_match, selector: "+sel+", baseline: home, tolerancePx: 1}", false)
	add("visual_match/missing", "{kind: visual_match, selector: "+sel+"}", false)
	add("visual_match/wrong-type", "{kind: visual_match, selector: "+sel+", baseline: 3}", false)
	add("selector/state-alone", "{kind: exists, selector: {state: {visible: true}}}", false)
	add("selector/within-alone", "{kind: exists, selector: {within: {role: list}}}", false)
	add("selector/empty-resourceId", `{kind: exists, selector: {resourceId: ""}}`, false)
	add("selector/within-with-role", "{kind: exists, selector: {role: button, within: {role: list}, state: {visible: true}}}", true)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\nsteps:\n  - id: a\n    assert:\n      predicate: " + c.pred + "\n"
			js, _, yerr := yamlToJSON([]byte(doc), "m")
			var serr error
			if yerr == nil {
				v, err := jsonschema.UnmarshalJSON(bytes.NewReader(js))
				if err != nil {
					t.Fatal(err)
				}
				serr = schema.Validate(v)
			} else {
				serr = yerr
			}
			_, perr := Parse([]byte(doc), "m")
			if c.valid && (serr != nil || perr != nil) {
				t.Fatalf("want valid; schema=%v parse=%v", serr, perr)
			}
			if !c.valid && (serr == nil || perr == nil) {
				t.Fatalf("want invalid; schema=%v parse=%v", serr, perr)
			}
		})
	}
}
