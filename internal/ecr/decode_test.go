package ecr

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const baseTrace = `{
  "schema": "ecr.trace/0",
  "id": "t",
  "adapter": {"id": "mobile-maestro"},
  "persona": {"id": "p", "profile": "x", "goal": "g"},
  "params": [{"name": "NAME"}],
  "invariants": [{"id": "inv", "check": {"kind": "notVisible", "target": {"text": "Oops"}}}],
  "steps": [
    {"id": "open", "action": {"kind": "launchApp", "appId": "com.example.app"},
     "checkpoints": [{"id": "cp", "check": {"kind": "visible", "target": {"id": "home"}}}]},
    {"id": "tap", "action": {"kind": "tapOn", "target": {"text": {"param": "NAME"}}}}
  ],
  "provenance": {"exploredAt": "2026-11-25T14:00:00.000Z"}
}`

// mutated returns baseTrace after f changed its decoded form.
func mutated(t *testing.T, f func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(baseTrace), &m); err != nil {
		t.Fatal(err)
	}
	f(m)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func steps(m map[string]any) []any { return m["steps"].([]any) }

func step(m map[string]any, i int) map[string]any { return steps(m)[i].(map[string]any) }

func TestDecodeBaseTrace(t *testing.T) {
	tr, err := Decode([]byte(baseTrace), "base.json")
	if err != nil {
		t.Fatal(err)
	}
	if tr.ID != "t" || len(tr.Steps) != 2 || len(tr.Invariants) != 1 || tr.Steps[1].Action.Target.Text.Param != "NAME" {
		t.Fatalf("unexpected trace: %+v", tr)
	}
}

func TestDecodeFixtures(t *testing.T) {
	files, err := filepath.Glob("testdata/upstream/*.trace.json")
	if err != nil || len(files) < 6 {
		t.Fatalf("want at least 6 fixtures, got %v (%v)", files, err)
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			tr, err := Decode(data, filepath.Base(f))
			if err != nil {
				t.Fatal(err)
			}
			if tr.Schema != SchemaV0 || len(tr.Steps) == 0 || tr.Steps[0].Action.Kind != "launchApp" {
				t.Fatalf("unexpected trace: %+v", tr)
			}
		})
	}
}

func TestDecodeIgnoresUnknownKeys(t *testing.T) {
	data := mutated(t, func(m map[string]any) {
		m["extra"] = 1
		m["persona"].(map[string]any)["mood"] = "calm"
		step(m, 0)["note"] = "x"
	})
	if _, err := Decode(data, "x.json"); err != nil {
		t.Fatal(err)
	}
}

