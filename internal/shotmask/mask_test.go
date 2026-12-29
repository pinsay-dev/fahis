package shotmask

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

func white(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func snap(app string, sensitive bool) *snapshot.Snapshot {
	return &snapshot.Snapshot{
		Metadata: snapshot.Metadata{AppID: app, Viewport: driver.Viewport{Width: 100, Height: 100}},
		Elements: []distiller.Element{{Sensitive: sensitive, Bounds: driver.Bounds{0, 0, 50, 50}}},
	}
}

func TestMaskBlacksSensitiveRegion(t *testing.T) {
	out, err := Mask(white(t), snap("a", true), snap("a", true))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(1, 1).RGBA()
	r2, _, _, _ := img.At(8, 8).RGBA()
	if r|g|b != 0 || r2 == 0 {
		t.Fatalf("pixels: %v %v", img.At(1, 1), img.At(8, 8))
	}
}

func TestMaskFailsClosed(t *testing.T) {
	if _, err := Mask(white(t), snap("a", true), snap("b", true)); !errors.Is(err, ErrMasking) {
		t.Fatalf("context change: %v", err)
	}
	if _, err := Mask(white(t), snap("a", true), snap("a", false)); !errors.Is(err, ErrMasking) {
		t.Fatalf("regions changed: %v", err)
	}
	if _, err := Mask([]byte("nope"), snap("a", true), snap("a", true)); !errors.Is(err, ErrMasking) {
		t.Fatalf("bad png: %v", err)
	}
}

func TestMaskNoRegionsReturnsInput(t *testing.T) {
	in := white(t)
	out, err := Mask(in, snap("a", false), snap("a", false))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, in) {
		t.Fatal("output differs from the input")
	}
}

func TestMaskNoRegionsStillFailsClosed(t *testing.T) {
	if _, err := Mask(white(t), snap("a", false), snap("b", false)); !errors.Is(err, ErrMasking) {
		t.Fatalf("context change: %v", err)
	}
	if _, err := Mask([]byte("x"), snap("a", false), snap("a", false)); !errors.Is(err, ErrMasking) {
		t.Fatalf("not a png: %v", err)
	}
	zero := func() *snapshot.Snapshot {
		s := snap("a", false)
		s.Viewport = driver.Viewport{}
		return s
	}
	if _, err := Mask(white(t), zero(), zero()); !errors.Is(err, ErrMasking) {
		t.Fatalf("zero viewport: %v", err)
	}
}

func TestMaskInPlaceFormats(t *testing.T) {
	r := image.Rect(0, 0, 10, 10)
	nrgba := image.NewNRGBA(r)
	gray := image.NewGray(r)
	pal := image.NewPaletted(r, color.Palette{color.White, color.RGBA{R: 255, A: 255}})
	rgba := image.NewRGBA(r)
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			nrgba.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
			gray.SetGray(x, y, color.Gray{Y: 200})
			pal.SetColorIndex(x, y, uint8((x+y)%2))
			rgba.SetRGBA(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	nrgba.SetNRGBA(1, 1, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	cases := map[string]image.Image{"NRGBA": nrgba, "Gray": gray, "Paletted": pal, "RGBA": rgba}
	for name, im := range cases {
		t.Run(name, func(t *testing.T) {
			var in bytes.Buffer
			if err := png.Encode(&in, im); err != nil {
				t.Fatal(err)
			}
			out, err := Mask(in.Bytes(), snap("a", true), snap("a", true))
			if err != nil {
				t.Fatal(err)
			}
			got, err := png.Decode(bytes.NewReader(out))
			if err != nil {
				t.Fatal(err)
			}
			if r, g, b, a := got.At(1, 1).RGBA(); r != 0 || g != 0 || b != 0 || a != 0xffff {
				t.Fatalf("(1,1) not opaque black: %v", got.At(1, 1))
			}
			wr, wg, wb, wa := im.At(8, 8).RGBA()
			if r, g, b, a := got.At(8, 8).RGBA(); r != wr || g != wg || b != wb || a != wa {
				t.Fatalf("(8,8) changed: %v want %v", got.At(8, 8), im.At(8, 8))
			}
		})
	}
}

func TestMaskMemory(t *testing.T) {
	const w, h = 1080, 2400
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 7)
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var enc bytes.Buffer
	if err := png.Encode(&enc, img); err != nil {
		t.Fatal(err)
	}
	in := enc.Bytes()
	img = nil
	big := func(sensitive bool) *snapshot.Snapshot {
		s := snap("a", sensitive)
		s.Viewport = driver.Viewport{Width: w, Height: h}
		return s
	}
	delta := func(sensitive bool) uint64 {
		runtime.GC()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		if _, err := Mask(in, big(sensitive), big(sensitive)); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&m1)
		return m1.TotalAlloc - m0.TotalAlloc
	}
	if d := delta(true); d > 14<<20 {
		t.Fatalf("masking allocated %d bytes, want <= 14 MB", d)
	}
	if d := delta(false); d > 1<<20 {
		t.Fatalf("no regions allocated %d bytes, want <= 1 MB", d)
	}
}

func TestMaskAlsoHidesMorePlacesThatAgree(t *testing.T) {
	more := []driver.Bounds{{60, 60, 90, 90}}
	out, err := MaskAlso(white(t), snap("a", false), snap("a", false), more, more)
	if err != nil {
		t.Fatal(err)
	}
	img, _ := png.Decode(bytes.NewReader(out))
	r, _, _, _ := img.At(7, 7).RGBA()
	r2, _, _, _ := img.At(1, 1).RGBA()
	if r != 0 || r2 == 0 {
		t.Fatalf("pixels: %v %v", img.At(7, 7), img.At(1, 1))
	}
	if _, err := MaskAlso(white(t), snap("a", false), snap("a", false), more, nil); !errors.Is(err, ErrMasking) {
		t.Fatalf("places changed: %v", err)
	}
}

// Android's tree can leave out the system bars: the viewport is then shorter than the picture, at the same scale.
func TestMaskAndroidViewportWithoutTheBars(t *testing.T) {
	s := snap("a", true)
	s.Platform = driver.Android
	s.Viewport = driver.Viewport{Width: 10, Height: 9}
	s.Elements[0].Bounds = driver.Bounds{0, 7, 10, 8}
	out, err := Mask(white(t), s, s)
	if err != nil {
		t.Fatal(err)
	}
	img, _ := png.Decode(bytes.NewReader(out))
	for y, want := range map[int]bool{6: false, 7: true, 8: false} {
		if r, _, _, _ := img.At(5, y).RGBA(); (r == 0) != want {
			t.Errorf("row %d painted %v, want %v", y, r == 0, want)
		}
	}
}
