package testspec

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func guardYAML(v string) []byte {
	d := ""
	if v != "" {
		d = "defaults:\n  foregroundGuardMs: " + v + "\n"
	}
	return []byte("schemaVersion: 1\nname: t\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\n" + d +
		"steps:\n  - id: a\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: x}}\n")
}

func TestForegroundGuardMsDefaults(t *testing.T) {
	tt, err := Parse(guardYAML(""), "g.fahis.yaml")
	if err != nil || tt.Defaults.ForegroundGuardMs != nil {
		t.Fatalf("omitted: %v %v", err, tt)
	}
	for _, ok := range []string{"0", "1000", "60000"} {
		tt, err := Parse(guardYAML(ok), "g.fahis.yaml")
		if err != nil || tt.Defaults.ForegroundGuardMs == nil || *tt.Defaults.ForegroundGuardMs < 0 {
			t.Fatalf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"500", "999", "60001", "-1"} {
		_, err := Parse(guardYAML(bad), "g.fahis.yaml")
		if err == nil || errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "foregroundGuardMs") {
			t.Fatalf("%s: %v", bad, err)
		}
	}
}
