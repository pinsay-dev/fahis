package redact

import (
	"bytes"
	"testing"
)

// A date written 20YY-MM-DD that stands alone is not a phone number; everything else of 8 digits or more stays masked.
func TestPhoneDetectorKeepsDates(t *testing.T) {
	p := Policy{DetectEmail: true, DetectPhone: true}
	same := []string{
		`warning: no test has --tag "2026-12-20"`,
		"tags in them: 2026-12-20, 2027-01-02, smoke",
		"run tests/2026-12-20/login.fahis.yaml on dev",
		"tv-2026-12-20",
		"2026-12-20",
		"time=2026-12-20T10:11:12",
		"step 1\n2026-12-20\n2 steps",
	}
	masked := map[string]string{
		// Numbers, Latin, Arabic-Indic and Persian digits.
		"call +966 50 000 0000": "call [REDACTED]",
		"call 050-000-0000":     "call [REDACTED]",
		"call 05 00 00 00 00":   "call [REDACTED]",
		"call ٠٥٠ ٠٠٠ ٠٠٠٠":     "call [REDACTED]",
		"call ۰۹۱۲ ۰۰۰ ۰۰۰۰":    "call [REDACTED]",
		"call ٢٠٢٦-١٢-٢٠":       "call [REDACTED]",
		"call 20261220":         "call [REDACTED]", // 8 digits: a whole number in several countries
		"call 2026 12 20":       "call [REDACTED]",
		"call 2026-1220":        "call [REDACTED]",
		"call 20-26-12-20":      "call [REDACTED]",
		"call 2026-13-20":       "call [REDACTED]", // no such month
		"call 2026-12-32":       "call [REDACTED]",
		"call 2026-00-10":       "call [REDACTED]",
		"call 2126-12-20":       "call [REDACTED]",
		"call 1990-12-20":       "call [REDACTED]",
		"call +2026-12-20":      "call [REDACTED]",
		"call 2026-12-20-55":    "call [REDACTED]",
		"call 50 2026-12-20":    "call [REDACTED]",
		"2026-12-20 0500000000": "[REDACTED]",
		"2026-12-20 10:11":      "[REDACTED]:11",
		// A date-like part of a longer number.
		"call (021) 2026-12-20":     "call (021) [REDACTED]",
		"call (+49) 2026-12-20":     "call (+49) [REDACTED]",
		"call (+) 2026-12-20":       "call (+) [REDACTED]",
		"call 021/2026-12-20":       "call 021/[REDACTED]",
		"call 021.2026-12-20":       "call 021.[REDACTED]",
		"call 021\u00a02026-12-20":  "call 021\u00a0[REDACTED]",
		"call ٠٢١/2026-12-20":       "call ٠٢١/[REDACTED]",
		"call 021\u200e 2026-12-20": "call 021\u200e [REDACTED]",
		"call 2026-12-20/55":        "call [REDACTED]/55",
		"call 2026-12-20 (55)":      "call [REDACTED] (55)",
		"call 2026-12-20\u00a055":   "call [REDACTED]\u00a055",
	}
	check := func(in, want string) {
		t.Helper()
		if got := Text(in, p); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
		var b bytes.Buffer
		w := NewWriter(&b, p)
		for i := 0; i < len(in); i++ { // byte by byte: the writer decides on whole lines
			if _, err := w.Write([]byte{in[i]}); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if b.String() != want {
			t.Errorf("writer(%q) = %q, want %q", in, b.String(), want)
		}
	}
	for _, s := range same {
		check(s, s)
	}
	for in, want := range masked {
		check(in, want)
	}
	// Two dates with only a space between them are one run of digits.
	check("2026-12-20 2026-12-21", "[REDACTED]")
}
