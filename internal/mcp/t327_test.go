package mcp

import (
	"testing"
)

// T327 N1: MCP patterns are always compiled: a regex that merely contains ${name} is not deferred, so an invalid
// one is INVALID_INPUT, negated or not, never a false pass.
func TestInvalidRegexWithDollarBraceIsInvalidInput(t *testing.T) {
	h, id := t326Harness(t, "hello")
	title := map[string]any{"resourceId": "title"}
	for name, pred := range map[string]map[string]any{
		"predicate regex":         {"kind": "text", "selector": title, "regex": "[${c}"},
		"negated predicate regex": {"kind": "text", "selector": title, "regex": "[${c}", "negate": true},
		"selector text regex":     {"kind": "exists", "selector": map[string]any{"text": map[string]any{"regex": "[${c}"}}},
		"selector name regex":     {"kind": "exists", "selector": map[string]any{"name": map[string]any{"regex": "[${c}"}}},
		"resourceIdRegex":         {"kind": "exists", "selector": map[string]any{"resourceIdRegex": "[${c}"}, "negate": true},
		"accessibilityIdRegex":    {"kind": "exists", "selector": map[string]any{"accessibilityIdRegex": "[${c}"}, "negate": true},
	} {
		t.Run(name, func(t *testing.T) {
			h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": pred}), "INVALID_INPUT")
		})
	}
}
