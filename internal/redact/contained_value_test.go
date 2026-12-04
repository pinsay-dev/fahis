package redact

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
)

// Security finding 2 (T70f): a value collected from a sensitive element is scrubbed inside longer visible strings,
// and the element showing it becomes sensitive, with no explicit secret configured.
func TestCollectedValueInsideLongerText(t *testing.T) {
	cases := []struct {
		name   string
		source distiller.Element
		policy Policy
	}{
		{"secure input", distiller.Element{Role: distiller.RoleInput, Sensitive: true, Text: "hunter2", ParentIndex: -1,
			Actions: []string{}, Identity: distiller.Identity{Text: "hunter2"}}, Policy{}},
		{"configured sensitive id", distiller.Element{Role: distiller.RoleText, ResourceID: "app:id/pin", Text: "hunter2",
			ParentIndex: -1, Actions: []string{}, Identity: distiller.Identity{ResourceID: "app:id/pin", Text: "hunter2"}},
			Policy{SensitiveIDs: []string{"app:id/pin"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			els := []distiller.Element{
				tc.source,
				{Role: distiller.RoleText, Text: "typed: hunter2", ParentIndex: -1, Actions: []string{},
					Identity: distiller.Identity{Text: "typed: hunter2"}},
				{Role: distiller.RoleButton, Name: "Show hunter2 again", ParentIndex: -1, Actions: []string{},
					Identity: distiller.Identity{Name: "Show hunter2 again"}},
				{Role: distiller.RoleButton, Name: "Sign in", Text: "Sign in", ParentIndex: -1, Actions: []string{}},
			}
			mustElements(t, els, tc.policy)
			assertAbsent(t, els, "hunter2")
			if !els[1].Sensitive || els[1].Text != Replacement {
				t.Errorf("echo text: sensitive=%v text=%q, want sensitive and %q", els[1].Sensitive, els[1].Text, Replacement)
			}
			if !els[2].Sensitive || els[2].Name != Replacement {
				t.Errorf("echo name: sensitive=%v name=%q, want sensitive and %q", els[2].Sensitive, els[2].Name, Replacement)
			}
			if els[3].Sensitive || els[3].Name != "Sign in" || els[3].Text != "Sign in" {
				t.Errorf("unrelated element changed: %+v", els[3])
			}
		})
	}
}

// A newly sensitive echo contributes its own text: a later element showing the echo's other words is reached too
// (fixed point), still in one pass over the indexed edges.
func TestCollectedValueEchoPropagates(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleInput, Sensitive: true, Text: "hunter2", ParentIndex: -1, Actions: []string{}},
		{Role: distiller.RoleText, Text: "hunter2 / blue-falcon", ParentIndex: -1, Actions: []string{}},
		{Role: distiller.RoleText, Text: "copy: hunter2 / blue-falcon (saved)", ParentIndex: -1, Actions: []string{}},
	}
	var st closureStats
	if _, err := elements(els, Policy{}, &st); err != nil {
		t.Fatal(err)
	}
	for i := range els {
		if !els[i].Sensitive || strings.Contains(els[i].Text, "hunter2") || strings.Contains(els[i].Text, "falcon") {
			t.Errorf("els[%d] = sensitive %v text %q", i, els[i].Sensitive, els[i].Text)
		}
	}
	if st.edgesVisited > st.edges {
		t.Errorf("edges visited %d > %d indexed", st.edgesVisited, st.edges)
	}
}
