// Package shotmask blacks out the sensitive regions of a screenshot, failing closed.
package shotmask

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"slices"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// ErrMasking is returned when masking could not be established; the screenshot must then not be used.
var ErrMasking = errcode.New(errcode.PolicyDenied, "masking could not be established")

// SensitiveBounds lists the bounds of every sensitive element, sorted, for comparison.
func SensitiveBounds(snap *snapshot.Snapshot) []driver.Bounds {
	var out []driver.Bounds
	for _, el := range snap.Elements {
		if el.Sensitive {
			out = append(out, el.Bounds)
		}
	}
	slices.SortFunc(out, func(a, b driver.Bounds) int {
		for i := range a {
			if a[i] != b[i] {
				return a[i] - b[i]
			}
		}
		return 0
	})
	return out
}

// Screenshot dimension limits, checked before any pixel allocation.
const (
	maxShotSide   = 16384
	maxShotPixels = 64 << 20
)

// Mask blacks out the sensitive regions of img. before and after are the observations from right before and
// right after the screenshot; anything short of two that agree on the screen context fails closed.
// When nothing is sensitive it returns the input bytes unchanged, without decoding them. Otherwise it draws
// on the decoded image itself for the common pixel formats (RGBA, NRGBA, Gray and their 16-bit forms) and on
// an RGBA copy for the others.
func Mask(img []byte, before, after *snapshot.Snapshot) ([]byte, error) {
	return MaskAlso(img, before, after, nil, nil)
}

// MaskAlso is Mask that also blacks out alsoBefore, the places with other text to hide that go with before; alsoAfter are
// the ones that go with after. Like the sensitive regions, they must agree.
func MaskAlso(img []byte, before, after *snapshot.Snapshot, alsoBefore, alsoAfter []driver.Bounds) ([]byte, error) {
	if !before.SameScreenContext(after) {
		return nil, ErrMasking
	}
	regions := SensitiveBounds(before)
	if !slices.Equal(regions, SensitiveBounds(after)) || before.Viewport != after.Viewport || !slices.Equal(alsoBefore, alsoAfter) {
		return nil, ErrMasking
	}
	regions = append(regions, alsoBefore...)
	cfg, err := png.DecodeConfig(bytes.NewReader(img))
	if err != nil {
		return nil, ErrMasking
	}
	if cfg.Width > maxShotSide || cfg.Height > maxShotSide || cfg.Width*cfg.Height > maxShotPixels {
		return nil, errcode.New(errcode.ResourceLimit, "screenshot dimensions exceed the limit")
	}
	vw, vh := after.Viewport.Width, after.Viewport.Height
	if vw <= 0 || vh <= 0 {
		return nil, ErrMasking
	}
	if len(regions) == 0 {
		// nothing to black out: the device's PNG as it is, no decode
		return img, nil
	}
	src, err := png.Decode(bytes.NewReader(img))
	if err != nil {
		return nil, ErrMasking
	}
	var dst draw.Image
	switch src.(type) {
	case *image.RGBA, *image.NRGBA, *image.RGBA64, *image.NRGBA64, *image.Gray, *image.Gray16:
		dst = src.(draw.Image)
	default: // paletted and others: black may not be a palette entry, so draw on an RGBA copy as before
		rgba := image.NewRGBA(src.Bounds())
		draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)
		dst = rgba
	}
	b := dst.Bounds()
	sx, sy := scale(after.Platform, float64(b.Dx())/float64(vw), float64(b.Dy())/float64(vh))
	for _, r := range regions {
		x0 := b.Min.X + int(float64(r[0])*sx)
		y0 := b.Min.Y + int(float64(r[1])*sy)
		x1 := b.Min.X + ceilInt(float64(r[2])*sx)
		y1 := b.Min.Y + ceilInt(float64(r[3])*sy)
		rect := image.Rect(x0, y0, x1, y1).Intersect(b)
		if rect.Empty() {
			continue
		}
		draw.Draw(dst, rect, image.NewUniform(color.Black), image.Point{}, draw.Src)
	}
	var out bytes.Buffer
	out.Grow(len(img))
	if err := png.Encode(&out, dst); err != nil {
		return nil, ErrMasking
	}
	return out.Bytes(), nil
}

// scale is how many pixels of the picture one unit of the tree is. Android's tree is in the screen's own pixels, but its
// viewport can leave out the system bars (a dialog's tree does), so that the picture looks larger than it: a small
// difference is a bar, not a scale.
func scale(p driver.Platform, sx, sy float64) (float64, float64) {
	if p != driver.Android && p != driver.AndroidTV {
		return sx, sy
	}
	s := min(sx, sy)
	if s >= 1 && s < 1.25 {
		s = 1
	}
	return s, s
}

func ceilInt(f float64) int {
	i := int(f)
	if float64(i) < f {
		i++
	}
	return i
}
