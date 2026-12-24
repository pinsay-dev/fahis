package assertion

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// snap builds a complete RTL snapshot; refs are snap_0001:<i> (1-based, as snapshot mints them).
func snap(platform driver.Platform, els ...distiller.Element) *snapshot.Snapshot {
	s := &snapshot.Snapshot{
		Metadata:   snapshot.Metadata{Platform: platform, LayoutDirection: "rtl", Locale: "ar-SA", Warnings: []string{}},
		SnapshotID: "snap_0001",
		Complete:   true,
		Elements:   make([]distiller.Element, len(els)),
	}
	for i, e := range els {
		e.Ref = fmt.Sprintf("snap_0001:%d", i+1)
		s.Elements[i] = e
	}
	return s
}

// rtlEl is a visible, enabled element with an id, text and bounds.
func rtlEl(id, text string, bounds driver.Bounds) distiller.Element {
	return distiller.Element{
		ResourceID: id, Role: distiller.RoleText, Text: text, Bounds: bounds,
		Enabled: true, Visible: true, LayoutDirection: "rtl", Actions: []string{},
	}
}

func bp(v bool) *bool { return &v }

func baseEls() []distiller.Element {
	login := rtlEl("login", "تسجيل الدخول", driver.Bounds{100, 100, 200, 150})
	login.Focused = bp(true)
	eng := rtlEl("eng", "Login", driver.Bounds{100, 200, 200, 250})
	eng.LayoutDirection = "ltr"
	eng.Enabled = false
	eng.Visible = false
	eng.Focused = bp(false)
	mixed := rtlEl("mixed", "Total: ١٢٣ SAR", driver.Bounds{0, 0, 1000, 1000})
	mixed.Focused = bp(true)
	bidi := rtlEl("bidi", "abc", driver.Bounds{300, 100, 400, 150})
	bidi.Truncated = true
	bidi.FullText = "abc\u202edef"
	secret := rtlEl("secret", "[REDACTED]", driver.Bounds{300, 200, 400, 250})
	secret.Sensitive = true
	diac := rtlEl("diac", "تَسْجِيل", driver.Bounds{500, 100, 600, 150})
	nofocus := rtlEl("nofocus", "x", driver.Bounds{500, 200, 600, 250})
	nodir := rtlEl("nodir", "y", driver.Bounds{500, 300, 600, 350})
	nodir.LayoutDirection = ""
	dup1 := rtlEl("dup", "d", driver.Bounds{0, 300, 10, 310})
	dup2 := rtlEl("dup", "d", driver.Bounds{0, 320, 10, 330})
	return []distiller.Element{login, eng, mixed, bidi, secret, diac, nofocus, nodir, dup1, dup2}
}

