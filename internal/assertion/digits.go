package assertion

import (
	"fmt"
	"reflect"
	"strings"

	"golang.org/x/text/unicode/runenames"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

const maxDigitLines = 5

// forbiddenDigit reports whether r is a digit that `expected` forbids: arabic_indic forbids U+0030–U+0039 and
// U+06F0–U+06F9; latin forbids U+0660–U+0669 and U+06F0–U+06F9.
func forbiddenDigit(expected string, r rune) bool {
	if r >= 0x06F0 && r <= 0x06F9 {
		return true
	}
	switch expected {
	case "arabic_indic":
		return r >= '0' && r <= '9'
	case "latin":
		return r >= 0x0660 && r <= 0x0669
	}
	return false
}

// firstForbidden returns the rune index and rune of the first forbidden digit in s.
func firstForbidden(expected, s string) (int, rune, bool) {
	i := 0
	for _, r := range s {
		if forbiddenDigit(expected, r) {
			return i, r, true
		}
		i++
	}
	return 0, 0, false
}

// evalDigits checks every element of the scope (all elements, or the unique selector subject and its
// descendants via ParentIndex) whose Package is "" or allowed by opts.AllowsApp, skipping sensitive elements and
// system scroll indicators, and elements whose text or name matches any Except item. An element offends when its full text or full name
// contains a forbidden digit.
func evalDigits(p Predicate, snap *snapshot.Snapshot, opts Options) (Check, error) {
	c := Check{Kind: KindDigits, SnapshotID: snap.SnapshotID}
	expected := *p.Expected.Str
	els := snap.Elements
	scoped := make([]bool, len(els))
	if sel := p.Selector; !isZeroSelector(sel) {
		matches := selector.Find(sel, els)
		c.Count = len(matches)
		switch len(matches) {
		case 0:
			c.Reason = reasonNotFound
			c.Detail = nearestDetail(sel, els)
			return c, nil
		case 1:
		default:
			c.Reason = reasonAmbiguous
			return c, nil
		}
		c.Subject = els[matches[0]].Ref
		for i := range els {
			for j, hops := i, 0; j >= 0 && j < len(els) && hops <= len(els); j, hops = els[j].ParentIndex, hops+1 {
				if j == matches[0] {
					scoped[i] = true
					break
				}
			}
		}
	} else {
		for i := range scoped {
			scoped[i] = true
		}
	}

	c.Count = 0
	var lines []string
	for i, el := range els {
		if !scoped[i] || el.Sensitive || distiller.IsScrollIndicator(el) || (el.Package != "" && opts.AllowsApp != nil && !opts.AllowsApp(el.Package)) {
			continue
		}
		text, name := first(el.FullText, el.Text), first(el.FullName, el.Name)
		if excepted(p.Except, text, name) {
			continue
		}
		at, r, ok := firstForbidden(expected, text)
		shown := text
		if !ok {
			at, r, ok = firstForbidden(expected, name)
			shown = name
		}
		if !ok {
			continue
		}
		c.Count++
		if len(lines) < maxDigitLines {
			who := el.ResourceID
			if who == "" {
				who = string(el.Role)
			}
			lines = append(lines, fmt.Sprintf("%s %q: U+%04X %s at character %d", who, shown, r, runenames.Name(r), at))
		}
	}
	c.Satisfied = c.Count == 0
	if !c.Satisfied {
		c.Reason = reasonMismatch
		if more := c.Count - len(lines); more > 0 {
			lines = append(lines, fmt.Sprintf("… and %d more", more))
		}
		c.Detail = strings.Join(lines, "\n")
	}
	return c, nil
}

func isZeroSelector(s selector.Selector) bool { return reflect.DeepEqual(s, selector.Selector{}) }

func excepted(items []selector.TextMatch, text, name string) bool {
	for _, it := range items {
		if (text != "" && it.Matches(text)) || (name != "" && it.Matches(name)) {
			return true
		}
	}
	return false
}
