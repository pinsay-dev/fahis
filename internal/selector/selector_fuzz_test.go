package selector

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func FuzzResolveNeverPicksOne(f *testing.F) {
	f.Add("Submit", uint8(2))
	f.Add("أحمد", uint8(3))
	f.Add("", uint8(4))
	f.Add("مدرسة", uint8(6))

	f.Fuzz(func(t *testing.T, text string, n uint8) {
		count := int(n%5) + 2 // 2..6
		els := make([]distiller.Element, count)
		for i := range els {
			els[i] = distiller.Element{
				Role:        distiller.RoleButton,
				Text:        text,
				Bounds:      driver.Bounds{i * 100, i * 50, 80, 40},
				Enabled:     true,
				Visible:     true,
				ParentIndex: -1,
			}
		}
		sel := Selector{
			Atom: Atom{
				Text: &TextMatch{Value: text},
			},
		}
		idx, err := Resolve(sel, els)
		if idx != -1 {
			t.Fatalf("Resolve returned index %d for %d identical elements, want -1", idx, count)
		}
		if code := errcode.CodeOf(err); code != errcode.AmbiguousSelector {
			t.Fatalf("Resolve(%q) with %d elements returned code %q (err=%v), want %q", text, count, code, err, errcode.AmbiguousSelector)
		}
	})
}
