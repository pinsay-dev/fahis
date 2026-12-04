package shotmask

import (
	"bytes"
	"errors"
	"image"
	"image/png"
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
