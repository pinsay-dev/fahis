package assertion

import (
	"encoding/json"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

func sel(id string) selector.Selector { return selector.Selector{Atom: selector.Atom{ResourceID: id}} }
func selp(id string) *selector.Selector {
	s := sel(id)
	return &s
}
func fp(f float64) *float64 { return &f }

func wantInvalid(t *testing.T, err error) {
	t.Helper()
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.InvalidInput {
		t.Fatalf("err = %v, want INVALID_INPUT", err)
	}
}

func TestPredicateJSONRoundTrip(t *testing.T) {
	preds := []Predicate{
		{Kind: KindExists, Selector: sel("a")},
		{Kind: KindAbsent, Selector: sel("a")},
		{Kind: KindCount, Selector: sel("a"), Expected: IntExpected(3)},
		{Kind: KindVisible, Selector: sel("a")},
		{Kind: KindEnabled, Selector: sel("a")},
		{Kind: KindFocused, Selector: sel("a")},
		{Kind: KindText, Selector: sel("a"), Expected: StringExpected("تسجيل الدخول"), Match: "ar-search"},
		{Kind: KindLayoutDirection, Selector: sel("a"), Expected: StringExpected("rtl")},
		{Kind: KindWithinBounds, Selector: sel("a"), Other: selp("b"), TolerancePx: fp(2)},
		{Kind: KindRelation, Selector: sel("a"), Other: selp("b"), Relation: AlignedStart, Direction: "rtl", TolerancePx: fp(1.5)},
		{Kind: KindNoOverflow, Selector: sel("a"), TolerancePx: fp(0)},
		{Kind: KindNoBidiControls, Selector: sel("a")},
		{Kind: KindVisualMatch, Selector: sel("a"), Baseline: "home", MaxDiffRatio: fp(0.01)},
	}
	for _, p := range preds {
		t.Run(string(p.Kind), func(t *testing.T) {
			raw, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			var got Predicate
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatalf("%s: %v", raw, err)
			}
			got.present = 0 // JSON member presence is not part of the value
			if !reflect.DeepEqual(got, p) {
				t.Fatalf("round trip: got %+v, want %+v (json %s)", got, p, raw)
			}
		})
	}
}

func TestExpectedDecoding(t *testing.T) {
	tests := []struct {
		in      string
		wantStr string
		wantInt int
		kind    string // "str", "int", "err"
	}{
		{`"a"`, "a", 0, "str"},
		{`0`, "", 0, "int"},
		{`3`, "", 3, "int"},
		{`3.0`, "", 3, "int"},
		{`1.5`, "", 0, "err"},
		{`-1`, "", 0, "err"},
		{`true`, "", 0, "err"},
		{`null`, "", 0, "err"},
		{`1e400`, "", 0, "err"},
		{`30e-1`, "", 3, "int"},
		{`1e2`, "", 100, "int"},
		{`1E+2`, "", 100, "int"},
		{`-0`, "", 0, "int"},
		{`-0.0`, "", 0, "int"},
		{`0e999`, "", 0, "int"},
		{`2147483648`, "", 2147483648, "int"},
		{`2147483648.0`, "", 2147483648, "int"},
		{strconv.Itoa(math.MaxInt), "", math.MaxInt, "int"},
		{`9223372036854775808`, "", 0, "err"},
		{`1.00000000000000001`, "", 0, "err"},
		{`0.99999999999999999`, "", 0, "err"},
		{`1e-400`, "", 0, "err"},
		{`1e65`, "", 0, "err"},
		{`1e-65`, "", 0, "err"},
		{`01`, "", 0, "err"},
		{`1.`, "", 0, "err"},
		{`+1`, "", 0, "err"},
		{`1e99999999999999999999`, "", 0, "err"},
		{`1` + strings.Repeat("0", 70), "", 0, "err"},
		{`{}`, "", 0, "err"},
		{`[1]`, "", 0, "err"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			var e Expected
			err := e.UnmarshalJSON([]byte(tt.in))
			switch tt.kind {
			case "err":
				wantInvalid(t, err)
			case "str":
				if err != nil || e.Str == nil || e.Int != nil || *e.Str != tt.wantStr {
					t.Fatalf("got %+v, %v", e, err)
				}
			case "int":
				if err != nil || e.Int == nil || e.Str != nil || *e.Int != tt.wantInt {
					t.Fatalf("got %+v, %v", e, err)
				}
			}
		})
	}
	// Through a predicate, non-pointer decoding paths are the same.
	var p Predicate
	if err := json.Unmarshal([]byte(`{"kind":"count","selector":{"resourceId":"a"},"expected":-1}`), &p); err == nil {
		t.Fatal("negative expected accepted")
	}
}

