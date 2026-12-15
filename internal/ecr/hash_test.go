package ecr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each hash is the "# Trace hash" line of the trace's compiled .flow.yaml in the ECR repository
// (commit 96b41f0): packages/adapter-maestro/device and packages/adapter-maestro/examples.
var recordedHashes = map[string]string{
	"ecr-device-tiny-todo-first-task.trace.json": "a1322fcaae9bbb7dd7a0b30604582ba1162bee30a6436440a630b14c915b25d9",
	"ecr-device-tiny-todo-one-tasks.trace.json":  "189f1b6fe00bc49dbb5dbcce208ad9b9b3421597fc696f9d0088241d9c0a6b75",
	"ecr-anna-first-item-mobile.trace.json":      "fba3d6dd9cad86745d143810879e070472f838020ab38c614c25dd0b0891e77c",
	"ecr-anna-renames-an-item-mobile.trace.json": "f5b699ee2999e655f33c8dd96a665c33b7eec30e4885a2fcc97b46f79c8d23b1",
}

func TestHashMatchesECR(t *testing.T) {
	for name, want := range recordedHashes {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", "upstream", name))
			if err != nil {
				t.Fatal(err)
			}
			tr, err := Decode(data, name)
			if err != nil {
				t.Fatal(err)
			}
			if got := Hash(tr); got != want {
				t.Fatalf("hash %s, want %s", got, want)
			}
		})
	}
}

func hashOf(t *testing.T, data []byte) string {
	t.Helper()
	tr, err := Decode(data, "x.json")
	if err != nil {
		t.Fatal(err)
	}
	return Hash(tr)
}

func TestHashIgnoresUnknownKeysAndKeyOrder(t *testing.T) {
	data, err := os.ReadFile("testdata/upstream/ecr-device-tiny-todo-first-task.trace.json")
	if err != nil {
		t.Fatal(err)
	}
	want := hashOf(t, data)
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	m["somethingNew"] = map[string]any{"a": 1}
	m["steps"].([]any)[0].(map[string]any)["note"] = "x"
	m["persona"].(map[string]any)["mood"] = "calm"
	reordered, err := json.Marshal(m) // Go writes the keys sorted: not the file's order
	if err != nil {
		t.Fatal(err)
	}
	if got := hashOf(t, reordered); got != want {
		t.Fatalf("hash changed: %s, want %s", got, want)
	}
}

func TestHashChangesWithStepID(t *testing.T) {
	data, err := os.ReadFile("testdata/upstream/ecr-device-tiny-todo-first-task.trace.json")
	if err != nil {
		t.Fatal(err)
	}
	want := hashOf(t, data)
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	m["steps"].([]any)[1].(map[string]any)["id"] = "renamed"
	changed, _ := json.Marshal(m)
	if got := hashOf(t, changed); got == want {
		t.Fatal("hash did not change with a step id")
	}
}

func TestCanonicalJSON(t *testing.T) {
	parse := func(s string) any {
		var v any
		dec := json.NewDecoder(strings.NewReader(s))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	cases := []struct{ in, want string }{
		{`1.5`, `1.5`},
		{`100`, `100`},
		{`1.0`, `1`},
		{`-0`, `0`},
		{`1e21`, `1e+21`},
		{`1e-7`, `1e-7`},
		{`0.000001`, `0.000001`},
		{`[true,null,false]`, `[true,null,false]`},
		{`{"b":1,"a":{"d":[2,1],"c":0}}`, `{"a":{"c":0,"d":[2,1]},"b":1}`},
		{`{"10":1,"9":2,"a":3,"01":4}`, `{"9":2,"10":1,"01":4,"a":3}`},
		{`{"￿":1,"😀":2}`, "{\"\U0001F600\":2,\"￿\":1}"}, // UTF-16 order, not code-point order
		{`"a\"b\\c\b\f\n\r\t\u0001\u001f<>&  \u007f"`, "\"a\\\"b\\\\c\\b\\f\\n\\r\\t\\u0001\\u001f<>&  \u007f\""},
	}
	for _, c := range cases {
		if got := string(CanonicalJSON(parse(c.in))); got != c.want {
			t.Errorf("CanonicalJSON(%s) = %s, want %s", c.in, got, c.want)
		}
	}
}
