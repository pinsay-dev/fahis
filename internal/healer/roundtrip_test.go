package healer

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

const oldSubmit = "          role: button\n          accessibilityId: login-submit # the old id\n"

// writeSource writes the login fixture with edit applied and returns the dir and the bytes.
func writeSource(t *testing.T, edit func(string) string) (string, []byte) {
	t.Helper()
	src := []byte(edit(string(readFixture(t, "login.fahis.yaml"))))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, srcName), src, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, src
}

func withDefaultsMatch(m string) func(string) string {
	return func(s string) string {
		return strings.Replace(s, "status: validated\n", "status: validated\ndefaults:\n  match: "+m+"\n", 1)
	}
}

// proposeFor ranks the submit step against a screen whose submit button lost its id, so the only stable selector
// is {role, name}, and returns the patch as it would be written to disk and read back.
func proposeFor(t *testing.T, dir string, src []byte) *Patch {
	t.Helper()
	tt := parseFile(t, dir)
	step := findStep(tt.Steps, "submit")
	var fp *testspec.Fingerprint
	if f, ok := tt.Fingerprints["submit"]; ok {
		fp = &f
	}
	snap := loginScreen()
	snap.Elements[3].AccessibilityID = ""
	cands, _, err := Rank(EvidenceFrom(*step.Action.Target.Selector, fp), StateFrom(snap, "submit", "ELEMENT_NOT_FOUND"), testApp)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(cands, func(c Candidate) bool { return c.Key == "k_submit" })
	if i < 0 {
		t.Fatalf("no k_submit candidate: %+v", cands)
	}
	c := cands[i]
	if n := c.NewSelector.Name; n == nil || n.Value != "تسجيل الدخول" || c.NewSelector.AccessibilityID != "" {
		t.Fatalf("want a {role, name} selector, got %+v", c.NewSelector)
	}
	p := &Patch{SchemaVersion: 1, SourcePath: srcName, SourceSha256: sha256Hex(src), Proposals: []Proposal{{
		StepID: "submit", OldSelector: *step.Action.Target.Selector, NewSelector: c.NewSelector,
		Score: c.Score, Confidence: Low, Evidence: c.Evidence}}}
	data, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodePatch(data)
	if err != nil {
		t.Fatal(err)
	}
	return back
}

func TestProposeApplyRoleNameUnderDefaultExact(t *testing.T) {
	dir, src := writeSource(t, func(s string) string { return s })
	p := proposeFor(t, dir, src)
	if _, err := Apply(p, ApplyOptions{Dir: dir}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := findStep(parseFile(t, dir).Steps, "submit").Action.Target.Selector
	if got.Name == nil || got.Name.Value != "تسجيل الدخول" || got.Name.Match != arabic.Exact || got.Role != "button" {
		t.Fatalf("applied selector %+v", got)
	}
}

// Under a lossy defaults.match an id-based step must be repaired with an explicit exact match, never by
// silently inheriting the lossy default.
func TestProposeApplyKeepsExactUnderLossyDefault(t *testing.T) {
	for _, m := range []string{"ar-search", "ar-legacy"} {
		t.Run(m, func(t *testing.T) {
			dir, src := writeSource(t, withDefaultsMatch(m))
			p := proposeFor(t, dir, src)
			if p.Proposals[0].NewSelector.Name.Match != arabic.Exact {
				t.Fatalf("proposal match %q", p.Proposals[0].NewSelector.Name.Match)
			}
			if _, err := Apply(p, ApplyOptions{Dir: dir}); err != nil {
				t.Fatalf("apply: %v", err)
			}
			now, _ := os.ReadFile(filepath.Join(dir, srcName))
			if !strings.Contains(string(now), "match: exact") {
				t.Fatalf("the exact profile is not written out:\n%s", now)
			}
			got := findStep(parseFile(t, dir).Steps, "submit").Action.Target.Selector
			if got.Name == nil || got.Name.Match != arabic.Exact {
				t.Fatalf("applied selector %+v", got)
			}
		})
	}
}

func nameSel(v string, m arabic.Profile) selector.Selector {
	return selector.Selector{Atom: selector.Atom{Role: "button", Name: &selector.TextMatch{Value: v, Match: m}}}
}

// A hand-written patch may omit match on both sides, as the YAML does: it means defaults.match.
func TestApplyHandWrittenPatchOmittingMatch(t *testing.T) {
	dir, src := writeSource(t, func(s string) string {
		s = withDefaultsMatch("ar-search")(s)
		return strings.Replace(s, oldSubmit, "          role: button\n          name: {value: دخول}\n", 1)
	})
	p := &Patch{SchemaVersion: 1, SourcePath: srcName, SourceSha256: sha256Hex(src), Proposals: []Proposal{{
		StepID: "submit", OldSelector: nameSel("دخول", ""), NewSelector: nameSel("تسجيل الدخول", ""),
		Score: 0.5, Confidence: Low, Evidence: []string{"x"}}}}
	if _, err := Apply(p, ApplyOptions{Dir: dir}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got := findStep(parseFile(t, dir).Steps, "submit").Action.Target.Selector
	if got.Name == nil || got.Name.Value != "تسجيل الدخول" || got.Name.Match != arabic.ARSearch {
		t.Fatalf("applied selector %+v", got)
	}
}

// A new selector that omits match under a lossy defaults.match would inherit it: that weakens an exact step.
func TestApplyOmittedMatchCannotInheritLossyDefault(t *testing.T) {
	dir, src := writeSource(t, func(s string) string {
		s = withDefaultsMatch("ar-search")(s)
		return strings.Replace(s, oldSubmit, "          role: button\n          name: {value: دخول, match: exact}\n", 1)
	})
	p := &Patch{SchemaVersion: 1, SourcePath: srcName, SourceSha256: sha256Hex(src), Proposals: []Proposal{{
		StepID: "submit", OldSelector: nameSel("دخول", arabic.Exact), NewSelector: nameSel("تسجيل الدخول", ""),
		Score: 0.5, Confidence: Low, Evidence: []string{"x"}}}}
	_, err := Apply(p, ApplyOptions{Dir: dir})
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "weaken") {
		t.Fatalf("err = %v, want INVALID_INPUT weaken", err)
	}
	unchanged(t, dir, src)
}