func TestExpectedMarshal(t *testing.T) {
	if _, err := (Expected{}).MarshalJSON(); err == nil {
		t.Fatal("empty Expected marshaled")
	}
	s, n := "x", 1
	if _, err := (Expected{Str: &s, Int: &n}).MarshalJSON(); err == nil {
		t.Fatal("double Expected marshaled")
	}
}

func TestNormalizeValid(t *testing.T) {
	long := make([]byte, 256)
	for i := range long {
		long[i] = 'a'
	}
	tests := []Predicate{
		{Kind: KindExists, Selector: sel("a")},
		{Kind: KindAbsent, Selector: sel("a")},
		{Kind: KindCount, Selector: sel("a"), Expected: IntExpected(0)},
		{Kind: KindVisible, Selector: sel("a")},
		{Kind: KindEnabled, Selector: sel("a")},
		{Kind: KindFocused, Selector: sel("a")},
		{Kind: KindText, Selector: sel("a"), Expected: StringExpected("x")},
		{Kind: KindText, Selector: sel("a"), Expected: StringExpected("x"), Match: "nfc"},
		{Kind: KindLayoutDirection, Selector: sel("a"), Expected: StringExpected("ltr")},
		{Kind: KindWithinBounds, Selector: sel("a"), Other: selp("b")},
		{Kind: KindRelation, Selector: sel("a"), Other: selp("b"), Relation: LeftOf},
		{Kind: KindRelation, Selector: sel("a"), Other: selp("b"), Relation: AlignedStart, Direction: "ltr", TolerancePx: fp(100)},
		{Kind: KindNoOverflow, Selector: sel("a")},
		{Kind: KindNoBidiControls, Selector: sel("a")},
		{Kind: KindVisualMatch, Selector: sel("a"), Baseline: string(long), MaxDiffRatio: fp(1)},
	}
	for _, p := range tests {
		t.Run(string(p.Kind), func(t *testing.T) {
			if _, err := p.Normalize(); err != nil {
				t.Fatalf("Normalize: %v", err)
			}
		})
	}
}

