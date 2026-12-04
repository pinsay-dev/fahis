package arabic

import (
	"slices"
	"testing"
)

func TestBidiControls(t *testing.T) {
	if !HasBidiControls("abc\u200f") {
		t.Errorf("HasBidiControls(\"abc\\u200f\") = false, want true")
	}

	controls := []rune{
		0x061C,
		0x200E, 0x200F,
		0x202A, 0x202B, 0x202C, 0x202D, 0x202E,
		0x2066, 0x2067, 0x2068, 0x2069,
	}
	for _, r := range controls {
		if !IsBidiControl(r) {
			t.Errorf("IsBidiControl(%U) = false, want true", r)
		}
		if !HasBidiControls(string(r)) {
			t.Errorf("HasBidiControls(%U) = false, want true", r)
		}
	}

	if HasBidiControls("\u200c") {
		t.Errorf("HasBidiControls(\"\\u200c\") = true, want false")
	}

	got := BidiControls("a\u202bb\u202c")
	want := []string{"U+202B", "U+202C"}
	if !slices.Equal(got, want) {
		t.Errorf("BidiControls(\"a\\u202bb\\u202c\") = %v, want %v", got, want)
	}
}

func TestMixedScript(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"Login تسجيل", true},
		{"تسجيل 123 !", false},
		{"ABC", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := MixedScript(tc.in); got != tc.want {
			t.Errorf("MixedScript(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
