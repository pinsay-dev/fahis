package mcp

import (
	"strings"
	"testing"
)

func TestNearestSuggestsOnlyTheOneCloseField(t *testing.T) {
	waitFor := []string{"pollMs", "predicate", "requestId", "sessionId", "stableForMs", "timeoutMs"}
	selector := []string{"accessibilityId", "accessibilityIdRegex", "label", "name", "resourceId", "resourceIdRegex", "role", "state", "text", "within"}
	for _, tc := range []struct {
		in     string
		accept []string
		want   string
	}{
		{"timoutMs", waitFor, "timeoutMs"},
		{"TIMEOUTMS", waitFor, "timeoutMs"},
		{"timeout-ms", waitFor, "timeoutMs"},
		{"timeoutsMs", waitFor, "timeoutMs"},
		{"itmeoutMs", waitFor, "timeoutMs"},
		{"resourceID", selector, "resourceId"},
		{"resource_id", selector, "resourceId"},
		{"resorceId", selector, "resourceId"},
		{"txt", selector, ""}, // a short name needs the same letters
		{"test", selector, "text"},
		{"hunter2", selector, ""},
		{"password", selector, ""},
		{"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4ifQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c", selector, ""},
		{"x", selector, ""},
		{"", selector, ""},
		{strings.Repeat("x", 10000), selector, ""},
		{"timeoutMs" + strings.Repeat("s", 100), waitFor, ""},
		{"abcdeh", []string{"abcdef", "abcdeg"}, ""}, // two fields equally close: no suggestion
	} {
		if got := nearest(tc.in, tc.accept); got != tc.want {
			t.Errorf("nearest(%.40q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
