package testspec

import (
	"fmt"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const measureHead = "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\ncaptures: [c]\nsteps:\n"

const measureAssert = "  - id: ok\n    assert: {predicate: {kind: exists, selector: {accessibilityId: x}}}\n"

// parseMeasure parses steps followed by one plain assert, so that a validated test passes static validation.
func parseMeasure(steps string) (*Test, error) {
	return Parse([]byte(measureHead+steps+measureAssert), "m")
}

func TestMeasureParsesPlanExamples(t *testing.T) {
	tst, err := parseMeasure("  - id: move-speed\n    measure_response: {keys: [RIGHT, LEFT], presses: 10, cpuSlowdown: 4, limitMs: 100, in: {resourceId: grid}}\n" +
		"  - id: home-layers\n    measure_layers: {maxLayers: 40}\n")
	if err != nil {
		t.Fatal(err)
	}
	r := tst.Steps[0].Response
	if r == nil || len(r.Keys) != 2 || r.Keys[0] != "RIGHT" || r.Presses != 10 || r.CPUSlowdown != 4 || r.LimitMs != 100 || r.In == nil || r.In.ResourceID != "grid" {
		t.Fatalf("response = %+v", r)
	}
	if l := tst.Steps[1].Layers; l == nil || l.MaxLayers != 40 {
		t.Fatalf("layers = %+v", l)
	}
	steps, _, err := tst.Expand(driver.Android)
	if err != nil || steps[0].Response == nil || steps[1].Layers == nil {
		t.Fatalf("expand: %v", err)
	}
}

func TestMeasureDefaultsAndEmptyLayers(t *testing.T) {
	tst, err := parseMeasure("  - id: a\n    measure_response: {keys: [DOWN]}\n  - id: b\n    measure_layers: {}\n")
	if err != nil {
		t.Fatal(err)
	}
	r := tst.Steps[0].Response
	if r.Presses != DefaultPresses || r.CPUSlowdown != 1 || r.LimitMs != 0 || r.In != nil {
		t.Fatalf("defaults = %+v", r)
	}
	if tst.Steps[1].Layers.MaxLayers != 0 {
		t.Fatalf("layers = %+v", tst.Steps[1].Layers)
	}
}

func TestMeasureBounds(t *testing.T) {
	cases := []struct {
		field string
		value int
		ok    bool
	}{
		{"presses", MinPresses - 1, false}, {"presses", MinPresses, true}, {"presses", MaxPresses, true}, {"presses", MaxPresses + 1, false}, {"presses", 0, false},
		{"cpuSlowdown", 0, false}, {"cpuSlowdown", 1, true}, {"cpuSlowdown", MaxCPUSlowdown, true}, {"cpuSlowdown", MaxCPUSlowdown + 1, false},
		{"limitMs", 0, false}, {"limitMs", MinLimitMs - 1, false}, {"limitMs", MinLimitMs, true}, {"limitMs", MaxLimitMs, true}, {"limitMs", MaxLimitMs + 1, false},
	}
	for _, c := range cases {
		_, err := parseMeasure(fmt.Sprintf("  - id: a\n    measure_response: {keys: [UP], %s: %d}\n", c.field, c.value))
		if c.ok != (err == nil) {
			t.Errorf("%s=%d: err = %v", c.field, c.value, err)
		}
		if err != nil && (errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "measure_response."+c.field)) {
			t.Errorf("%s=%d: message %v", c.field, c.value, err)
		}
	}
	for _, c := range []struct {
		v  int
		ok bool
	}{{0, false}, {1, true}, {MaxMaxLayers, true}, {MaxMaxLayers + 1, false}, {-1, false}} {
		_, err := parseMeasure(fmt.Sprintf("  - id: a\n    measure_layers: {maxLayers: %d}\n", c.v))
		if c.ok != (err == nil) {
			t.Errorf("maxLayers=%d: err = %v", c.v, err)
		}
		if err != nil && errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("maxLayers=%d: code %v", c.v, err)
		}
	}
}

func TestMeasureLowLimitMessage(t *testing.T) {
	_, err := parseMeasure("  - id: a\n    measure_response: {keys: [UP], limitMs: 16}\n")
	want := "measure_response.limitMs must be 50 to 2000 (got 16): one frame is about 17 ms, so a lower limit fails at random"
	if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), `step "a": `) {
		t.Fatalf("err = %v", err)
	}
}

