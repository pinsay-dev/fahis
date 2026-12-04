package redact

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
)

// An ordinary (non-secure) field and a separate label that show an explicit secret value become sensitive, so
// their bounds are masked in screenshots, and their text is replaced.
func TestExplicitSecretMarksSensitive(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleInput, Text: "tok-123", ParentIndex: -1, Identity: distiller.Identity{Text: "tok-123"}},
		{Role: distiller.RoleText, Text: "typed: tok-123", ParentIndex: -1},
		{Role: distiller.RoleButton, Text: "Next", ParentIndex: -1},
	}
	if _, err := Elements(els, Policy{SecretValues: []string{"tok-123"}}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if !els[i].Sensitive || els[i].Text != Replacement {
			t.Fatalf("element %d: sensitive=%v text=%q", i, els[i].Sensitive, els[i].Text)
		}
	}
	if els[2].Sensitive || els[2].Text != "Next" {
		t.Fatalf("unrelated element changed: %+v", els[2])
	}
}
