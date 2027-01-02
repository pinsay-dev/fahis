package redact

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// Messages quote values with %q, which escapes quotes, backslashes and control characters: a secret is found in that
// form too, by Text, the replacer and the stream writer.
func TestQuotedSecretIsFound(t *testing.T) {
	for _, secret := range []string{`pa"ss`, `pa\ss`, "pa\tss\n", `"`, "plain"} {
		p := Policy{SecretValues: []string{secret}}
		in := fmt.Sprintf("invalid value %q here", secret)
		want := `invalid value "[REDACTED]" here`
		if secret == `"` { // the quotes around it are the secret as well
			want = `invalid value [REDACTED][REDACTED][REDACTED] here`
		}
		if got := Text(in, p); got != want {
			t.Errorf("Text(%s) = %s, want %s", in, got, want)
		}
		if got := SecretReplacer(p.SecretValues).Replace(in); got != want {
			t.Errorf("replacer(%s) = %s, want %s", in, got, want)
		}
		var b bytes.Buffer
		w := NewWriter(&b, p)
		for _, c := range strings.Split(in, "") {
			if _, err := w.Write([]byte(c)); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if b.String() != want {
			t.Errorf("writer(%s) = %s, want %s", in, b.String(), want)
		}
	}
}
