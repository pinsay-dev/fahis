package testspec

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// compileAt compiles a location of the test schema ("" = the whole document, "#/$defs/flowFile" = flow files).
func compileAt(t *testing.T, loc string) *jsonschema.Schema {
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
	s, err := c.Compile("schema.json" + loc)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func schemaCheck(t *testing.T, s *jsonschema.Schema, yaml []byte, name string) error {
	t.Helper()
	js, _, err := yamlToJSON(yaml, name)
	if err != nil {
		return err
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(js))
	if err != nil {
		t.Fatal(err)
	}
	return s.Validate(v)
}

// TestSchemaAcceptsEveryParsedTestFile validates every test file under tests/ and every testdata folder that
// the Go parser accepts, and every flow file such a test calls, against the schema.
func TestSchemaAcceptsEveryParsedTestFile(t *testing.T) {
	testSchema, flowSchema := compileAt(t, ""), compileAt(t, "#/$defs/flowFile")
	root := "../.."
	tests, flows := 0, 0
	err := filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if de.IsDir() {
			switch de.Name() {
			case ".git", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		slash := filepath.ToSlash(p)
		inScope := strings.Contains(slash, "/tests/") || strings.Contains(slash, "/testdata/")
		if !inScope || !(strings.HasSuffix(p, ".fahis.yaml") || strings.HasSuffix(p, ".fahis.yml")) {
			return nil
		}
		tst, perr := ParseFile(p, "")
		if perr != nil {
			return nil // the parser rejects it: not a valid example
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		tests++
		if verr := schemaCheck(t, testSchema, data, p); verr != nil {
			t.Errorf("%s: parser accepts, schema rejects: %v", p, verr)
		}
		walkFlowFiles(tst.Steps, func(rel string) {
			fp := filepath.Join(tst.Root, filepath.FromSlash(rel))
			fd, ferr := os.ReadFile(fp)
			if ferr != nil {
				t.Errorf("%s: %v", fp, ferr)
				return
			}
			flows++
			if verr := schemaCheck(t, flowSchema, fd, fp); verr != nil {
				t.Errorf("%s: parser accepts, flow schema rejects: %v", fp, verr)
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if tests == 0 || flows == 0 {
		t.Fatalf("walked %d test files and %d flow files: the walk found nothing to check", tests, flows)
	}
}

func walkFlowFiles(steps []Step, fn func(rel string)) {
	for _, s := range steps {
		if s.Block == nil {
			continue
		}
		if s.Block.FlowFile != "" {
			fn(s.Block.FlowFile)
		}
		walkFlowFiles(s.Block.Steps, fn)
	}
}

// TestSchemaControlFlowMatrix feeds the same step YAML to the schema and to Parse: both accept the valid
// cases and reject the invalid ones.
func TestSchemaControlFlowMatrix(t *testing.T) {
	schema := compileAt(t, "")
	const sel = "{accessibilityId: x}"
	const tap = "{id: k, tap: {target: {selector: " + sel + "}}}"
	type tc struct {
		name, step string
		valid      bool
	}
	cases := []tc{
		{"run_flow/inline", "id: a\n    run_flow: {steps: [" + tap + "]}", true},
		{"run_flow/when-visible", "id: a\n    run_flow: {when: {visible: " + sel + "}, steps: [" + tap + "]}", true},
		{"run_flow/when-absent", "id: a\n    run_flow: {when: {absent: " + sel + "}, steps: [" + tap + "]}", true},
		{"run_flow/when-platform", "id: a\n    run_flow: {when: {platform: [android]}, steps: [" + tap + "]}", true},
		{"run_flow/when-two", "id: a\n    run_flow: {when: {visible: " + sel + ", absent: " + sel + "}, steps: [" + tap + "]}", false},
		{"run_flow/when-empty", "id: a\n    run_flow: {when: {}, steps: [" + tap + "]}", false},
		{"run_flow/when-empty-platform", "id: a\n    run_flow: {when: {platform: []}, steps: [" + tap + "]}", false},
		{"run_flow/both", "id: a\n    run_flow: {file: f.fahis-flow.yaml, steps: [" + tap + "]}", false},
		{"run_flow/neither", "id: a\n    run_flow: {}", false},
		{"run_flow/params-with-steps", "id: a\n    run_flow: {params: {x: y}, steps: [" + tap + "]}", false},
		{"run_flow/empty-steps", "id: a\n    run_flow: {steps: []}", false},
		{"run_flow/unknown-key", "id: a\n    run_flow: {steps: [" + tap + "], times: 2}", false},
		{"run_flow/nested", "id: a\n    run_flow: {steps: [{id: b, repeat: {times: 2, steps: [" + tap + "]}}]}", true},
		{"repeat/valid", "id: a\n    repeat: {times: 3, steps: [" + tap + "]}", true},
		{"repeat/while", "id: a\n    repeat: {times: 3, while: {kind: absent, selector: " + sel + "}, steps: [" + tap + "]}", true},
		{"repeat/times-100", "id: a\n    repeat: {times: 100, steps: [" + tap + "]}", true},
		{"repeat/times-0", "id: a\n    repeat: {times: 0, steps: [" + tap + "]}", false},
		{"repeat/times-101", "id: a\n    repeat: {times: 101, steps: [" + tap + "]}", false},
		{"repeat/no-times", "id: a\n    repeat: {steps: [" + tap + "]}", false},
		{"repeat/no-steps", "id: a\n    repeat: {times: 2}", false},
		{"repeat/bad-while", "id: a\n    repeat: {times: 2, while: {kind: exists}, steps: [" + tap + "]}", false},
		{"skipIfAbsent/tap", "id: a\n    tap: {target: {selector: " + sel + "}}\n    skipIfAbsent: true", true},
		{"skipIfAbsent/tap-timeout", "id: a\n    tap: {target: {selector: " + sel + "}}\n    skipIfAbsent: true\n    absentTimeoutMs: 120000", true},
		{"skipIfAbsent/timeout-too-big", "id: a\n    tap: {target: {selector: " + sel + "}}\n    skipIfAbsent: true\n    absentTimeoutMs: 120001", false},
		{"skipIfAbsent/timeout-negative", "id: a\n    tap: {target: {selector: " + sel + "}}\n    skipIfAbsent: true\n    absentTimeoutMs: -1", false},
		{"skipIfAbsent/timeout-without", "id: a\n    tap: {target: {selector: " + sel + "}}\n    absentTimeoutMs: 100", false},
		{"skipIfAbsent/timeout-with-false", "id: a\n    tap: {target: {selector: " + sel + "}}\n    skipIfAbsent: false\n    absentTimeoutMs: 100", false},
		{"skipIfAbsent/long_press", "id: a\n    long_press: {target: {selector: " + sel + "}}\n    skipIfAbsent: true", true},
		{"skipIfAbsent/fill", "id: a\n    fill: {target: {selector: " + sel + "}, text: hi}\n    skipIfAbsent: true", true},
		{"skipIfAbsent/erase_text", "id: a\n    erase_text: {target: {selector: " + sel + "}}\n    skipIfAbsent: true", true},
		{"skipIfAbsent/swipe-target", "id: a\n    swipe: {target: {selector: " + sel + "}, direction: up}\n    skipIfAbsent: true", true},
		{"skipIfAbsent/swipe-no-target", "id: a\n    swipe: {direction: up}\n    skipIfAbsent: true", false},
		{"skipIfAbsent/swipe-no-target-false", "id: a\n    swipe: {direction: up}", true},
		{"skipIfAbsent/wait", "id: a\n    wait: {predicate: {kind: exists, selector: " + sel + "}}\n    skipIfAbsent: true", true},
		{"skipIfAbsent/wait-timeout", "id: a\n    wait: {predicate: {kind: exists, selector: " + sel + "}}\n    skipIfAbsent: true\n    absentTimeoutMs: 100", false},
		{"skipIfAbsent/assert", "id: a\n    assert: {predicate: {kind: exists, selector: " + sel + "}}\n    skipIfAbsent: true", false},
		{"copy_text/text", "id: a\n    copy_text: {target: {selector: " + sel + "}, from: text, into: c}", true},
		{"copy_text/name", "id: a\n    copy_text: {target: {selector: " + sel + "}, from: name, into: c}", true},
		{"copy_text/skip", "id: a\n    copy_text: {target: {selector: " + sel + "}, from: text, into: c}\n    skipIfAbsent: true\n    absentTimeoutMs: 10", true},
		{"copy_text/bad-from", "id: a\n    copy_text: {target: {selector: " + sel + "}, from: value, into: c}", false},
		{"copy_text/no-into", "id: a\n    copy_text: {target: {selector: " + sel + "}, from: text}", false},
		{"copy_text/no-target", "id: a\n    copy_text: {from: text, into: c}", false},
		{"press_dpad/color-key", "id: a\n    press_dpad: {key: YELLOW}", true},
		{"press_dpad/unknown-color", "id: a\n    press_dpad: {key: PURPLE}", false},
		{"two-keys", "id: a\n    tap: {target: {selector: " + sel + "}}\n    repeat: {times: 2, steps: [" + tap + "]}", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\ncaptures: [c]\nsteps:\n  - " + c.step +
				"\n  - id: z\n    assert: {predicate: {kind: exists, selector: " + sel + "}}\n"
			serr := schemaCheck(t, schema, []byte(doc), "m")
			_, perr := Parse([]byte(doc), "m")
			if c.valid && (serr != nil || perr != nil) {
				t.Fatalf("want valid; schema=%v parse=%v", serr, perr)
			}
			if !c.valid && (serr == nil || perr == nil) {
				t.Fatalf("want invalid; schema=%v parse=%v", serr, perr)
			}
		})
	}
	t.Run("blocks and copy_text are not allowed in finally", func(t *testing.T) {
		for _, step := range []string{
			"id: f\n    repeat: {times: 2, steps: [{id: k, press_dpad: {key: up}}]}",
			"id: f\n    run_flow: {steps: [{id: k, press_dpad: {key: up}}]}",
			"id: f\n    copy_text: {target: {selector: " + sel + "}, from: text, into: c}",
		} {
			doc := "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\ncaptures: [c]\nsteps:\n  - id: z\n    assert: {predicate: {kind: exists, selector: " + sel + "}}\nfinally:\n  - " + step + "\n"
			serr := schemaCheck(t, schema, []byte(doc), "m")
			_, perr := Parse([]byte(doc), "m")
			if serr == nil || perr == nil {
				t.Fatalf("want invalid; schema=%v parse=%v\n%s", serr, perr, step)
			}
		}
	})
	t.Run("captures", func(t *testing.T) {
		base := "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\n"
		step := "steps:\n  - id: z\n    assert: {predicate: {kind: exists, selector: " + sel + "}}\n"
		for doc, valid := range map[string]bool{
			base + "captures: [a, b]\n" + step: true,
			base + "captures: [a, a]\n" + step: false,
			base + "captures: [1a]\n" + step:   false,
			base + "captures: a\n" + step:      false,
		} {
			serr := schemaCheck(t, schema, []byte(doc), "m")
			_, perr := Parse([]byte(doc), "m")
			if valid != (serr == nil) || valid != (perr == nil) {
				t.Fatalf("valid=%v schema=%v parse=%v\n%s", valid, serr, perr, doc)
			}
		}
	})
}

// TestFlowFileSchemaMatrix checks the flow file schema against what the parser demands of a flow file.
func TestFlowFileSchemaMatrix(t *testing.T) {
	schema := compileAt(t, "#/$defs/flowFile")
	const step = "steps:\n  - id: k\n    tap: {target: {selector: {accessibilityId: x}}}\n"
	for name, c := range map[string]struct {
		doc   string
		valid bool
	}{
		"minimal":        {"schemaVersion: 1\nkind: flow\nname: login\n" + step, true},
		"params":         {"schemaVersion: 1\nkind: flow\nname: login\nparams:\n  user: {}\n  pass: {default: x}\n" + step, true},
		"wrong kind":     {"schemaVersion: 1\nkind: test\nname: login\n" + step, false},
		"no kind":        {"schemaVersion: 1\nname: login\n" + step, false},
		"wrong version":  {"schemaVersion: 2\nkind: flow\nname: login\n" + step, false},
		"no name":        {"schemaVersion: 1\nkind: flow\n" + step, false},
		"blank name":     {"schemaVersion: 1\nkind: flow\nname: \" \"\n" + step, false},
		"no steps":       {"schemaVersion: 1\nkind: flow\nname: login\n", false},
		"empty steps":    {"schemaVersion: 1\nkind: flow\nname: login\nsteps: []\n", false},
		"bad param name": {"schemaVersion: 1\nkind: flow\nname: login\nparams:\n  1x: {}\n" + step, false},
		"param app":      {"schemaVersion: 1\nkind: flow\nname: login\nparams:\n  app: {}\n" + step, false},
		"param default":  {"schemaVersion: 1\nkind: flow\nname: login\nparams:\n  x: {default: 1}\n" + step, false},
		"param extra":    {"schemaVersion: 1\nkind: flow\nname: login\nparams:\n  x: {required: true}\n" + step, false},
		"extra key":      {"schemaVersion: 1\nkind: flow\nname: login\nplatforms: [android]\n" + step, false},
		"nested block":   {"schemaVersion: 1\nkind: flow\nname: login\nsteps:\n  - id: r\n    repeat: {times: 2, steps: [{id: k, tap: {target: {selector: {accessibilityId: x}}}}]}\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			if err := schemaCheck(t, schema, []byte(c.doc), "flow"); (err == nil) != c.valid {
				t.Fatalf("valid=%v, schema error: %v", c.valid, err)
			}
		})
	}
}