func TestEvaluateKinds(t *testing.T) {
	s := snap(driver.Android, baseEls()...)
	other := selp("mixed")
	tests := []struct {
		name string
		p    Predicate
		sat  bool
		cnt  int
		rsn  string
		obs  string
	}{
		{"exists satisfied", Predicate{Kind: KindExists, Selector: sel("login")}, true, 1, "", ""},
		{"exists not satisfied", Predicate{Kind: KindExists, Selector: sel("zzz")}, false, 0, "not_found", ""},
		{"exists ambiguous still satisfied", Predicate{Kind: KindExists, Selector: sel("dup")}, true, 2, "", ""},
		{"absent satisfied", Predicate{Kind: KindAbsent, Selector: sel("zzz")}, true, 0, "", ""},
		{"absent not satisfied", Predicate{Kind: KindAbsent, Selector: sel("login")}, false, 1, "mismatch", ""},
		{"count satisfied", Predicate{Kind: KindCount, Selector: sel("dup"), Expected: IntExpected(2)}, true, 2, "", ""},
		{"count not satisfied", Predicate{Kind: KindCount, Selector: sel("dup"), Expected: IntExpected(1)}, false, 2, "mismatch", ""},
		{"visible satisfied", Predicate{Kind: KindVisible, Selector: sel("login")}, true, 1, "", ""},
		{"visible not satisfied", Predicate{Kind: KindVisible, Selector: sel("eng")}, false, 1, "mismatch", ""},
		{"enabled satisfied", Predicate{Kind: KindEnabled, Selector: sel("login")}, true, 1, "", ""},
		{"enabled not satisfied", Predicate{Kind: KindEnabled, Selector: sel("eng")}, false, 1, "mismatch", ""},
		{"focused satisfied", Predicate{Kind: KindFocused, Selector: sel("login")}, true, 1, "", ""},
		{"focused not satisfied", Predicate{Kind: KindFocused, Selector: sel("eng")}, false, 1, "mismatch", ""},
		{"text exact satisfied", Predicate{Kind: KindText, Selector: sel("login"), Expected: StringExpected("تسجيل الدخول")}, true, 1, "", "تسجيل الدخول"},
		{"text exact not satisfied", Predicate{Kind: KindText, Selector: sel("login"), Expected: StringExpected("Login")}, false, 1, "mismatch", "تسجيل الدخول"},
		{"text mixed", Predicate{Kind: KindText, Selector: sel("mixed"), Expected: StringExpected("Total: ١٢٣ SAR")}, true, 1, "", "Total: ١٢٣ SAR"},
		{"text ar-search matches diacritic-free", Predicate{Kind: KindText, Selector: sel("diac"), Expected: StringExpected("تسجيل"), Match: "ar-search"}, true, 1, "", "تَسْجِيل"},
		{"text exact does not match diacritic-free", Predicate{Kind: KindText, Selector: sel("diac"), Expected: StringExpected("تسجيل"), Match: "exact"}, false, 1, "mismatch", "تَسْجِيل"},
		{"text uses FullText", Predicate{Kind: KindText, Selector: sel("bidi"), Expected: StringExpected("abc\u202edef")}, true, 1, "", "abc\u202edef"},
		{"layout_direction satisfied", Predicate{Kind: KindLayoutDirection, Selector: sel("login"), Expected: StringExpected("rtl")}, true, 1, "", "rtl"},
		{"layout_direction not satisfied", Predicate{Kind: KindLayoutDirection, Selector: sel("eng"), Expected: StringExpected("rtl")}, false, 1, "mismatch", "ltr"},
		{"within_bounds satisfied", Predicate{Kind: KindWithinBounds, Selector: sel("login"), Other: other}, true, 1, "", ""},
		{"within_bounds not satisfied", Predicate{Kind: KindWithinBounds, Selector: sel("mixed"), Other: selp("login")}, false, 1, "mismatch", ""},
		{"relation satisfied", Predicate{Kind: KindRelation, Selector: sel("login"), Other: selp("bidi"), Relation: LeftOf}, true, 1, "", ""},
		{"relation not satisfied", Predicate{Kind: KindRelation, Selector: sel("login"), Other: selp("bidi"), Relation: RightOf}, false, 1, "mismatch", ""},
		{"relation aligned_start rtl", Predicate{Kind: KindRelation, Selector: sel("login"), Other: selp("eng"), Relation: AlignedStart, Direction: "rtl"}, true, 1, "", ""},
		{"no_bidi_controls satisfied", Predicate{Kind: KindNoBidiControls, Selector: sel("login")}, true, 1, "", ""},
		{"no_bidi_controls inspects original text", Predicate{Kind: KindNoBidiControls, Selector: sel("bidi")}, false, 1, "mismatch", "bidi_controls"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Evaluate(tt.p, s, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if c.Satisfied != tt.sat || c.Count != tt.cnt || c.Reason != tt.rsn || c.Observed != tt.obs {
				t.Fatalf("check = %+v, want sat=%v count=%d reason=%q observed=%q", c, tt.sat, tt.cnt, tt.rsn, tt.obs)
			}
			if c.Kind != tt.p.Kind || c.SnapshotID != "snap_0001" {
				t.Fatalf("kind/snapshot = %q/%q", c.Kind, c.SnapshotID)
			}
		})
	}
}

func TestEvaluateRefs(t *testing.T) {
	s := snap(driver.Android, baseEls()...)
	c, err := Evaluate(Predicate{Kind: KindRelation, Selector: sel("login"), Other: selp("bidi"), Relation: LeftOf}, s, Options{})
	if err != nil || c.Subject != "snap_0001:1" || c.Other != "snap_0001:4" || c.OtherCount == nil || *c.OtherCount != 1 {
		t.Fatalf("check = %+v, %v", c, err)
	}
	c, _ = Evaluate(Predicate{Kind: KindExists, Selector: sel("login")}, s, Options{})
	if c.Subject != "" || c.OtherCount != nil {
		t.Fatalf("exists must not set subject: %+v", c)
	}
}

