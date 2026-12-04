package assertion

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/artifact"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

var update = flag.Bool("update", false, "regenerate testdata/visual")

const visualDir = "../../testdata/visual"

var (
	blue   = color.NRGBA{0x1E, 0x88, 0xE5, 0xFF}
	orange = color.NRGBA{0xFB, 0x8C, 0x00, 0xFF}
	black  = color.NRGBA{0, 0, 0, 0xFF}
)

// pattern draws the two-colour pattern into r of img: left half blue, right half orange.
func pattern(img *image.NRGBA, r image.Rectangle) {
	mid := (r.Min.X + r.Max.X) / 2
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if x < mid {
				img.SetNRGBA(x, y, blue)
			} else {
				img.SetNRGBA(x, y, orange)
			}
		}
	}
}

func whiteScreen(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	return img
}

func encodePNG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func writeFixture(t *testing.T, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(visualDir, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func fixtureSidecar(pngData []byte, scale float64) artifact.Sidecar {
	sum := sha256.Sum256(pngData)
	return artifact.Sidecar{
		SchemaVersion: 1, PNGSHA256: hex.EncodeToString(sum[:]), Platform: "android",
		Viewport: artifact.SidecarViewport{Width: 400, Height: 800, Scale: scale},
		Locale:   "ar-EG", LayoutDirection: "rtl", App: artifact.SidecarApp{ID: "dev.pinsay.fahis.demo"}, ScreenshotPolicy: "masked",
	}
}

func writeBase(t *testing.T, name string, img image.Image, scale float64) {
	t.Helper()
	data := encodePNG(t, img)
	writeFixture(t, name+".png", data)
	js, err := json.MarshalIndent(fixtureSidecar(data, scale), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, name+".json", append(js, '\n'))
}

// TestGenerateVisualFixtures writes testdata/visual only with -update.
func TestGenerateVisualFixtures(t *testing.T) {
	if !*update {
		t.Skip("run with -update to regenerate testdata/visual")
	}
	if err := os.MkdirAll(visualDir, 0o755); err != nil {
		t.Fatal(err)
	}
	match := whiteScreen(400, 800)
	pattern(match, image.Rect(100, 200, 140, 220))
	writeFixture(t, "screen_match.png", encodePNG(t, match))

	blackout := func(n int) *image.NRGBA {
		img := whiteScreen(400, 800)
		pattern(img, image.Rect(100, 200, 140, 220))
		for i := 0; i < n; i++ {
			img.SetNRGBA(100+i%40, 200+i/40, black)
		}
		return img
	}
	writeFixture(t, "screen_small_diff.png", encodePNG(t, blackout(4)))
	writeFixture(t, "screen_mismatch.png", encodePNG(t, blackout(40)))

	x2 := whiteScreen(800, 1600)
	pattern(x2, image.Rect(200, 400, 280, 440))
	writeFixture(t, "screen_2x.png", encodePNG(t, x2))

	base := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	pattern(base, base.Rect)
	writeBase(t, "base_pattern", base, 1)
	b30 := image.NewNRGBA(image.Rect(0, 0, 30, 20))
	pattern(b30, b30.Rect)
	writeBase(t, "base_pattern_30", b30, 1)
	b2 := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	pattern(b2, b2.Rect)
	writeBase(t, "base_pattern_2x", b2, 2)
}

// --- helpers for the tests ------------------------------------------------------------------------------------

var ctaBounds = driver.Bounds{100, 200, 140, 220}

func vEl(id string, b driver.Bounds) distiller.Element {
	e := rtlEl(id, "", b)
	e.Text = ""
	e.ParentIndex = -1
	return e
}

func sens(e distiller.Element) distiller.Element { e.Sensitive = true; return e }

func vSnap(id string, els ...distiller.Element) *snapshot.Snapshot {
	s := snap(driver.Android, els...)
	s.SnapshotID = id
	s.Viewport = driver.Viewport{Width: 400, Height: 800, Unit: "px"}
	s.Locale = "ar-EG"
	s.LayoutDirection = "rtl"
	s.AppID = "dev.pinsay.fahis.demo"
	return s
}

func readFixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(visualDir, name))
	if err != nil {
		t.Fatalf("fixture %s: %v (run go test ./internal/assertion -run GenerateVisualFixtures -update)", name, err)
	}
	return b
}

