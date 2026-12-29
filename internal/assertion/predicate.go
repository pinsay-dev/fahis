// Package assertion validates and evaluates non-visual predicates against one complete observation (SPEC §9.3, §11.4).
package assertion

import (
	"bytes"
	"encoding/json"
	"math"
	"math/big"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Kind is a predicate kind (SPEC §10.1 Predicate).
type Kind string

// Predicate kinds.
const (
	KindExists          Kind = "exists"
	KindAbsent          Kind = "absent"
	KindCount           Kind = "count"
	KindVisible         Kind = "visible"
	KindEnabled         Kind = "enabled"
	KindFocused         Kind = "focused"
	KindText            Kind = "text"
	KindLayoutDirection Kind = "layout_direction"
	KindWithinBounds    Kind = "within_bounds"
	KindRelation        Kind = "relation"
	KindNoOverflow      Kind = "no_overflow"
	KindNoBidiControls  Kind = "no_bidi_controls"
	KindVisualMatch     Kind = "visual_match"
	KindDigits          Kind = "digits"
)

// IsAbsence reports whether p is satisfied by an empty screen: absent, or count 0. Such a check cannot tell the app's
// screen from another app's (ASR-02), so callers judge the app in front before the predicate.
func (p Predicate) IsAbsence() bool {
	switch p.Kind {
	case KindAbsent:
		return true
	case KindCount:
		return p.Expected != nil && p.Expected.Int != nil && *p.Expected.Int == 0
	}
	return false
}

// Relation is a physical relation between two elements (SPEC §9.3).
type Relation string

// Relations.
const (
	LeftOf       Relation = "left_of"
	RightOf      Relation = "right_of"
	Above        Relation = "above"
	Below        Relation = "below"
	AlignedStart Relation = "aligned_start"
)

// Expected is the predicate's `expected` member: a JSON string or a JSON nonnegative integer.
// Exactly one of Str/Int is non-nil after decoding.
type Expected struct {
	Str *string
	Int *int
}

// StringExpected returns an Expected holding a string.
func StringExpected(s string) *Expected { return &Expected{Str: &s} }

// IntExpected returns an Expected holding an integer.
func IntExpected(n int) *Expected { return &Expected{Int: &n} }

// MarshalJSON encodes the string or the integer; it fails when both or neither is set.
func (e Expected) MarshalJSON() ([]byte, error) {
	switch {
	case e.Str != nil && e.Int == nil:
		return json.Marshal(*e.Str)
	case e.Int != nil && e.Str == nil:
		return json.Marshal(*e.Int)
	}
	return nil, errcode.New(errcode.InvalidInput, "expected must hold exactly one of a string or an integer")
}

// UnmarshalJSON accepts a JSON string, or a JSON number that is an integer >= 0.
func (e *Expected) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	bad := errcode.New(errcode.InvalidInput, "expected must be a string or a nonnegative integer")
	if len(b) == 0 {
		return bad
	}
	switch c := b[0]; {
	case c == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return bad
		}
		*e = Expected{Str: &s}
		return nil
	case c == '-' || (c >= '0' && c <= '9'):
		n, err := exactInt(string(b))
		if err != nil {
			return err
		}
		*e = Expected{Int: &n}
		return nil
	}
	return bad
}

var numberLiteral = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)

// exactInt decodes a JSON number literal that must be a nonnegative integer fitting the platform int, using
// exact decimal arithmetic (no binary floating point).
func exactInt(lit string) (int, error) {
	bad := errcode.New(errcode.InvalidInput, "expected must be an integer")
	if len(lit) > 64 || !numberLiteral.MatchString(lit) {
		return 0, errcode.New(errcode.InvalidInput, "expected must be a string or a nonnegative integer")
	}
	mant, exp, _ := strings.Cut(strings.ToLower(lit), "e")
	zero := strings.Trim(strings.NewReplacer("-", "", ".", "").Replace(mant), "0") == ""
	if zero {
		return 0, nil
	}
	if strings.HasPrefix(lit, "-") {
		return 0, errcode.New(errcode.InvalidInput, "expected must not be negative")
	}
	if exp != "" {
		if x, err := strconv.Atoi(exp); err != nil || x < -64 || x > 64 {
			return 0, errcode.New(errcode.InvalidInput, "expected has an exponent outside [-64, 64]")
		}
	}
	r, ok := new(big.Rat).SetString(lit)
	if !ok || !r.IsInt() {
		return 0, bad
	}
	if r.Num().Cmp(big.NewInt(math.MaxInt)) > 0 {
		return 0, errcode.New(errcode.InvalidInput, "expected is too large")
	}
	return int(r.Num().Int64()), nil
}

