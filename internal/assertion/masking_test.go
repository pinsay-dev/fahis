package assertion

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// TestEvaluateSensitiveOutputMasked fails if Evaluate ever puts a sensitive element's raw text into the Check,
// either as Observed or anywhere else in its serialized or %+v form.
func TestEvaluateSensitiveOutputMasked(t *testing.T) {
	el := rtlEl("pin", "raw-sensitive-TEXT", driver.Bounds{0, 0, 10, 10})
	el.Sensitive = true
	s := snap(driver.Android, el)
	for _, exp := range []string{"raw-sensitive-TEXT", "raw-sensitive-OTHER"} {
		c, err := Evaluate(Predicate{Kind: KindText, Selector: sel("pin"), Expected: StringExpected(exp)}, s, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if want := exp == "raw-sensitive-TEXT"; c.Satisfied != want {
			t.Fatalf("expected %q: satisfied = %v, want %v", exp, c.Satisfied, want)
		}
		if c.Observed != "[REDACTED]" {
			t.Fatalf("expected %q: Observed = %q", exp, c.Observed)
		}
		raw, _ := json.Marshal(c)
		for _, leak := range []string{"raw-sensitive-TEXT", "raw-sensitive-OTHER"} {
			if strings.Contains(string(raw), leak) {
				t.Fatalf("expected %q: json leaks %q: %s", exp, leak, raw)
			}
			if strings.Contains(fmt.Sprintf("%+v", c), leak) {
				t.Fatalf("expected %q: %%+v leaks %q: %+v", exp, leak, c)
			}
		}
	}
}
