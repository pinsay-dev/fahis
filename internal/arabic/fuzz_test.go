package arabic

import (
	"testing"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var allProfiles = []Profile{Exact, NFC, ARSearch, ARLegacy}

func seedMatchInputs(f *testing.F) {
	f.Helper()
	seen := make(map[string]bool, len(matchCases)*2)
	for _, tc := range matchCases {
		for _, s := range []string{tc.A, tc.B} {
			if !seen[s] {
				seen[s] = true
				f.Add(s)
			}
		}
	}
}

// singlePassRegression is the minimized FuzzNormalizeIdempotent input from REVIEW-p1-core-gpt.md finding 9: folding
// U+0625 (from NFC of U+0623 U+0655) leaves U+0627 U+0654, which a second NFC pass would compose again.
const singlePassRegression = "\u0623\u0655"

// referenceNormalize is the SPEC §13.1 ar-search/ar-legacy transformation written out independently: NFC once,
// then one pass of the fold table. It is never applied to convergence.
func referenceNormalize(s string, legacy bool) string {
	drop := map[rune]bool{0x0640: true, 0x0670: true}
	for r := rune(0x064B); r <= 0x0652; r++ {
		drop[r] = true
	}
	fold := map[rune]rune{0x0622: 0x0627, 0x0623: 0x0627, 0x0625: 0x0627, 0x0671: 0x0627, 0x0649: 0x064A}
	if legacy {
		fold[0x0629] = 0x0647
	}
	var out []rune
	for _, r := range norm.NFC.String(s) {
		if drop[r] {
			continue
		}
		if to, ok := fold[r]; ok {
			r = to
		}
		out = append(out, r)
	}
	return string(out)
}

// FuzzNormalizeIdempotent checks idempotence where the contract has it (exact, nfc) and, for the lossy profiles,
// equality with the single-pass reference transformation (SPEC §13.1); ar profiles are not idempotent in general.
func FuzzNormalizeIdempotent(f *testing.F) {
	seedMatchInputs(f)
	f.Add(singlePassRegression)
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		for _, p := range []Profile{Exact, NFC} {
			once := Normalize(p, s)
			if twice := Normalize(p, once); twice != once {
				t.Errorf("Normalize(%q) not idempotent on %q: once=%q twice=%q", p, s, once, twice)
			}
		}
		for _, p := range []Profile{ARSearch, ARLegacy} {
			if got, want := Normalize(p, s), referenceNormalize(s, p == ARLegacy); got != want {
				t.Errorf("Normalize(%q, %q) = %q, want single-pass reference %q", p, s, got, want)
			}
		}
	})
}

func TestNormalizeSinglePassRegression(t *testing.T) {
	for _, p := range []Profile{ARSearch, ARLegacy} {
		if got, want := Normalize(p, singlePassRegression), "\u0627\u0654"; got != want {
			t.Errorf("Normalize(%q, %q) = %q, want %q (one NFC pass, then one fold pass)", p, singlePassRegression, got, want)
		}
	}
}

type preservedCounts struct {
	digits int
	zwnj   int
	zwj    int
	bidi   int
}

func countPreserved(s string) preservedCounts {
	var c preservedCounts
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			c.digits++
		case r == 0x200C:
			c.zwnj++
		case r == 0x200D:
			c.zwj++
		case IsBidiControl(r):
			c.bidi++
		}
	}
	return c
}

func FuzzPreserved(f *testing.F) {
	seedMatchInputs(f)
	f.Fuzz(func(t *testing.T, s string) {
		exactWant := countPreserved(s)
		nfcWant := countPreserved(norm.NFC.String(s))
		for _, p := range allProfiles {
			got := countPreserved(Normalize(p, s))
			want := nfcWant
			if p == Exact {
				want = exactWant
			}
			if got != want {
				t.Errorf("Normalize(%q) changed preserved counts on %q: got=%+v want=%+v", p, s, got, want)
			}
		}
	})
}
