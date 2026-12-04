package tsgen

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/mcp/schema"
)

func render(t *testing.T, js string) (string, error) {
	t.Helper()
	var v any
	if err := jsonUnmarshal(js, &v); err != nil {
		t.Fatal(err)
	}
	g := &gen{}
	return g.decl("X", v, "x")
}

func TestMappingRules(t *testing.T) {
	cases := []struct{ name, schema, want string }{
		{"string", `{"type":"string"}`, "export type X = string;\n"},
		{"integer", `{"type":"integer"}`, "export type X = number;\n"},
		{"number", `{"type":"number"}`, "export type X = number;\n"},
		{"boolean", `{"type":"boolean"}`, "export type X = boolean;\n"},
		{"null", `{"type":"null"}`, "export type X = null;\n"},
		{"type list", `{"type":["string","null"]}`, "export type X = string | null;\n"},
		{"const", `{"const":"a\"b"}`, "export type X = \"a\\\"b\";\n"},
		{"const number", `{"const":1}`, "export type X = 1;\n"},
		{"enum", `{"enum":["a","b"]}`, "export type X = \"a\" | \"b\";\n"},
		{"ref", `{"$ref":"#/$defs/Foo"}`, "export type X = Foo;\n"},
		{"object", `{"type":"object","properties":{"b":{"type":"string"},"a-b":{"type":"number"}},"required":["b"],"additionalProperties":false}`,
			"export type X = { \"a-b\"?: number; b: string };\n"},
		{"unevaluated false", `{"type":"object","properties":{"a":{"type":"string"}},"unevaluatedProperties":false}`,
			"export type X = { a?: string };\n"},
		{"index signature", `{"type":"object","additionalProperties":{"type":"string"}}`, "export type X = { [key: string]: string };\n"},
		{"array", `{"type":"array","items":{"type":"string"}}`, "export type X = string[];\n"},
		{"array of union", `{"type":"array","items":{"enum":["a","b"]}}`, "export type X = (\"a\" | \"b\")[];\n"},
		{"oneOf", `{"oneOf":[{"type":"string"},{"type":"number"}]}`, "export type X = string | number;\n"},
		{"anyOf", `{"anyOf":[{"type":"string"},{"type":"boolean"}]}`, "export type X = string | boolean;\n"},
		{"allOf", `{"allOf":[{"$ref":"#/$defs/A"},{"$ref":"#/$defs/B"}]}`, "export type X = A & B;\n"},
		{"allOf union member", `{"allOf":[{"$ref":"#/$defs/A"},{"oneOf":[{"const":1},{"const":2}]}]}`, "export type X = A & (1 | 2);\n"},
		{"shapeless branches dropped", `{"type":"object","properties":{"a":{"type":"string"}},"oneOf":[{"required":["a"]},{"required":["b"]}]}`,
			"export type X = { a?: string };\n"},
		{"shapeless members dropped", `{"allOf":[{"$ref":"#/$defs/A"},{"required":["a"]},{"not":{"const":1}}]}`, "export type X = A;\n"},
		{"no shape", `{"minLength":1,"pattern":"x","description":"d"}`, "export type X = unknown;\n"},
		{"bounds ignored", `{"type":"integer","minimum":1,"maximum":2,"exclusiveMinimum":0}`, "export type X = number;\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := render(t, c.schema)
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}

func TestUnsupportedKeyword(t *testing.T) {
	for _, kw := range []string{"if", "patternProperties", "prefixItems", "$dynamicRef"} {
		_, err := render(t, `{"type":"object","properties":{"a":{"type":"string","`+kw+`":{}}}}`)
		if err == nil || !strings.Contains(err.Error(), `"`+kw+`"`) || !strings.Contains(err.Error(), "x/properties/a") {
			t.Fatalf("%s: err = %v", kw, err)
		}
	}
}

func TestPascal(t *testing.T) {
	if got := Pascal("press_dpad"); got != "PressDpad" {
		t.Fatal(got)
	}
}

func TestGeneratedTypeScriptUpToDate(t *testing.T) {
	defs, err := schema.Defs()
	if err != nil {
		t.Fatal(err)
	}
	tools, err := schema.Tools()
	if err != nil {
		t.Fatal(err)
	}
	ts, err := os.ReadFile("../../../../schemas/test.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := Render(defs, tools, ts)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../../../sdk/typescript/src/generated.ts")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("sdk/typescript/src/generated.ts is stale: run go generate ./internal/mcp/schema")
	}
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
