// Package arabic implements Fahis text-matching profiles and bidi diagnostics. It never changes stored text.
package arabic

import (
	"strings"
	"unicode"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"golang.org/x/text/unicode/norm"
)

// Profile identifies a Fahis text-matching profile (SPEC §13.1): ar (the default), exact, nfc, ar-search, ar-legacy.
type Profile string

const (
	AR       Profile = "ar"
	Exact    Profile = "exact"
	NFC      Profile = "nfc"
	ARSearch Profile = "ar-search"
	ARLegacy Profile = "ar-legacy"
)

// Default is the profile used when none is named.
const Default = AR

// UnicodeVersion is the Unicode data version used for NFC (recorded in drivers.lock.json).
const UnicodeVersion = norm.Version

// ParseProfile parses a profile name. An empty string defaults to Default.
func ParseProfile(s string) (Profile, error) {
	switch s {
	case "":
		return Default, nil
	case string(AR):
		return AR, nil
	case string(Exact):
		return Exact, nil
	case string(NFC):
		return NFC, nil
	case string(ARSearch):
		return ARSearch, nil
	case string(ARLegacy):
		return ARLegacy, nil
	default:
		return "", errcode.New(errcode.InvalidInput, "unknown match profile: "+s)
	}
}

// Lossy reports whether p performs lossy Arabic folding.
func (p Profile) Lossy() bool {
	return p == AR || p == ARSearch || p == ARLegacy
}

// Normalize applies the ordered transformation of profile p to s.
func Normalize(p Profile, s string) string {
	switch p {
	case Exact:
		return s
	case NFC:
		return norm.NFC.String(s)
	case AR:
		return normalizeAR(s, true)
	case ARSearch:
		return normalizeArabic(s, false)
	case ARLegacy:
		return normalizeArabic(s, true)
	default:
		return s
	}
}

// NormalizeRegex normalizes text that is matched by a regular expression: like Normalize, but profile ar keeps
// digits as written so that a pattern may name them.
func NormalizeRegex(p Profile, s string) string {
	switch p {
	case AR:
		return normalizeAR(s, false)
	case Exact:
		return s
	default:
		return Normalize(p, s)
	}
}

// Equal reports whether a and b match under profile p.
func Equal(p Profile, a, b string) bool {
	return Normalize(p, a) == Normalize(p, b)
}

func normalizeArabic(s string, foldTehMarbuta bool) string {
	s = norm.NFC.String(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == 0x0640 || (r >= 0x064B && r <= 0x0652) || r == 0x0670 {
			continue
		}
		switch r {
		case 0x0622, 0x0623, 0x0625, 0x0671:
			r = 0x0627
		case 0x0649:
			r = 0x064A
		case 0x0629:
			if foldTehMarbuta {
				r = 0x0647
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

func normalizeAR(s string, foldDigits bool) string {
	s = norm.NFC.String(s)
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		switch {
		case r == 0x061C, r == 0x200E, r == 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0xFEFF:
			continue
		case r == 0x0640, r >= 0x064B && r <= 0x065F, r == 0x0670, r >= 0x06D6 && r <= 0x06ED:
			continue
		}
		switch r {
		case 0x0622, 0x0623, 0x0625, 0x0671, 0x0672, 0x0673:
			r = 0x0627
		case 0x0649, 0x06CC:
			r = 0x064A
		case 0x0629:
			r = 0x0647
		case 0x06A9:
			r = 0x0643
		}
		if foldDigits {
			switch {
			case r >= 0x0660 && r <= 0x0669:
				r = '0' + (r - 0x0660)
			case r >= 0x06F0 && r <= 0x06F9:
				r = '0' + (r - 0x06F0)
			}
		}
		if unicode.IsSpace(r) || unicode.Is(unicode.Zs, r) {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return strings.TrimSpace(b.String())
}
