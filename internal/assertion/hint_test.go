package assertion

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

func TestHintFor(t *testing.T) {
	const ref = "snap_0001:1"
	named := rtlEl("btn", "", driver.Bounds{0, 0, 10, 10})
	named.Name = "Submit"
	withText := rtlEl("btn", "Login", driver.Bounds{0, 0, 10, 10})
	withText.Name = "Login"
	unnamed := rtlEl("btn", "", driver.Bounds{0, 0, 10, 10})
	sensitive := rtlEl("pw", "[REDACTED]", driver.Bounds{0, 0, 10, 10})
	sensitive.Sensitive = true
	sensitive.Name = "Password"

	textCheck := func(subject string, satisfied bool) Check {
		return Check{Kind: KindText, Satisfied: satisfied, Subject: subject}
	}
	tests := []struct {
		name  string
		check Check
		snap  bool
		els   []distiller.Element
		want  string
	}{
		{"non-text kind", Check{Kind: KindExists, Subject: ref}, true, []distiller.Element{named}, ""},
		{"satisfied check", textCheck(ref, true), true, []distiller.Element{named}, ""},
		{"no unique subject", textCheck("", false), true, []distiller.Element{named}, ""},
		{"nil snapshot", textCheck(ref, false), false, nil, ""},
		{"subject not in snapshot", textCheck("snap_0001:9", false), true, []distiller.Element{named}, ""},
		{"empty text with name", textCheck(ref, false), true, []distiller.Element{named}, NameHint},
		{"non-empty text", textCheck(ref, false), true, []distiller.Element{withText}, ""},
		{"empty text without name", textCheck(ref, false), true, []distiller.Element{unnamed}, ""},
		{"sensitive subject", textCheck(ref, false), true, []distiller.Element{sensitive}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := snap(driver.Android, tc.els...)
			if !tc.snap {
				s = nil
			}
			if got := HintFor(tc.check, s); got != tc.want {
				t.Fatalf("HintFor = %q, want %q", got, tc.want)
			}
		})
	}
}