func TestNormalizeRejects(t *testing.T) {
	bad := fp(100.5)
	tests := []struct {
		name string
		p    Predicate
	}{
		{"unknown kind", Predicate{Kind: "hover", Selector: sel("a")}},
		{"empty kind", Predicate{Selector: sel("a")}},
		{"invalid selector", Predicate{Kind: KindExists}},
		{"exists with tolerancePx", Predicate{Kind: KindExists, Selector: sel("a"), TolerancePx: fp(0)}},
		{"exists with expected", Predicate{Kind: KindExists, Selector: sel("a"), Expected: IntExpected(1)}},
		{"absent with other", Predicate{Kind: KindAbsent, Selector: sel("a"), Other: selp("b")}},
		{"visible with match", Predicate{Kind: KindVisible, Selector: sel("a"), Match: "exact"}},
		{"enabled with relation", Predicate{Kind: KindEnabled, Selector: sel("a"), Relation: LeftOf}},
		{"focused with direction", Predicate{Kind: KindFocused, Selector: sel("a"), Direction: "ltr"}},
		{"no_bidi_controls with baseline", Predicate{Kind: KindNoBidiControls, Selector: sel("a"), Baseline: "x"}},
		{"count with match", Predicate{Kind: KindCount, Selector: sel("a"), Expected: IntExpected(1), Match: "exact"}},
		{"count missing expected", Predicate{Kind: KindCount, Selector: sel("a")}},
		{"count with string expected", Predicate{Kind: KindCount, Selector: sel("a"), Expected: StringExpected("1")}},
		{"count with negative expected", Predicate{Kind: KindCount, Selector: sel("a"), Expected: IntExpected(-1)}},
		{"expected with both set", Predicate{Kind: KindCount, Selector: sel("a"), Expected: &Expected{Str: new(string), Int: new(int)}}},
		{"text missing expected", Predicate{Kind: KindText, Selector: sel("a")}},
		{"text with int expected", Predicate{Kind: KindText, Selector: sel("a"), Expected: IntExpected(1)}},
		{"text unknown match", Predicate{Kind: KindText, Selector: sel("a"), Expected: StringExpected("x"), Match: "fuzzy"}},
		{"text with other", Predicate{Kind: KindText, Selector: sel("a"), Expected: StringExpected("x"), Other: selp("b")}},
		{"layout_direction missing expected", Predicate{Kind: KindLayoutDirection, Selector: sel("a")}},
		{"layout_direction bad value", Predicate{Kind: KindLayoutDirection, Selector: sel("a"), Expected: StringExpected("up")}},
		{"layout_direction int", Predicate{Kind: KindLayoutDirection, Selector: sel("a"), Expected: IntExpected(1)}},
		{"layout_direction with match", Predicate{Kind: KindLayoutDirection, Selector: sel("a"), Expected: StringExpected("rtl"), Match: "exact"}},
		{"within_bounds missing other", Predicate{Kind: KindWithinBounds, Selector: sel("a")}},
		{"within_bounds invalid other", Predicate{Kind: KindWithinBounds, Selector: sel("a"), Other: &selector.Selector{}}},
		{"within_bounds tolerance 100.5", Predicate{Kind: KindWithinBounds, Selector: sel("a"), Other: selp("b"), TolerancePx: bad}},
		{"within_bounds negative tolerance", Predicate{Kind: KindWithinBounds, Selector: sel("a"), Other: selp("b"), TolerancePx: fp(-1)}},
		{"within_bounds with relation", Predicate{Kind: KindWithinBounds, Selector: sel("a"), Other: selp("b"), Relation: Above}},
		{"relation missing other", Predicate{Kind: KindRelation, Selector: sel("a"), Relation: LeftOf}},
		{"relation missing relation", Predicate{Kind: KindRelation, Selector: sel("a"), Other: selp("b")}},
		{"relation unknown", Predicate{Kind: KindRelation, Selector: sel("a"), Other: selp("b"), Relation: "beside"}},
		{"relation left_of with direction", Predicate{Kind: KindRelation, Selector: sel("a"), Other: selp("b"), Relation: LeftOf, Direction: "ltr"}},
		{"relation aligned_start without direction", Predicate{Kind: KindRelation, Selector: sel("a"), Other: selp("b"), Relation: AlignedStart}},
		{"relation aligned_start bad direction", Predicate{Kind: KindRelation, Selector: sel("a"), Other: selp("b"), Relation: AlignedStart, Direction: "up"}},
		{"relation tolerance NaN", Predicate{Kind: KindRelation, Selector: sel("a"), Other: selp("b"), Relation: Above, TolerancePx: fp(nan())}},
		{"relation tolerance Inf", Predicate{Kind: KindRelation, Selector: sel("a"), Other: selp("b"), Relation: Above, TolerancePx: fp(inf())}},
		{"no_overflow with other", Predicate{Kind: KindNoOverflow, Selector: sel("a"), Other: selp("b")}},
		{"no_overflow tolerance 100.5", Predicate{Kind: KindNoOverflow, Selector: sel("a"), TolerancePx: bad}},
		{"visual_match missing baseline", Predicate{Kind: KindVisualMatch, Selector: sel("a")}},
		{"visual_match long baseline", Predicate{Kind: KindVisualMatch, Selector: sel("a"), Baseline: string(make([]rune, 257))}},
		{"visual_match maxDiffRatio 1.1", Predicate{Kind: KindVisualMatch, Selector: sel("a"), Baseline: "x", MaxDiffRatio: fp(1.1)}},
		{"visual_match negative maxDiffRatio", Predicate{Kind: KindVisualMatch, Selector: sel("a"), Baseline: "x", MaxDiffRatio: fp(-0.1)}},
		{"visual_match NaN maxDiffRatio", Predicate{Kind: KindVisualMatch, Selector: sel("a"), Baseline: "x", MaxDiffRatio: fp(nan())}},
		{"visual_match with tolerancePx", Predicate{Kind: KindVisualMatch, Selector: sel("a"), Baseline: "x", TolerancePx: fp(1)}},
		{"exists with maxDiffRatio", Predicate{Kind: KindExists, Selector: sel("a"), MaxDiffRatio: fp(0.1)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.p.Normalize()
			wantInvalid(t, err)
		})
	}
}

func TestNormalizeDefaultsAndPurity(t *testing.T) {
	text := Predicate{Kind: KindText, Selector: sel("a"), Expected: StringExpected("x")}
	rel := Predicate{Kind: KindRelation, Selector: sel("a"), Other: selp("b"), Relation: Above}
	for _, p := range []Predicate{text, rel,
		{Kind: KindWithinBounds, Selector: sel("a"), Other: selp("b")},
		{Kind: KindNoOverflow, Selector: sel("a")}} {
		before := p
		got, err := p.Normalize()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(p, before) {
			t.Fatalf("Normalize mutated input: %+v -> %+v", before, p)
		}
		switch p.Kind {
		case KindText:
			if got.Match != "exact" || p.Match != "" {
				t.Fatalf("match default: got %q input %q", got.Match, p.Match)
			}
		default:
			if got.TolerancePx == nil || *got.TolerancePx != 0 || p.TolerancePx != nil {
				t.Fatalf("tolerance default: got %v input %v", got.TolerancePx, p.TolerancePx)
			}
		}
	}
	// A given tolerance is copied, not aliased.
	tol := 3.0
	p := Predicate{Kind: KindNoOverflow, Selector: sel("a"), TolerancePx: &tol}
	got, _ := p.Normalize()
	*got.TolerancePx = 9
	if tol != 3 {
		t.Fatal("Normalize aliased TolerancePx")
	}
}

