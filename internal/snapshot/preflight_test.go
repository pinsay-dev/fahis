package snapshot

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const loginIdx = 6 // the login button in loginScreen

// pair captures loginScreen and then the screen changed by edit, in the given window.
func pair(t *testing.T, edit func([]node) []node, window string) (*Snapshot, *Snapshot) {
	t.Helper()
	s := NewStore("sess_01")
	old := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	fresh := mustCapture(t, s, obs("app", window), screen(edit(loginScreen())))
	return old, fresh
}

func TestPreflightAcceptsUnchanged(t *testing.T) {
	old, fresh := pair(t, func(n []node) []node { return n }, "Main")
	for i := range old.Elements {
		if old.Elements[i].Sensitive {
			continue
		}
		if old.isOccurrenceOnly(i) { // the identical Retry buttons: never identity (review fixes 2)
			_, err := Preflight(old.Elements[i], old, fresh)
			wantStale(t, err, "duplicate "+old.Elements[i].Ref)
			continue
		}
		el, err := Preflight(old.Elements[i], old, fresh)
		if err != nil {
			t.Fatalf("%s: %v", old.Elements[i].Ref, err)
		}
		if el.Ref != fresh.Elements[i].Ref || el.Handle != fresh.Elements[i].Handle {
			t.Fatalf("%s: got %s, want %s", old.Elements[i].Ref, el.Ref, fresh.Elements[i].Ref)
		}
	}
}

func TestPreflightRejectsDrift(t *testing.T) {
	for _, tc := range []struct {
		name   string
		edit   func([]node) []node
		window string
		idx    int
		want   string
	}{
		{"moved bounds by one pixel", func(n []node) []node { n[loginIdx].bounds[1]++; return n }, "Main", loginIdx, "bounds changed"},
		{"resized bounds", func(n []node) []node { n[loginIdx].bounds[2]--; return n }, "Main", loginIdx, "bounds changed"},
		{"changed text (accessibility ID kept the key)", func(n []node) []node { n[loginIdx].name = "خروج"; return n }, "Main", loginIdx, "name changed"},
		{"changed text (platform ID kept the key)", func(n []node) []node { n[2].text = "other@example.com"; return n }, "Main", 2, "text changed"},
		{"changed role", func(n []node) []node { n[2].role = distiller.RoleText; return n }, "Main", 2, "element is gone"},
		{"disabled", func(n []node) []node { n[loginIdx].disabled = true; return n }, "Main", loginIdx, "enabled changed"},
		{"hidden", func(n []node) []node { n[loginIdx].hidden = true; return n }, "Main", loginIdx, "visible changed"},
		{"removed (zero candidates)", func(n []node) []node { return n[:loginIdx] }, "Main", loginIdx, "element is gone"},
		{"duplicated (two candidates by evidence)", func(n []node) []node {
			return append(n, n[loginIdx])
		}, "Main", loginIdx, ""},
		{"other window", func(n []node) []node { return n }, "Dialog", loginIdx, "window changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old, fresh := pair(t, tc.edit, tc.window)
			_, err := Preflight(old.Elements[tc.idx], old, fresh)
			wantStale(t, err, tc.name)
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not name %q", err, tc.want)
			}
		})
	}
}

func TestPreflightRejectsOtherAppAndContext(t *testing.T) {
	s := NewStore("sess_01")
	old := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	for name, o := range map[string]*driver.RawObservation{
		"app changed":     obs("other.app", "Main"),
		"context changed": func() *driver.RawObservation { o := obs("app", "Main"); o.Context = driver.ContextWeb; return o }(),
	} {
		fresh := mustCapture(t, NewStore("sess_01"), o, screen(loginScreen()))
		// Force the same keys so only the context check can refuse.
		for i := range fresh.Elements {
			fresh.Elements[i].Key = old.Elements[i].Key
		}
		_, err := Preflight(old.Elements[loginIdx], old, fresh)
		wantStale(t, err, name)
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("error %q does not name %q", err, name)
		}
	}
	other := mustCapture(t, NewStore("sess_02"), obs("app", "Main"), screen(loginScreen()))
	_, err := Preflight(old.Elements[loginIdx], old, other)
	wantStale(t, err, "other session")
}

