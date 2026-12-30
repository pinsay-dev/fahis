package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestInvalidInputNamesUnknownFields(t *testing.T) {
	const predicate = `"predicate":{"kind":"exists","selector":{"resourceId":"x"}}`
	for _, tc := range []struct{ name, tool, raw, want string }{
		{"known elsewhere", "assert_state", `{"sessionId":"s","timeoutMs":5,` + predicate + `}`,
			`/: unknown field "timeoutMs"; accepted: "predicate", "requestId", "sessionId"`},
		{"several", "end_session", `{"sessionId":"s","timeoutMs":5,"cursor":"c"}`,
			`/: unknown fields "cursor", "timeoutMs"; accepted: "requestId", "sessionId"`},
		{"known and not known", "end_session", `{"sessionId":"s","timeoutMs":5,"hunter2":"p","zz":1}`,
			`/: unknown fields "timeoutMs" and 2 more; accepted: "requestId", "sessionId"`},
		{"misspelled", "end_session", `{"session_id":"s"}`,
			`/: missing required field "sessionId"; 1 unknown field (did you mean "sessionId"?); accepted: "requestId", "sessionId"`},
		{"no required fields", "get_docs", `{"page":"mcp"}`,
			`/: 1 unknown field; accepted: "lang", "requestId", "topic"`},
		{"the predicate's kind decides", "wait_for", `{"sessionId":"s","predicate":{"kind":"visible","selector":{"resourceId":"x"},"timeoutMs":5}}`,
			`/predicate: unknown field "timeoutMs"; accepted: "kind", "selector"`},
		{"a field of another kind", "assert_state", `{"sessionId":"s","predicate":{"kind":"focused","selector":{"resourceId":"x"},"other":{"resourceId":"y"}}}`,
			`/predicate: unknown field "other"; accepted: "kind", "selector"`},
		{"inside a selector", "assert_state", `{"sessionId":"s","predicate":{"kind":"visible","selector":{"resourceId":"x","focused":true}}}`,
			`/predicate/selector: unknown field "focused"; accepted: "accessibilityId", "accessibilityIdRegex", "label", "name", "resourceId", "resourceIdRegex", "role", "state", "text", "within"`},
		{"no branch of the kind accepts it", "assert_state", `{"sessionId":"s","predicate":{"kind":"text","selector":{"resourceId":"x"},"expected":"a","timeoutMs":5}}`,
			`/predicate: unknown field "timeoutMs"; accepted: "contains", "expected", "kind", "match", "negate", "regex", "selector"`},
		{"the one branch that fits", "assert_state", `{"sessionId":"s","predicate":{"kind":"text","selector":{"resourceId":"x","focused":true},"contains":"a"}}`,
			`/predicate/selector: unknown field "focused"; accepted: "accessibilityId", "accessibilityIdRegex", "label", "name", "resourceId", "resourceIdRegex", "role", "state", "text", "within"`},
		{"the action's op decides", "execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"press_dpad","key":"UP","repeat":1},{"op":"tap","selector":{"resourceId":"x"}}]}`,
			`/actions/1: missing required field "target"; unknown field "selector"; accepted: "op", "target"`},
		// Each field is right in one branch of kind text: none is named.
		{"two branches", "assert_state", `{"sessionId":"s","predicate":{"kind":"text","selector":{"resourceId":"x"},"expected":"a","contains":"b"}}`,
			`/predicate`},
		{"no such kind", "assert_state", `{"sessionId":"s","predicate":{"kind":"zzz","selector":{"resourceId":"x"},"timeoutMs":5}}`,
			`/predicate/kind`},
		{"a launch argument's name is the caller's", "execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"launch","appId":"a","arguments":{"hunter2":[1]}}]}`,
			`/actions/0/arguments/*`},
		{"typo", "wait_for", `{"sessionId":"s",` + predicate + `,"timoutMs":5}`,
			`/: 1 unknown field (did you mean "timeoutMs"?); accepted: "pollMs", "predicate", "requestId", "sessionId", "stableForMs", "timeoutMs"`},
		{"underscore", "wait_for", `{"sessionId":"s",` + predicate + `,"timeout_ms":5}`,
			`/: 1 unknown field (did you mean "timeoutMs"?); accepted: "pollMs", "predicate", "requestId", "sessionId", "stableForMs", "timeoutMs"`},
		{"both at once", "wait_for", `{"sessionId":"s",` + predicate + `,"timoutMs":5,"timeout_ms":5}`,
			`/: 2 unknown fields (did you mean "timeoutMs"?); accepted: "pollMs", "predicate", "requestId", "sessionId", "stableForMs", "timeoutMs"`},
		{"already sent", "wait_for", `{"sessionId":"s",` + predicate + `,"timeoutMs":5,"timoutMs":5}`,
			`/: 1 unknown field; accepted: "pollMs", "predicate", "requestId", "sessionId", "stableForMs", "timeoutMs"`},
		{"two different", "wait_for", `{"sessionId":"s",` + predicate + `,"timoutMs":5,"poll_ms":5}`,
			`/: 2 unknown fields (did you mean "pollMs", "timeoutMs"?); accepted: "pollMs", "predicate", "requestId", "sessionId", "stableForMs", "timeoutMs"`},
		{"one typo and a secret", "wait_for", `{"sessionId":"s",` + predicate + `,"timoutMs":5,"hunter2":"p"}`,
			`/: 2 unknown fields (did you mean "timeoutMs"?); accepted: "pollMs", "predicate", "requestId", "sessionId", "stableForMs", "timeoutMs"`},
		{"inside a predicate", "assert_state", `{"sessionId":"s","predicate":{"kind":"exists","selectr":{"resourceId":"x"}}}`,
			`/predicate: missing required field "selector"; 1 unknown field (did you mean "selector"?); accepted: "kind", "selector"`},
		{"a batch action", "execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"tap","taget":{"resourceId":"x"}}]}`,
			`/actions/0: missing required field "target"; 1 unknown field (did you mean "target"?); accepted: "op", "target"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 20 { // the schema library walks maps: the message must not depend on their order
				got := validateInput(tc.tool, []byte(tc.raw))
				if want := "INVALID_INPUT: invalid input at " + tc.want; got == nil || got.Error() != want {
					t.Fatalf("got  %v\nwant %s", got, want)
				}
			}
		})
	}
}

// The same through a tool call: the strict decoders of predicates, actions and selectors must not answer first.
func TestToolCallNamesUnknownFieldsInsidePredicates(t *testing.T) {
	h := newHarness(t, listScene(2, 0), nil)
	id, _ := h.start(nil)
	target := map[string]any{"resourceId": "x"}
	for _, tc := range []struct {
		tool, key string
		val       any
		want      string
	}{
		{"wait_for", "predicate", map[string]any{"kind": "visible", "selector": target, "timeoutMs": 5}, `/predicate: unknown field "timeoutMs"; accepted: "kind", "selector"`},
		{"assert_state", "predicate", map[string]any{"kind": "visible", "selector": target, "hunter2": 5}, `/predicate: 1 unknown field; accepted: "kind", "selector"`},
		{"execute_batch", "actions", []any{map[string]any{"op": "tap", "selector": target}}, `/actions/0: missing required field "target"; unknown field "selector"; accepted: "op", "target"`},
	} {
		args := map[string]any{"sessionId": id, tc.key: tc.val}
		if tc.tool == "execute_batch" {
			args["requestId"] = "r"
		}
		if got := h.mustFail(h.call(tc.tool, args), "INVALID_INPUT").Message; got != "invalid input at "+tc.want {
			t.Errorf("%s: %q, want %q", tc.tool, got, tc.want)
		}
	}
}

func TestInvalidInputNeverEchoesTheCaller(t *testing.T) {
	h := newHarness(t, listScene(2, 0), nil)
	secret := "hunter2-" + strings.Repeat("x", 5000)
	for _, tc := range [][2]string{
		{"get_screen", `{"sessionId":"s","` + secret + `":1}`},
		{"assert_state", `{"sessionId":"s","predicate":{"kind":"` + secret + `","` + secret + `":{"` + secret + `":1}}}`},
		{"assert_state", `{"sessionId":"s","predicate":{"kind":"` + secret + `","selector":{"resourceId":"x"}}}`},
		{"wait_for", `{"sessionId":"s","predicate":{"kind":"exists","selector":{"resourceId":"x","state":{"` + secret + `":true}}}}`},
		{"wait_for", `{"sessionId":"s","predicate":{"kind":"exists","selector":{"text":{"value":"x","` + secret + `":true}}}}`},
		{"execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"fill","target":{"` + secret + `":"x"},"text":"` + secret + `"}]}`},
		{"execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"launch","appId":"a","arguments":{"` + secret + `":[1]}}]}`},
		{"execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"` + secret + `"}]}`},
		{"assert_state", `{"sessionId":"s","predicate":{"kind":"exists","selector":{"resourceId":"x"},"` + secret + `":null}}`},
		{"assert_state", `{"sessionId":"s","predicate":{"kind":"exists","selector":{"text":{"value":"x","` + secret + `":null}}}}`},
		{"assert_state", `{"sessionId":"s","predicate":{"kind":"exists","Selector":{"resourceId":"x"},"` + secret + `":1}}`},
		{"execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"hide_keyboard","` + secret + `":null}]}`},
		{"execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"tap","target":{"ref":"x","` + secret + `":null}}]}`},
		{"execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"launch","appId":"a","arguments":{"` + secret + `":null}}]}`},
		{"press_dpad", `{"sessionId":"s","requestId":"r","key":"` + secret + `"}`},
		{"wait_for", `{"sessionId":"s","predicate":{"kind":"exists","selector":{"resourceId":"x"}},"timoutMs":5,"` + secret + `":1}`},
		{"wait_for", `{"sessionId":"s","predicate":{"kind":"exists","selector":{"resourceId":"x"}},"timoutMs":"` + secret + `"}`},
		{"wait_for", `{"sessionId":"s","predicate":{"kind":"exists","selector":{"resourceId":"x"}},"` + strings.Repeat("x", 10000) + `":1}`},
	} {
		var args map[string]any
		if err := json.Unmarshal([]byte(tc[1]), &args); err != nil {
			t.Fatal(err)
		}
		got := h.mustFail(h.call(tc[0], args), "INVALID_INPUT").Message
		if strings.Contains(got, "hunter2") || len(got) > 500 {
			t.Errorf("%s: %.200s", tc[0], got)
		}
	}
}

// A field that differs from ours only by letter case keeps the message that says so.
func TestInvalidInputNamesTheRightCase(t *testing.T) {
	h := newHarness(t, listScene(2, 0), nil)
	got := h.mustFail(h.call("get_screen", map[string]any{"sessionid": "s"}), "INVALID_INPUT").Message
	if !strings.Contains(got, `differs from "sessionId" only by case`) {
		t.Errorf("%q", got)
	}
}

func TestTooDeepArgumentsAreRefusedFirst(t *testing.T) {
	h := newHarness(t, listScene(2, 0), nil)
	var deep any = 1
	for range 100 {
		deep = map[string]any{"hunter2": deep}
	}
	if got := h.mustFail(h.call("get_screen", map[string]any{"sessionId": deep}), "INVALID_INPUT").Message; got != "JSON nesting exceeds 64" {
		t.Errorf("%q", got)
	}
}

func TestDuplicateMemberNeverEchoesTheCaller(t *testing.T) {
	h := newHarness(t, listScene(2, 0), nil)
	for raw, want := range map[string]string{
		`{"sessionId":"a","sessionId":"b"}`: `arguments contain a duplicate member "sessionId"`,
		`{"hunter2":1,"hunter2":2}`:         `arguments contain a duplicate member"`,
	} {
		env, failed := h.srv.CallTool(context.Background(), "A", "get_screen", json.RawMessage(raw))
		if !failed || strings.Contains(string(env), "hunter2") || !strings.Contains(strings.ReplaceAll(string(env), `\"`, `"`), want) {
			t.Errorf("%s: %s", raw, env)
		}
	}
}

// Every tool takes a requestId, so a caller that always sends one is never refused for it.
func TestEveryToolAcceptsRequestID(t *testing.T) {
	h := newHarness(t, listScene(2, 0), nil)
	id, snap := h.start(nil)
	predicate := map[string]any{"kind": "exists", "selector": map[string]any{"resourceIdRegex": ".*"}}
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"get_screen", map[string]any{"sessionId": id}},
		{"get_screen_diff", map[string]any{"sessionId": id, "baseSnapshotId": snap["snapshotId"]}},
		{"wait_for", map[string]any{"sessionId": id, "predicate": predicate}},
		{"assert_state", map[string]any{"sessionId": id, "predicate": predicate}},
		{"get_focused_element", map[string]any{"sessionId": id}},
		{"capture_screenshot", map[string]any{"sessionId": id}},
		{"get_docs", map[string]any{}},
		{"end_session", map[string]any{"sessionId": id}},
	} {
		tc.args["requestId"] = "same"
		if e := h.call(tc.tool, tc.args); e.Error != nil && e.Error.Code == "INVALID_INPUT" {
			t.Errorf("%s: %s", tc.tool, e.Error.Message)
		}
	}
}

// On a tool that is not deduplicated the requestId is ignored: the same one runs again and sees the new screen.
func TestRequestIDDoesNotReplayAReadOnlyTool(t *testing.T) {
	h := newHarness(t, listScene(2, 0), nil)
	id, _ := h.start(nil)
	args := map[string]any{"sessionId": id, "requestId": "same"}
	first := string(h.mustOK("get_focused_element", args))
	h.op.last().setScene(listScene(2, 1))
	if second := string(h.mustOK("get_focused_element", args)); second == first {
		t.Fatalf("the second call returned the first result: %s", second)
	}
	args["maxElements"] = 5
	h.mustOK("get_screen", args) // other arguments, same requestId: no conflict
}

// A wrong constant (a predicate's kind, an action's op) gets the kind or op we meant; the caller's own word never does.
func TestInvalidInputSuggestsTheRightConstant(t *testing.T) {
	const sel = `"selector":{"resourceId":"x"}`
	for _, tc := range []struct{ name, tool, raw, want string }{
		{"not_exists", "assert_state", `{"sessionId":"s","predicate":{"kind":"not_exists",` + sel + `}}`,
			`/predicate/kind (did you mean "absent"?)`},
		{"no kind near", "assert_state", `{"sessionId":"s","predicate":{"kind":"zzz",` + sel + `}}`,
			`/predicate/kind`},
		{"a kind that is not a string", "assert_state", `{"sessionId":"s","predicate":{"kind":5,` + sel + `}}`,
			`/predicate/kind`},
		{"an op close to long_press", "execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"longpres","target":{"ref":"x"}}]}`,
			`/actions/0/op (did you mean "long_press"?)`},
		{"txt in a predicate's selector", "assert_state", `{"sessionId":"s","predicate":{"kind":"visible","selector":{"txt":"x"}}}`,
			`/predicate/selector: 1 unknown field (did you mean "text"?); accepted: "accessibilityId", "accessibilityIdRegex", "label", "name", "resourceId", "resourceIdRegex", "role", "state", "text", "within"`},
		{"txt in a target's selector", "execute_batch", `{"sessionId":"s","requestId":"r","actions":[{"op":"tap","target":{"selector":{"txt":"x"}}}]}`,
			`/actions/0/target/selector: 1 unknown field (did you mean "text"?); accepted: "accessibilityId", "accessibilityIdRegex", "label", "name", "resourceId", "resourceIdRegex", "role", "state", "text", "within"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := validateInput(tc.tool, []byte(tc.raw))
			if want := "INVALID_INPUT: invalid input at " + tc.want; got == nil || got.Error() != want {
				t.Fatalf("got  %v\nwant %s", got, want)
			}
		})
	}
}

func TestInvalidInputNeverHoldsTheKindTheCallerSent(t *testing.T) {
	const word = "not_exists_secret"
	got := validateInput("assert_state", []byte(`{"sessionId":"s","predicate":{"kind":"`+word+`","selector":{"resourceId":"x"}}}`))
	if got == nil || strings.Contains(got.Error(), word) {
		t.Fatalf("got %v", got)
	}
}

// A selector without an identity field (only state, only within, or empty) says what is missing and what to add.
func TestInvalidInputNamesMissingSelectorIdentity(t *testing.T) {
	const wantSuffix = `: must set at least one of "accessibilityId", "accessibilityIdRegex", "label", "name", "resourceId", "resourceIdRegex", "role", "text"`
	for _, tc := range []struct{ name, tool, raw, place string }{
		{"state only in assert_state", "assert_state",
			`{"sessionId":"s","predicate":{"kind":"exists","selector":{"state":{"focused":true}}}}`,
			`/predicate/selector`},
		{"state only in wait_for", "wait_for",
			`{"sessionId":"s","predicate":{"kind":"visible","selector":{"state":{"visible":true}}}}`,
			`/predicate/selector`},
		{"within and state only", "assert_state",
			`{"sessionId":"s","predicate":{"kind":"exists","selector":{"within":{"role":"list"},"state":{"enabled":true}}}}`,
			`/predicate/selector`},
		{"empty selector", "assert_state",
			`{"sessionId":"s","predicate":{"kind":"exists","selector":{}}}`,
			`/predicate/selector`},
		{"state only in execute_batch target", "execute_batch",
			`{"sessionId":"s","requestId":"r","actions":[{"op":"tap","target":{"selector":{"state":{"focused":true}}}}]}`,
			`/actions/0/target/selector`},
		{"state only in predicate other", "assert_state",
			`{"sessionId":"s","predicate":{"kind":"within_bounds","selector":{"resourceId":"x"},"other":{"state":{"focused":true}}}}`,
			`/predicate/other`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 20 {
				got := validateInput(tc.tool, []byte(tc.raw))
				want := "INVALID_INPUT: invalid input at " + tc.place + wantSuffix
				if got == nil || got.Error() != want {
					t.Fatalf("got  %v\nwant %s", got, want)
				}
			}
		})
	}
	// An unknown field alongside state-only still reports the unknown field and never echoes caller text.
	got := validateInput("assert_state", []byte(`{"sessionId":"s","predicate":{"kind":"exists","selector":{"state":{"focused":true},"hunter2":1}}}`))
	if got == nil || strings.Contains(got.Error(), "hunter2") || !strings.Contains(got.Error(), "1 unknown field") {
		t.Fatalf("unknown alongside state-only: %v", got)
	}
}