func nan() float64 { return math.NaN() }
func inf() float64 { return math.Inf(1) }

func TestExpectedIntRoundTripAboveInt32(t *testing.T) {
	for _, n := range []int{2147483648, math.MaxInt} {
		raw, err := json.Marshal(IntExpected(n))
		if err != nil {
			t.Fatal(err)
		}
		var got Expected
		if err := json.Unmarshal(raw, &got); err != nil || got.Int == nil || *got.Int != n {
			t.Fatalf("%d: got %+v, %v", n, got, err)
		}
	}
	var e Expected
	wantInvalid(t, e.UnmarshalJSON([]byte("9223372036854775808"))) // MaxInt+1
}

func TestPredicateRawJSONInvalid(t *testing.T) {
	const a = `"selector":{"resourceId":"a"}`
	tests := []struct{ name, in string }{
		{"exists match empty", `{"kind":"exists",` + a + `,"match":""}`},
		{"exists expected null", `{"kind":"exists",` + a + `,"expected":null}`},
		{"exists tolerancePx null", `{"kind":"exists",` + a + `,"tolerancePx":null}`},
		{"count baseline empty", `{"kind":"count",` + a + `,"expected":0,"baseline":""}`},
		{"left_of direction empty", `{"kind":"relation",` + a + `,"other":{"resourceId":"b"},"relation":"left_of","direction":""}`},
		{"no_overflow tolerancePx null", `{"kind":"no_overflow",` + a + `,"tolerancePx":null}`},
		{"aligned_start direction empty", `{"kind":"relation",` + a + `,"other":{"resourceId":"b"},"relation":"aligned_start","direction":""}`},
		{"text match empty", `{"kind":"text",` + a + `,"expected":"x","match":""}`},
		{"visual_match baseline empty", `{"kind":"visual_match",` + a + `,"baseline":""}`},
		{"match null", `{"kind":"text",` + a + `,"expected":"x","match":null}`},
		{"kind null", `{"kind":null,` + a + `}`},
		{"unknown member", `{"kind":"exists",` + a + `,"bogus":1}`},
		{"case-confusable member", `{"kind":"exists","Selector":{"resourceId":"a"}}`},
		{"case-confusable nested", `{"kind":"exists","selector":{"ResourceId":"a"}}`},
		{"duplicate member", `{"kind":"exists",` + a + `,"kind":"absent"}`},
		{"count expected fraction", `{"kind":"count",` + a + `,"expected":1.00000000000000001}`},
		{"not an object", `[]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var p Predicate
			if err := strictjson.Decode([]byte(tt.in), &p, strictjson.Options{}); err != nil {
				wantInvalid(t, err)
				return
			}
			_, err := p.Normalize()
			wantInvalid(t, err)
		})
	}
	// Errors name the kind and the field.
	var p Predicate
	if err := strictjson.Decode([]byte(`{"kind":"exists",`+a+`,"match":""}`), &p, strictjson.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Normalize(); err == nil || !strings.Contains(err.Error(), "exists") || !strings.Contains(err.Error(), "match") {
		t.Fatalf("err = %v, want kind and field named", err)
	}
	if err := strictjson.Decode([]byte(`{"kind":"exists",`+a+`,"expected":null}`), &p, strictjson.Options{}); err == nil || !strings.Contains(err.Error(), "expected") {
		t.Fatalf("err = %v, want field named", err)
	}
}

func TestPredicateRawJSONValid(t *testing.T) {
	for _, in := range []string{
		`{"kind":"exists","selector":{"resourceId":"a"}}`,
		`{"kind":"count","selector":{"resourceId":"a"},"expected":30e-1}`,
		`{"kind":"text","selector":{"resourceId":"a"},"expected":"x","match":"ar-search"}`,
		`{"kind":"relation","selector":{"resourceId":"a"},"other":{"resourceId":"b"},"relation":"aligned_start","direction":"rtl"}`,
	} {
		var p Predicate
		if err := strictjson.Decode([]byte(in), &p, strictjson.Options{}); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		n, err := p.Normalize()
		if err != nil || n.present != p.present || p.present == 0 {
			t.Fatalf("%s: %+v, %v", in, n, err)
		}
	}
}
