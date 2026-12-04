package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func t326Harness(t *testing.T, text string) (*harness, string) {
	h := newHarness(t, listScene(2, -1), nil)
	id, _ := h.start(nil)
	h.op.last().setScene(func() driver.RawObservation {
		n := rawButton(0, text, driver.Bounds{0, 0, 500, 100}, false)
		n.ResourceID = "title"
		return rawBase(rawRoot(n))
	})
	return h, id
}

// T326 #12: a text mismatch returns its profile and Explain lines; a pass returns its profile.
func TestAssertStateReturnsMatchAndDetail(t *testing.T) {
	h, id := t326Harness(t, "مرحبا")
	pred := func(expected string) map[string]any {
		return map[string]any{"kind": "text", "selector": map[string]any{"resourceId": "title"}, "expected": expected, "match": "ar"}
	}
	e := h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": pred("مرحبى")}), "ASSERTION_FAILED")
	if !strings.Contains(e.Message, "\nmatch ar: expected") || !strings.Contains(e.Message, "first difference") {
		t.Errorf("assert_state message %q", e.Message)
	}
	var ok struct {
		Passed bool   `json:"passed"`
		Match  string `json:"match"`
	}
	if err := json.Unmarshal(h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": pred("مرحبا")}), &ok); err != nil {
		t.Fatal(err)
	}
	if !ok.Passed || ok.Match != "ar" {
		t.Errorf("passing check %+v", ok)
	}
	w := h.mustFail(h.call("wait_for", map[string]any{"sessionId": id, "predicate": pred("مرحبى"), "timeoutMs": 150, "pollMs": 50}), "WAIT_TIMEOUT")
	if !strings.Contains(w.Message, "\nmatch ar: expected") {
		t.Errorf("wait_for message %q", w.Message)
	}
	b := h.mustFail(h.call("execute_batch", map[string]any{"sessionId": id, "requestId": "t326",
		"actions": []any{map[string]any{"op": "assert", "predicate": pred("مرحبى")}}}), "ASSERTION_FAILED")
	if !strings.Contains(b.Message, "\nmatch ar: expected") {
		t.Errorf("execute_batch message %q", b.Message)
	}
}

func TestAssertStateDigitsDetail(t *testing.T) {
	h, id := t326Harness(t, "الخطوة 1")
	e := h.mustFail(h.call("assert_state", map[string]any{"sessionId": id,
		"predicate": map[string]any{"kind": "digits", "expected": "arabic_indic"}}), "ASSERTION_FAILED")
	if !strings.Contains(e.Message, "\n") || !strings.Contains(e.Message, "U+0031 DIGIT ONE") {
		t.Errorf("message %q", e.Message)
	}
}
