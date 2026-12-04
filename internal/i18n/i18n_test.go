package i18n

import (
	"reflect"
	"regexp"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

var verbRE = regexp.MustCompile(`%[-+# 0]*[0-9]*(\.[0-9]+)?[a-zA-Z%]`)

func hasArabicLetter(s string) bool {
	for _, r := range s {
		if r >= 0x0600 && r <= 0x06FF {
			return true
		}
	}
	return false
}

func TestCatalogParity(t *testing.T) {
	for k := range ar {
		if _, ok := en[k]; !ok {
			t.Errorf("key %q present in ar but missing in en", k)
		}
	}
	for k := range en {
		if _, ok := ar[k]; !ok {
			t.Errorf("key %q present in en but missing in ar", k)
		}
	}

	for k, arVal := range ar {
		enVal := en[k]
		if arVal == "" {
			t.Errorf("ar[%q] is empty", k)
		}
		if enVal == "" {
			t.Errorf("en[%q] is empty", k)
		}
		if !hasArabicLetter(arVal) {
			t.Errorf("ar[%q] = %q contains no Arabic letter (U+0600..U+06FF)", k, arVal)
		}
		arVerbs := verbRE.FindAllString(arVal, -1)
		enVerbs := verbRE.FindAllString(enVal, -1)
		if !reflect.DeepEqual(arVerbs, enVerbs) {
			t.Errorf("key %q format verbs mismatch: ar=%v en=%v", k, arVerbs, enVerbs)
		}
	}
}

func TestAllErrorCodesPresent(t *testing.T) {
	for _, code := range errcode.All() {
		key := "error." + string(code)
		if _, ok := ar[key]; !ok {
			t.Errorf("missing ar key for errcode %q (%s)", code, key)
		}
		if _, ok := en[key]; !ok {
			t.Errorf("missing en key for errcode %q (%s)", code, key)
		}
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		in      string
		want    Lang
		wantErr bool
	}{
		{"", AR, false},
		{"ar", AR, false},
		{"en", EN, false},
		{"fr", "", true},
		{"AR", "", true},
	}
	for _, tc := range cases {
		got, err := Parse(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("Parse(%q) = %q, nil; want error", tc.in, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("Parse(%q) = %q, %v; want %q, nil", tc.in, got, err, tc.want)
		}
	}
}

func TestT(t *testing.T) {
	if got := T(EN, "error.INVALID_INPUT", "bad"); got != "Invalid input: bad" {
		t.Errorf("T(EN, error.INVALID_INPUT) = %q", got)
	}
	if got := T(AR, "doctor.summary", 3, 1, 0); got != "3 ناجح، 1 تحذير، 0 فشل" {
		t.Errorf("T(AR, doctor.summary) = %q", got)
	}
	if got := T(EN, "missing.key"); got != "missing.key" {
		t.Errorf("T(EN, missing.key) = %q; want missing.key", got)
	}
}