func TestEvaluateUniqueSubject(t *testing.T) {
	s := snap(driver.Android, baseEls()...)
	kinds := []Predicate{
		{Kind: KindVisible, Selector: sel("zzz")},
		{Kind: KindEnabled, Selector: sel("zzz")},
		{Kind: KindFocused, Selector: sel("zzz")},
		{Kind: KindText, Selector: sel("zzz"), Expected: StringExpected("x")},
		{Kind: KindLayoutDirection, Selector: sel("zzz"), Expected: StringExpected("rtl")},
		{Kind: KindWithinBounds, Selector: sel("zzz"), Other: selp("mixed")},
		{Kind: KindRelation, Selector: sel("zzz"), Other: selp("mixed"), Relation: Above},
		{Kind: KindNoOverflow, Selector: sel("zzz")},
		{Kind: KindNoBidiControls, Selector: sel("zzz")},
	}
	for _, p := range kinds {
		t.Run(string(p.Kind)+" not_found", func(t *testing.T) {
			c, err := Evaluate(p, s, Options{})
			if err != nil || c.Satisfied || c.Reason != "not_found" || c.Count != 0 || c.Subject != "" {
				t.Fatalf("check = %+v, %v", c, err)
			}
		})
		t.Run(string(p.Kind)+" ambiguous", func(t *testing.T) {
			p := p
			p.Selector = sel("dup")
			c, err := Evaluate(p, s, Options{})
			if err != nil || c.Satisfied || c.Reason != "ambiguous" || c.Count != 2 || c.Subject != "" {
				t.Fatalf("check = %+v, %v", c, err)
			}
		})
	}
	for _, rel := range []Predicate{
		{Kind: KindWithinBounds, Selector: sel("login"), Other: selp("zzz")},
		{Kind: KindRelation, Selector: sel("login"), Other: selp("zzz"), Relation: Above},
	} {
		t.Run(string(rel.Kind)+" other_not_found", func(t *testing.T) {
			c, err := Evaluate(rel, s, Options{})
			if err != nil || c.Satisfied || c.Reason != "other_not_found" || c.OtherCount == nil || *c.OtherCount != 0 || c.Subject != "snap_0001:1" {
				t.Fatalf("check = %+v, %v", c, err)
			}
		})
		t.Run(string(rel.Kind)+" other_ambiguous", func(t *testing.T) {
			rel := rel
			rel.Other = selp("dup")
			c, err := Evaluate(rel, s, Options{})
			if err != nil || c.Satisfied || c.Reason != "other_ambiguous" || c.OtherCount == nil || *c.OtherCount != 2 || c.Other != "" {
				t.Fatalf("check = %+v, %v", c, err)
			}
		})
		t.Run(string(rel.Kind)+" subject failure reported first", func(t *testing.T) {
			rel := rel
			rel.Selector = sel("zzz")
			rel.Other = selp("dup")
			c, _ := Evaluate(rel, s, Options{})
			if c.Reason != "not_found" || c.OtherCount != nil {
				t.Fatalf("check = %+v", c)
			}
		})
	}
}

func TestEvaluateSensitiveText(t *testing.T) {
	s := snap(driver.Android, baseEls()...)
	const raw = "hunter2-raw-secret"
	c, err := Evaluate(Predicate{Kind: KindText, Selector: sel("secret"), Expected: StringExpected(raw)}, s, Options{})
	if err != nil || c.Satisfied || c.Observed != "[REDACTED]" {
		t.Fatalf("check = %+v, %v", c, err)
	}
	if strings.Contains(fmt.Sprintf("%+v", c), raw) {
		t.Fatal("expected value leaked into Check")
	}
	// The snapshot holds the redacted value, so comparing against it still works and stays redacted.
	c, _ = Evaluate(Predicate{Kind: KindText, Selector: sel("secret"), Expected: StringExpected("[REDACTED]")}, s, Options{})
	if !c.Satisfied || c.Observed != "[REDACTED]" {
		t.Fatalf("check = %+v", c)
	}
}