func TestDecodeRefusals(t *testing.T) {
	cases := []struct {
		name string
		data func(t *testing.T) []byte
		want string // substring of the message
	}{
		{"bad JSON", func(*testing.T) []byte { return []byte(`{"schema": `) }, "trace.json"},
		{"not an object", func(*testing.T) []byte { return []byte(`[]`) }, "trace.json"},
		{"schema ecr.trace/1", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) { m["schema"] = "ecr.trace/1" })
		}, "ecr.trace/1"},
		{"empty steps", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) { m["steps"] = []any{} })
		}, "steps must not be empty"},
		{"first step tapOn", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				s := steps(m)
				s[0], s[1] = s[1], s[0]
			})
		}, "step tap: the first step must be launchApp"},
		{"duplicate step id", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) { step(m, 1)["id"] = "open" })
		}, "step open: duplicate step id"},
		{"duplicate oracle id", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				step(m, 0)["checkpoints"].([]any)[0].(map[string]any)["id"] = "inv"
			})
		}, "oracle inv: duplicate oracle id"},
		{"invariant observed failed", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				m["invariants"].([]any)[0].(map[string]any)["observed"] = "failed"
			})
		}, "oracle inv: an invariant cannot be recorded as a bug"},
		{"observed neither held nor failed", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				step(m, 0)["checkpoints"].([]any)[0].(map[string]any)["observed"] = "maybe"
			})
		}, "oracle cp: observed"},
		{"undeclared param", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				step(m, 1)["action"].(map[string]any)["target"] = map[string]any{"text": map[string]any{"param": "OTHER"}}
			})
		}, "step tap: tapOn target text: param \"OTHER\" is not declared"},
		{"bad param name", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				m["params"] = []any{map[string]any{"name": "1bad"}}
				step(m, 1)["action"].(map[string]any)["target"] = map[string]any{"text": map[string]any{"param": "1bad"}}
			})
		}, "step tap: tapOn target text: param name \"1bad\""},
		{"duplicate param", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				m["params"] = []any{map[string]any{"name": "A"}, map[string]any{"name": "A"}}
			})
		}, "duplicate param name \"A\""},
		{"unknown action kind dragTo", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) { step(m, 1)["action"] = map[string]any{"kind": "dragTo"} })
		}, "step tap: unknown action kind \"dragTo\""},
		{"unknown field speed on swipe", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				step(m, 1)["action"] = map[string]any{"kind": "swipe", "direction": "UP", "speed": 2}
			})
		}, "step tap: action swipe: unknown field \"speed\""},
		{"target with id and text", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				step(m, 1)["action"].(map[string]any)["target"] = map[string]any{"id": "a", "text": "b"}
			})
		}, "step tap: tapOn target must have exactly one of id, text or point"},
		{"pressKey F1", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) { step(m, 1)["action"] = map[string]any{"kind": "pressKey", "key": "F1"} })
		}, "step tap: action pressKey: key \"F1\""},
		{"swipe direction outside enum", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) { step(m, 1)["action"] = map[string]any{"kind": "swipe", "direction": "up"} })
		}, "step tap: action swipe: direction"},
		{"point not in percent", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				step(m, 1)["action"].(map[string]any)["target"] = map[string]any{"point": "101%,5%"}
			})
		}, "step tap: tapOn target: point"},
		{"eraseText zero characters", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				step(m, 1)["action"] = map[string]any{"kind": "eraseText", "characters": 0}
			})
		}, "step tap: action eraseText: characters"},
		{"launchApp bad appId", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) { step(m, 0)["action"].(map[string]any)["appId"] = "com example" })
		}, "step open: action launchApp: appId"},
		{"at on a point target", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				a := step(m, 1)["action"].(map[string]any)
				a["target"] = map[string]any{"point": "50%,50%"}
				a["at"] = "10%,10%"
			})
		}, "step tap: action tapOn: at says where in an element"},
		{"swipe from without to", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				step(m, 1)["action"] = map[string]any{"kind": "swipe", "direction": "UP", "from": "50%,80%"}
			})
		}, "step tap: action swipe: from and to go together"},
		{"point target in an oracle", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) {
				step(m, 0)["checkpoints"].([]any)[0].(map[string]any)["check"] = map[string]any{"kind": "visible", "target": map[string]any{"point": "1%,1%"}}
			})
		}, "oracle cp: check visible target: a point is not allowed here"},
		{"missing persona.goal", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) { delete(m["persona"].(map[string]any), "goal") })
		}, "persona.goal is required"},
		{"exploredAt yesterday", func(t *testing.T) []byte {
			return mutated(t, func(m map[string]any) { m["provenance"].(map[string]any)["exploredAt"] = "yesterday" })
		}, "provenance.exploredAt"},
		{"more than 8 MiB", func(*testing.T) []byte { return []byte(strings.Repeat(" ", MaxTraceBytes+1)) }, "exceeds"},
		{"invalid UTF-8", func(*testing.T) []byte { return []byte("{\"schema\": \"\xff\"}") }, "UTF-8"},
		{"duplicate member", func(*testing.T) []byte { return []byte(`{"schema":"a","schema":"b"}`) }, "duplicate member"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Decode(c.data(t), "trace.json")
			if err == nil {
				t.Fatal("want a refusal, got none")
			}
			e, ok := errcode.As(err)
			if !ok || e.Code != errcode.InvalidInput {
				t.Fatalf("want INVALID_INPUT, got %v", err)
			}
			if !strings.Contains(e.Message, c.want) {
				t.Fatalf("message %q does not contain %q", e.Message, c.want)
			}
			if !strings.HasPrefix(e.Message, "trace.json: ") {
				t.Fatalf("message %q does not start with the file name", e.Message)
			}
		})
	}
}
