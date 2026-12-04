package healer

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func compilePatchSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile("../../schemas/patch.v1.schema.json")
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

// TestPatchSchemaAgreesWithDecoder: every valid fixture passes the schema and DecodePatch, every invalid one fails both.
func TestPatchSchemaAgreesWithDecoder(t *testing.T) {
	schema := compilePatchSchema(t)
	files, _ := filepath.Glob(filepath.Join(fixtureDir, "patch-*.json"))
	if len(files) < 8 {
		t.Fatalf("expected the patch fixtures, got %d", len(files))
	}
	for _, f := range files {
		name := filepath.Base(f)
		valid := strings.HasPrefix(name, "patch-valid-")
		if !valid && !strings.HasPrefix(name, "patch-invalid-") {
			t.Fatalf("unclassified fixture %s", name)
		}
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			v, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			serr := schema.Validate(v)
			_, derr := DecodePatch(raw)
			if valid && (serr != nil || derr != nil) {
				t.Fatalf("schema: %v, decoder: %v", serr, derr)
			}
			if !valid && (serr == nil || derr == nil) {
				t.Fatalf("an invalid fixture passes: schema %v, decoder %v", serr, derr)
			}
		})
	}
}

// TestPatchSchemaRefusesSelectorWithoutIdentity: SPEC §10.1, a selector names resourceId, accessibilityId, role, text or
// name; a state-only selector is refused by the schema and by the decoder.
func TestPatchSchemaRefusesSelectorWithoutIdentity(t *testing.T) {
	schema := compilePatchSchema(t)
	for _, field := range []string{"oldSelector", "newSelector"} {
		old, next := `{"accessibilityId":"a"}`, `{"accessibilityId":"b"}`
		if field == "oldSelector" {
			old = `{"state":{"visible":true}}`
		} else {
			next = `{"state":{"visible":true}}`
		}
		raw := []byte(`{"schemaVersion":1,"sourcePath":"t.fahis.yaml","sourceSha256":"` + strings.Repeat("a", 64) + `","proposals":[{"stepId":"s","oldSelector":` + old + `,"newSelector":` + next + `,"score":0.9,"confidence":"high","evidence":["x"]}]}`)
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if schema.Validate(v) == nil {
			t.Errorf("%s: the schema accepts a selector without an identity", field)
		}
		if _, err := DecodePatch(raw); err == nil {
			t.Errorf("%s: DecodePatch accepts a selector without an identity", field)
		}
	}
}
