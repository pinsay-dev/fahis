package assertion

import (
	"math"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// WithinBounds reports whether every edge of s lies inside the container c expanded by tol on each side.
func WithinBounds(s, c driver.Bounds, tol float64) bool {
	return float64(s[0]) >= float64(c[0])-tol && float64(s[1]) >= float64(c[1])-tol &&
		float64(s[2]) <= float64(c[2])+tol && float64(s[3]) <= float64(c[3])+tol
}

// Related implements the SPEC §9.3 relation formulas on [left, top, right, bottom] bounds. Physical relations
// never depend on locale or layout direction (SPEC §13.4); only aligned_start uses dir ("ltr" or "rtl").
// An unknown relation, or aligned_start with a dir other than ltr/rtl, returns false.
func Related(r Relation, s, o driver.Bounds, tol float64, dir string) bool {
	sl, st, sr, sb := float64(s[0]), float64(s[1]), float64(s[2]), float64(s[3])
	ol, ot, or, ob := float64(o[0]), float64(o[1]), float64(o[2]), float64(o[3])
	switch r {
	case LeftOf:
		return sr <= ol+tol
	case RightOf:
		return sl >= or-tol
	case Above:
		return sb <= ot+tol
	case Below:
		return st >= ob-tol
	case AlignedStart:
		switch dir {
		case "ltr":
			return math.Abs(sl-ol) <= tol
		case "rtl":
			return math.Abs(sr-or) <= tol
		}
	}
	return false
}
