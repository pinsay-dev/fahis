package snapshot

import (
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// The two identical Retry buttons of loginScreen are a duplicate group: duplicate occurrence is never
// identity (T16 review fixes 2), so they get new keys on every capture; every other key is stable.
func TestKeysStableForUnchangedScreen(t *testing.T) {
	s := NewStore("sess_01")
	first := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	want := []string{first.Elements[0].Key, first.Elements[1].Key, first.Elements[2].Key, first.Elements[3].Key,
		"dup", "dup", first.Elements[6].Key}
	if !reflect.DeepEqual(identityKeys(first), want) {
		t.Fatalf("occurrenceOnly marks %v, want only the two Retry buttons", identityKeys(first))
	}
	prev := first
	for i := 0; i < 5; i++ {
		next := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
		if !reflect.DeepEqual(identityKeys(next), want) {
			t.Fatalf("capture %d keys %v, want %v", i+2, identityKeys(next), want)
		}
		wantNewKeys(t, prev, next)
		prev = next
	}
	// Invalidation does not break lineage: keys track identity, refs are what become stale.
	s.Invalidate("")
	next := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	if !reflect.DeepEqual(identityKeys(next), want) {
		t.Fatalf("keys after mutation %v, want %v", identityKeys(next), want)
	}
	wantNewKeys(t, prev, next)
}

func TestKeysDeterministicAcrossStores(t *testing.T) {
	a := mustCapture(t, NewStore("sess_01"), obs("app", "Main"), screen(loginScreen()))
	b := mustCapture(t, NewStore("sess_01"), obs("app", "Main"), screen(loginScreen()))
	if !reflect.DeepEqual(keysOf(a), keysOf(b)) {
		t.Fatalf("same session, same screen, different keys: %v vs %v", keysOf(a), keysOf(b))
	}
}

func TestKeysFollowPriority(t *testing.T) {
	s := NewStore("sess_01")
	first := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	nodes := loginScreen()
	// Insert a banner before everything: tree positions shift, IDs do not.
	banner := node{parent: 0, role: distiller.RoleText, class: "android.widget.TextView", text: "Offline", bounds: driver.Bounds{0, 72, 1080, 150}}
	shifted := append([]node{nodes[0], banner}, nodes[1:]...)
	for i := 2; i < len(shifted); i++ {
		shifted[i].parent = 0
	}
	shifted[3].text = "user2@example.com" // tier 1 (unique platform ID) survives a text change
	next := mustCapture(t, s, obs("app", "Main"), screen(shifted))
	same := func(oldIdx, newIdx int, why string) {
		t.Helper()
		if first.Elements[oldIdx].Key != next.Elements[newIdx].Key {
			t.Errorf("%s: key %s, want %s", why, next.Elements[newIdx].Key, first.Elements[oldIdx].Key)
		}
	}
	same(0, 0, "root (structure)")
	same(2, 3, "user field (platform ID, text changed)")
	same(3, 4, "password (platform ID)")
	same(6, 7, "login (accessibility ID)")
	same(1, 2, "heading (structure)")
	// The identical Retry buttons are told apart only by occurrence: never identity (review fixes 2).
	wantNewKeys(t, first, next)
	if !next.isOccurrenceOnly(5) || !next.isOccurrenceOnly(6) {
		t.Error("Retry buttons not marked occurrenceOnly")
	}
	for i := range first.Elements {
		if next.Elements[1].Key == first.Elements[i].Key {
			t.Errorf("new banner took old key %s", first.Elements[i].Key)
		}
	}
}

func TestKeysTier4Geometry(t *testing.T) {
	cart := func(label string) []node {
		return []node{
			{parent: -1, role: distiller.RoleContainer, class: "Frame", bounds: driver.Bounds{0, 0, 1080, 2400}},
			{parent: 0, role: distiller.RoleButton, class: "Button", text: label, bounds: driver.Bounds{0, 0, 200, 100}},
			{parent: 1, role: distiller.RoleImage, class: "Image", bounds: driver.Bounds{10, 10, 50, 50}},
		}
	}
	s := NewStore("sess_01")
	first := mustCapture(t, s, obs("app", "Main"), screen(cart("Cart (1)")))
	next := mustCapture(t, s, obs("app", "Main"), screen(cart("Cart (2)")))
	// The icon's tree position changed (its parent's text is part of it); role/class/ancestry/geometry did not.
	if first.Elements[2].Key != next.Elements[2].Key {
		t.Fatalf("icon key %s, want %s", next.Elements[2].Key, first.Elements[2].Key)
	}
	// The relabelled button has no ID: conservatively a new element.
	if first.Elements[1].Key == next.Elements[1].Key {
		t.Fatal("relabelled id-less button kept its key")
	}
}

func TestDuplicateIdenticalButtons(t *testing.T) {
	dup := func(n int, b driver.Bounds, parentClass string) []node {
		nodes := []node{{parent: -1, role: distiller.RoleList, class: parentClass, bounds: driver.Bounds{0, 0, 1080, 2400}}}
		for i := 0; i < n; i++ {
			nodes = append(nodes, node{parent: 0, role: distiller.RoleButton, class: "android.widget.Button", rid: "app:id/buy", text: "Buy", bounds: b})
		}
		return nodes
	}
	s := NewStore("sess_01")
	first := mustCapture(t, s, obs("app", "Main"), screen(dup(4, driver.Bounds{0, 0, 100, 100}, "ListView")))
	assertDistinct(t, first)
	second := mustCapture(t, s, obs("app", "Main"), screen(dup(4, driver.Bounds{0, 0, 100, 100}, "ListView")))
	// Even unchanged, duplicates get new keys: occurrence is never identity (review fixes 2). The list keeps
	// its key.
	if first.Elements[0].Key != second.Elements[0].Key {
		t.Fatalf("unchanged list changed key: %s vs %s", first.Elements[0].Key, second.Elements[0].Key)
	}
	wantNewKeys(t, first, second)
	// Preflight refuses all of them: identical evidence is ambiguous even though keys differ.
	for i := 1; i < len(first.Elements); i++ {
		_, err := Preflight(first.Elements[i], first, second)
		wantStale(t, err, "identical duplicate "+first.Elements[i].Ref)
	}
	// Structure changes (parent class) and the four duplicates share every remaining signature:
	// the correspondence is ambiguous, so they all get new keys, never a guessed old one.
	third := mustCapture(t, s, obs("app", "Main"), screen(dup(4, driver.Bounds{0, 0, 100, 100}, "RecyclerView")))
	assertDistinct(t, third)
	old := map[string]bool{}
	for _, k := range keysOf(second) {
		old[k] = true
	}
	for i := 1; i < len(third.Elements); i++ {
		if old[third.Elements[i].Key] {
			t.Fatalf("ambiguous duplicate %d took old key %s", i, third.Elements[i].Key)
		}
		_, err := Preflight(second.Elements[i], second, third)
		wantStale(t, err, "ambiguous duplicate after structure change")
	}
}

func assertDistinct(t *testing.T, s *Snapshot) {
	t.Helper()
	seen := map[string]bool{}
	for _, k := range keysOf(s) {
		if seen[k] {
			t.Fatalf("duplicate key %s in %s", k, s.SnapshotID)
		}
		seen[k] = true
	}
}

func TestMintedKeysAvoidRetainedKeys(t *testing.T) {
	s := NewStore("sess_01")
	all := map[string]string{}
	for i := 0; i < Retained; i++ {
		nodes := loginScreen()
		nodes[1].text = "screen " + strconv.Itoa(i) // a new heading each time: a new key each time
		snap := mustCapture(t, s, obs("app", "Main"), screen(nodes))
		k := snap.Elements[1].Key
		if prev, dup := all[k]; dup {
			t.Fatalf("key %s minted for %s was already used by %s", k, snap.SnapshotID, prev)
		}
		all[k] = snap.SnapshotID
	}
}

// TestSensitiveTextNeverInfluencesKeys is a property test: for random screens and random lineages, changing
// any sensitive element's name or text (in every place the pipeline may carry it) never changes any key.
func TestSensitiveTextNeverInfluencesKeys(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for iter := 0; iter < 500; iter++ {
		base := randomNodes(rng, 1+rng.IntN(12))
		steps := 1 + rng.IntN(3)
		lineage := [][]node{base}
		for i := 1; i < steps; i++ {
			lineage = append(lineage, mutate(rng, lineage[i-1], 1+rng.IntN(3)))
		}
		run := func(scramble bool) [][]string {
			s := NewStore("sess_p")
			var out [][]string
			for _, nodes := range lineage {
				els := screen(nodes)
				if scramble {
					for i := range els {
						if els[i].Sensitive {
							v := "secret-" + strconv.Itoa(rng.IntN(1000))
							els[i].Name, els[i].Text, els[i].FullName, els[i].FullText = v, v+"t", v+"fn", v+"ft"
							els[i].Identity.Name, els[i].Identity.Text = v+"in", v+"it"
							els[i].Truncated = rng.IntN(2) == 0
						}
					}
				}
				out = append(out, keysOf(mustCapture(t, s, obs("app", "Main"), els)))
			}
			return out
		}
		if a, b := run(false), run(true); !reflect.DeepEqual(a, b) {
			t.Fatalf("iteration %d: sensitive text changed keys:\n%v\n%v", iter, a, b)
		}
	}
}

func TestRedactedIDsNotUsedForCorrespondence(t *testing.T) {
	s := NewStore("sess_01")
	nodes := []node{
		{parent: -1, role: distiller.RoleContainer, class: "Frame", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 0, role: distiller.RoleButton, class: "Button", rid: "[REDACTED]", bounds: driver.Bounds{0, 0, 10, 10}},
	}
	els := screen(nodes)
	els[1].IDRedacted = true
	first := mustCapture(t, s, obs("app", "Main"), els)
	// Same redacted ID, different structure and geometry: no tier may match it.
	moved := []node{nodes[0], {parent: 0, role: distiller.RoleContainer, class: "Frame", bounds: driver.Bounds{0, 50, 100, 60}}, nodes[1]}
	moved[2].parent = 1
	moved[2].bounds = driver.Bounds{0, 50, 10, 60}
	els = screen(moved)
	els[2].IDRedacted = true
	next := mustCapture(t, s, obs("app", "Main"), els)
	if next.Elements[2].Key == first.Elements[1].Key {
		t.Fatal("a redacted ID carried a key")
	}
}

// anonRows is a list of anonymous rows (no IDs, no name or text), each labelled only by a text child.
func anonRows(labels ...string) []node {
	nodes := []node{{parent: -1, role: distiller.RoleList, class: "RecyclerView", bounds: driver.Bounds{0, 0, 1080, 2400}}}
	for i, l := range labels {
		row := len(nodes)
		y := 100 * i
		nodes = append(nodes,
			node{parent: 0, role: distiller.RoleListItem, class: "android.widget.LinearLayout", bounds: driver.Bounds{0, y, 1080, y + 100}},
			node{parent: row, role: distiller.RoleText, class: "android.widget.TextView", text: l, bounds: driver.Bounds{10, y, 500, y + 90}})
	}
	return nodes
}

func TestAnonymousRowsKeepKeys(t *testing.T) {
	s := NewStore("sess_01")
	first := mustCapture(t, s, obs("app", "Main"), screen(anonRows("Add podcast", "Downloads", "Settings")))
	second := mustCapture(t, s, obs("app", "Main"), screen(anonRows("Add podcast", "Downloads", "Settings")))
	for i := range first.Elements {
		if second.isOccurrenceOnly(i) || first.isOccurrenceOnly(i) {
			t.Fatalf("element %d is occurrenceOnly", i)
		}
		if first.Elements[i].Key != second.Elements[i].Key {
			t.Fatalf("element %d key %s, want %s", i, second.Elements[i].Key, first.Elements[i].Key)
		}
	}
	third := mustCapture(t, s, obs("app", "Main"), screen(anonRows("Add podcast", "Downloads", "Settings")))
	el, err := Preflight(second.Elements[1], second, third) // the "Add podcast" row
	if err != nil {
		t.Fatalf("Add podcast row ref: %v", err)
	}
	if el.Ref != third.Elements[1].Ref {
		t.Fatalf("got %s, want %s", el.Ref, third.Elements[1].Ref)
	}
}

func TestAnonymousIdenticalRowsStayDuplicates(t *testing.T) {
	s := NewStore("sess_01")
	first := mustCapture(t, s, obs("app", "Main"), screen(anonRows("Same", "Same")))
	second := mustCapture(t, s, obs("app", "Main"), screen(anonRows("Same", "Same")))
	for _, row := range []int{1, 3} {
		if !first.isOccurrenceOnly(row) || !second.isOccurrenceOnly(row) {
			t.Fatalf("row %d not occurrenceOnly", row)
		}
		if first.Elements[row].Key == second.Elements[row].Key {
			t.Fatalf("row %d kept key %s", row, first.Elements[row].Key)
		}
	}
}

func TestAnonymousRowSensitiveChildNoText(t *testing.T) {
	rows := func() []node {
		n := anonRows("Add podcast", "secret")
		n[4].sensitive = true
		return n
	}
	capture := func(secret string) *Snapshot {
		els := screen(rows())
		els[4].Name, els[4].Text, els[4].FullName, els[4].FullText = secret, secret+"t", secret+"fn", secret+"ft"
		els[4].Identity.Name, els[4].Identity.Text = secret+"in", secret+"it"
		return mustCapture(t, NewStore("sess_01"), obs("app", "Main"), els)
	}
	a, b := capture("hunter2"), capture("another-secret")
	if !reflect.DeepEqual(keysOf(a), keysOf(b)) {
		t.Fatalf("a sensitive child's text changed keys: %v vs %v", keysOf(a), keysOf(b))
	}
}
