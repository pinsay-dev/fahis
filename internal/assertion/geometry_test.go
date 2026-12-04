package assertion

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

type b = driver.Bounds

func TestRelatedEdges(t *testing.T) {
	// o is the reference element; every case places s against it.
	o := b{100, 100, 200, 200}
	tests := []struct {
		name string
		rel  Relation
		s    b
		tol  float64
		dir  string
		want bool
	}{
		{"left_of true", LeftOf, b{0, 100, 50, 200}, 0, "", true},
		{"left_of false", LeftOf, b{150, 100, 250, 200}, 0, "", false},
		{"left_of edge equal tol0", LeftOf, b{0, 100, 100, 200}, 0, "", true},
		{"left_of off by one tol0", LeftOf, b{0, 100, 101, 200}, 0, "", false},
		{"left_of off by one tol1", LeftOf, b{0, 100, 101, 200}, 1, "", true},

		{"right_of true", RightOf, b{250, 100, 300, 200}, 0, "", true},
		{"right_of false", RightOf, b{0, 100, 50, 200}, 0, "", false},
		{"right_of edge equal tol0", RightOf, b{200, 100, 300, 200}, 0, "", true},
		{"right_of off by one tol0", RightOf, b{199, 100, 300, 200}, 0, "", false},
		{"right_of off by one tol1", RightOf, b{199, 100, 300, 200}, 1, "", true},

		{"above true", Above, b{100, 0, 200, 50}, 0, "", true},
		{"above false", Above, b{100, 150, 200, 250}, 0, "", false},
		{"above edge equal tol0", Above, b{100, 0, 200, 100}, 0, "", true},
		{"above off by one tol0", Above, b{100, 0, 200, 101}, 0, "", false},
		{"above off by one tol1", Above, b{100, 0, 200, 101}, 1, "", true},

		{"below true", Below, b{100, 250, 200, 300}, 0, "", true},
		{"below false", Below, b{100, 0, 200, 50}, 0, "", false},
		{"below edge equal tol0", Below, b{100, 200, 200, 300}, 0, "", true},
		{"below off by one tol0", Below, b{100, 199, 200, 300}, 0, "", false},
		{"below off by one tol1", Below, b{100, 199, 200, 300}, 1, "", true},

		{"aligned_start ltr true", AlignedStart, b{100, 0, 150, 50}, 0, "ltr", true},
		{"aligned_start ltr false", AlignedStart, b{110, 0, 200, 50}, 0, "ltr", false},
		{"aligned_start ltr off by one tol0", AlignedStart, b{101, 0, 200, 50}, 0, "ltr", false},
		{"aligned_start ltr off by one tol1", AlignedStart, b{101, 0, 200, 50}, 1, "ltr", true},
		{"aligned_start rtl right edges equal, left differ", AlignedStart, b{150, 0, 200, 50}, 0, "rtl", true},
		{"aligned_start rtl false", AlignedStart, b{100, 0, 190, 50}, 0, "rtl", false},
		{"aligned_start rtl off by one tol0", AlignedStart, b{100, 0, 199, 50}, 0, "rtl", false},
		{"aligned_start rtl off by one tol1", AlignedStart, b{100, 0, 199, 50}, 1, "rtl", true},
		{"aligned_start without direction", AlignedStart, b{100, 0, 200, 50}, 0, "", false},
		{"aligned_start bad direction", AlignedStart, b{100, 0, 200, 50}, 0, "up", false},
		{"unknown relation", Relation("beside"), b{0, 0, 1, 1}, 0, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Related(tt.rel, tt.s, o, tt.tol, tt.dir); got != tt.want {
				t.Fatalf("Related(%s, %v, %v, %g, %q) = %v, want %v", tt.rel, tt.s, o, tt.tol, tt.dir, got, tt.want)
			}
		})
	}
}

func TestWithinBounds(t *testing.T) {
	c := b{100, 100, 200, 200}
	tests := []struct {
		name string
		s    b
		tol  float64
		want bool
	}{
		{"inside", b{110, 110, 190, 190}, 0, true},
		{"touching edges", b{100, 100, 200, 200}, 0, true},
		{"1px outside left tol0", b{99, 100, 200, 200}, 0, false},
		{"1px outside left tol1", b{99, 100, 200, 200}, 1, true},
		{"1px outside top tol0", b{100, 99, 200, 200}, 0, false},
		{"1px outside top tol1", b{100, 99, 200, 200}, 1, true},
		{"1px outside right tol0", b{100, 100, 201, 200}, 0, false},
		{"1px outside right tol1", b{100, 100, 201, 200}, 1, true},
		{"1px outside bottom tol0", b{100, 100, 200, 201}, 0, false},
		{"1px outside bottom tol1", b{100, 100, 200, 201}, 1, true},
		{"far outside", b{0, 0, 500, 500}, 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := WithinBounds(tt.s, c, tt.tol); got != tt.want {
				t.Fatalf("WithinBounds(%v, %v, %g) = %v, want %v", tt.s, c, tt.tol, got, tt.want)
			}
		})
	}
}

// Physical relations are never inverted by layout direction (SPEC §13.4): on an RTL screen the element at the
// physical left is still left_of the one at the physical right.
func TestRelatedIgnoresRTL(t *testing.T) {
	s := snap(driver.Tizen, rtlEl("a", "left", b{0, 0, 100, 50}), rtlEl("b", "right", b{200, 0, 300, 50}))
	if s.LayoutDirection != "rtl" {
		t.Fatalf("fixture layout direction = %q", s.LayoutDirection)
	}
	l, r := s.Elements[0].Bounds, s.Elements[1].Bounds
	if !Related(LeftOf, l, r, 0, "") || Related(LeftOf, r, l, 0, "") {
		t.Fatal("left_of must follow physical position in an RTL fixture")
	}
	if !Related(RightOf, r, l, 0, "") || Related(RightOf, l, r, 0, "") {
		t.Fatal("right_of must follow physical position in an RTL fixture")
	}
}
