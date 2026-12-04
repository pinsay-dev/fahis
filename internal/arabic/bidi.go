package arabic

import (
	"fmt"
	"slices"
	"sync"
	"unicode"
)

// IsBidiControl reports U+061C, U+200E, U+200F, U+202A..U+202E, U+2066..U+2069.
func IsBidiControl(r rune) bool {
	switch {
	case r == 0x061C:
		return true
	case r == 0x200E || r == 0x200F:
		return true
	case r >= 0x202A && r <= 0x202E:
		return true
	case r >= 0x2066 && r <= 0x2069:
		return true
	default:
		return false
	}
}

// HasBidiControls reports whether s contains any detected bidi control character.
func HasBidiControls(s string) bool {
	for _, r := range s {
		if IsBidiControl(r) {
			return true
		}
	}
	return false
}

// BidiControls returns the code points found, in order (for diagnostics), e.g. []string{"U+200F"}.
func BidiControls(s string) []string {
	var out []string
	for _, r := range s {
		if IsBidiControl(r) {
			out = append(out, fmt.Sprintf("U+%04X", r))
		}
	}
	return out
}

var sortedScripts = sync.OnceValue(func() []string {
	names := make([]string, 0, len(unicode.Scripts))
	for name := range unicode.Scripts {
		if name == "Common" || name == "Inherited" {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
})

func letterScript(r rune) string {
	for _, name := range sortedScripts() {
		if unicode.Is(unicode.Scripts[name], r) {
			return name
		}
	}
	return ""
}

// MixedScript reports letters from more than one Unicode script, ignoring Common and Inherited.
func MixedScript(s string) bool {
	var first string
	for _, r := range s {
		if !unicode.IsLetter(r) {
			continue
		}
		sc := letterScript(r)
		if sc == "" {
			continue
		}
		if first == "" {
			first = sc
		} else if sc != first {
			return true
		}
	}
	return false
}
