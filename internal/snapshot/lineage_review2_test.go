package snapshot

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// Regression tests for REVIEW-p1-snapshot-fix-gpt.md (T16 review fixes 2), ported from the reviewer's probes
// (review-probes/snapshot_probe_test.go) with the assertions set to the safe result. Native handles are the
// ground truth of which node is which. Decision: duplicate occurrence is never identity evidence.

// Finding 1: a duplicate group that keeps its size is still no evidence. Remove A, move B into A's slot and
// insert an identical C into B's old slot: A's old ref must be stale, never dispatched to B.
func TestSameSizeReplacementIsStale(t *testing.T) {
	nodes := []node{
		{parent: -1, role: distiller.RoleList, class: "List", bounds: driver.Bounds{0, 0, 100, 300}},
		{parent: 0, role: distiller.RoleButton, class: "Button", rid: "app:id/buy", text: "Buy", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 0, role: distiller.RoleButton, class: "Button", rid: "app:id/buy", text: "Buy", bounds: driver.Bounds{0, 100, 100, 200}},
	}
	s := NewStore("sess_01")
	old := mustCapture(t, s, obs("app", "Main"), withHandles(screen(nodes), []string{"list", "node-A", "node-B"}))
	fresh := mustCapture(t, s, obs("app", "Main"), withHandles(screen(nodes), []string{"list", "node-B", "node-C"}))
	for i := 1; i <= 2; i++ {
		_, got, err := s.ResolveFresh(old.Elements[i].Ref, fresh)
		if err == nil {
			t.Fatalf("%s (%s) dispatched to %s", old.Elements[i].Ref, old.Elements[i].Handle, got.Handle)
		}
		wantStale(t, err, "duplicate "+old.Elements[i].Handle)
	}
	if old.Elements[1].Key == fresh.Elements[1].Key || old.Elements[2].Key == fresh.Elements[2].Key {
		t.Fatalf("duplicate-group members kept keys: %v -> %v", keysOf(old), keysOf(fresh))
	}
	// The list itself is no duplicate: it keeps its key and stays actionable.
	if _, got, err := s.ResolveFresh(old.Elements[0].Ref, fresh); err != nil || got.Handle != "list" {
		t.Fatalf("list: got %q, %v", got.Handle, err)
	}
}

// An anonymous card is told apart by its subtree (T502, QA-BUG-01): the card holding the only Delete button keeps
// its key across a native handle swap.
func TestAnonymousAncestorToldApartByContent(t *testing.T) {
	nodes := []node{
		{parent: -1, role: distiller.RoleContainer, class: "Root", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 0, role: distiller.RoleContainer, class: "Card", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 0, role: distiller.RoleContainer, class: "Card", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 1, role: distiller.RoleButton, class: "Button", rid: "app:id/delete", text: "Delete", bounds: driver.Bounds{0, 0, 100, 100}},
	}
	s := NewStore("sess_01")
	old := mustCapture(t, s, obs("app", "Main"), withHandles(screen(nodes), []string{"root", "parent-A", "parent-B", "delete"}))
	fresh := mustCapture(t, s, obs("app", "Main"), withHandles(screen(nodes), []string{"root", "parent-B", "parent-A", "delete"}))
	_, got, err := s.ResolveFresh(old.Elements[3].Ref, fresh)
	if err != nil {
		t.Fatalf("button under a card told apart by content: %v", err)
	}
	if got.Handle != "delete" {
		t.Fatalf("dispatched to %s, want delete", got.Handle)
	}
	if old.isOccurrenceOnly(1) || fresh.isOccurrenceOnly(1) {
		t.Fatal("card holding the Delete button marked occurrenceOnly")
	}
	if old.Elements[3].ParentKey != fresh.Elements[3].ParentKey {
		t.Fatalf("card key changed: %s -> %s", old.Elements[3].ParentKey, fresh.Elements[3].ParentKey)
	}
}

