package redact

import (
	"math/rand"
	"sort"
	"strings"
	"testing"
)

func sortedDistinct(vals []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, v := range vals {
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

// bruteContained returns the ids of pats contained in any of ss.
func bruteContained(pats []string, ss ...string) []int32 {
	var out []int32
	for k, p := range pats {
		for _, s := range ss {
			if strings.Contains(s, p) {
				out = append(out, int32(k))
				break
			}
		}
	}
	return out
}

func sortedIDs(ids []int32) []int32 {
	out := append([]int32(nil), ids...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func equalIDs(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestACAutomatonKnownCases(t *testing.T) {
	pats := sortedDistinct([]string{"he", "she", "his", "hers", "a", "aa", "aaa", "ال"})
	ac := newACAutomaton(pats)
	stamp := make([]int, len(pats))
	cases := []string{"ushers", "ahishers", "aaaa", "", "zzz", "مال", "h", "hehehe"}
	for r, s := range cases {
		got := sortedIDs(ac.scan(s, stamp, r+1, nil))
		if want := bruteContained(pats, s); !equalIDs(got, want) {
			t.Errorf("scan(%q) = %v, want %v", s, got, want)
		}
	}
}

// Every contained pattern is reported exactly once per receiver, across all of the receiver's strings, and stamps
// from one receiver never hide a pattern from the next.
func TestACAutomatonRandomAgainstBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	word := func(alpha string, maxLen int) string {
		b := make([]byte, 1+rng.Intn(maxLen))
		for i := range b {
			b[i] = alpha[rng.Intn(len(alpha))]
		}
		return string(b)
	}
	for iter := 0; iter < 500; iter++ {
		alpha := "abc"[:1+rng.Intn(3)]
		raw := make([]string, 1+rng.Intn(12))
		for i := range raw {
			raw[i] = word(alpha, 5)
		}
		pats := sortedDistinct(raw)
		ac := newACAutomaton(pats)
		stamp := make([]int, len(pats))
		for r := 1; r <= 6; r++ {
			ss := []string{word(alpha, 30), word(alpha, 30)}
			var got []int32
			for _, s := range ss {
				got = ac.scan(s, stamp, r, got)
			}
			seen := make(map[int32]bool)
			for _, id := range got {
				if seen[id] {
					t.Fatalf("iter %d: pattern %q reported twice for one receiver", iter, pats[id])
				}
				seen[id] = true
			}
			if want := bruteContained(pats, ss...); !equalIDs(sortedIDs(got), want) {
				t.Fatalf("iter %d: pats %q in %q: got %v, want %v", iter, pats, ss, sortedIDs(got), want)
			}
		}
	}
}

// Work stays linear when one short pattern occurs at every position: it is reported once.
func TestACAutomatonRepeatedOccurrences(t *testing.T) {
	pats := sortedDistinct([]string{"a", "aa", "aaa"})
	ac := newACAutomaton(pats)
	stamp := make([]int, len(pats))
	got := ac.scan(strings.Repeat("a", 1<<16), stamp, 1, nil)
	if len(got) != 3 {
		t.Fatalf("reported %d patterns, want 3", len(got))
	}
}