func TestEvaluateSensitiveMasking(t *testing.T) {
	el := rtlEl("hidden", "[REDACTED]", driver.Bounds{0, 0, 10, 10})
	el.Sensitive = true
	el.FullText = "raw-secret-ELEMENT"
	s := snap(driver.Android, el)
	for _, exp := range []string{"raw-secret-EXPECTED", "[REDACTED]"} {
		c, err := Evaluate(Predicate{Kind: KindText, Selector: sel("hidden"), Expected: StringExpected(exp)}, s, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if want := exp == "[REDACTED]"; c.Satisfied != want {
			t.Fatalf("expected %q: satisfied = %v, want %v", exp, c.Satisfied, want)
		}
		if c.Observed != "[REDACTED]" {
			t.Fatalf("Observed = %q", c.Observed)
		}
		raw, _ := json.Marshal(c)
		if strings.Contains(string(raw), "raw-secret-ELEMENT") || strings.Contains(string(raw), "raw-secret-EXPECTED") {
			t.Fatalf("check leaks raw text: %s", raw)
		}
	}
}

func TestEvaluateTinyExponentExpectedRejected(t *testing.T) {
	var p Predicate
	if err := strictjson.Decode([]byte(`{"kind":"count","selector":{"resourceId":"a"},"expected":1e-400}`), &p, strictjson.Options{}); err == nil {
		c, err := Evaluate(p, snap(driver.Android), Options{})
		wantInvalid(t, err)
		if c != (Check{}) {
			t.Fatalf("check = %+v", c)
		}
	}
}

func TestEvaluateErrors(t *testing.T) {
	s := snap(driver.Android, baseEls()...)
	incomplete := snap(driver.Android, baseEls()...)
	incomplete.Complete = false
	tests := []struct {
		name string
		p    Predicate
		s    *snapshot.Snapshot
		o    Options
		code errcode.Code
	}{
		{"focused nil", Predicate{Kind: KindFocused, Selector: sel("nofocus")}, s, Options{}, errcode.UnsupportedCapability},
		{"layout_direction empty", Predicate{Kind: KindLayoutDirection, Selector: sel("nodir"), Expected: StringExpected("rtl")}, s, Options{}, errcode.UnsupportedCapability},
		{"no_bidi_controls sensitive", Predicate{Kind: KindNoBidiControls, Selector: sel("secret")}, s, Options{}, errcode.UnsupportedCapability},
		{"no_overflow android", Predicate{Kind: KindNoOverflow, Selector: sel("login")}, s, Options{}, errcode.UnsupportedCapability},
		{"no_overflow android-tv", Predicate{Kind: KindNoOverflow, Selector: sel("login")}, snap(driver.AndroidTV, baseEls()...), Options{}, errcode.UnsupportedCapability},
		{"no_overflow ios", Predicate{Kind: KindNoOverflow, Selector: sel("login")}, snap(driver.IOS, baseEls()...), Options{}, errcode.UnsupportedCapability},
		{"no_overflow tvos", Predicate{Kind: KindNoOverflow, Selector: sel("login")}, snap(driver.TVOS, baseEls()...), Options{}, errcode.UnsupportedCapability},
		{"no_overflow tizen nil Overflow", Predicate{Kind: KindNoOverflow, Selector: sel("login")}, snap(driver.Tizen, baseEls()...), Options{}, errcode.UnsupportedCapability},
		{"no_overflow tizen metrics unavailable", Predicate{Kind: KindNoOverflow, Selector: sel("login")}, snap(driver.Tizen, baseEls()...),
			Options{Overflow: func(distiller.Element) (OverflowMetrics, bool) { return OverflowMetrics{}, false }}, errcode.UnsupportedCapability},
		{"visual_match", Predicate{Kind: KindVisualMatch, Selector: sel("login"), Baseline: "home"}, s, Options{}, errcode.UnavailableFeature},
		{"incomplete snapshot", Predicate{Kind: KindExists, Selector: sel("login")}, incomplete, Options{}, errcode.InvalidInput},
		{"nil snapshot", Predicate{Kind: KindExists, Selector: sel("login")}, nil, Options{}, errcode.InvalidInput},
		{"invalid predicate", Predicate{Kind: KindCount, Selector: sel("login")}, s, Options{}, errcode.InvalidInput},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Evaluate(tt.p, tt.s, tt.o)
			e, ok := errcode.As(err)
			if !ok || e.Code != tt.code {
				t.Fatalf("err = %v, want %s", err, tt.code)
			}
			if c != (Check{}) {
				t.Fatalf("error must not return a Check: %+v", c)
			}
		})
	}
}

