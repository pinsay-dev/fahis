package distiller

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestElementJSONOmitsTrustedFields(t *testing.T) {
	e := Element{Ref: "snap_0001:1", Key: "k_00000001", Role: RoleInput, Text: "x", FullText: "secret-full",
		ParentIndex: 3, Handle: "h", Identity: Identity{Text: "secret-identity"}, Actions: []string{}}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, bad := range []string{"secret-full", "secret-identity", "ParentIndex", "Handle", "Identity"} {
		if strings.Contains(s, bad) {
			t.Fatalf("serialized trusted field %q: %s", bad, s)
		}
	}
	if !strings.Contains(s, `"actions":[]`) || !strings.Contains(s, `"sensitive":false`) {
		t.Fatalf("required fields missing: %s", s)
	}
	if !RoleListItem.Valid() || Role("tab").Valid() {
		t.Fatal("role validity wrong")
	}
}
