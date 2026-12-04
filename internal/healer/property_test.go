package healer

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/selector"
)

func randomCase(r *rand.Rand) (Evidence, *State) {
	roles := []string{"button", "input", "text"}
	n := 1 + r.IntN(12)
	els := make([]distiller.Element, n)
	for i := range els {
		parent := -1
		if i > 0 && r.IntN(3) > 0 {
			parent = r.IntN(i)
		}
		l, t := r.IntN(900), r.IntN(1900)
		els[i] = el(fmt.Sprintf("k_%02d", r.IntN(20)), roles[r.IntN(len(roles))],
			[]string{"", "دخول", "login", "ok"}[r.IntN(4)], "", []string{"", "a", "b", fmt.Sprint("id", i)}[r.IntN(4)],
			parent, driver.Bounds{l, t, l + 1 + r.IntN(100), t + 1 + r.IntN(100)})
		els[i].Visible = r.IntN(5) > 0
		els[i].Sensitive = r.IntN(6) == 0
	}
	st := StateFrom(snapOf(els...), "s", "ELEMENT_NOT_FOUND")
	ev := Evidence{
		Old:       selector.Selector{Atom: selector.Atom{AccessibilityID: "gone"}},
		Role:      roles[r.IntN(len(roles))],
		Profile:   "exact",
		Bounds:    [4]float64{r.Float64() / 2, r.Float64() / 2, 0.5 + r.Float64()/2, 0.5 + r.Float64()/2},
		HasBounds: r.IntN(2) == 0,
		Order:     r.IntN(n),
		HasOrder:  r.IntN(2) == 0,
	}
	if r.IntN(2) == 0 {
		ev.AccessibilityID = []string{"a", "id1", "zz"}[r.IntN(3)]
	}
	if r.IntN(2) == 0 {
		ev.Label = []string{"دخول", "login"}[r.IntN(2)]
	}
	if r.IntN(2) == 0 {
		ev.Ancestors = []string{"a", "b"}
	}
	return ev, st
}

func TestPropertyGeometryOnlyNeverHigh(t *testing.T) {
	r := rand.New(rand.NewPCG(48, 1))
	for i := 0; i < 500; i++ {
		ev, st := randomCase(r)
		ev.AccessibilityID, ev.ResourceID, ev.Label, ev.Ancestors = "", "", "", nil
		ev.HasBounds, ev.HasOrder = true, true
		_, conf, err := Rank(ev, st, testApp)
		if err != nil {
			t.Fatal(err)
		}
		if conf == High {
			t.Fatalf("case %d: geometry/sibling-only candidate is high", i)
		}
	}
}

func TestPropertyDeterministicBoundedConsistent(t *testing.T) {
	r := rand.New(rand.NewPCG(48, 2))
	for i := 0; i < 500; i++ {
		ev, st := randomCase(r)
		a, ca, errA := Rank(ev, st, testApp)
		b, cb, errB := Rank(ev, st, testApp)
		if errA != nil || errB != nil {
			t.Fatal(errA, errB)
		}
		if !reflect.DeepEqual(a, b) || ca != cb {
			t.Fatalf("case %d: not deterministic", i)
		}
		if len(a) > MaxCandidates {
			t.Fatalf("case %d: %d candidates", i, len(a))
		}
		for _, c := range a {
			if c.Score < 0 || c.Score > 1 || c.Score != c.Components.Total() {
				t.Fatalf("case %d: score %v comps %+v", i, c.Score, c.Components)
			}
			if c.Components.Identifier == 0 && c.Components.Label == 0 && c.Components.Context == 0 && ca == High && c.Index == a[0].Index {
				t.Fatalf("case %d: high without semantic evidence", i)
			}
		}
	}
}