func TestEvaluateNoOverflowTizen(t *testing.T) {
	s := snap(driver.Tizen, baseEls()...)
	metrics := func(sw, sh float64) Options {
		return Options{Overflow: func(el distiller.Element) (OverflowMetrics, bool) {
			if el.ResourceID != "login" {
				return OverflowMetrics{}, false
			}
			return OverflowMetrics{ClientWidth: 100, ClientHeight: 50, ScrollWidth: sw, ScrollHeight: sh}, true
		}}
	}
	tests := []struct {
		name string
		tol  float64
		sw   float64
		sat  bool
		obs  string
	}{
		{"fits", 0, 100, true, "scroll 100x50 client 100x50"},
		{"overflows by 3 tol 0", 0, 103, false, "scroll 103x50 client 100x50"},
		{"overflows by 3 tol 3", 3, 103, true, "scroll 103x50 client 100x50"},
		{"overflows by 3 tol 2", 2, 103, false, "scroll 103x50 client 100x50"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := Predicate{Kind: KindNoOverflow, Selector: sel("login"), TolerancePx: fp(tt.tol)}
			c, err := Evaluate(p, s, metrics(tt.sw, 50))
			if err != nil || c.Satisfied != tt.sat || c.Observed != tt.obs {
				t.Fatalf("check = %+v, %v", c, err)
			}
			if !tt.sat && c.Reason != "mismatch" {
				t.Fatalf("reason = %q", c.Reason)
			}
		})
	}
	t.Run("vertical overflow", func(t *testing.T) {
		c, err := Evaluate(Predicate{Kind: KindNoOverflow, Selector: sel("login")}, s, metrics(100, 60))
		if err != nil || c.Satisfied {
			t.Fatalf("check = %+v, %v", c, err)
		}
	})
}

func TestEvaluateSearchesAllElements(t *testing.T) {
	els := make([]distiller.Element, 300)
	for i := range els {
		els[i] = rtlEl(fmt.Sprintf("n%d", i), "x", driver.Bounds{0, i, 10, i + 1})
	}
	els[299].ResourceID = "last"
	s := snap(driver.Android, els...)
	c, err := Evaluate(Predicate{Kind: KindAbsent, Selector: sel("last")}, s, Options{})
	if err != nil || c.Satisfied || c.Count != 1 {
		t.Fatalf("absent: %+v, %v", c, err)
	}
	c, err = Evaluate(Predicate{Kind: KindCount, Selector: sel("last"), Expected: IntExpected(1)}, s, Options{})
	if err != nil || !c.Satisfied {
		t.Fatalf("count: %+v, %v", c, err)
	}
	c, err = Evaluate(Predicate{Kind: KindVisible, Selector: sel("last")}, s, Options{})
	if err != nil || !c.Satisfied || c.Subject != "snap_0001:300" {
		t.Fatalf("visible: %+v, %v", c, err)
	}
}