func TestPreflightTwoCandidatesWithKey(t *testing.T) {
	old, fresh := pair(t, func(n []node) []node { return n }, "Main")
	fresh.Elements[1].Key = fresh.Elements[loginIdx].Key // a forged fresh snapshot with a repeated key
	_, err := Preflight(old.Elements[loginIdx], old, fresh)
	wantStale(t, err, "two candidates")
	if !strings.Contains(err.Error(), "2 fresh elements with key") {
		t.Fatalf("error %q", err)
	}
}

func TestPreflightTwoCandidatesWithIdenticalEvidence(t *testing.T) {
	old, fresh := pair(t, func(n []node) []node { return append(n, n[loginIdx]) }, "Main")
	// An indistinguishable twin appeared: lineage gives neither the old key (review finding 1).
	if fresh.Elements[loginIdx].Key == old.Elements[loginIdx].Key || fresh.Elements[len(fresh.Elements)-1].Key == old.Elements[loginIdx].Key {
		t.Fatal("a member of a grown duplicate group kept the old key")
	}
	_, err := Preflight(old.Elements[loginIdx], old, fresh)
	wantStale(t, err, "grown duplicate group")
	// Forge the key back: the identical-evidence check alone must still refuse.
	fresh.Elements[loginIdx].Key = old.Elements[loginIdx].Key
	_, err = Preflight(old.Elements[loginIdx], old, fresh)
	wantStale(t, err, "identical evidence")
	if !strings.Contains(err.Error(), "2 fresh elements with identical evidence") {
		t.Fatalf("error %q", err)
	}
}

func TestPreflightRejectsForgedOldElement(t *testing.T) {
	old, fresh := pair(t, func(n []node) []node { return n }, "Main")
	forged := old.Elements[loginIdx]
	forged.Key = old.Elements[4].Key
	_, err := Preflight(forged, old, fresh)
	wantStale(t, err, "forged key")
	forged = old.Elements[loginIdx]
	forged.Bounds[0]++
	_, err = Preflight(forged, old, fresh)
	wantStale(t, err, "forged bounds")
	forged = old.Elements[loginIdx]
	forged.Ref = "snap_0002:7"
	_, err = Preflight(forged, old, fresh)
	wantStale(t, err, "ref of another snapshot")
	_, err = Preflight(old.Elements[loginIdx], nil, fresh)
	wantStale(t, err, "nil old")
	_, err = Preflight(old.Elements[loginIdx], old, nil)
	wantStale(t, err, "nil fresh")
}

func TestPreflightSensitive(t *testing.T) {
	// A sensitive field's value is no evidence: typing into it does not make its ref stale, and errors never
	// carry its value.
	old, fresh := pair(t, func(n []node) []node { n[3].text = "different-secret"; return n }, "Main")
	if _, err := Preflight(old.Elements[3], old, fresh); err != nil {
		t.Fatalf("sensitive value change: %v", err)
	}
	old, fresh = pair(t, func(n []node) []node { n[3].text = "different-secret"; n[3].bounds[0]++; return n }, "Main")
	_, err := Preflight(old.Elements[3], old, fresh)
	wantStale(t, err, "sensitive moved")
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("error leaks sensitive text: %q", err)
	}
	// Losing sensitivity is drift.
	old, fresh = pair(t, func(n []node) []node { n[3].sensitive = false; return n }, "Main")
	_, err = Preflight(old.Elements[3], old, fresh)
	wantStale(t, err, "sensitivity changed")
}

// FuzzNoArbitraryDispatch: random element lists, random mutations between captures. Whenever Preflight (or
// the store's ResolveFresh) returns an element, it is the unique fresh element whose identity evidence, state
// and bounds equal the referenced element's, in the same app/context/window.
func FuzzNoArbitraryDispatch(f *testing.F) {
	f.Add(uint64(1), uint64(2), uint8(3), uint8(5), false)
	f.Add(uint64(7), uint64(9), uint8(12), uint8(0), false)
	f.Add(uint64(42), uint64(4242), uint8(1), uint8(9), true)
	f.Fuzz(func(t *testing.T, a, b uint64, size, ops uint8, otherWindow bool) {
		checkNoArbitraryDispatch(t, a, b, size, ops, otherWindow)
	})
}

