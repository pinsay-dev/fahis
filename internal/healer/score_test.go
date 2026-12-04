package healer

import (
	"math"
	"reflect"
	"testing"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/compiler"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestSimilarityTable(t *testing.T) {
	cases := []struct {
		a, b string
		want float64
	}{
		{"login-submit", "login-submit", 1},
		{"", "x", 0},
		{"x", "", 0},
		{"", "", 0},
		{"abc", "abd", 1 - 1.0/3},
		{"تسجيل الدخول", "تسجيل دخول", 1 - 2.0/12},
		// "e" + combining acute is two scalars; vs "e" one edit over two scalars.
		{"é", "e", 0.5},
	}
	for _, c := range cases {
		if got := Similarity(c.a, c.b); !near(got, c.want) {
			t.Errorf("Similarity(%q,%q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
	s := Similarity("login-submit", "submit-login")
	if s <= 0 || s >= 1 {
		t.Errorf("Similarity(login-submit, submit-login) = %v, want in (0,1)", s)
	}
}

func TestWeightsSumToOne(t *testing.T) {
	if !near(WeightIdentifier+WeightLabel+WeightContext+WeightGeometry+WeightSibling, 1) {
		t.Fatal("weights do not sum to 1")
	}
	if got := (Components{1, 1, 1, 1, 1}).Total(); got != 1 {
		t.Fatalf("Total of all ones = %v", got)
	}
}

func TestLabelUsesOnlySelectedProfile(t *testing.T) {
	st := StateFrom(snapOf(el("k_a", "button", "ادخل", "", "", -1, driver.Bounds{0, 0, 10, 10})), "s", "ELEMENT_NOT_FOUND")
	search := Evidence{Role: "button", Label: "أدخل", Profile: arabic.ARSearch}
	if got := Score(search, st, 0).Label; got != 1 {
		t.Errorf("ar-search label = %v, want 1", got)
	}
	exact := Evidence{Role: "button", Label: "أدخل", Profile: arabic.Exact}
	if got := Score(exact, st, 0).Label; got >= 1 {
		t.Errorf("exact label = %v, want < 1", got)
	}
}

func TestNoRedistributionWithoutBoundsOrOrder(t *testing.T) {
	st := StateFrom(loginScreen(), "submit", "ELEMENT_NOT_FOUND")
	fp := &testspec.Fingerprint{AccessibilityID: "submit-login", Role: "button", Text: "تسجيل الدخول", Ancestors: []string{"form", "screen"}}
	ev := EvidenceFrom(selector.Selector{Atom: selector.Atom{AccessibilityID: "old"}}, fp)
	ev.HasOrder = false
	c := Score(ev, st, 3)
	if c.Geometry != 0 || c.Sibling != 0 {
		t.Fatalf("geometry/sibling = %v/%v, want 0", c.Geometry, c.Sibling)
	}
	if c.Total() != 0.85 {
		t.Fatalf("total = %v, want 0.85 (weights not redistributed)", c.Total())
	}
}

func TestContextInOrder(t *testing.T) {
	// candidate ancestors nearest first: form, card, screen
	st := StateFrom(snapOf(
		el("k0", "container", "", "", "screen", -1, driver.Bounds{}),
		el("k1", "container", "", "", "card", 0, driver.Bounds{}),
		el("k2", "container", "", "", "form", 1, driver.Bounds{}),
		el("k3", "button", "x", "", "", 2, driver.Bounds{}),
	), "s", "ELEMENT_NOT_FOUND")
	if got := Score(Evidence{Ancestors: []string{"form", "screen"}}, st, 3).Context; got != 1 {
		t.Errorf("in order = %v, want 1", got)
	}
	if got := Score(Evidence{Ancestors: []string{"screen", "form"}}, st, 3).Context; got != 0.5 {
		t.Errorf("reversed = %v, want 0.5", got)
	}
	if got := Score(Evidence{}, st, 3).Context; got != 0 {
		t.Errorf("no ancestors = %v, want 0", got)
	}
}

func TestGeometry(t *testing.T) {
	st := StateFrom(snapOf(
		el("k0", "button", "a", "", "", -1, driver.Bounds{0, 0, 0, 0}),
		el("k1", "button", "b", "", "", -1, driver.Bounds{1000, 2000, 1000, 2000}),
		el("k2", "button", "c", "", "", -1, driver.Bounds{400, 800, 600, 1200}),
	), "s", "ELEMENT_NOT_FOUND")
	same := Evidence{Bounds: [4]float64{0.4, 0.4, 0.6, 0.6}, HasBounds: true}
	if got := Score(same, st, 2).Geometry; !near(got, 1) {
		t.Errorf("same center = %v", got)
	}
	corner := Evidence{Bounds: [4]float64{0, 0, 0, 0}, HasBounds: true}
	if got := Score(corner, st, 1).Geometry; !near(got, 0) {
		t.Errorf("opposite corner = %v", got)
	}
	if got := Score(Evidence{}, st, 2).Geometry; got != 0 {
		t.Errorf("no bounds = %v", got)
	}
}

func TestSibling(t *testing.T) {
	st := StateFrom(loginScreen(), "s", "ELEMENT_NOT_FOUND")
	ev := Evidence{Order: 3, HasOrder: true}
	if got := Score(ev, st, 3).Sibling; got != 1 {
		t.Errorf("same index = %v", got)
	}
	if got := Score(ev, st, 1).Sibling; !near(got, 1.0/3) {
		t.Errorf("two apart = %v", got)
	}
}

func TestIdentifierRedactedCandidateScoresZero(t *testing.T) {
	snap := loginScreen()
	snap.Elements[3].IDRedacted = true
	st := StateFrom(snap, "s", "ELEMENT_NOT_FOUND")
	if st.Elements[3].AccessibilityID != "" {
		t.Fatal("redacted id kept in state")
	}
	if got := Score(Evidence{AccessibilityID: "submit-login"}, st, 3).Identifier; got != 0 {
		t.Errorf("identifier = %v", got)
	}
}

func TestAncestorLabelsMatchCompiler(t *testing.T) {
	snap := loginScreen()
	snap.Elements[1].AccessibilityID = ""
	snap.Elements[1].ResourceID = "form_rid"
	snap.Elements[0].AccessibilityID = ""
	snap.Elements[0].Name = "الشاشة"
	st := StateFrom(snap, "s", "ELEMENT_NOT_FOUND")
	for idx := range snap.Elements {
		want := compiler.EvidenceOf(snap, idx, arabic.Exact, "").Fingerprint.Ancestors
		got := ancestorLabels(st.DistillerElements(), idx)
		if len(want) == 0 && len(got) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("element %d: healer %q, compiler %q", idx, got, want)
		}
	}
}

func TestEvidenceFromProfileAndLabel(t *testing.T) {
	old := selector.Selector{Atom: selector.Atom{Role: "button", Name: &selector.TextMatch{Value: "دخول", Match: arabic.ARSearch}}}
	ev := EvidenceFrom(old, nil)
	if ev.Profile != arabic.ARSearch || ev.Label != "دخول" || ev.HasOrder || ev.HasBounds {
		t.Fatalf("no fingerprint: %+v", ev)
	}
	fp := &testspec.Fingerprint{Role: "button", Text: "secret", Redacted: true, Match: "nfc", Bounds: [4]float64{0.1, 0.1, 0.2, 0.2}}
	ev = EvidenceFrom(selector.Selector{Atom: selector.Atom{AccessibilityID: "a"}}, fp)
	if ev.Label != "" || ev.Profile != arabic.NFC || !ev.HasBounds || !ev.HasOrder || ev.AccessibilityID != "a" {
		t.Fatalf("fingerprint: %+v", ev)
	}
}
