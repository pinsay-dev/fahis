package arabic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

type matchCase struct {
	A       string  `json:"a"`
	B       string  `json:"b"`
	Profile Profile `json:"profile"`
	Equal   bool    `json:"equal"`
}

var matchCases = []matchCase{
	{A: "أحمد", B: "احمد", Profile: ARSearch, Equal: true},
	{A: "أحمد", B: "احمد", Profile: Exact, Equal: false},
	{A: "إسلام", B: "اسلام", Profile: ARSearch, Equal: true},
	{A: "آمن", B: "امن", Profile: ARSearch, Equal: true},
	{A: "ٱلله", B: "الله", Profile: ARSearch, Equal: true},
	{A: "مُحَمَّد", B: "محمد", Profile: ARSearch, Equal: true},
	{A: "مـحـمـد", B: "محمد", Profile: ARSearch, Equal: true},
	{A: "موسى", B: "موسي", Profile: ARSearch, Equal: true},
	{A: "مدرسة", B: "مدرسه", Profile: ARSearch, Equal: false},
	{A: "مدرسة", B: "مدرسه", Profile: ARLegacy, Equal: true},
	{A: "١٢٣", B: "123", Profile: ARLegacy, Equal: false},
	{A: "۱۲۳", B: "١٢٣", Profile: ARSearch, Equal: false},
	{A: "ب\u200cت", B: "بت", Profile: ARSearch, Equal: false},
	{A: "\u200fمرحبا", B: "مرحبا", Profile: ARLegacy, Equal: false},
	{A: "e\u0301", B: "é", Profile: Exact, Equal: false},
	{A: "e\u0301", B: "é", Profile: NFC, Equal: true},
	{A: "Login", B: "login", Profile: ARSearch, Equal: false},
	{A: "ﻻ", B: "لا", Profile: NFC, Equal: false},
}

func TestEqual(t *testing.T) {
	for i, tc := range matchCases {
		got := Equal(tc.Profile, tc.A, tc.B)
		if got != tc.Equal {
			t.Errorf("case %d: Equal(%q, %q, %q) = %v, want %v (normA=%q normB=%q)",
				i, tc.Profile, tc.A, tc.B, got, tc.Equal, Normalize(tc.Profile, tc.A), Normalize(tc.Profile, tc.B))
		}
	}
}

func TestMatchCasesFile(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "arabic", "match_cases.json"))
	if err != nil {
		t.Fatalf("read match_cases.json: %v", err)
	}
	var cases []matchCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("unmarshal match_cases.json: %v", err)
	}
	if len(cases) != len(matchCases) {
		t.Fatalf("match_cases.json has %d rows, want %d", len(cases), len(matchCases))
	}
	for i, tc := range cases {
		p, err := ParseProfile(string(tc.Profile))
		if err != nil {
			t.Fatalf("row %d: invalid profile %q: %v", i, tc.Profile, err)
		}
		got := Equal(p, tc.A, tc.B)
		if got != tc.Equal {
			t.Errorf("row %d: Equal(%q, %q, %q) = %v, want %v", i, p, tc.A, tc.B, got, tc.Equal)
		}
	}
}

func TestParseProfile(t *testing.T) {
	valid := []struct {
		in   string
		want Profile
	}{
		{"", AR},
		{"ar", AR},
		{"exact", Exact},
		{"nfc", NFC},
		{"ar-search", ARSearch},
		{"ar-legacy", ARLegacy},
	}
	for _, tc := range valid {
		got, err := ParseProfile(tc.in)
		if err != nil {
			t.Errorf("ParseProfile(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseProfile(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	_, err := ParseProfile("fuzzy")
	if err == nil {
		t.Fatal("ParseProfile(\"fuzzy\") expected error, got nil")
	}
	ec, ok := errcode.As(err)
	if !ok {
		t.Fatalf("ParseProfile(\"fuzzy\") error type = %T, want *errcode.Error", err)
	}
	if ec.Code != errcode.InvalidInput {
		t.Errorf("ParseProfile(\"fuzzy\") code = %q, want %q", ec.Code, errcode.InvalidInput)
	}
}

func TestProfileLossy(t *testing.T) {
	cases := []struct {
		p    Profile
		want bool
	}{
		{Exact, false},
		{NFC, false},
		{ARSearch, true},
		{ARLegacy, true},
	}
	for _, tc := range cases {
		if got := tc.p.Lossy(); got != tc.want {
			t.Errorf("(%q).Lossy() = %v, want %v", tc.p, got, tc.want)
		}
	}
}

func TestARProfile(t *testing.T) {
	eq := []struct{ a, b string }{
		{"الخطوة ١ من ٣", "الخطوه 1 من 3"},
		{"كلاسيـك رايق", "كلاسيك رايق"},
		{"إلغاء", "الغاء"},
		{"مُسْتَخْدِم", "مستخدم"},
		{"\u200fتبوك ٢٤°", "تبوك 24°"},
		{"Photo AM", "Photo AM"},
	}
	for _, tc := range eq {
		if !Equal(AR, tc.a, tc.b) {
			t.Errorf("ar: %q != %q (%q vs %q)", tc.a, tc.b, Normalize(AR, tc.a), Normalize(AR, tc.b))
		}
	}
	if Equal(AR, "می\u200cخواهم", "میخواهم") {
		t.Error("ar must keep ZWNJ")
	}
	if got := NormalizeRegex(AR, "١٢"); got != "١٢" {
		t.Errorf("NormalizeRegex(AR, ١٢) = %q", got)
	}
	if !AR.Lossy() {
		t.Error("ar must be lossy")
	}
}