// checkNoArbitraryDispatch runs one fuzz case and counts accepted and rejected references.
func checkNoArbitraryDispatch(t *testing.T, a, b uint64, size, ops uint8, otherWindow bool) (accepted, rejected int) {
	rng := rand.New(rand.NewPCG(a, b))
	base := randomNodes(rng, 1+int(size)%16)
	next := mutate(rng, base, int(ops)%12)
	s := NewStore("sess_f")
	old := mustCapture(t, s, obs("app", "Main"), screen(base))
	window := "Main"
	if otherWindow {
		window = "Other"
	}
	fresh := mustCapture(t, s, obs("app", window), screen(next))
	assertDistinct(t, fresh)
	for i := range old.Elements {
		o := old.Elements[i]
		el, err := Preflight(o, old, fresh)
		el2, err2 := func() (distiller.Element, error) { _, e, err := s.ResolveFresh(o.Ref, fresh); return e, err }()
		if (err == nil) != (err2 == nil) || (err == nil && el.Ref != el2.Ref) {
			t.Fatalf("%s: Preflight (%v, %s) and ResolveFresh (%v, %s) disagree", o.Ref, err, el.Ref, err2, el2.Ref)
		}
		if err != nil {
			if errcode.CodeOf(err) != errcode.StaleReference {
				t.Fatalf("%s: %v", o.Ref, err)
			}
			rejected++
			continue
		}
		if otherWindow {
			t.Fatalf("%s: dispatched across a window change", o.Ref)
		}
		var matches []string
		for j := range fresh.Elements {
			if sameEvidence(&o, &fresh.Elements[j]) {
				matches = append(matches, fresh.Elements[j].Ref)
			}
		}
		if len(matches) != 1 || matches[0] != el.Ref {
			t.Fatalf("%s: returned %s, elements with identical evidence: %v", o.Ref, el.Ref, matches)
		}
		// Both sides unambiguous: the referenced element was the only one with its evidence in its own
		// snapshot too (review finding 1).
		if n := countSame(old, &o); n != 1 {
			t.Fatalf("%s: accepted, but %d elements of its own snapshot had identical evidence", o.Ref, n)
		}
		// The parent chains correspond key for key up to the root (review finding 2).
		for oi, fi := i, refIndex(el.Ref); ; {
			op, fp := old.Elements[oi].ParentIndex, fresh.Elements[fi].ParentIndex
			if op < 0 || fp < 0 {
				if op != fp {
					t.Fatalf("%s: accepted, but root-ness changed at %s", o.Ref, old.Elements[oi].Ref)
				}
				break
			}
			if old.Elements[op].Key != fresh.Elements[fp].Key {
				t.Fatalf("%s: accepted, but ancestor %s became %s", o.Ref, old.Elements[op].Key, fresh.Elements[fp].Key)
			}
			// No ancestor is identified only by its occurrence among identical siblings (review fixes 2).
			if old.isOccurrenceOnly(op) || fresh.isOccurrenceOnly(fp) {
				t.Fatalf("%s: accepted under an occurrenceOnly ancestor %s", o.Ref, old.Elements[op].Ref)
			}
			oi, fi = op, fp
		}
		if !slices.ContainsFunc(fresh.Elements, func(e distiller.Element) bool { return e.Ref == el.Ref && e.Key == o.Key }) {
			t.Fatalf("%s: returned element %s is not the fresh element with key %s", o.Ref, el.Ref, o.Key)
		}
		accepted++
	}
	return accepted, rejected
}

// TestNoArbitraryDispatchNonVacuous runs the fuzz property over many seeds and checks both outcomes occur
// often, so the property is not passing by refusing everything.
func TestNoArbitraryDispatchNonVacuous(t *testing.T) {
	var acc, rej int
	for seed := uint64(0); seed < 2000; seed++ {
		a, r := checkNoArbitraryDispatch(t, seed, seed*31+7, uint8(seed%17), uint8(seed%5), seed%10 == 0)
		acc += a
		rej += r
	}
	if acc < 1000 || rej < 1000 {
		t.Fatalf("accepted %d, rejected %d: want both >= 1000", acc, rej)
	}
	t.Logf("accepted %d, rejected %d", acc, rej)
}

func countSame(s *Snapshot, e *distiller.Element) int {
	n := 0
	for i := range s.Elements {
		if sameEvidence(e, &s.Elements[i]) {
			n++
		}
	}
	return n
}

// refIndex is the 0-based element index of a well-formed ref.
func refIndex(ref string) int {
	_, _, idx, _ := parseRef(ref)
	return idx - 1
}