// A unique anonymous wrapper keeps its own identity (T511): a text change inside it must not move the keys of
// its other descendants.
func TestUnrelatedChangeBehindAnonymousWrapperKeepsKeys(t *testing.T) {
	build := func(pct string, nextTop int) []node {
		return []node{
			{parent: -1, role: distiller.RoleContainer, class: "FrameLayout", rid: "android:id/content", bounds: driver.Bounds{0, 0, 1080, 2400}},
			{parent: 0, role: distiller.RoleContainer, class: "Wrapper", bounds: driver.Bounds{0, 0, 1080, 2400}},
			{parent: 1, role: distiller.RoleText, class: "TextView", text: pct, bounds: driver.Bounds{0, 100, 500, 200}},
			{parent: 1, role: distiller.RoleButton, class: "Button", text: "Next", bounds: driver.Bounds{0, nextTop, 500, nextTop + 100}},
		}
	}
	s := NewStore("sess_01")
	old := mustCapture(t, s, obs("app", "Main"), screen(build("40%", 500)))
	fresh := mustCapture(t, s, obs("app", "Main"), screen(build("41%", 300)))
	if old.Elements[3].Key != fresh.Elements[3].Key {
		t.Fatalf("Next changed key: %s -> %s", old.Elements[3].Key, fresh.Elements[3].Key)
	}
	if old.isOccurrenceOnly(3) || fresh.isOccurrenceOnly(3) {
		t.Fatal("Next marked occurrenceOnly")
	}
}

// Finding 2: two indistinguishable ID-less cards swap and the unique button now belongs to the other card.
// The button keeps its unique-ID key, but its ancestor is identified only by occurrence: stale.
func TestAmbiguousAncestorIsStale(t *testing.T) {
	nodes := []node{
		{parent: -1, role: distiller.RoleContainer, class: "Root", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 0, role: distiller.RoleContainer, class: "Card", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 0, role: distiller.RoleContainer, class: "Card", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 1, role: distiller.RoleButton, class: "Button", rid: "app:id/delete", text: "Delete", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 2, role: distiller.RoleButton, class: "Button", rid: "app:id/delete", text: "Delete", bounds: driver.Bounds{0, 0, 100, 100}},
	}
	s := NewStore("sess_01")
	old := mustCapture(t, s, obs("app", "Main"), withHandles(screen(nodes), []string{"root", "parent-A", "parent-B", "delete-A", "delete-B"}))
	fresh := mustCapture(t, s, obs("app", "Main"), withHandles(screen(nodes), []string{"root", "parent-B", "parent-A", "delete-B", "delete-A"}))
	_, got, err := s.ResolveFresh(old.Elements[3].Ref, fresh)
	if err == nil {
		t.Fatalf("button under parent-A dispatched to %s under %s", got.Ref, fresh.Elements[1].Handle)
	}
	wantStale(t, err, "button under an ambiguous ancestor")
	if !old.isOccurrenceOnly(1) || !fresh.isOccurrenceOnly(1) {
		t.Fatal("identical cards not marked occurrenceOnly")
	}
}

// Rule 2 on its own: with equal ancestor keys (an unmarked chain), setting the occurrenceOnly mark by hand on
// the ancestor in either snapshot makes the ref stale.
func TestPreflightRefusesOccurrenceOnlyAncestor(t *testing.T) {
	nodes := []node{
		{parent: -1, role: distiller.RoleContainer, class: "Root", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 0, role: distiller.RoleContainer, class: "Card", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 1, role: distiller.RoleButton, class: "Button", rid: "app:id/delete", text: "Delete", bounds: driver.Bounds{0, 0, 100, 100}},
	}
	for _, side := range []string{"old", "fresh"} {
		s := NewStore("sess_01")
		old := mustCapture(t, s, obs("app", "Main"), screen(nodes))
		fresh := mustCapture(t, s, obs("app", "Main"), screen(nodes))
		if _, err := Preflight(old.Elements[2], old, fresh); err != nil {
			t.Fatalf("unmarked chain refused: %v", err)
		}
		mark := old
		if side == "fresh" {
			mark = fresh
		}
		mark.occurrenceOnly[1] = true
		_, err := Preflight(old.Elements[2], old, fresh)
		wantStale(t, err, "occurrenceOnly ancestor in the "+side+" snapshot")
	}
}
