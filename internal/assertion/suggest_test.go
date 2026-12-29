package assertion

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestSuggestKind(t *testing.T) {
	for in, want := range map[string]string{
		"not_exists":   "absent",
		"NOT EXISTS":   "absent",
		"not-exists":   "absent",
		"notexists":    "absent",
		"notexist":     "absent",
		"doesnotexist": "absent",
		"notpresent":   "absent",
		"nonexistent":  "absent",
		"txet":         "text",
		"zzz":          "",
		"":             "",
	} {
		if got := SuggestKind(in); got != want {
			t.Errorf("SuggestKind(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeUnknownKindSuggests(t *testing.T) {
	for _, tc := range []struct{ kind, want string }{
		{"not_exists", `unknown predicate kind: not_exists (did you mean "absent"?)`},
		{"zzz", "unknown predicate kind: zzz"},
	} {
		_, err := Predicate{Kind: Kind(tc.kind)}.Normalize()
		e, ok := errcode.As(err)
		if !ok || e.Code != errcode.InvalidInput || e.Message != tc.want {
			t.Errorf("Normalize(%q) = %v, want %q", tc.kind, err, tc.want)
		}
	}
}