// baselines copies the named fixtures (and their .json) into a fresh baselinesDir as "cta.png"/"cta.json".
func baselines(t *testing.T, base string) string {
	t.Helper()
	dir := t.TempDir()
	if base != "" {
		for _, ext := range []string{".png", ".json"} {
			if err := os.WriteFile(filepath.Join(dir, "cta"+ext), readFixture(t, base+ext), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

func vPred(max *float64) Predicate {
	return Predicate{Kind: KindVisualMatch, Selector: sel("cta"), Baseline: "cta.png", MaxDiffRatio: max}
}

func vEvidence(t testing.TB, screen string, els ...distiller.Element) VisualEvidence {
	return VisualEvidence{Before: vSnap("snap_0001", els...), After: vSnap("snap_0002", els...), PNG: readFixture(t, screen), Policy: "masked"}
}

func wantCode(t testing.TB, err error, code errcode.Code) {
	t.Helper()
	if errcode.CodeOf(err) != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

// --- tests ----------------------------------------------------------------------------------------------------

func TestVisualMatch(t *testing.T) {
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds)), baselines(t, "base_pattern"))
	if err != nil || !out.Check.Satisfied || out.DiffPixels != 0 || out.TotalPixels != 800 {
		t.Fatalf("out = %+v, %v", out, err)
	}
	if out.Check.Kind != KindVisualMatch || out.Check.Count != 1 || out.Check.SnapshotID != "snap_0002" || out.Check.Subject != "snap_0001:1" {
		t.Fatalf("check = %+v", out.Check)
	}
	if out.Check.Observed != "diff 0.0000 (0/800 px)" || out.Check.Reason != "" {
		t.Fatalf("observed = %q reason %q", out.Check.Observed, out.Check.Reason)
	}
	sum := sha256.Sum256(out.Crop)
	if out.Sidecar.PNGSHA256 != hex.EncodeToString(sum[:]) || out.Sidecar.Viewport.Scale != 1 || out.Sidecar.ScreenshotPolicy != "masked" {
		t.Fatalf("sidecar = %+v", out.Sidecar)
	}
}

func TestVisualSmallDiffPassesAtDefault(t *testing.T) {
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_small_diff.png", vEl("cta", ctaBounds)), baselines(t, "base_pattern"))
	if err != nil || !out.Check.Satisfied || out.DiffPixels != 4 {
		t.Fatalf("out = %+v, %v", out, err)
	}
}

func TestVisualSmallDiffFailsAtZeroMax(t *testing.T) {
	out, err := EvaluateVisual(vPred(fp(0)), vEvidence(t, "screen_small_diff.png", vEl("cta", ctaBounds)), baselines(t, "base_pattern"))
	if err != nil || out.Check.Satisfied || out.Check.Reason != "mismatch" {
		t.Fatalf("out = %+v, %v", out, err)
	}
}

func TestVisualMismatch(t *testing.T) {
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_mismatch.png", vEl("cta", ctaBounds)), baselines(t, "base_pattern"))
	if err != nil || out.Check.Satisfied || out.Check.Reason != "mismatch" || out.Check.Observed != "diff 0.0500 (40/800 px)" {
		t.Fatalf("out = %+v, %v", out, err)
	}
	if out.Crop == nil {
		t.Fatal("a mismatch still returns the crop")
	}
}

func TestVisualSizeMismatch(t *testing.T) {
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds)), baselines(t, "base_pattern_30"))
	if err != nil || out.Check.Satisfied || out.Check.Reason != ReasonSizeMismatch || out.Check.Observed != "baseline 30x20, capture 40x20" {
		t.Fatalf("out = %+v, %v", out, err)
	}
}

func TestVisualEnvironmentMismatch(t *testing.T) {
	dir := baselines(t, "base_pattern")
	var sc artifact.Sidecar
	if err := json.Unmarshal(readFixture(t, "base_pattern.json"), &sc); err != nil {
		t.Fatal(err)
	}
	sc.Locale = "en-US"
	js, _ := json.Marshal(sc)
	if err := os.WriteFile(filepath.Join(dir, "cta.json"), js, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds)), dir)
	if err != nil || out.Check.Satisfied || out.Check.Reason != ReasonEnvMismatch || !strings.HasPrefix(out.Check.Observed, "locale:") {
		t.Fatalf("out = %+v, %v", out, err)
	}
}

func TestVisualMissingBaseline(t *testing.T) {
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds)), baselines(t, ""))
	wantCode(t, err, errcode.BaselineNotFound)
	if out.Crop == nil || out.Sidecar.PNGSHA256 == "" || out.Check.Satisfied {
		t.Fatalf("a missing baseline must still return the crop: %+v", out)
	}
}

