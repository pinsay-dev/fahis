// Package nearname finds the one name a caller most likely meant: a field of ours written with another letter case,
// with _ or - in it, or with a typing mistake. It is used for "did you mean" hints in error messages.
package nearname

import "strings"

// maxSuggestName is the longest name that is compared: no field of ours is near it, and a caller's name can be very long.
const maxSuggestName = 64

// Nearest returns the one accepted name closest to name, or "" when none is close or two are equally close.
func Nearest(name string, accept []string) string {
	if len(name) > maxSuggestName {
		return ""
	}
	n := foldField(name)
	best, bestDist, tie := "", 0, false
	for _, a := range accept {
		f := foldField(a)
		d := editDistance(n, f)
		if d > allowedEdits(min(len(n), len(f))) && !(len(n) == 3 && len(f) == 4 && d == 1) {
			continue
		}
		switch {
		case best == "" || d < bestDist:
			best, bestDist, tie = a, d, false
		case d == bestDist:
			tie = true
		}
	}
	if tie {
		return ""
	}
	return best
}

// foldField drops what people write differently in one name: letter case, _ and -.
func foldField(s string) string {
	return strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(s))
}

// allowedEdits is how many typing mistakes still count as close for a name of n bytes.
func allowedEdits(n int) int {
	switch {
	case n <= 3:
		return 0
	case n <= 7:
		return 1
	}
	return 2
}

// editDistance counts the added, missing, changed or swapped neighbouring bytes between a and b.
func editDistance(a, b string) int {
	prev2, prev := make([]int, len(b)+1), make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev = prev, cur
	}
	return prev[len(b)]
}