func TestMeasureKeys(t *testing.T) {
	for name, keys := range map[string]string{
		"duplicate": "[UP, UP]", "unknown": "[SIDEWAYS]", "empty": "[]", "five": "[UP, DOWN, LEFT, RIGHT, SELECT]", "home": "[HOME]",
		"lowercase": "[up]",
	} {
		_, err := parseMeasure("  - id: a\n    measure_response: {keys: " + keys + "}\n")
		if err == nil || errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "measure_response.keys") && name != "home" {
			t.Errorf("%s: err = %v", name, err)
		}
		if name == "home" && (err == nil || !strings.Contains(err.Error(), "measure_response cannot press HOME on a TV web target")) {
			t.Errorf("home: err = %v", err)
		}
	}
	if _, err := parseMeasure("  - id: a\n    measure_response: {}\n"); err == nil || !strings.Contains(err.Error(), "measure_response.keys") {
		t.Errorf("missing keys: %v", err)
	}
	if _, err := parseMeasure("  - id: a\n    measure_response: {keys: [UP, DOWN, LEFT, RIGHT]}\n"); err != nil {
		t.Errorf("four keys: %v", err)
	}
}

func TestMeasureShapeRefusals(t *testing.T) {
	for name, y := range map[string]string{
		"unknown field":      "  - id: a\n    measure_response: {keys: [UP], speed: 1}\n",
		"unknown layers":     "  - id: a\n    measure_layers: {max: 1}\n",
		"ref in":             "  - id: a\n    measure_response: {keys: [UP], in: {ref: e1}}\n",
		"empty in":           "  - id: a\n    measure_response: {keys: [UP], in: {}}\n",
		"two kinds":          "  - id: a\n    measure_layers: {}\n    tap: {target: {selector: {accessibilityId: x}}}\n",
		"skipIfAbsent resp":  "  - id: a\n    measure_response: {keys: [UP]}\n    skipIfAbsent: true\n",
		"skipIfAbsent layer": "  - id: a\n    measure_layers: {}\n    skipIfAbsent: true\n",
		"fractional":         "  - id: a\n    measure_response: {keys: [UP], presses: 5.5}\n",
	} {
		if _, err := parseMeasure(y); err == nil || errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	for _, k := range []string{"measure_response: {keys: [UP]}", "measure_layers: {}"} {
		doc := measureHead + measureAssert + "finally:\n  - id: f\n    " + k + "\n"
		if _, err := Parse([]byte(doc), "m"); err == nil || !strings.Contains(err.Error(), "only terminate and press_dpad") {
			t.Errorf("finally %s: %v", k, err)
		}
	}
}

func TestMeasureInExpandsAndInherits(t *testing.T) {
	doc := strings.Replace(measureHead, "captures: [c]\n", "captures: [c]\nvariables: {v: Grid}\n", 1) +
		"  - id: a\n    measure_response: {keys: [UP], in: {text: {value: \"${c}\"}}}\n" +
		"  - id: b\n    measure_response: {keys: [UP], in: {text: {value: \"${v}\"}}}\n" +
		measureAssert
	tst, err := Parse([]byte(doc), "m")
	if err != nil {
		t.Fatal(err)
	}
	steps, _, err := tst.Expand(driver.Android)
	if err != nil {
		t.Fatal(err)
	}
	if !steps[0].Captures || steps[1].Captures {
		t.Fatalf("Captures = %v %v", steps[0].Captures, steps[1].Captures)
	}
	if steps[1].Response.In.Text.Value != "Grid" {
		t.Fatalf("variable not expanded: %+v", steps[1].Response.In)
	}
	got, err := ExpandCaptures(steps[0], map[string]string{"c": "Blue"})
	if err != nil || got.Response.In.Text.Value != "Blue" || got.Captures || got.Response.Keys[0] != "UP" {
		t.Fatalf("%+v %v", got.Response, err)
	}
	if steps[0].Response.In.Text.Value != "${c}" || tst.Steps[0].Response.In.Text.Value != "${c}" || tst.Steps[1].Response.In.Text.Value != "${v}" {
		t.Fatal("Expand or ExpandCaptures changed its input")
	}
	if _, err := ExpandCaptures(steps[0], map[string]string{}); err == nil || !strings.Contains(err.Error(), "capture ${c} is not set yet") {
		t.Fatalf("err = %v", err)
	}
	bad := strings.Replace(doc, "${v}", "${nope}", 1)
	tst, err = Parse([]byte(bad), "m")
	if err == nil {
		_, _, err = tst.Expand(driver.Android)
	}
	if err == nil || errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("unknown variable: %v", err)
	}
}