// Predicate is a SPEC §10.1 Predicate.
type Predicate struct {
	Kind         Kind                 `json:"kind"`
	Selector     selector.Selector    `json:"selector,omitzero"`
	Expected     *Expected            `json:"expected,omitempty"`
	Contains     *string              `json:"contains,omitempty"`
	Regex        *string              `json:"regex,omitempty"`
	Negate       bool                 `json:"negate,omitempty"`
	Match        arabic.Profile       `json:"match,omitempty"`
	Other        *selector.Selector   `json:"other,omitempty"`
	Relation     Relation             `json:"relation,omitempty"`
	Direction    string               `json:"direction,omitempty"` // "ltr" | "rtl"
	TolerancePx  *float64             `json:"tolerancePx,omitempty"`
	Baseline     string               `json:"baseline,omitempty"`
	MaxDiffRatio *float64             `json:"maxDiffRatio,omitempty"`
	Except       []selector.TextMatch `json:"except,omitempty"`

	present fieldSet // members supplied in JSON; never serialized
}

// fieldSet has one bit per JSON member of a Predicate.
type fieldSet uint16

const (
	fKind fieldSet = 1 << iota
	fSelector
	fExpected
	fMatch
	fOther
	fRelation
	fDirection
	fTolerancePx
	fBaseline
	fMaxDiffRatio
	fContains
	fRegex
	fNegate
	fExcept
)

var memberBits = map[string]fieldSet{
	"kind": fKind, "selector": fSelector, "expected": fExpected, "match": fMatch, "other": fOther,
	"relation": fRelation, "direction": fDirection, "tolerancePx": fTolerancePx, "baseline": fBaseline,
	"maxDiffRatio": fMaxDiffRatio, "contains": fContains, "regex": fRegex, "negate": fNegate, "except": fExcept,
}

// UnmarshalJSON decodes a predicate strictly: null members, unknown members, duplicates and case-confusable
// names are INVALID_INPUT, and the set of supplied members is remembered for Normalize.
func (p *Predicate) UnmarshalJSON(b []byte) error {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(b, &members); err != nil || members == nil {
		return errcode.New(errcode.InvalidInput, "predicate must be a JSON object")
	}
	var present fieldSet
	for name, raw := range members {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return errcode.New(errcode.InvalidInput, "predicate: "+name+" must be omitted, not null")
		}
		present |= memberBits[name] // unknown names are rejected by the strict decode below
	}
	type plain Predicate // no methods
	var out plain
	if err := strictjson.Decode(b, &out, strictjson.Options{}); err != nil {
		return err
	}
	*p = Predicate(out)
	p.present = present
	return nil
}

// fields is the set of optional predicate members a kind allows or requires.
type fields struct {
	expected, match, other, relation, direction, tol, baseline, maxDiff, textModes, except bool
}

func invalid(k Kind, field, why string) error {
	return errcode.New(errcode.InvalidInput, "predicate "+string(k)+": "+field+" "+why)
}