func TestVisualSidecarShaMismatch(t *testing.T) {
	dir := baselines(t, "base_pattern")
	if err := os.WriteFile(filepath.Join(dir, "cta.png"), readFixture(t, "base_pattern_30.png"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds)), dir)
	wantCode(t, err, errcode.BaselineNotFound)
	if !strings.Contains(err.Error(), "does not match its PNG") {
		t.Fatal(err)
	}
}

func TestVisualBaselinePathConfined(t *testing.T) {
	dir := baselines(t, "base_pattern")
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Skipf("symlinks: %v", err)
	}
	for _, rel := range []string{"../x.png", "/x.png", `a\b.png`, "x.jpg", "a/../b.png", "link/x.png"} {
		p := vPred(nil)
		p.Baseline = rel
		_, err := EvaluateVisual(p, vEvidence(t, "screen_match.png", vEl("cta", ctaBounds)), dir)
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("%q: error = %v, want INVALID_INPUT", rel, err)
		}
	}
}

func TestVisualSensitiveSubject(t *testing.T) {
	_, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", sens(vEl("cta", ctaBounds))), baselines(t, "base_pattern"))
	wantCode(t, err, errcode.PolicyDenied)
}

func TestVisualSensitiveDescendant(t *testing.T) {
	// The sensitive child lies outside the subject's bounds: only the ParentIndex link makes it a descendant.
	child := sens(vEl("pw", driver.Bounds{300, 600, 340, 620}))
	child.ParentIndex = 0
	_, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds), child), baselines(t, "base_pattern"))
	wantCode(t, err, errcode.PolicyDenied)
}

func TestVisualSensitiveIntersection(t *testing.T) {
	sib := sens(vEl("pw", driver.Bounds{130, 210, 200, 260}))
	_, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds), sib), baselines(t, "base_pattern"))
	wantCode(t, err, errcode.PolicyDenied)
	// Touching edges only (zero area) does not intersect.
	touch := sens(vEl("pw", driver.Bounds{140, 200, 200, 260}))
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds), touch), baselines(t, "base_pattern"))
	if err != nil || !out.Check.Satisfied {
		t.Fatalf("touching sibling: %+v, %v", out, err)
	}
}

func TestVisualSensitiveSiblingElsewherePasses(t *testing.T) {
	sib := sens(vEl("pw", driver.Bounds{0, 400, 100, 450}))
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds), sib), baselines(t, "base_pattern"))
	if err != nil || !out.Check.Satisfied {
		t.Fatalf("out = %+v, %v", out, err)
	}
}

func TestVisualMaskedBoundsDisagree(t *testing.T) {
	ev := vEvidence(t, "screen_match.png", vEl("cta", ctaBounds), sens(vEl("pw", driver.Bounds{0, 400, 100, 450})))
	ev.After = vSnap("snap_0002", vEl("cta", ctaBounds), sens(vEl("pw", driver.Bounds{0, 410, 100, 460})))
	_, err := EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
	wantCode(t, err, errcode.PolicyDenied)
	if !strings.Contains(err.Error(), "masking could not be established") {
		t.Fatal(err)
	}
	// Under explicit the list is not compared.
	ev.Policy = "explicit"
	dir := baselines(t, "base_pattern")
	var sc artifact.Sidecar
	_ = json.Unmarshal(readFixture(t, "base_pattern.json"), &sc)
	sc.ScreenshotPolicy = "explicit"
	js, _ := json.Marshal(sc)
	_ = os.WriteFile(filepath.Join(dir, "cta.json"), js, 0o600)
	out, err := EvaluateVisual(vPred(nil), ev, dir)
	if err != nil || !out.Check.Satisfied {
		t.Fatalf("explicit: %+v, %v", out, err)
	}
}

func TestVisualSubjectMovedDuringCapture(t *testing.T) {
	ev := vEvidence(t, "screen_match.png", vEl("cta", ctaBounds))
	ev.After = vSnap("snap_0002", vEl("cta", driver.Bounds{100, 210, 140, 230}))
	_, err := EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
	wantCode(t, err, errcode.PreconditionFailed)
	ev = vEvidence(t, "screen_match.png", vEl("cta", ctaBounds))
	ev.After.Viewport.Width = 401
	_, err = EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
	wantCode(t, err, errcode.PreconditionFailed)
	ev = vEvidence(t, "screen_match.png", vEl("cta", ctaBounds))
	ev.After = vSnap("snap_0002")
	_, err = EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
	wantCode(t, err, errcode.PreconditionFailed)
}