func TestEvaluateTextModesAndDetail(t *testing.T) {
	secret := rtlEl("pw", "الخطوة ١ من ٣", driver.Bounds{0, 0, 10, 10})
	secret.Sensitive = true
	s := snap(driver.Android, rtlEl("step", "الخطوة ١ من ٣", driver.Bounds{0, 0, 10, 10}), secret)
	str := func(v string) *string { return &v }
	sel := func(id string) selector.Selector { return selector.Selector{Atom: selector.Atom{ResourceID: id}} }
	tests := []struct {
		name       string
		p          Predicate
		sat        bool
		wantDetail string // substring; "" means Detail must be empty
	}{
		{"contains", Predicate{Kind: KindText, Selector: sel("step"), Contains: str("1 من 3")}, true, ""},
		{"regex", Predicate{Kind: KindText, Selector: sel("step"), Regex: str(".*١ من ٣.*")}, true, ""},
		{"regex mismatch", Predicate{Kind: KindText, Selector: sel("step"), Regex: str(".*2 من 3.*")}, false, "regex"},
		{"equals mismatch", Predicate{Kind: KindText, Selector: sel("step"), Expected: StringExpected("الخطوة 2 من 3")}, false, "first difference at character 8"},
		{"negate pass", Predicate{Kind: KindText, Selector: sel("step"), Contains: str("zzz"), Negate: true}, true, ""},
		{"negate fail", Predicate{Kind: KindText, Selector: sel("step"), Contains: str("من"), Negate: true}, false, "negate: text matched"},
		{"sensitive no detail", Predicate{Kind: KindText, Selector: sel("pw"), Expected: StringExpected("other")}, false, ""},
	}
	for _, tt := range tests {
		c, err := Evaluate(tt.p, s, Options{})
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if c.Satisfied != tt.sat || c.Match != "ar" {
			t.Errorf("%s: %+v", tt.name, c)
		}
		if (tt.wantDetail == "") != (c.Detail == "") || !strings.Contains(c.Detail, tt.wantDetail) {
			t.Errorf("%s: detail %q, want containing %q", tt.name, c.Detail, tt.wantDetail)
		}
	}
	nf := Predicate{Kind: KindVisible, Selector: selector.Selector{Atom: selector.Atom{Text: selector.Equals("الخطوة 2 من 3", "")}}}
	c, err := Evaluate(nf, s, Options{})
	if err != nil || c.Reason != "not_found" || !strings.Contains(c.Detail, "nearest: match ar") || strings.Contains(c.Detail, "REDACTED") {
		t.Fatalf("not_found: %+v %v", c, err)
	}
	for _, bad := range []Predicate{
		{Kind: KindText, Selector: sel("step")},
		{Kind: KindText, Selector: sel("step"), Expected: StringExpected("a"), Contains: str("a")},
		{Kind: KindText, Selector: sel("step"), Contains: str("")},
		{Kind: KindText, Selector: sel("step"), Regex: str("(")},
		{Kind: KindExists, Selector: sel("step"), Negate: true},
		{Kind: KindExists, Selector: sel("step"), Contains: str("a")},
	} {
		if _, err := bad.Normalize(); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

// TestEvaluateExistsNoMatchIsNotFound: an exists whose selector matches nothing, also with state visible:false, is
// not_found (oss benchmark F7), never mismatch.
func TestEvaluateExistsNoMatchIsNotFound(t *testing.T) {
	s := snap(driver.Android, baseEls()...)
	hidden := sel("login")
	f := false
	hidden.State = &selector.State{Visible: &f}
	for name, p := range map[string]Predicate{
		"no match":      {Kind: KindExists, Selector: sel("zzz")},
		"visible false": {Kind: KindExists, Selector: hidden},
	} {
		c, err := Evaluate(p, s, Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if c.Satisfied || c.Reason != "not_found" || c.Count != 0 {
			t.Fatalf("%s: check = %+v, want unsatisfied not_found with count 0", name, c)
		}
	}
	// With a text selector the failure names the nearest elements.
	tsel := selector.Selector{Atom: selector.Atom{Text: &selector.TextMatch{Value: "Logi"}}}
	c, err := Evaluate(Predicate{Kind: KindExists, Selector: tsel}, s, Options{})
	if err != nil || c.Reason != "not_found" || !strings.Contains(c.Detail, "nearest:") {
		t.Fatalf("text selector: check = %+v, err %v; want not_found with a nearest: line", c, err)
	}
}

// A label inside a focused container does not pass focused (the container holds many cards), and within_bounds
// with the focused element as other, the form FocusHint gives, tells the label inside from the one in another card.
func TestEvaluateFocusedAncestor(t *testing.T) {
	card := rtlEl("card", "", driver.Bounds{0, 0, 100, 100})
	card.Key, card.Focused = "k1", bp(true)
	one := rtlEl("one", "One", driver.Bounds{0, 0, 50, 10})
	one.Key, one.ParentKey, one.Focused = "k2", "k1", bp(false)
	two := rtlEl("two", "Two", driver.Bounds{0, 20, 50, 30})
	two.Key, two.ParentKey, two.Focused = "k3", "k1", bp(false)
	card2 := rtlEl("card2", "", driver.Bounds{0, 200, 100, 300})
	card2.Key, card2.Focused = "k4", bp(false)
	far := rtlEl("far", "Far", driver.Bounds{0, 200, 50, 210})
	far.Key, far.ParentKey, far.Focused = "k5", "k4", bp(false)
	s := snap(driver.Android, card, one, two, card2, far)
	for _, id := range []string{"one", "two"} {
		c, err := Evaluate(Predicate{Kind: KindFocused, Selector: sel(id)}, s, Options{})
		if err != nil || c.Satisfied {
			t.Fatalf("focused %s: %+v, %v", id, c, err)
		}
	}
	yes := true
	focusedAny := &selector.Selector{Atom: selector.Atom{ResourceIDRegex: ".*"}, State: &selector.State{Focused: &yes}}
	for id, want := range map[string]bool{"one": true, "two": true, "far": false} {
		c, err := Evaluate(Predicate{Kind: KindWithinBounds, Selector: sel(id), Other: focusedAny}, s, Options{})
		if err != nil || c.Satisfied != want {
			t.Fatalf("within_bounds %s: %+v, %v (want %v)", id, c, err, want)
		}
	}
}

// With several focused elements on the path, the FocusHint selector matches more than one: other_ambiguous. That is
// why FocusPathHint names the element instead.
func TestEvaluateFocusHintSelectorOnFocusPath(t *testing.T) {
	outer := rtlEl("outer", "", driver.Bounds{0, 0, 200, 200})
	outer.Key, outer.Focused = "k1", bp(true)
	card := rtlEl("card", "", driver.Bounds{0, 0, 100, 100})
	card.Key, card.ParentKey, card.Focused = "k2", "k1", bp(true)
	label := rtlEl("label", "Title", driver.Bounds{0, 0, 50, 10})
	label.Key, label.ParentKey, label.Focused = "k3", "k2", bp(false)
	s := snap(driver.Android, outer, card, label)
	yes := true
	focusedAny := &selector.Selector{Atom: selector.Atom{ResourceIDRegex: ".*"}, State: &selector.State{Focused: &yes}}
	c, err := Evaluate(Predicate{Kind: KindWithinBounds, Selector: sel("label"), Other: focusedAny}, s, Options{})
	if err != nil || c.Satisfied || c.Reason != "other_ambiguous" {
		t.Fatalf("check = %+v, err %v; want other_ambiguous", c, err)
	}
}

// A dialog over a card that stays lit: two elements have focus. The check names no winner; its hint points at within,
// and with within only the element lit inside the dialog is judged.
func TestTwoFocusedElementsNeedWithin(t *testing.T) {
	at := func(id, key, parent string, parentIndex int, b driver.Bounds, focused bool) distiller.Element {
		el := rtlEl(id, "", b)
		el.Key, el.ParentKey, el.ParentIndex, el.Focused = key, parent, parentIndex, bp(focused)
		return el
	}
	s := snap(driver.Tizen,
		at("card", "k1", "", -1, driver.Bounds{0, 0, 200, 200}, true),
		at("card-title", "k2", "k1", 0, driver.Bounds{0, 0, 50, 10}, false),
		at("dialog", "k3", "", -1, driver.Bounds{0, 0, 400, 400}, false),
		at("ok", "k4", "k3", 2, driver.Bounds{0, 300, 100, 400}, true),
		at("ok-label", "k5", "k4", 3, driver.Bounds{0, 310, 50, 320}, false),
	)
	yes := true
	lit := selector.Selector{Atom: selector.Atom{ResourceIDRegex: ".*"}, State: &selector.State{Focused: &yes}}
	eval := func(p Predicate) Check {
		t.Helper()
		c, err := Evaluate(p, s, Options{})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := eval(Predicate{Kind: KindWithinBounds, Selector: sel("ok-label"), Other: &lit})
	if c.Satisfied || c.Reason != reasonOtherAmbiguous || HintFor(c, s) != OtherAmbiguousHint {
		t.Errorf("other: %+v, hint %q", c, HintFor(c, s))
	}
	c = eval(Predicate{Kind: KindEnabled, Selector: lit})
	if c.Satisfied || c.Reason != reasonAmbiguous || HintFor(c, s) != AmbiguousHint {
		t.Errorf("selector: %+v, hint %q", c, HintFor(c, s))
	}
	lit.Within = &selector.Atom{ResourceID: "dialog"}
	for id, want := range map[string]bool{"ok-label": true, "card-title": false} {
		if c := eval(Predicate{Kind: KindWithinBounds, Selector: sel(id), Other: &lit}); c.Satisfied != want || HintFor(c, s) != "" {
			t.Errorf("within the dialog, %s: %+v, hint %q", id, c, HintFor(c, s))
		}
	}
}

// The selector a hint tells the caller to use must be one Fahis accepts.
func TestHintSelectorsAreValid(t *testing.T) {
	for _, hint := range []string{ManyFocusedHint, FocusHint} {
		from := strings.Index(hint, "{resourceIdRegex")
		if from < 0 {
			t.Fatalf("no whole selector in %q", hint)
		}
		text := strings.TrimSuffix(hint[from:], ")")
		text = regexp.MustCompile(`(\w+): `).ReplaceAllString(text, `"$1": `)
		var s selector.Selector
		if err := json.Unmarshal([]byte(text), &s); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if err := s.Validate(); err != nil || s.State == nil {
			t.Errorf("%s: %v", text, err)
		}
	}
}
