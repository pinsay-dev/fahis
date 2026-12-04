package snapshot

import (
	"fmt"
	"strings"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// evidence is the identity, state and geometry a reference action must find unchanged. Sensitive elements
// carry no text evidence.
type evidence struct {
	role       distiller.Role
	class      string
	resourceID string
	accessID   string
	idRedacted bool
	ancestry   string
	sensitive  bool
	name       string
	text       string
	enabled    bool
	visible    bool
	bounds     driver.Bounds
}

func evidenceOf(e *distiller.Element) evidence {
	ev := evidence{
		role:       e.Role,
		class:      e.Identity.Class,
		resourceID: e.ResourceID,
		accessID:   e.AccessibilityID,
		idRedacted: e.IDRedacted,
		ancestry:   digest(e.Identity.AncestorPath...),
		sensitive:  e.Sensitive,
		enabled:    e.Enabled,
		visible:    e.Visible,
		bounds:     e.Bounds,
	}
	if !e.Sensitive {
		ev.name, ev.text = fullName(e), fullText(e)
	}
	return ev
}

// drift names every difference between a and b. Values are never included: they may be sensitive.
func drift(a, b evidence) []string {
	var d []string
	add := func(changed bool, what string) {
		if changed {
			d = append(d, what)
		}
	}
	add(a.role != b.role, "role changed")
	add(a.class != b.class, "class changed")
	add(a.resourceID != b.resourceID || a.idRedacted != b.idRedacted, "resourceId changed")
	add(a.accessID != b.accessID, "accessibilityId changed")
	add(a.ancestry != b.ancestry, "ancestry changed")
	add(a.sensitive != b.sensitive, "sensitivity changed")
	add(a.name != b.name, "name changed")
	add(a.text != b.text, "text changed")
	add(a.enabled != b.enabled, "enabled changed")
	add(a.visible != b.visible, "visible changed")
	if a.bounds != b.bounds {
		d = append(d, fmt.Sprintf("bounds changed from %v to %v", [4]int(a.bounds), [4]int(b.bounds)))
	}
	return d
}

// Preflight checks a referenced element against a fresh capture taken right before dispatch (SPEC §8.3). It
// returns the fresh element (fresh bounds and driver handle) only when:
//   - old is exactly the element its ref names in oldSnap;
//   - fresh has the same session, platform, app, context and window as oldSnap;
//   - no other element of oldSnap carries old's evidence (a ref to one of several indistinguishable elements
//     is never actionable, whatever the fresh capture holds);
//   - exactly one fresh element has old's key;
//   - that element has identical identity evidence (role, class, IDs, ancestry, sensitivity, and full name
//     and text unless sensitive), the same enabled and visible state, and bounds that did not move by a pixel;
//   - its parent chain corresponds to old's: at every level up to the root the fresh ancestor carries the old
//     ancestor's key (keys map across captures only on a unique correspondence), so a target that moved to
//     another parent is stale even when its own fields and its role/ID ancestry path are unchanged; and no
//     ancestor in either chain is occurrenceOnly (a duplicate-group member, identified only by its
//     occurrence), so equal ancestor keys always mean an independently established ancestor;
//   - no other fresh element carries the same evidence.
//
// Anything else is STALE_REFERENCE naming the drift. Preflight never searches for a similar element.
func Preflight(old distiller.Element, oldSnap *Snapshot, fresh *Snapshot) (distiller.Element, error) {
	ref := old.Ref
	if oldSnap == nil || fresh == nil {
		return distiller.Element{}, stale(ref, "no snapshot to check against")
	}
	_, seq, idx, ok := parseRef(ref)
	if !ok || seq != oldSnap.Sequence || SnapshotID(seq) != oldSnap.SnapshotID || idx > len(oldSnap.Elements) {
		return distiller.Element{}, stale(ref, "reference does not belong to snapshot "+oldSnap.SnapshotID)
	}
	orig := &oldSnap.Elements[idx-1]
	if orig.Ref != ref || orig.Key != old.Key || evidenceOf(orig) != evidenceOf(&old) {
		return distiller.Element{}, stale(ref, "element does not match its snapshot")
	}
	switch {
	case oldSnap.SessionID != fresh.SessionID:
		return distiller.Element{}, stale(ref, "session changed")
	case oldSnap.Platform != fresh.Platform:
		return distiller.Element{}, stale(ref, "platform changed")
	case oldSnap.AppID != fresh.AppID:
		return distiller.Element{}, stale(ref, "app changed")
	case oldSnap.Context != fresh.Context:
		return distiller.Element{}, stale(ref, "context changed")
	case oldSnap.window != fresh.window:
		return distiller.Element{}, stale(ref, "window changed")
	}
	want := evidenceOf(orig)
	if same := countEvidence(oldSnap, want); same != 1 {
		return distiller.Element{}, stale(ref, fmt.Sprintf("ambiguous: %d elements with identical evidence in snapshot %s", same, oldSnap.SnapshotID))
	}
	var cand *distiller.Element
	ci, n := -1, 0
	for i := range fresh.Elements {
		if fresh.Elements[i].Key == old.Key {
			n++
			ci, cand = i, &fresh.Elements[i]
		}
	}
	switch {
	case n == 0:
		return distiller.Element{}, stale(ref, "element is gone (no fresh element with key "+old.Key+")")
	case n > 1:
		return distiller.Element{}, stale(ref, fmt.Sprintf("ambiguous: %d fresh elements with key %s", n, old.Key))
	}
	got := evidenceOf(cand)
	if d := drift(want, got); len(d) > 0 {
		return distiller.Element{}, stale(ref, "element drifted: "+strings.Join(d, ", "))
	}
	if why := ancestryDrift(oldSnap, idx-1, fresh, ci); why != "" {
		return distiller.Element{}, stale(ref, why)
	}
	if same := countEvidence(fresh, got); same != 1 {
		return distiller.Element{}, stale(ref, fmt.Sprintf("ambiguous: %d fresh elements with identical evidence", same))
	}
	return cloneElement(*cand), nil
}

func countEvidence(s *Snapshot, ev evidence) int {
	n := 0
	for i := range s.Elements {
		if evidenceOf(&s.Elements[i]) == ev {
			n++
		}
	}
	return n
}

// ancestryDrift walks the parent chains of oldSnap.Elements[oi] and fresh.Elements[fi] together and names the
// first level where they stop corresponding: one is a root and the other not, an ancestor on either side is
// occurrenceOnly, or the ancestors' keys (or the recorded parentKey) differ. A chain that does not go strictly towards the root is malformed (a forged
// snapshot) and also refused. "" means the chains correspond.
func ancestryDrift(oldSnap *Snapshot, oi int, fresh *Snapshot, fi int) string {
	for level := 1; ; level++ {
		o, f := &oldSnap.Elements[oi], &fresh.Elements[fi]
		what := "parent changed"
		if level > 1 {
			what = fmt.Sprintf("parent changed (ancestor %d levels up)", level)
		}
		op, fp := o.ParentIndex, f.ParentIndex
		switch {
		case op >= oi || fp >= fi:
			return "malformed parent chain"
		case op < 0 && fp < 0:
			return ""
		case op >= 0 && oldSnap.isOccurrenceOnly(op) || fp >= 0 && fresh.isOccurrenceOnly(fp):
			return fmt.Sprintf("ambiguous ancestor (%d levels up): identified only by its occurrence among identical siblings", level)
		case op < 0 || fp < 0 || o.ParentKey != f.ParentKey ||
			oldSnap.Elements[op].Key != fresh.Elements[fp].Key:
			return what
		}
		oi, fi = op, fp
	}
}