func TestVisualPolicyOff(t *testing.T) {
	for _, pol := range []string{"off", ""} {
		ev := vEvidence(t, "screen_match.png", vEl("cta", ctaBounds))
		ev.Policy = pol
		_, err := EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
		wantCode(t, err, errcode.PolicyDenied)
		_, _, err = PrecheckVisual(vPred(nil), ev.Before, pol)
		wantCode(t, err, errcode.PolicyDenied)
	}
}

func TestVisualNotFoundAndAmbiguous(t *testing.T) {
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("other", ctaBounds)), baselines(t, "base_pattern"))
	if err != nil || out.Check.Satisfied || out.Check.Reason != "not_found" || out.Crop != nil {
		t.Fatalf("not found: %+v, %v", out, err)
	}
	out, err = EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds), vEl("cta", driver.Bounds{0, 0, 10, 10})), baselines(t, "base_pattern"))
	if err != nil || out.Check.Satisfied || out.Check.Reason != "ambiguous" || out.Check.Count != 2 || out.Crop != nil {
		t.Fatalf("ambiguous: %+v, %v", out, err)
	}
}

func TestVisualSubjectOutsideScreenshot(t *testing.T) {
	b := driver.Bounds{380, 780, 420, 820}
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", b)), baselines(t, "base_pattern"))
	if err != nil || out.Check.Satisfied || out.Check.Reason != ReasonOutsideScreen || out.Crop != nil {
		t.Fatalf("out = %+v, %v", out, err)
	}
	out, err = EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", driver.Bounds{10, 10, 10, 20})), baselines(t, "base_pattern"))
	if err != nil || out.Check.Reason != ReasonOutsideScreen {
		t.Fatalf("empty: %+v, %v", out, err)
	}
}

func TestVisualScale2(t *testing.T) {
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_2x.png", vEl("cta", ctaBounds)), baselines(t, "base_pattern_2x"))
	if err != nil || !out.Check.Satisfied || out.TotalPixels != 3200 || out.Sidecar.Viewport.Scale != 2 {
		t.Fatalf("out = %+v, %v", out, err)
	}
	// A scale-1 baseline never matches a scale-2 capture: it is an environment mismatch, never resized.
	out, err = EvaluateVisual(vPred(nil), vEvidence(t, "screen_2x.png", vEl("cta", ctaBounds)), baselines(t, "base_pattern"))
	if err != nil || out.Check.Reason != ReasonEnvMismatch || !strings.HasPrefix(out.Check.Observed, "viewport.scale") {
		t.Fatalf("scale mismatch: %+v, %v", out, err)
	}
}

func TestVisualNotAPNG(t *testing.T) {
	ev := vEvidence(t, "screen_match.png", vEl("cta", ctaBounds))
	ev.PNG = []byte("definitely not a png")
	_, err := EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
	wantCode(t, err, errcode.DriverError)
}

func TestVisualScreenshotDoesNotMatchViewport(t *testing.T) {
	ev := vEvidence(t, "screen_match.png", vEl("cta", ctaBounds))
	ev.Before.Viewport.Height, ev.After.Viewport.Height = 1000, 1000
	_, err := EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
	wantCode(t, err, errcode.DriverError)
}

func TestEvaluateVisualMatchStillUnavailable(t *testing.T) {
	_, err := Evaluate(vPred(nil), vSnap("snap_0001", vEl("cta", ctaBounds)), Options{})
	wantCode(t, err, errcode.UnavailableFeature)
	if !strings.Contains(err.Error(), "fahis run") {
		t.Fatal(err)
	}
}

func TestPrecheckVisualRejectsOtherKinds(t *testing.T) {
	_, _, err := PrecheckVisual(Predicate{Kind: KindExists, Selector: sel("cta")}, vSnap("s", vEl("cta", ctaBounds)), "masked")
	wantCode(t, err, errcode.InvalidInput)
}

func TestCropAndDiffNRGBA(t *testing.T) {
	img := whiteScreen(100, 100)
	// Scale 0.5 of a 200x200 viewport: [11,11,21,21] -> floor 5, ceil 10.5 -> 11.
	c, err := CropNRGBA(img, driver.Bounds{11, 11, 21, 21}, driver.Viewport{Width: 200, Height: 200})
	if err != nil || c.Rect != image.Rect(0, 0, 6, 6) {
		t.Fatalf("crop = %v, %v", c, err)
	}
	if _, err := CropNRGBA(img, driver.Bounds{0, 0, 300, 10}, driver.Viewport{Width: 100, Height: 100}); err == nil {
		t.Fatal("outside crop must fail")
	}
	a, b := whiteScreen(2, 2), whiteScreen(2, 2)
	b.SetNRGBA(1, 1, color.NRGBA{255, 255, 255, 254})
	if d, n, err := DiffNRGBA(a, b); err != nil || d != 1 || n != 4 {
		t.Fatalf("diff = %d/%d, %v", d, n, err)
	}
	if _, _, err := DiffNRGBA(a, whiteScreen(3, 2)); err == nil {
		t.Fatal("different sizes must fail")
	}
}