func TestMeasureInheritsMatchProfile(t *testing.T) {
	tst, err := parseMeasure("  - id: a\n    measure_response: {keys: [UP], in: {text: {value: x}}}\n")
	if err != nil {
		t.Fatal(err)
	}
	if tst.Steps[0].Response.In.Text.Match != "" {
		t.Fatalf("match = %q before the project profile", tst.Steps[0].Response.In.Text.Match)
	}
	tst.ApplyProjectMatch(arabic.ARSearch)
	if tst.Steps[0].Response.In.Text.Match == "" {
		t.Fatal("in did not inherit the project match profile")
	}
}

func TestMeasureCountsAsRequiredAssertion(t *testing.T) {
	// A validated test must pass static validation, so Parse itself reports a missing required assertion.
	has := func(steps string) bool {
		_, err := Parse([]byte(measureHead+steps), "m")
		if err != nil && !strings.Contains(err.Error(), "no required assertion") {
			t.Fatal(err)
		}
		return err == nil
	}
	if !has("  - id: a\n    measure_response: {keys: [UP], limitMs: 100}\n") {
		t.Error("limitMs must count")
	}
	if !has("  - id: a\n    measure_layers: {maxLayers: 5}\n") {
		t.Error("maxLayers must count")
	}
	if has("  - id: a\n    measure_response: {keys: [UP]}\n") {
		t.Error("no limit must not count")
	}
	if has("  - id: a\n    measure_layers: {}\n") {
		t.Error("no max must not count")
	}
	if has("  - id: a\n    optional: true\n    measure_response: {keys: [UP], limitMs: 100}\n") {
		t.Error("optional must not count")
	}
	if has("  - id: a\n    optional: true\n    measure_layers: {maxLayers: 5}\n") {
		t.Error("optional must not count")
	}
	if !has("  - id: f\n    run_flow:\n      steps:\n        - id: a\n          measure_response: {keys: [UP], limitMs: 100}\n") {
		t.Error("inside run_flow must count")
	}
	if has("  - id: f\n    repeat:\n      times: 2\n      steps:\n        - id: a\n          measure_response: {keys: [UP], limitMs: 100}\n") {
		t.Error("inside repeat must not count")
	}
}

func TestMeasureSchemaAgreesWithParser(t *testing.T) {
	schema := compileAt(t, "")
	for _, c := range []struct {
		name, step string
		ok         bool
	}{
		{"plan example", "measure_response: {keys: [RIGHT, LEFT], presses: 10, cpuSlowdown: 4, limitMs: 100, in: {resourceId: grid}}", true},
		{"layers", "measure_layers: {maxLayers: 40}", true},
		{"empty layers", "measure_layers: {}", true},
		{"presses low", "measure_response: {keys: [UP], presses: 4}", false},
		{"presses high", "measure_response: {keys: [UP], presses: 51}", false},
		{"cpu high", "measure_response: {keys: [UP], cpuSlowdown: 11}", false},
		{"limit low", "measure_response: {keys: [UP], limitMs: 49}", false},
		{"limit high", "measure_response: {keys: [UP], limitMs: 2001}", false},
		{"layers zero", "measure_layers: {maxLayers: 0}", false},
		{"layers high", "measure_layers: {maxLayers: 10001}", false},
		{"duplicate keys", "measure_response: {keys: [UP, UP]}", false},
		{"five keys", "measure_response: {keys: [UP, DOWN, LEFT, RIGHT, SELECT]}", false},
		{"empty keys", "measure_response: {keys: []}", false},
		{"home", "measure_response: {keys: [HOME]}", false},
		{"unknown field", "measure_response: {keys: [UP], speed: 1}", false},
		{"skipIfAbsent", "measure_layers: {}\n    skipIfAbsent: true", false},
	} {
		doc := measureHead + measureAssert + "  - id: m\n    " + c.step + "\n"
		err := schemaCheck(t, schema, []byte(doc), "m")
		if c.ok != (err == nil) {
			t.Errorf("%s: schema err = %v", c.name, err)
		}
		_, perr := Parse([]byte(doc), "m")
		if c.ok != (perr == nil) {
			t.Errorf("%s: parser err = %v", c.name, perr)
		}
	}
}

func TestMeasureKeyboardKeys(t *testing.T) {
	tst, err := parseMeasure("  - id: a\n    measure_response: {keys: [IME_DONE, IME_CANCEL]}\n")
	if err != nil {
		t.Fatal(err)
	}
	if r := tst.Steps[0].Response; r == nil || len(r.Keys) != 2 || r.Keys[0] != "IME_DONE" || r.Keys[1] != "IME_CANCEL" {
		t.Fatalf("response = %+v", r)
	}
}
