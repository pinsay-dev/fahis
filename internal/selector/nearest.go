package selector

import (
	"sort"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/distiller"
)

// Candidate is an element whose text or name is close to a selector's text/name constraint.
type Candidate struct {
	Index    int
	Field    string
	Observed string
	Explain  string
}

// Nearest returns up to n non-sensitive elements whose normalized text (or name) is nearest to the
// selector's Text (or Name) value/contains value by rune edit distance, keeping only distance <=
// max(2, 40% of the normalized expected length), nearest first, ties by element order. Regex constraints
// and selectors without text/name return nil.
func Nearest(s Selector, els []distiller.Element, n int) []Candidate {
	tm, field, get := s.Text, "text", elementText
	if tm == nil {
		tm, field, get = s.Name, "name", elementName
	}
	if tm == nil || tm.mode == modeRegex || n <= 0 {
		return nil
	}
	prof := profileOf(tm.Match)
	want := []rune(arabic.Normalize(prof, tm.Expected()))
	if len(want) < 2 {
		return nil
	}
	limit := len(want) * 40 / 100
	if limit < 2 {
		limit = 2
	}
	type scored struct {
		c Candidate
		d int
	}
	var all []scored
	for i, el := range els {
		if el.Sensitive {
			continue
		}
		obs := get(el)
		got := []rune(arabic.Normalize(prof, obs))
		if len(got) == 0 {
			continue
		}
		if d := levenshtein(want, got); d <= limit {
			all = append(all, scored{Candidate{Index: i, Field: field, Observed: obs, Explain: tm.Explain(obs)}, d})
		}
	}
	sort.SliceStable(all, func(a, b int) bool { return all[a].d < all[b].d })
	if len(all) > n {
		all = all[:n]
	}
	var out []Candidate
	for _, s := range all {
		out = append(out, s.c)
	}
	return out
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
