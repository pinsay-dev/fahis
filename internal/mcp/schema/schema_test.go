package schema

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	sel  = `{"role":"button"}`
	tgt  = `{"selector":{"role":"button"}}`
	pred = `{"kind":"exists","selector":{"role":"button"}}`
)

// TestFillTextIsDescribed: a client reads what text is, and that secretEnv is the other choice, from the schema itself.
func TestFillTextIsDescribed(t *testing.T) {
	raw, err := Defs()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Defs struct {
			Action struct {
				OneOf []struct {
					Properties map[string]struct {
						Const       string `json:"const"`
						Description string `json:"description"`
					} `json:"properties"`
				} `json:"oneOf"`
			} `json:"Action"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, a := range doc.Defs.Action.OneOf {
		if a.Properties["op"].Const == "fill" {
			if d := a.Properties["text"].Description; !strings.Contains(d, "secretEnv") {
				t.Fatalf("description of fill text = %q", d)
			}
			return
		}
	}
	t.Fatal("no fill action in the schema")
}

func TestToolNames(t *testing.T) {
	want := []string{"start_session", "get_screen", "get_screen_diff", "execute_batch", "press_dpad", "wait_for",
		"assert_state", "get_focused_element", "capture_screenshot", "save_test", "end_session", "get_docs"}
	b, err := specFS.ReadFile("spec/tools.json")
	if err != nil {
		t.Fatal(err)
	}
	var raws []struct{ Name string }
	if err := json.Unmarshal(b, &raws); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range raws {
		got = append(got, r.Name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tool names = %v, want %v", got, want)
	}
	tools, err := Tools()
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, tl := range tools {
		got = append(got, tl.Name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Tools() names = %v, want %v", got, want)
	}
}

// specBlock returns the idx-th ```json fence after the first line starting with heading.
func specBlock(t *testing.T, lines []string, heading string, idx int) []byte {
	t.Helper()
	i := -1
	for k, l := range lines {
		if strings.HasPrefix(l, heading) {
			i = k
			break
		}
	}
	if i < 0 {
		t.Fatalf("heading %q not found in SPEC.md", heading)
	}
	n := -1
	for k := i; k < len(lines); k++ {
		if lines[k] != "```json" {
			continue
		}
		n++
		j := k + 1
		for lines[j] != "```" {
			j++
		}
		if n == idx {
			return []byte(strings.Join(lines[k+1:j], "\n"))
		}
		k = j
	}
	t.Fatalf("no json block %d after %q", idx, heading)
	return nil
}

func TestSpecCopiesMatchSPEC(t *testing.T) {
	raw, err := os.ReadFile("../../../SPEC.md")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	cases := []struct {
		file, heading string
		idx           int
	}{
		{"defs.json", "### 10.1", 0},
		{"envelope_ok.json", "### 10.2", 0},
		{"envelope_error.json", "### 10.2", 1},
		{"tools.json", "### 10.3", 0},
	}
	for _, c := range cases {
		var want, got any
		if err := json.Unmarshal(specBlock(t, lines, c.heading, c.idx), &want); err != nil {
			t.Fatalf("%s: SPEC block: %v", c.file, err)
		}
		b, err := specFS.ReadFile("spec/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if !reflect.DeepEqual(want, got) {
			t.Errorf("spec/%s differs from SPEC.md %s", c.file, c.heading)
		}
	}
}

// handWritten lists committed schemas that other packages own and test (not emitted by Generate).
var handWritten = map[string]bool{
	"test.v1.schema.json":   true, // internal/testspec (T36) validates its fixtures against it
	"config.v1.schema.json": true, // internal/config validates fahis.config.json against it (T31b)
	"patch.v1.schema.json":  true, // internal/healer validates its patch fixtures against it (T49)

	// internal/worker validates its policy and protocol bodies against these (T58b).
	"worker/policy.v1.schema.json":   true,
	"worker/create.request.json":     true,
	"worker/command.request.json":    true,
	"worker/info.response.json":      true,
	"worker/devices.response.json":   true,
	"worker/heartbeat.response.json": true,
	"worker/upload.response.json":    true,
}

func TestCommittedSchemasUpToDate(t *testing.T) {
	files, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	root := "../../../schemas"
	seen := map[string]bool{}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		seen[rel] = true
		want, ok := files[rel]
		if !ok && handWritten[rel] {
			return nil
		}
		if !ok {
			t.Errorf("schemas/%s is committed but not generated", rel)
			return nil
		}
		got, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			t.Errorf("schemas/%s differs from generator output; run go generate ./internal/mcp/schema", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for rel := range files {
		if !seen[rel] {
			t.Errorf("schemas/%s is generated but not committed", rel)
		}
	}
}

func TestSchemasCompile(t *testing.T) {
	tools, err := Tools()
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools {
		if _, err := CompileInput(tl.Name); err != nil {
			t.Errorf("%s input: %v", tl.Name, err)
		}
		if _, err := CompileOutput(tl.Name); err != nil {
			t.Errorf("%s output: %v", tl.Name, err)
		}
	}
	if _, err := CompileInput("nope"); err == nil {
		t.Error("unknown tool must fail")
	}
	files, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		if _, err := compileDoc(b); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSnapshotGoldensValidate(t *testing.T) {
	files, _ := Generate()
	s, err := compileDoc(files["snapshot.v1.schema.json"])
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	err = filepath.WalkDir("../../../testdata/golden", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".json") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var probe map[string]json.RawMessage
		if json.Unmarshal(b, &probe) != nil {
			return nil
		}
		_, a := probe["snapshotId"]
		_, e := probe["elements"]
		if !a || !e {
			return nil
		}
		found = append(found, p)
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err != nil {
			return err
		}
		if err := s.Validate(doc); err != nil {
			t.Errorf("%s: %v", p, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatal("no snapshot goldens found")
	}
	t.Logf("validated %d goldens: %v", len(found), found)
}

// valid reports whether the JSON value validates against the named $defs entry of the specialized defs.
func defValidator(t *testing.T, name string) *jsonschema.Schema {
	t.Helper()
	defs, err := specializedDefs()
	if err != nil {
		t.Fatal(err)
	}
	b, err := marshal(map[string]any{
		"$schema": draft, "$id": baseURL + "test/" + name + ".json", "$defs": defs, "$ref": "#/$defs/" + name,
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := compileDoc(b)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func schemaValid(t *testing.T, s *jsonschema.Schema, js string) bool {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(js))
	if err != nil {
		t.Fatalf("bad test JSON %s: %v", js, err)
	}
	return s.Validate(doc) == nil
}

type row struct {
	js           string
	semanticOnly bool // schema cannot express the rule; excluded from the equality
}

func TestActionMatrixAgreesWithNormalize(t *testing.T) {
	s := defValidator(t, "Action")
	rows := []row{
		// valid
		{`{"op":"tap","target":` + tgt + `}`, false},
		{`{"op":"tap","target":{"ref":"e1"}}`, false},
		{`{"op":"long_press","target":` + tgt + `}`, false},
		{`{"op":"long_press","target":` + tgt + `,"durationMs":100}`, false},
		{`{"op":"long_press","target":` + tgt + `,"durationMs":5000}`, false},
		{`{"op":"fill","target":` + tgt + `,"text":"hi"}`, false},
		{`{"op":"fill","target":` + tgt + `,"text":""}`, false},
		{`{"op":"fill","target":` + tgt + `,"secretEnv":"PASSWORD"}`, false},
		{`{"op":"fill","target":` + tgt + `,"text":"x","replace":false,"inputMode":"ime"}`, false},
		{`{"op":"fill","target":` + tgt + `,"text":"x","inputMode":"set_text"}`, false},
		{`{"op":"swipe","direction":"left"}`, false},
		{`{"op":"swipe","direction":"up","target":` + tgt + `,"distance":0.5,"durationMs":50}`, false},
		{`{"op":"navigate","direction":"next","target":` + tgt + `}`, false},
		{`{"op":"navigate","direction":"back","target":` + tgt + `,"forwardSwipe":"right"}`, false},
		{`{"op":"press_dpad","key":"UP"}`, false},
		{`{"op":"press_dpad","key":"HOME","repeat":20}`, false},
		{`{"op":"press_dpad","key":"YELLOW"}`, false},
		{`{"op":"press_dpad","key":"IME_DONE"}`, false},
		{`{"op":"press_dpad","key":"IME_CANCEL","repeat":2}`, false},
		{`{"op":"launch","appId":"com.example.app"}`, false},
		{`{"op":"terminate","appId":"com.example.app"}`, false},
		{`{"op":"wait","predicate":` + pred + `}`, false},
		{`{"op":"wait","predicate":` + pred + `,"timeoutMs":0,"pollMs":50,"stableForMs":0}`, false},
		{`{"op":"wait","predicate":` + pred + `,"timeoutMs":120000,"pollMs":5000,"stableForMs":30000}`, false},
		{`{"op":"wait","predicate":` + pred + `,"timeoutMs":2000,"stableForMs":500}`, false},
		{`{"op":"assert","predicate":` + pred + `}`, false},
		// semantic-only: stableForMs > timeoutMs
		{`{"op":"wait","predicate":` + pred + `,"timeoutMs":100,"stableForMs":500}`, true},
		{`{"op":"wait","predicate":` + pred + `,"stableForMs":20000}`, true},
		// invalid: unknown op, missing op
		{`{"op":"shake"}`, false},
		{`{"target":` + tgt + `}`, false},
		// invalid: missing required
		{`{"op":"tap"}`, false},
		{`{"op":"long_press"}`, false},
		{`{"op":"fill","target":` + tgt + `}`, false},
		{`{"op":"fill","text":"x"}`, false},
		{`{"op":"swipe"}`, false},
		{`{"op":"navigate","direction":"next"}`, false},
		{`{"op":"navigate","target":` + tgt + `}`, false},
		{`{"op":"press_dpad"}`, false},
		{`{"op":"launch"}`, false},
		{`{"op":"terminate"}`, false},
		{`{"op":"wait"}`, false},
		{`{"op":"assert"}`, false},
		// invalid: irrelevant fields
		{`{"op":"tap","target":` + tgt + `,"text":"x"}`, false},
		{`{"op":"tap","target":` + tgt + `,"durationMs":100}`, false},
		{`{"op":"long_press","target":` + tgt + `,"distance":0.5}`, false},
		{`{"op":"fill","target":` + tgt + `,"text":"x","durationMs":100}`, false},
		{`{"op":"swipe","direction":"left","text":"x"}`, false},
		{`{"op":"swipe","direction":"left","forwardSwipe":"left"}`, false},
		{`{"op":"navigate","direction":"next","target":` + tgt + `,"distance":0.5}`, false},
		{`{"op":"navigate","direction":"next","target":` + tgt + `,"durationMs":100}`, false},
		{`{"op":"press_dpad","key":"UP","target":` + tgt + `}`, false},
		{`{"op":"launch","appId":"a","key":"UP"}`, false},
		{`{"op":"terminate","appId":"a","repeat":2}`, false},
		{`{"op":"wait","predicate":` + pred + `,"text":"x"}`, false},
		{`{"op":"assert","predicate":` + pred + `,"timeoutMs":100}`, false},
		// invalid: out of range, wrong enum, both text and secretEnv
		{`{"op":"long_press","target":` + tgt + `,"durationMs":99}`, false},
		{`{"op":"long_press","target":` + tgt + `,"durationMs":5001}`, false},
		{`{"op":"swipe","direction":"left","distance":0.05}`, false},
		{`{"op":"swipe","direction":"left","distance":0.95}`, false},
		{`{"op":"swipe","direction":"left","durationMs":49}`, false},
		{`{"op":"swipe","direction":"next"}`, false},
		{`{"op":"navigate","direction":"left","target":` + tgt + `}`, false},
		{`{"op":"navigate","direction":"next","target":` + tgt + `,"forwardSwipe":"up"}`, false},
		{`{"op":"press_dpad","key":"UP","repeat":0}`, false},
		{`{"op":"press_dpad","key":"UP","repeat":21}`, false},
		{`{"op":"press_dpad","key":"MENU"}`, false},
		{`{"op":"press_dpad","key":"PURPLE"}`, false},
		{`{"op":"press_key","key":"IME_DONE"}`, false},
		{`{"op":"fill","target":` + tgt + `,"text":"x","secretEnv":"PASSWORD"}`, false},
		{`{"op":"fill","target":` + tgt + `,"secretEnv":"1BAD"}`, false},
		{`{"op":"fill","target":` + tgt + `,"text":"x","inputMode":"magic"}`, false},
		{`{"op":"wait","predicate":` + pred + `,"timeoutMs":120001}`, false},
		{`{"op":"wait","predicate":` + pred + `,"pollMs":49}`, false},
		{`{"op":"wait","predicate":` + pred + `,"stableForMs":30001}`, false},
		{`{"op":"launch","appId":""}`, false},
		{`{"op":"tap","target":{"ref":""}}`, false},
		{`{"op":"tap","target":{"ref":"e1","selector":` + sel + `}}`, false},
		{`{"op":"tap","target":{"selector":{}}}`, false},
		{`{"op":"wait","predicate":{"kind":"count","selector":` + sel + `}}`, false},
		// invalid: null and empty-string members the action does not use (T73)
		{`{"op":"tap","target":` + tgt + `,"secretEnv":""}`, false},
		{`{"op":"tap","target":` + tgt + `,"direction":""}`, false},
		{`{"op":"tap","target":` + tgt + `,"inputMode":""}`, false},
		{`{"op":"tap","target":` + tgt + `,"forwardSwipe":""}`, false},
		{`{"op":"fill","target":` + tgt + `,"text":"x","inputMode":""}`, false},
		{`{"op":"navigate","direction":"next","target":` + tgt + `,"forwardSwipe":""}`, false},
		{`{"op":"tap","target":` + tgt + `,"key":""}`, false},
		{`{"op":"tap","target":` + tgt + `,"appId":""}`, false},
		{`{"op":"tap","target":` + tgt + `,"repeat":0}`, false},
		{`{"op":"tap","target":` + tgt + `,"text":null}`, false},
		{`{"op":"tap","target":` + tgt + `,"timeoutMs":null}`, false},
		{`{"op":"tap","target":` + tgt + `,"predicate":null}`, false},
		{`{"op":"wait","predicate":` + pred + `,"timeoutMs":null}`, false},
		{`{"op":"fill","target":` + tgt + `,"text":null}`, false},
		{`{"op":"tap","target":null}`, false},
		{`{"op":"tap","target":{"ref":null}}`, false},
		{`{"op":"tap","target":{"selector":null}}`, false},
	}
	if len(rows) < 40 {
		t.Fatalf("only %d rows", len(rows))
	}
	for _, r := range rows {
		got := schemaValid(t, s, r.js)
		var a action.Action
		want := json.Unmarshal([]byte(r.js), &a) == nil && a.Normalize() == nil
		if r.semanticOnly {
			if !got || want {
				t.Errorf("semantic-only row must be schema-valid and Go-invalid: %s (schema %v, go %v)", r.js, got, want)
			}
			continue
		}
		if got != want {
			t.Errorf("schema valid = %v, Normalize ok = %v: %s", got, want, r.js)
		}
	}
}

func TestPredicateMatrixAgreesWithNormalize(t *testing.T) {
	s := defValidator(t, "Predicate")
	k := func(kind, extra string) string {
		if extra != "" {
			extra = "," + extra
		}
		return `{"kind":"` + kind + `","selector":` + sel + extra + `}`
	}
	oth := `"other":{"text":{"value":"Name"}}`
	rows := []row{
		// valid
		{k("exists", ""), false},
		{k("absent", ""), false},
		{k("visible", ""), false},
		{k("enabled", ""), false},
		{k("focused", ""), false},
		{k("no_bidi_controls", ""), false},
		{k("count", `"expected":0`), false},
		{k("count", `"expected":3`), false},
		{k("text", `"expected":"Login"`), false},
		{k("text", `"expected":"Login","match":"ar-search"`), false},
		{k("text", `"expected":"Login","match":"ar"`), false},
		{k("text", `"contains":"Log","negate":true`), false},
		{k("text", `"regex":".*Log.*","match":"exact"`), false},
		{k("layout_direction", `"expected":"rtl"`), false},
		{k("layout_direction", `"expected":"ltr"`), false},
		{k("within_bounds", oth), false},
		{k("within_bounds", oth+`,"tolerancePx":4.5`), false},
		{k("relation", oth+`,"relation":"left_of"`), false},
		{k("relation", oth+`,"relation":"right_of","tolerancePx":100`), false},
		{k("relation", oth+`,"relation":"above"`), false},
		{k("relation", oth+`,"relation":"below","tolerancePx":0`), false},
		{k("relation", oth+`,"relation":"aligned_start","direction":"rtl"`), false},
		{k("relation", oth+`,"relation":"aligned_start","direction":"ltr","tolerancePx":2`), false},
		{k("no_overflow", ""), false},
		{k("no_overflow", `"tolerancePx":1`), false},
		{k("visual_match", `"baseline":"home"`), false},
		{k("visual_match", `"baseline":"home","maxDiffRatio":0.02`), false},
		// invalid: unknown kind, missing selector
		{k("teleport", ""), false},
		{`{"kind":"exists"}`, false},
		{`{"selector":` + sel + `}`, false},
		{`{"kind":"exists","selector":{}}`, false},
		// invalid: missing required
		{k("count", ""), false},
		{k("text", ""), false},
		{k("layout_direction", ""), false},
		{k("within_bounds", ""), false},
		{k("relation", oth), false},
		{k("relation", `"relation":"left_of"`), false},
		{k("relation", oth+`,"relation":"aligned_start"`), false},
		{k("visual_match", ""), false},
		// invalid: irrelevant fields
		{k("exists", `"expected":1`), false},
		{k("absent", `"match":"exact"`), false},
		{k("visible", oth), false},
		{k("enabled", `"tolerancePx":1`), false},
		{k("focused", `"baseline":"x"`), false},
		{k("no_bidi_controls", `"relation":"above"`), false},
		{k("count", `"expected":1,"match":"exact"`), false},
		{k("text", `"expected":"a","tolerancePx":1`), false},
		{k("layout_direction", `"expected":"rtl","direction":"rtl"`), false},
		{k("within_bounds", oth+`,"relation":"above"`), false},
		{k("within_bounds", oth+`,"direction":"ltr"`), false},
		{k("relation", oth+`,"relation":"left_of","direction":"ltr"`), false},
		{k("relation", oth+`,"relation":"below","direction":"rtl"`), false},
		{k("relation", oth+`,"relation":"above","expected":1`), false},
		{k("no_overflow", oth), false},
		{k("no_overflow", `"maxDiffRatio":0.1`), false},
		{k("visual_match", `"baseline":"x","tolerancePx":1`), false},
		{k("visual_match", `"baseline":"x","expected":"a"`), false},
		// invalid: wrong types and ranges
		{k("count", `"expected":-1`), false},
		{k("count", `"expected":"3"`), false},
		{k("count", `"expected":1.5`), false},
		{k("text", `"expected":5`), false},
		{k("text", `"expected":"a","match":"fuzzy"`), false},
		{k("text", ``), false},
		{k("text", `"expected":"a","contains":"a"`), false},
		{k("text", `"contains":"a","regex":"a"`), false},
		{k("text", `"contains":""`), false},
		{k("text", `"regex":""`), false},
		{k("exists", `"negate":true`), false},
		{k("exists", `"contains":"a"`), false},
		{k("count", `"regex":"a"`), false},
		{k("layout_direction", `"expected":"up"`), false},
		{k("within_bounds", oth+`,"tolerancePx":-1`), false},
		{k("within_bounds", oth+`,"tolerancePx":100.5`), false},
		{k("relation", oth+`,"relation":"diagonal"`), false},
		{k("relation", oth+`,"relation":"aligned_start","direction":"up"`), false},
		{k("no_overflow", `"tolerancePx":101`), false},
		{k("visual_match", `"baseline":""`), false},
		{k("visual_match", `"baseline":"x","maxDiffRatio":1.1`), false},
		{k("visual_match", `"baseline":"x","maxDiffRatio":-0.1`), false},
	}
	if len(rows) < 40 {
		t.Fatalf("only %d rows", len(rows))
	}
	for _, r := range rows {
		got := schemaValid(t, s, r.js)
		var p assertion.Predicate
		want := json.Unmarshal([]byte(r.js), &p) == nil
		if want {
			_, err := p.Normalize()
			want = err == nil
		}
		if got != want {
			t.Errorf("schema valid = %v, Normalize ok = %v: %s", got, want, r.js)
		}
	}
}

func TestLaunchArgumentStringsRefuseControlCharacters(t *testing.T) {
	s := defValidator(t, "Action")
	launch := func(v string) string {
		return `{"op":"launch","appId":"com.example.app","arguments":{"k":` + v + `}}`
	}
	for _, c := range []struct {
		v  string
		ok bool
	}{
		{`"مرحبا"`, true},
		{`"a b"`, true},
		{`"a\nb"`, false},
		{`"a\u0000b"`, false},
		{`"a\u001fb"`, false},
		{`"a\u007fb"`, false},
	} {
		if got := schemaValid(t, s, launch(c.v)); got != c.ok {
			t.Errorf("argument %s: valid = %v, want %v", c.v, got, c.ok)
		}
	}
}

// The Samsung TV keyboard keys are press_dpad keys, not press_key keys.
func TestKeyboardKeysInActionSchema(t *testing.T) {
	s := defValidator(t, "Action")
	for _, c := range []struct {
		js   string
		want bool
	}{
		{`{"op":"press_dpad","key":"IME_DONE"}`, true},
		{`{"op":"press_dpad","key":"IME_CANCEL","repeat":20}`, true},
		{`{"op":"press_key","key":"IME_DONE"}`, false},
		{`{"op":"press_dpad","key":"ime_done"}`, false},
	} {
		if got := schemaValid(t, s, c.js); got != c.want {
			t.Errorf("schema valid = %v, want %v: %s", got, c.want, c.js)
		}
	}
}