// Normalize validates p against the closed field matrix of its kind and returns a copy with defaults applied
// (tolerancePx 0, match exact). Every violation is INVALID_INPUT naming the kind and the field. It never
// mutates p.
func (p Predicate) Normalize() (Predicate, error) {
	var allow fields
	switch p.Kind {
	case KindExists, KindAbsent, KindVisible, KindEnabled, KindFocused, KindNoBidiControls:
	case KindCount, KindLayoutDirection:
		allow.expected = true
	case KindText:
		allow.expected, allow.match, allow.textModes = true, true, true
	case KindWithinBounds:
		allow.other, allow.tol = true, true
	case KindRelation:
		allow.other, allow.relation, allow.direction, allow.tol = true, true, true, true
	case KindNoOverflow:
		allow.tol = true
	case KindVisualMatch:
		allow.baseline, allow.maxDiff = true, true
	case KindDigits:
		allow.expected, allow.except = true, true
	default:
		msg := "unknown predicate kind: " + string(p.Kind)
		if s := SuggestKind(string(p.Kind)); s != "" {
			msg += " (did you mean " + strconv.Quote(s) + "?)"
		}
		return Predicate{}, errcode.New(errcode.InvalidInput, msg)
	}
	k := p.Kind

	// digits takes an optional selector: the zero value means the whole screen.
	if !(k == KindDigits && reflect.DeepEqual(p.Selector, selector.Selector{})) {
		if err := p.Selector.Validate(); err != nil {
			return Predicate{}, invalid(k, "selector", "is invalid: "+err.Error())
		}
	}
	// Forbidden fields.
	forbid := []struct {
		name    string
		present bool
		ok      bool
	}{
		{"expected", p.Expected != nil || p.present&fExpected != 0, allow.expected},
		{"contains", p.Contains != nil || p.present&fContains != 0, allow.textModes},
		{"regex", p.Regex != nil || p.present&fRegex != 0, allow.textModes},
		{"negate", p.Negate || p.present&fNegate != 0, allow.textModes},
		{"match", p.Match != "" || p.present&fMatch != 0, allow.match},
		{"other", p.Other != nil || p.present&fOther != 0, allow.other},
		{"relation", p.Relation != "" || p.present&fRelation != 0, allow.relation},
		{"direction", p.Direction != "" || p.present&fDirection != 0, allow.direction},
		{"tolerancePx", p.TolerancePx != nil || p.present&fTolerancePx != 0, allow.tol},
		{"baseline", p.Baseline != "" || p.present&fBaseline != 0, allow.baseline},
		{"maxDiffRatio", p.MaxDiffRatio != nil || p.present&fMaxDiffRatio != 0, allow.maxDiff},
		{"except", len(p.Except) > 0 || p.present&fExcept != 0, allow.except},
	}
	for _, f := range forbid {
		if f.present && !f.ok {
			return Predicate{}, invalid(k, f.name, "is not allowed")
		}
	}

	out := p
	if k == KindText {
		n := 0
		if p.Expected != nil {
			n++
		}
		if p.Contains != nil {
			n++
		}
		if p.Regex != nil {
			n++
		}
		if n != 1 {
			return Predicate{}, invalid(k, "expected", "exactly one of expected, contains, regex is required")
		}
		if p.Contains != nil && *p.Contains == "" {
			return Predicate{}, invalid(k, "contains", "must not be empty")
		}
		if p.Regex != nil {
			if l := len(*p.Regex); l < 1 || l > 1024 {
				return Predicate{}, invalid(k, "regex", "must be 1 to 1024 bytes")
			}
		}
	}
	if allow.expected && !(k == KindText && p.Expected == nil) {
		if p.Expected == nil {
			return Predicate{}, invalid(k, "expected", "is required")
		}
		if (p.Expected.Str == nil) == (p.Expected.Int == nil) {
			return Predicate{}, invalid(k, "expected", "must be exactly one of a string or an integer")
		}
		switch k {
		case KindCount:
			if p.Expected.Int == nil || *p.Expected.Int < 0 {
				return Predicate{}, invalid(k, "expected", "must be an integer >= 0")
			}
		case KindText:
			if p.Expected.Str == nil {
				return Predicate{}, invalid(k, "expected", "must be a string")
			}
		case KindDigits:
			if p.Expected.Str == nil || (*p.Expected.Str != "arabic_indic" && *p.Expected.Str != "latin") {
				return Predicate{}, invalid(k, "expected", "must be \"arabic_indic\" or \"latin\"")
			}
		case KindLayoutDirection:
			if p.Expected.Str == nil || (*p.Expected.Str != "ltr" && *p.Expected.Str != "rtl") {
				return Predicate{}, invalid(k, "expected", "must be \"ltr\" or \"rtl\"")
			}
		}
	}
	if allow.except {
		if len(p.Except) > 20 {
			return Predicate{}, invalid(k, "except", "must have 0 to 20 items")
		}
		for i := range p.Except {
			if err := p.Except[i].Validate(); err != nil {
				return Predicate{}, invalid(k, "except", "item "+strconv.Itoa(i)+" is invalid: "+err.Error())
			}
		}
	}
	if allow.match {
		if p.present&fMatch != 0 && p.Match == "" {
			return Predicate{}, invalid(k, "match", "must not be empty")
		}
		m, err := arabic.ParseProfile(string(p.Match))
		if err != nil {
			return Predicate{}, invalid(k, "match", "is not a known profile")
		}
		out.Match = m
		if p.Regex != nil {
			if err := selector.RegexText(*p.Regex, m).Validate(); err != nil {
				return Predicate{}, invalid(k, "regex", "is invalid: "+err.Error())
			}
		}
	}
	if allow.other {
		if p.Other == nil {
			return Predicate{}, invalid(k, "other", "is required")
		}
		if err := p.Other.Validate(); err != nil {
			return Predicate{}, invalid(k, "other", "is invalid: "+err.Error())
		}
		o := *p.Other
		out.Other = &o
	}
	if allow.relation {
		switch p.Relation {
		case LeftOf, RightOf, Above, Below, AlignedStart:
		case "":
			return Predicate{}, invalid(k, "relation", "is required")
		default:
			return Predicate{}, invalid(k, "relation", "is unknown: "+string(p.Relation))
		}
		if p.Relation == AlignedStart {
			if p.Direction == "" {
				return Predicate{}, invalid(k, "direction", "is required for aligned_start")
			}
			if p.Direction != "ltr" && p.Direction != "rtl" {
				return Predicate{}, invalid(k, "direction", "must be \"ltr\" or \"rtl\"")
			}
		} else if p.Direction != "" || p.present&fDirection != 0 {
			return Predicate{}, invalid(k, "direction", "is only allowed for aligned_start")
		}
	}
	if allow.tol {
		t := 0.0
		if p.TolerancePx != nil {
			t = *p.TolerancePx
			if math.IsNaN(t) || math.IsInf(t, 0) || t < 0 || t > 100 {
				return Predicate{}, invalid(k, "tolerancePx", "must be within [0, 100]")
			}
		}
		out.TolerancePx = &t
	}
	if allow.baseline {
		if n := utf8.RuneCountInString(p.Baseline); n < 1 || n > 256 {
			return Predicate{}, invalid(k, "baseline", "must be 1 to 256 characters")
		}
	}
	if allow.maxDiff && p.MaxDiffRatio != nil {
		r := *p.MaxDiffRatio
		if math.IsNaN(r) || r < 0 || r > 1 {
			return Predicate{}, invalid(k, "maxDiffRatio", "must be within [0, 1]")
		}
		v := r
		out.MaxDiffRatio = &v
	}
	return out, nil
}
