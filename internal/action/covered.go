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
// Only trusted snapshots (they carry ParentIndex) on Android are checked: there the snapshot order is the
// pre-order of the view tree, which is the drawing order of siblings. On Apple the accessibility order is not
// the drawing order, so it returns -1. Candidates come after idx, are visible and clickable (a non-clickable
// view lets the touch through), contain pt and are not descendants of idx; the last one is the topmost.
func CoveredBy(snap *snapshot.Snapshot, idx int, pt [2]int) int {
	if snap == nil || !snap.Trusted || (snap.Platform != driver.Android && snap.Platform != driver.AndroidTV) {
		return -1
	}
	els := snap.Elements
	if idx < 0 || idx >= len(els) {
		return -1
	}
	covered := -1
	for i := idx + 1; i < len(els); i++ {
		c := els[i]
		if !c.Visible || !hasTap(c) || !containsPoint(c.Bounds, pt) || isDescendant(els, i, idx) {
			continue
		}
		covered = i
	}
	return covered
}

func hasTap(el distiller.Element) bool {
	for _, a := range el.Actions {
		if a == "tap" {
			return true
		}
	}
	return false
}

func containsPoint(b driver.Bounds, pt [2]int) bool {
	return pt[0] >= b[0] && pt[0] < b[2] && pt[1] >= b[1] && pt[1] < b[3]
}

func isDescendant(els []distiller.Element, i, ancestor int) bool {
	for p, n := els[i].ParentIndex, 0; p >= 0 && p < len(els) && n <= len(els); p, n = els[p].ParentIndex, n+1 {
		if p == ancestor {
			return true
		}
	}
	return false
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