// sameEvidence is the test's own definition of "identical identity evidence and bounds", independent of the
// package's evidence type.
func sameEvidence(a, b *distiller.Element) bool {
	if a.Role != b.Role || a.Identity.Class != b.Identity.Class || a.ResourceID != b.ResourceID ||
		a.AccessibilityID != b.AccessibilityID || !slices.Equal(a.Identity.AncestorPath, b.Identity.AncestorPath) ||
		a.Sensitive != b.Sensitive || a.Enabled != b.Enabled || a.Visible != b.Visible || a.Bounds != b.Bounds {
		return false
	}
	return a.Sensitive || (a.Identity.Name == b.Identity.Name && a.Identity.Text == b.Identity.Text)
}

// Small vocabularies make collisions (duplicates, shared IDs, equal bounds) frequent.
var (
	fuzzRoles   = []distiller.Role{distiller.RoleButton, distiller.RoleText, distiller.RoleInput, distiller.RoleContainer}
	fuzzClasses = []string{"Button", "TextView", "Frame"}
	fuzzIDs     = []string{"", "", "id/a", "id/b"}
	fuzzTexts   = []string{"", "OK", "إلغاء", "OK "}
)

func randomNode(rng *rand.Rand, parent int) node {
	x, y := 100*rng.IntN(3), 100*rng.IntN(3)
	return node{
		parent:    parent,
		role:      fuzzRoles[rng.IntN(len(fuzzRoles))],
		class:     fuzzClasses[rng.IntN(len(fuzzClasses))],
		rid:       fuzzIDs[rng.IntN(len(fuzzIDs))],
		aid:       fuzzIDs[rng.IntN(len(fuzzIDs))],
		name:      fuzzTexts[rng.IntN(len(fuzzTexts))],
		text:      fuzzTexts[rng.IntN(len(fuzzTexts))],
		bounds:    driver.Bounds{x, y, x + 100, y + 100},
		disabled:  rng.IntN(5) == 0,
		hidden:    rng.IntN(8) == 0,
		sensitive: rng.IntN(6) == 0,
	}
}

func randomNodes(rng *rand.Rand, n int) []node {
	nodes := make([]node, n)
	for i := range nodes {
		nodes[i] = randomNode(rng, rng.IntN(i+1)-1)
	}
	return nodes
}

// mutate applies k random mutations to a copy of nodes, keeping parents before children.
func mutate(rng *rand.Rand, in []node, k int) []node {
	nodes := slices.Clone(in)
	for ; k > 0; k-- {
		if len(nodes) == 0 {
			nodes = append(nodes, randomNode(rng, -1))
			continue
		}
		i := rng.IntN(len(nodes))
		n := &nodes[i]
		switch rng.IntN(12) {
		case 0:
			n.text = fuzzTexts[rng.IntN(len(fuzzTexts))]
		case 1:
			n.name = fuzzTexts[rng.IntN(len(fuzzTexts))]
		case 2:
			n.bounds[rng.IntN(4)] += rng.IntN(3) - 1
		case 3:
			n.role = fuzzRoles[rng.IntN(len(fuzzRoles))]
		case 4:
			n.disabled = !n.disabled
		case 5:
			n.hidden = !n.hidden
		case 6:
			n.sensitive = !n.sensitive
		case 7:
			n.rid, n.aid = fuzzIDs[rng.IntN(len(fuzzIDs))], fuzzIDs[rng.IntN(len(fuzzIDs))]
		case 8: // duplicate an element under the same parent
			nodes = append(nodes, *n)
		case 9: // delete; children move to the deleted node's parent
			p := n.parent
			nodes = slices.Delete(nodes, i, i+1)
			for j := range nodes {
				switch {
				case nodes[j].parent == i:
					nodes[j].parent = p
				case nodes[j].parent > i:
					nodes[j].parent--
				}
			}
		case 10: // insert a random node at i
			nn := randomNode(rng, rng.IntN(i+1)-1)
			nodes = slices.Insert(nodes, i, nn)
			for j := i + 1; j < len(nodes); j++ {
				if nodes[j].parent >= i {
					nodes[j].parent++
				}
			}
		case 11: // swap the content of two elements, keeping the tree
			j := rng.IntN(len(nodes))
			pi, pj := nodes[i].parent, nodes[j].parent
			nodes[i], nodes[j] = nodes[j], nodes[i]
			nodes[i].parent, nodes[j].parent = pi, pj
		}
	}
	return nodes
}
