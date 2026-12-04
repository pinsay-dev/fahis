package selector

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"sync"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

type textMode uint8

const (
	modeValue textMode = iota // zero: equals
	modeContains
	modeRegex
)

const maxRegexBytes = 1024

// TextMatch matches a text or name field under a Fahis matching profile: equals (Value), substring (Contains)
// or an anchored RE2 full match (Regex). Exactly one mode applies; a composite literal that sets only Value
// is value mode.
type TextMatch struct {
	Value    string         // equals; JSON "value"
	Contains string         // substring, non-empty; JSON "contains"
	Regex    string         // RE2, anchored full match; JSON "regex"
	Match    arabic.Profile // JSON "match", omitted when ""
	mode     textMode       // set by UnmarshalJSON and the constructors; zero means value mode
}

// Equals returns a value-mode TextMatch.
func Equals(v string, p arabic.Profile) *TextMatch { return &TextMatch{Value: v, Match: p} }

// ContainsText returns a contains-mode TextMatch.
func ContainsText(v string, p arabic.Profile) *TextMatch {
	return &TextMatch{Contains: v, Match: p, mode: modeContains}
}

// RegexText returns a regex-mode TextMatch.
func RegexText(pat string, p arabic.Profile) *TextMatch {
	return &TextMatch{Regex: pat, Match: p, mode: modeRegex}
}

// MarshalJSON emits exactly one of value, contains, regex, plus match when set.
func (t TextMatch) MarshalJSON() ([]byte, error) {
	var out struct {
		Value    *string        `json:"value,omitempty"`
		Contains *string        `json:"contains,omitempty"`
		Regex    *string        `json:"regex,omitempty"`
		Match    arabic.Profile `json:"match,omitempty"`
	}
	switch t.mode {
	case modeContains:
		out.Contains = &t.Contains
	case modeRegex:
		out.Regex = &t.Regex
	default:
		out.Value = &t.Value
	}
	out.Match = t.Match
	return json.Marshal(out)
}

// UnmarshalJSON decodes strictly: unknown members, duplicates and null members are INVALID_INPUT, and exactly
// one of value, contains, regex must be present.
func (t *TextMatch) UnmarshalJSON(b []byte) error {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(b, &members); err != nil || members == nil {
		return errcode.New(errcode.InvalidInput, "text must be a JSON object")
	}
	for name, raw := range members {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return errcode.New(errcode.InvalidInput, "text: "+name+" must be omitted, not null")
		}
	}
	var in struct {
		Value    *string        `json:"value"`
		Contains *string        `json:"contains"`
		Regex    *string        `json:"regex"`
		Match    arabic.Profile `json:"match"`
	}
	if err := strictjson.Decode(b, &in, strictjson.Options{}); err != nil {
		return err
	}
	n := 0
	var out TextMatch
	if in.Value != nil {
		n++
		out.Value = *in.Value
	}
	if in.Contains != nil {
		n++
		out.Contains, out.mode = *in.Contains, modeContains
		if out.Contains == "" {
			return errcode.New(errcode.InvalidInput, "text contains must not be empty")
		}
	}
	if in.Regex != nil {
		n++
		out.Regex, out.mode = *in.Regex, modeRegex
		if l := len(out.Regex); l < 1 || l > maxRegexBytes {
			return errcode.New(errcode.InvalidInput, "text regex must be 1 to 1024 bytes")
		}
	}
	if n != 1 {
		return errcode.New(errcode.InvalidInput, "text must set exactly one of value, contains, regex")
	}
	out.Match = in.Match
	*t = out
	return nil
}

func profileOf(p arabic.Profile) arabic.Profile {
	if p == "" {
		return arabic.Default
	}
	return p
}

// Validate checks the profile and, in regex mode, that the pattern compiles.
func (t TextMatch) Validate() error {
	prof, err := arabic.ParseProfile(string(t.Match))
	if err != nil {
		return err
	}
	switch t.mode {
	case modeContains:
		if t.Contains == "" {
			return errcode.New(errcode.InvalidInput, "text contains must not be empty")
		}
	case modeRegex:
		if l := len(t.Regex); l < 1 || l > maxRegexBytes {
			return errcode.New(errcode.InvalidInput, "text regex must be 1 to 1024 bytes")
		}
		if HasCaptureRef(t.Regex) {
			break // compiled after ExpandCaptures substitutes the real values
		}
		if _, err := regexp.Compile("^(?:" + arabic.NormalizeRegex(prof, t.Regex) + ")$"); err != nil {
			return errcode.New(errcode.InvalidInput, "invalid regex: "+err.Error())
		}
	}
	return nil
}

var captureRefPattern = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)

// HasCaptureRef reports whether s holds a ${name} reference. A regex that does is only compiled once the
// reference has been replaced by its value, so parse checks its length alone.
func HasCaptureRef(s string) bool { return captureRefPattern.MatchString(s) }

var regexCache sync.Map // string -> *regexp.Regexp

func cachedRegexp(key, pattern string) *regexp.Regexp {
	if v, ok := regexCache.Load(key); ok {
		return v.(*regexp.Regexp)
	}
	re, err := regexp.Compile("^(?:" + pattern + ")$")
	if err != nil {
		return nil
	}
	v, _ := regexCache.LoadOrStore(key, re)
	return v.(*regexp.Regexp)
}

// Matches reports whether observed satisfies t.
func (t TextMatch) Matches(observed string) bool {
	prof := profileOf(t.Match)
	switch t.mode {
	case modeContains:
		return strings.Contains(arabic.Normalize(prof, observed), arabic.Normalize(prof, t.Contains))
	case modeRegex:
		re := cachedRegexp(string(prof)+"\x00"+t.Regex, arabic.NormalizeRegex(prof, t.Regex))
		return re != nil && re.MatchString(arabic.NormalizeRegex(prof, observed))
	default:
		return arabic.Equal(prof, t.Value, observed)
	}
}

// Explain describes why observed does not match t, in normalized form.
func (t TextMatch) Explain(observed string) string {
	prof := profileOf(t.Match)
	if t.mode == modeRegex {
		return arabic.ExplainRegex(prof, t.Regex, observed)
	}
	return arabic.Explain(prof, t.Expected(), observed)
}

// Expected returns the value, contains or regex text, for messages.
func (t TextMatch) Expected() string {
	switch t.mode {
	case modeContains:
		return t.Contains
	case modeRegex:
		return t.Regex
	default:
		return t.Value
	}
}
