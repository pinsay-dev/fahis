package healer

import (
	"math"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// SPEC §12.5 weights and limits.
const (
	WeightIdentifier = 0.35
	WeightLabel      = 0.30
	WeightContext    = 0.20
	WeightGeometry   = 0.10
	WeightSibling    = 0.05
	HighScore        = 0.85
	HighMargin       = 0.15
	MaxCandidates    = 3
)

// Evidence is what the failed step recorded about its original target.
type Evidence struct {
	Old             selector.Selector // the step's target selector as parsed from the source (unexpanded)
	ResourceID      string
	AccessibilityID string
	Role            string
	Label           string         // original non-secret text; "" when redacted or unknown
	Profile         arabic.Profile // the test's explicitly selected profile; Exact when none
	Ancestors       []string       // nearest first
	Order           int
	HasOrder        bool
	Bounds          [4]float64 // normalized l,t,r,b
	HasBounds       bool
}

// EvidenceFrom builds Evidence from the step's selector and its fingerprint (nil when the test has none).
func EvidenceFrom(old selector.Selector, fp *testspec.Fingerprint) Evidence {
	ev := Evidence{Old: old, Profile: arabic.Exact}
	switch {
	case old.Text != nil && old.Text.Match != "":
		ev.Profile = old.Text.Match
	case old.Name != nil && old.Name.Match != "":
		ev.Profile = old.Name.Match
	case fp != nil && fp.Match != "":
		if p, err := arabic.ParseProfile(fp.Match); err == nil {
			ev.Profile = p
		}
	}
	ev.AccessibilityID, ev.ResourceID, ev.Role = old.AccessibilityID, old.ResourceID, old.Role
	if fp != nil {
		if fp.AccessibilityID != "" {
			ev.AccessibilityID = fp.AccessibilityID
		}
		if fp.ResourceID != "" {
			ev.ResourceID = fp.ResourceID
		}
		if fp.Role != "" {
			ev.Role = fp.Role
		}
		if !fp.Redacted {
			ev.Label = fp.Text
		}
		ev.Ancestors = append([]string(nil), fp.Ancestors...)
		ev.Order, ev.HasOrder = fp.Order, true
		ev.Bounds = fp.Bounds
		ev.HasBounds = fp.Bounds != [4]float64{}
	} else {
		switch {
		case old.Text != nil:
			ev.Label = old.Text.Value
		case old.Name != nil:
			ev.Label = old.Name.Value
		}
	}
	return ev
}

// Components are the five §12.5 similarities, each in [0,1].
type Components struct {
	Identifier, Label, Context, Geometry, Sibling float64
}

// Total is the weighted sum rounded to 4 decimals: math.Round(x*1e4)/1e4.
func (c Components) Total() float64 {
	x := WeightIdentifier*c.Identifier + WeightLabel*c.Label + WeightContext*c.Context +
		WeightGeometry*c.Geometry + WeightSibling*c.Sibling
	return math.Round(x*1e4) / 1e4
}

// Similarity is the normalized Levenshtein similarity over Unicode scalars:
// 1 - lev(ra, rb)/max(len(ra), len(rb)) with ra, rb = []rune. Either string empty -> 0 (missing evidence).
func Similarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return 0
	}
	return 1 - float64(levenshtein(ra, rb))/float64(max(len(ra), len(rb)))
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

// Score computes the components of candidate st.Elements[idx] against ev.
func Score(ev Evidence, st *State, idx int) Components {
	c := st.Elements[idx]
	var out Components
	if !c.IDRedacted {
		out.Identifier = max(Similarity(ev.AccessibilityID, c.AccessibilityID), Similarity(ev.ResourceID, c.ResourceID))
	}
	if ev.Label != "" && !c.Sensitive {
		n := func(s string) string { return arabic.Normalize(ev.Profile, s) }
		l := n(ev.Label)
		out.Label = max(Similarity(l, n(c.Text)), Similarity(l, n(c.Name)))
	}
	if len(ev.Ancestors) > 0 {
		have := ancestorLabels(st.DistillerElements(), idx)
		found, j := 0, 0
		for _, want := range ev.Ancestors {
			for k := j; k < len(have); k++ {
				if have[k] == want {
					found++
					j = k + 1
					break
				}
			}
		}
		out.Context = float64(found) / float64(len(ev.Ancestors))
	}
	if ev.HasBounds && st.Viewport.Width > 0 && st.Viewport.Height > 0 {
		w, h := float64(st.Viewport.Width), float64(st.Viewport.Height)
		cx := (float64(c.Bounds[0]) + float64(c.Bounds[2])) / 2 / w
		cy := (float64(c.Bounds[1]) + float64(c.Bounds[3])) / 2 / h
		ex := (ev.Bounds[0] + ev.Bounds[2]) / 2
		ey := (ev.Bounds[1] + ev.Bounds[3]) / 2
		out.Geometry = max(0, 1-math.Hypot(cx-ex, cy-ey)/math.Sqrt2)
	}
	if ev.HasOrder {
		d := ev.Order - idx
		if d < 0 {
			d = -d
		}
		out.Sibling = 1 / (1 + float64(d))
	}
	return out
}

// ancestorLabels lists up to five ancestors' accessibility id, else resource id, else name, nearest first:
// exactly the compiler's rule (compiler journal.go ancestors), so recorded and fresh labels compare equal.
func ancestorLabels(els []distiller.Element, idx int) []string {
	var out []string
	seen := map[int]bool{idx: true}
	for p := els[idx].ParentIndex; p >= 0 && p < len(els) && !seen[p] && len(out) < 5; p = els[p].ParentIndex {
		seen[p] = true
		a := els[p]
		label := a.AccessibilityID
		if a.IDRedacted {
			label = ""
		}
		if label == "" && !a.IDRedacted {
			label = a.ResourceID
		}
		if label == "" && !a.Sensitive {
			label = a.Name
		}
		if label != "" {
			out = append(out, label)
		}
	}
	return out
}
