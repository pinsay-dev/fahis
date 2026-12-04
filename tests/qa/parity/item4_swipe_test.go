package parity

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/runner"
)

// scrollingList is a 40-row list (rows 140 px high from y=300) inside a scrollable container "list" that covers
// the screen below a header. Every swipe scrolls by 5 rows until the last row is on screen; then nothing moves.
func scrollingList(rows int) func(state) []el {
	const top, h, perSwipe, viewBottom = 300, 140, 5, 2400
	maxOff := rows - (viewBottom-top)/h
	if maxOff < 0 {
		maxOff = 0
	}
	return func(st state) []el {
		off := st.swipes() * perSwipe
		if off > maxOff {
			off = maxOff
		}
		out := []el{
			{id: "header", text: "قائمة", bounds: [4]int{0, 100, 1080, 280}},
			{id: "list", class: "android.widget.ScrollView", scrollable: true, bounds: [4]int{0, top, 1080, viewBottom}},
		}
		for i := 0; i < rows; i++ {
			y := top + (i-off)*h
			if y+h <= top || y >= viewBottom {
				continue // scrolled out of the container
			}
			id := "row_" + strconv.Itoa(i+1)
			if i == rows-1 {
				id = "row_end"
			}
			b := [4]int{0, y, 1080, y + h}
			if b[3] > viewBottom {
				b[3] = viewBottom + 70 // partly below the screen edge
			}
			out = append(out, el{id: id, text: "صف " + strconv.Itoa(i+1), bounds: b})
		}
		return out
	}
}

var swipesRe = regexp.MustCompile(`after (\d+) swipes`)

// TestQAParitySwipeUntil — REQUEST item 2 "swipe/scroll until visible" and item 4 (ahead of Maestro, F8):
// element-anchored swipe that stops at the end of the list instead of swiping blind (PLAN § D, T308).
func TestQAParitySwipeUntil(t *testing.T) {
	assertEnd := "  - id: ok\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceId: header}\n"

	t.Run("parity item4 — swipe until a row is fully visible", func(t *testing.T) {
		op := newOpener(scrollingList(40))
		tr := runSteps(t, options(t, op), "",
			"  - id: s\n    swipe:\n      target: {selector: {resourceId: list}}\n      direction: up\n      until: {selector: {resourceId: row_end}}\n      maxSwipes: 10\n"+assertEnd)
		mustPass(t, tr)
		n := len(dispatched(op, "swipe"))
		if n < 1 || n > 10 {
			t.Errorf("swipes = %d", n)
		}
		if got := stepJSON(t, tr, "s"); stepNum(got, "iterations") != n && !strings.Contains(stepStr(got, "message"), strconv.Itoa(n)) {
			t.Errorf("step result does not record the %d swipes: %v", n, got)
		}
	})

	t.Run("parity item4 — already visible: no swipe", func(t *testing.T) {
		op := newOpener(scrollingList(40))
		mustPass(t, runSteps(t, options(t, op), "",
			"  - id: s\n    swipe:\n      target: {selector: {resourceId: list}}\n      direction: up\n      until: {selector: {resourceId: row_2}}\n"+assertEnd))
		if n := len(dispatched(op, "swipe")); n != 0 {
			t.Errorf("swiped %d times for a visible row", n)
		}
	})

	t.Run("parity item4 — reached the end stops early", func(t *testing.T) {
		op := newOpener(scrollingList(40))
		tr := runSteps(t, options(t, op), "",
			"  - id: s\n    swipe:\n      target: {selector: {resourceId: list}}\n      direction: up\n      until: {selector: {resourceId: row_99}}\n      maxSwipes: 30\n"+assertEnd)
		sr := mustFailAt(t, tr, "s", string(errcode.ElementNotFound))
		if !strings.Contains(sr.Message, "reached the end") {
			t.Errorf("message %q lacks \"reached the end\"", sr.Message)
		}
		n := len(dispatched(op, "swipe"))
		if n >= 30 || n > 8 {
			t.Errorf("swiped %d times on a list that ends after ~5 swipes", n)
		}
		if m := swipesRe.FindStringSubmatch(sr.Message); m == nil || m[1] != strconv.Itoa(n) {
			t.Errorf("message %q does not state the %d swipes made", sr.Message, n)
		}
	})

	t.Run("parity item4 — maxSwipes bound", func(t *testing.T) {
		op := newOpener(scrollingList(400))
		tr := runSteps(t, options(t, op), "",
			"  - id: s\n    swipe:\n      target: {selector: {resourceId: list}}\n      direction: up\n      until: {selector: {resourceId: row_end}}\n      maxSwipes: 4\n"+assertEnd)
		sr := mustFailAt(t, tr, "s", string(errcode.ElementNotFound))
		if !strings.Contains(sr.Message, "not visible after 4 swipes") {
			t.Errorf("message %q", sr.Message)
		}
		if n := len(dispatched(op, "swipe")); n != 4 {
			t.Errorf("swipes = %d, want 4", n)
		}
	})

	t.Run("parity item4 — without a target the viewport is swiped", func(t *testing.T) {
		op := newOpener(scrollingList(40))
		mustPass(t, runSteps(t, options(t, op), "",
			"  - id: s\n    swipe:\n      direction: up\n      until: {selector: {resourceId: row_end}}\n"+assertEnd))
	})

	t.Run("parity item4 — invalid swipe-until forms", func(t *testing.T) {
		mustBeInvalid(t, "", "  - id: s\n    swipe: {direction: up, maxSwipes: 3}\n"+assertEnd, "maxSwipes")
		mustBeInvalid(t, "", "  - id: s\n    swipe: {direction: up, until: {selector: {resourceId: x}}, maxSwipes: 51}\n"+assertEnd, "maxSwipes")
		mustBeInvalid(t, "", "  - id: s\n    swipe: {direction: up, until: {selector: {resourceId: x}}, maxSwipes: 0}\n"+assertEnd, "maxSwipes")
		mustBeInvalid(t, "", "  - id: s\n    tap: {target: {selector: {resourceId: x}}, until: {selector: {resourceId: y}}}\n"+assertEnd, "until")
	})

	_ = runner.Passed
}
