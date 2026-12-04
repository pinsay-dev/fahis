package healer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const fixtureDir = "../../testdata/healer"

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixtureDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPatchRoundTrip(t *testing.T) {
	for _, name := range []string{"patch-valid-single.json", "patch-valid-two-proposals.json"} {
		p, err := DecodePatch(readFixture(t, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		enc, err := p.Encode()
		if err != nil || !strings.HasSuffix(string(enc), "}\n") {
			t.Fatalf("%s: encode: %v", name, err)
		}
		p2, err := DecodePatch(enc)
		if err != nil || p2.Proposals[0].NewSelector.AccessibilityID != p.Proposals[0].NewSelector.AccessibilityID {
			t.Fatalf("%s: round trip: %v", name, err)
		}
	}
}

func TestDecodePatchRejects(t *testing.T) {
	base := string(readFixture(t, "patch-valid-single.json"))
	cases := map[string]string{
		"unknown member":        strings.Replace(base, `"proposals"`, `"predicate": {}, "proposals"`, 1),
		"unknown in proposal":   strings.Replace(base, `"score"`, `"expected": "x", "score"`, 1),
		"case confusable":       strings.Replace(base, `"stepId"`, `"stepID"`, 1),
		"duplicate member":      strings.Replace(base, `"schemaVersion": 1,`, `"schemaVersion": 1, "schemaVersion": 1,`, 1),
		"version 2":             strings.Replace(base, `"schemaVersion": 1`, `"schemaVersion": 2`, 1),
		"dotdot":                strings.Replace(base, "tests/login", "../login", 1),
		"inner dotdot":          strings.Replace(base, "tests/login", "tests/../login", 1),
		"backslash":             strings.Replace(base, "tests/login", `tests\\login`, 1),
		"drive letter":          strings.Replace(base, "tests/login", "C:/login", 1),
		"leading slash":         strings.Replace(base, "tests/login", "/tests/login", 1),
		"unclean":               strings.Replace(base, "tests/login", "tests//login", 1),
		"wrong extension":       strings.Replace(base, ".fahis.yaml", ".yaml", 1),
		"no evidence":           strings.Replace(base, `"evidence": [`, `"evidenc": [`, 1),
		"empty step id":         strings.Replace(base, `"stepId": "submit"`, `"stepId": ""`, 1),
		"empty selector":        strings.Replace(base, `"newSelector": {"accessibilityId": "submit-login"}`, `"newSelector": {}`, 1),
		"unknown role":          strings.Replace(base, `"newSelector": {"accessibilityId": "submit-login"}`, `"newSelector": {"role": "nope"}`, 1),
		"unknown profile":       strings.Replace(base, `"newSelector": {"accessibilityId": "submit-login"}`, `"newSelector": {"text": {"value": "x", "match": "fuzzy"}}`, 1),
		"negative score":        strings.Replace(base, "0.91", "-0.1", 1),
		"too much evidence":     strings.Replace(base, `"evidence": [`, `"evidence": ["1","2","3","4","5","6","7","8","9","10","11",`, 1),
		"long evidence":         strings.Replace(base, `"evidence": [`, `"evidence": ["`+strings.Repeat("x", 201)+`",`, 1),
		"no proposals":          `{"schemaVersion":1,"sourcePath":"a.fahis.yaml","sourceSha256":"` + strings.Repeat("a", 64) + `","proposals":[]}`,
		"empty state selector":  strings.Replace(base, `"newSelector": {"accessibilityId": "submit-login"}`, `"newSelector": {"role": "button", "state": {}}`, 1),
		"trailing garbage":      base + "{}",
		"unknown field in step": strings.Replace(base, `"oldSelector": {`, `"oldSelector": {"text": 1, `, 1),
	}
	for name, in := range cases {
		if in == base {
			t.Errorf("%s: case did not change the fixture", name)
			continue
		}
		if _, err := DecodePatch([]byte(in)); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want INVALID_INPUT", name, err)
		}
	}
}

func TestDecodePatchRejectsOversize(t *testing.T) {
	big := append([]byte(`{"schemaVersion":1,"x":"`), []byte(strings.Repeat("a", MaxPatchBytes))...)
	if _, err := DecodePatch(big); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("err = %v", err)
	}
}