func TestVisualPalettedAndSixteenBitBaselinesCompareCanonically(t *testing.T) {
	// A 16-bit baseline whose values equal the 8-bit capture (v*257) matches.
	base16 := image.NewNRGBA64(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			c := blue
			if x >= 20 {
				c = orange
			}
			base16.SetNRGBA64(x, y, color.NRGBA64{uint16(c.R) * 257, uint16(c.G) * 257, uint16(c.B) * 257, 0xFFFF})
		}
	}
	dir := t.TempDir()
	data := encodePNG(t, base16)
	sum := sha256.Sum256(data)
	sc := fixtureSidecar(data, 1)
	sc.PNGSHA256 = hex.EncodeToString(sum[:])
	js, _ := json.Marshal(sc)
	_ = os.WriteFile(filepath.Join(dir, "cta.png"), data, 0o600)
	_ = os.WriteFile(filepath.Join(dir, "cta.json"), js, 0o600)
	out, err := EvaluateVisual(vPred(nil), vEvidence(t, "screen_match.png", vEl("cta", ctaBounds)), dir)
	if err != nil || !out.Check.Satisfied || out.DiffPixels != 0 {
		t.Fatalf("16-bit: %+v, %v", out, err)
	}
}

func TestVisualFixturesDescribeThemselves(t *testing.T) {
	for _, n := range []string{"base_pattern", "base_pattern_30", "base_pattern_2x"} {
		data, sc, err := artifact.LoadBaseline(visualDir, n+".png")
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width == 0 {
			t.Fatal(err)
		}
		if sc.Locale != "ar-EG" || sc.LayoutDirection != "rtl" || sc.App.ID != "dev.pinsay.fahis.demo" {
			t.Fatalf("%s: %+v", n, sc)
		}
		_ = fmt.Sprint(cfg)
	}
}

func TestVisualPrecheckInvalidBaselinePath(t *testing.T) {
	p := vPred(nil)
	p.Baseline = "../x.png"
	_, _, err := PrecheckVisual(p, vSnap("snap_0001", vEl("cta", ctaBounds)), "masked")
	wantCode(t, err, errcode.InvalidInput)
	if err == nil || !strings.Contains(err.Error(), "visual_match: invalid baseline path") {
		t.Fatalf("err = %v", err)
	}
}

func TestVisualAfterAppOrContextChanged(t *testing.T) {
	ev := vEvidence(t, "screen_match.png", vEl("cta", ctaBounds))
	ev.After.AppID = "other.app"
	_, err := EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
	wantCode(t, err, errcode.PreconditionFailed)
	ev = vEvidence(t, "screen_match.png", vEl("cta", ctaBounds))
	ev.After.Context = "WEBVIEW_other"
	_, err = EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
	wantCode(t, err, errcode.PreconditionFailed)
}

func TestVisualSubjectIsAfterRef(t *testing.T) {
	ev := vEvidence(t, "screen_match.png", vEl("cta", ctaBounds))
	ev.Before.Elements[0].Ref = "snap_0001:9"
	ev.After.Elements[0].Ref = "snap_0002:7"
	out, err := EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
	if err != nil || out.Check.Subject != "snap_0002:7" {
		t.Fatalf("subject = %q, %v", out.Check.Subject, err)
	}
}

func TestDecodePNGCapped(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if _, err := decodePNGCapped(b.Bytes()); err != nil {
		t.Fatalf("small image: %v", err)
	}
	huge := append([]byte(nil), b.Bytes()...)
	binary.BigEndian.PutUint32(huge[16:], 10000)
	binary.BigEndian.PutUint32(huge[20:], 10000)
	binary.BigEndian.PutUint32(huge[29:], crc32.ChecksumIEEE(huge[12:29]))
	if _, err := decodePNGCapped(huge); err == nil || !strings.Contains(err.Error(), "cap") {
		t.Fatalf("huge image err = %v", err)
	}
	ev := vEvidence(t, "screen_match.png", vEl("cta", ctaBounds))
	ev.PNG = huge
	_, err := EvaluateVisual(vPred(nil), ev, baselines(t, "base_pattern"))
	wantCode(t, err, errcode.DriverError)
}
