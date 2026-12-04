// Package arabic implements Fahis text-matching profiles and bidi diagnostics. It never changes stored text.
package arabic

import (
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"golang.org/x/text/unicode/norm"
)

// Profile identifies a Fahis text-matching profile (SPEC §13.1).
type Profile string

const (
	Exact    Profile = "exact"
	NFC      Profile = "nfc"
	ARSearch Profile = "ar-search"
	ARLegacy Profile = "ar-legacy"
)

// UnicodeVersion is the Unicode data version used for NFC (recorded in drivers.lock.json).
const UnicodeVersion = norm.Version

// ParseProfile parses a profile name. An empty string defaults to Exact.
func ParseProfile(s string) (Profile, error) {
	switch s {
	case "", string(Exact):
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
	return p == ARSearch || p == ARLegacy
}

// Normalize applies the ordered transformation of profile p to s.
func Normalize(p Profile, s string) string {
	switch p {
	case Exact:
		return s
	case NFC:
		return norm.NFC.String(s)
	case ARSearch:
		return normalizeArabic(s, false)
	case ARLegacy:
		return normalizeArabic(s, true)
	default:
		return s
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
