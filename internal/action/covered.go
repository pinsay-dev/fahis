package action

import (
	"fmt"
	"strings"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// tapPoint is the point a tap or long-press on el is dispatched at.
func tapPoint(el distiller.Element) [2]int {
	cx, cy := el.Bounds.Center()
	return [2]int{cx, cy}
}

// CoveredBy returns the index of an element drawn above el's tap point that would receive the tap, or -1.
//
// Only trusted snapshots on Android are checked; on Apple the accessibility order is not the drawing order, so it
// returns -1. Snapshot order is accessibility traversal, not drawing order, so the order comes from each element's
// TreePath/DrawingPath over the raw tree (pruned containers included; UIA2 drawing-order, Z included). A candidate
// c is visible, contains pt, consumes touches (clickable or long-clickable) and is neither an ancestor nor a
// descendant of idx. The two paths split at the first index where their TreePaths differ; c is above when its
// DrawingOrder there is higher. An unknown order (0), missing paths or equal orders are no evidence: not covered.
// The topmost cover is returned: covers are ranked against each other at their own first split (ties or
// unknown: the later in traversal).
func CoveredBy(snap *snapshot.Snapshot, idx int, pt [2]int) int {
	if snap == nil || !snap.Trusted || (snap.Platform != driver.Android && snap.Platform != driver.AndroidTV) {
		return -1
	}
	els := snap.Elements
	if idx < 0 || idx >= len(els) {
		return -1
	}
	covered := -1
	for i := range els {
		c := els[i]
		if i == idx || !c.Visible || !consumesTouch(c) || !containsPoint(c.Bounds, pt) {
			continue
		}
		co, to, ok := splitOrders(c, els[idx])
		if !ok || co <= 0 || to <= 0 || co <= to {
			continue
		}
		if covered >= 0 {
			// Rank against the best so far at their own first split; unknown or equal: the later one wins.
			if bo, no, ok := splitOrders(els[covered], c); ok && bo > 0 && no > 0 && bo > no {
				continue
			}
		}
		covered = i
	}
	return covered
}

// splitOrders returns the drawing orders of a and b at the first index where their tree paths differ; ok is false
// when a path is missing or malformed, or one path is a prefix of the other (ancestor, descendant or same node).
func splitOrders(a, b distiller.Element) (oa, ob int, ok bool) {
	ta, tb := a.TreePath, b.TreePath
	if ta == nil || tb == nil || len(a.DrawingPath) != len(ta) || len(b.DrawingPath) != len(tb) {
		return 0, 0, false
	}
	for k := 0; k < len(ta) && k < len(tb); k++ {
		if ta[k] != tb[k] {
			return a.DrawingPath[k], b.DrawingPath[k], true
		}
	}
	return 0, 0, false
}

// consumesTouch reports whether the view takes the touch itself: clickable or long-clickable.
func consumesTouch(el distiller.Element) bool {
	for _, a := range el.Actions {
		if a == "tap" || a == "long_press" {
			return true
		}
	}
	return false
}

func containsPoint(b driver.Bounds, pt [2]int) bool {
	return pt[0] >= b[0] && pt[0] < b[2] && pt[1] >= b[1] && pt[1] < b[3]
}

// CoveredError is the PRECONDITION_FAILED error for a tap or long-press whose target is covered by els[cover].
func CoveredError(op string, snap *snapshot.Snapshot, cover int) error {
	return errcode.New(errcode.PreconditionFailed,
		fmt.Sprintf("%s target is covered by %s at its tap point; nothing was dispatched", op, CoverSummary(snap.Elements[cover]))).
		WithOutcome(errcode.NotStarted)
}

// CoverSummary describes a cover for messages: role, id, text cut to 40 runes.
func CoverSummary(el distiller.Element) string {
	parts := []string{string(el.Role)}
	switch {
	case el.AccessibilityID != "":
		parts = append(parts, fmt.Sprintf("accessibilityId=%q", el.AccessibilityID))
	case el.ResourceID != "":
		parts = append(parts, fmt.Sprintf("resourceId=%q", el.ResourceID))
	}
	if t := []rune(el.Text); len(t) > 0 {
		if len(t) > 40 {
			t = t[:40]
		}
		parts = append(parts, fmt.Sprintf("text=%q", string(t)))
	}
	return strings.Join(parts, " ")
}

// elementIndex finds el in snap by ref (fresh elements keep the ref of their capture), or -1.
func elementIndex(snap *snapshot.Snapshot, el distiller.Element) int {
	for i := range snap.Elements {
		if snap.Elements[i].Ref == el.Ref && el.Ref != "" {
			return i
		}
	}
	return -1
}
