package assertion

import (
	"fmt"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// Unsatisfied reasons.
const (
	reasonNotFound       = "not_found"
	reasonAmbiguous      = "ambiguous"
	reasonOtherNotFound  = "other_not_found"
	reasonOtherAmbiguous = "other_ambiguous"
	reasonMismatch       = "mismatch"
	redacted             = "[REDACTED]"
)

// OverflowMetrics are DOM scroll/client sizes of one element in screenshot pixels.
type OverflowMetrics struct {
	ClientWidth, ClientHeight, ScrollWidth, ScrollHeight float64 // screenshot pixels
}

// Options carries evidence that is not part of the element list.
type Options struct {
	// Overflow returns DOM scroll/client metrics for an element of the SAME observation (webtv drivers provide it).
	// nil means the observation has no DOM metrics.
	Overflow func(el distiller.Element) (OverflowMetrics, bool)
}

// Check is the evidence of one evaluation. It never contains a sensitive element's text.
type Check struct {
	Kind       Kind   `json:"kind"`
	Satisfied  bool   `json:"satisfied"`
	SnapshotID string `json:"snapshotId"`
	Count      int    `json:"count"`                // selector matches in the complete observation
	OtherCount *int   `json:"otherCount,omitempty"` // only for kinds with `other`
	Subject    string `json:"subject,omitempty"`    // ref of the unique subject when there is one
	Other      string `json:"other,omitempty"`      // ref of the unique other element when there is one
	Reason     string `json:"reason,omitempty"`     // "", not_found, ambiguous, other_not_found, other_ambiguous, mismatch
	Observed   string `json:"observed,omitempty"`   // observed value, "[REDACTED]" for sensitive text
}

func unsupported(msg string) error { return errcode.New(errcode.UnsupportedCapability, msg) }

// Evaluate normalizes p and evaluates it against snap. It returns an error (never a Check) for an invalid
// predicate (INVALID_INPUT), snap == nil or !snap.Complete (INVALID_INPUT), unknown required metadata
// (UNSUPPORTED_CAPABILITY) and visual_match (UNAVAILABLE_FEATURE). A missing or ambiguous subject is an
// unsatisfied Check, not an error: the caller decides whether to wait or fail (SPEC §11.4).
func Evaluate(p Predicate, snap *snapshot.Snapshot, opts Options) (Check, error) {
	p, err := p.Normalize()
	if err != nil {
		return Check{}, err
	}
	if snap == nil || !snap.Complete {
		return Check{}, errcode.New(errcode.InvalidInput, "assertions evaluate the complete observation, never a page")
	}
	if p.Kind == KindVisualMatch {
		return Check{}, errcode.New(errcode.UnavailableFeature, "visual_match needs a screenshot: it runs in `fahis run` (YAML replay), not in this call")
	}
	c := Check{Kind: p.Kind, SnapshotID: snap.SnapshotID}
	matches := selector.Find(p.Selector, snap.Elements)
	c.Count = len(matches)

	switch p.Kind {
	case KindExists:
		c.Satisfied = c.Count >= 1
		return finish(c), nil
	case KindAbsent:
		c.Satisfied = c.Count == 0
		return finish(c), nil
	case KindCount:
		c.Satisfied = c.Count == *p.Expected.Int
		return finish(c), nil
	}

	switch len(matches) {
	case 0:
		c.Reason = reasonNotFound
		return c, nil
	case 1:
	default:
		c.Reason = reasonAmbiguous
		return c, nil
	}
	el := snap.Elements[matches[0]]
	c.Subject = el.Ref

	var o distiller.Element
	if p.Other != nil {
		om := selector.Find(*p.Other, snap.Elements)
		n := len(om)
		c.OtherCount = &n
		switch n {
		case 0:
			c.Reason = reasonOtherNotFound
			return c, nil
		case 1:
		default:
			c.Reason = reasonOtherAmbiguous
			return c, nil
		}
		o = snap.Elements[om[0]]
		c.Other = o.Ref
	}

	switch p.Kind {
	case KindVisible:
		c.Satisfied = el.Visible
	case KindEnabled:
		c.Satisfied = el.Enabled
	case KindFocused:
		if el.Focused == nil {
			return Check{}, unsupported("focus is not reported for this element")
		}
		c.Satisfied = *el.Focused
	case KindText:
		observed := first(el.FullText, el.Text)
		if el.Sensitive {
			observed = el.Text // a sensitive element is compared by its redacted text only
		}
		c.Satisfied = arabic.Equal(p.Match, observed, *p.Expected.Str)
		if el.Sensitive {
			c.Observed = redacted
		} else {
			c.Observed = observed
		}
	case KindLayoutDirection:
		if el.LayoutDirection == "" {
			return Check{}, unsupported("layout direction unknown")
		}
		c.Satisfied = el.LayoutDirection == *p.Expected.Str
		c.Observed = el.LayoutDirection
	case KindWithinBounds:
		c.Satisfied = WithinBounds(el.Bounds, o.Bounds, *p.TolerancePx)
	case KindRelation:
		c.Satisfied = Related(p.Relation, el.Bounds, o.Bounds, *p.TolerancePx, p.Direction)
	case KindNoBidiControls:
		if el.Sensitive {
			return Check{}, unsupported("sensitive text is not inspected")
		}
		c.Satisfied = !arabic.HasBidiControls(first(el.FullName, el.Name) + "\x00" + first(el.FullText, el.Text))
		if !c.Satisfied {
			c.Observed = "bidi_controls"
		}
	case KindNoOverflow:
		switch snap.Platform {
		case driver.Android, driver.AndroidTV, driver.IOS, driver.TVOS:
			return Check{}, unsupported("no_overflow needs DOM metrics; unsupported on native drivers")
		}
		if opts.Overflow == nil {
			return Check{}, unsupported("DOM metrics unavailable for this element")
		}
		m, ok := opts.Overflow(el)
		if !ok {
			return Check{}, unsupported("DOM metrics unavailable for this element")
		}
		tol := *p.TolerancePx
		c.Satisfied = m.ScrollWidth <= m.ClientWidth+tol && m.ScrollHeight <= m.ClientHeight+tol
		c.Observed = fmt.Sprintf("scroll %gx%g client %gx%g", m.ScrollWidth, m.ScrollHeight, m.ClientWidth, m.ClientHeight)
	}
	return finish(c), nil
}

func finish(c Check) Check {
	if !c.Satisfied && c.Reason == "" {
		c.Reason = reasonMismatch
	}
	return c
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
