package arabic

import (
	"fmt"
	"strings"

	"golang.org/x/text/unicode/runenames"
)

const explainWidth = 120

// Explain describes why expected and observed differ under profile p, for failure messages. It never
// returns more than 6 lines; strings are cut to 120 runes around the first difference.
func Explain(p Profile, expected, observed string) string {
	if p == "" {
		p = Default
	}
	if p == Exact {
		return fmt.Sprintf("match %s: expected %q\nmatch %s: observed %q", p, cut(expected, firstDiff([]rune(expected), []rune(observed))),
			p, cut(observed, firstDiff([]rune(expected), []rune(observed))))
	}
	ne, no := Normalize(p, expected), Normalize(p, observed)
	re, ro := []rune(ne), []rune(no)
	at := firstDiff(re, ro)
	lines := []string{
		fmt.Sprintf("match %s: expected %q → %q", p, cut(expected, at), cut(ne, at)),
		fmt.Sprintf("match %s: observed %q → %q", p, cut(observed, at), cut(no, at)),
	}
	if ne != no {
		lines = append(lines, fmt.Sprintf("first difference at character %d: expected %s, observed %s", at+1, runeAt(re, at), runeAt(ro, at)))
	}
	return strings.Join(lines, "\n")
}

// ExplainRegex describes an observed text that a regular expression did not match.
func ExplainRegex(p Profile, pattern, observed string) string {
	if p == "" {
		p = Default
	}
	return fmt.Sprintf("match %s regex %q: observed %q → %q", p, pattern, cut(observed, 0), cut(NormalizeRegex(p, observed), 0))
}

func firstDiff(a, b []rune) int {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	return i
}

func runeAt(rs []rune, i int) string {
	if i >= len(rs) {
		return "end of text"
	}
	return fmt.Sprintf("U+%04X %s", rs[i], runenames.Name(rs[i]))
}

// cut shortens s to explainWidth runes around rune index at.
func cut(s string, at int) string {
	rs := []rune(s)
	if len(rs) <= explainWidth {
		return s
	}
	start := at - explainWidth/2
	if start < 0 {
		start = 0
	}
	if start+explainWidth > len(rs) {
		start = len(rs) - explainWidth
	}
	return string(rs[start : start+explainWidth])
}
