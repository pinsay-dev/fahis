package assertion

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"

	"github.com/pinsay-dev/fahis/internal/artifact"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// DefaultMaxDiffRatio is the differing-pixel ratio a visual_match tolerates unless the predicate sets one.
const DefaultMaxDiffRatio = 0.01

// Visual reasons (Check.Reason), in addition to not_found / ambiguous / mismatch.
const (
	ReasonSizeMismatch  = "size_mismatch"
	ReasonEnvMismatch   = "environment_mismatch"
	ReasonOutsideScreen = "subject_outside_screenshot"
)

// VisualEvidence is one fresh capture: an observation right before the screenshot, the screenshot, and an
// observation right after it.
type VisualEvidence struct {
	Before, After *snapshot.Snapshot
	PNG           []byte
	Policy        string // config privacy.screenshots
	OS, AppBuild  string // "" when unknown
}

// VisualOutcome is the result of one visual_match evaluation.
type VisualOutcome struct {
	Check       Check
	Crop        []byte           // PNG-encoded NRGBA crop; nil when no crop was made
	Sidecar     artifact.Sidecar // describes Crop (PNGSHA256 = sha256(Crop))
	DiffPixels  int
	TotalPixels int
}

const sensitiveMsg = "visual_match subject is sensitive or overlaps a sensitive element"

// sensitiveConflict reports whether the subject at index idx is Sensitive, has a Sensitive descendant, or
// intersects a Sensitive element with positive area.
func sensitiveConflict(els []distiller.Element, idx int) bool {
	subj := els[idx]
	if subj.Sensitive {
		return true
	}
	for i, e := range els {
		if !e.Sensitive || i == idx {
			continue
		}
		if intersects(subj.Bounds, e.Bounds) {
			return true
		}
		p := e.ParentIndex
		for steps := 0; p >= 0 && p < len(els) && steps <= len(els); steps++ {
			if p == idx {
				return true
			}
			p = els[p].ParentIndex
		}
	}
	return false
}

func intersects(a, b driver.Bounds) bool {
	return min(a[2], b[2]) > max(a[0], b[0]) && min(a[3], b[3]) > max(a[1], b[1])
}

// PrecheckVisual runs before any screenshot. It normalizes p, requires a visual_match and a masked or explicit
// screenshot policy, resolves the unique subject in before and applies the sensitivity rule. A missing or
// ambiguous subject is an unsatisfied Check (nil error); a screenshot must not follow. It returns the subject
// index in before.Elements.
func PrecheckVisual(p Predicate, before *snapshot.Snapshot, policy string) (Check, int, error) {
	p, err := p.Normalize()
	if err != nil {
		return Check{}, -1, err
	}
	if p.Kind != KindVisualMatch {
		return Check{}, -1, errcode.New(errcode.InvalidInput, "predicate is not a visual_match")
	}
	if err := artifact.ValidBaselineRel(p.Baseline); err != nil {
		return Check{}, -1, errcode.New(errcode.InvalidInput, "visual_match: invalid baseline path: "+err.Error())
	}
	if policy != "masked" && policy != "explicit" {
		return Check{}, -1, errcode.New(errcode.PolicyDenied, "visual_match needs privacy.screenshots masked or explicit")
	}
	if before == nil || !before.Complete {
		return Check{}, -1, errcode.New(errcode.InvalidInput, "assertions evaluate the complete observation, never a page")
	}
	c := Check{Kind: KindVisualMatch, SnapshotID: before.SnapshotID}
	matches := selector.Find(p.Selector, before.Elements)
	c.Count = len(matches)
	switch len(matches) {
	case 0:
		c.Reason = reasonNotFound
		return c, -1, nil
	case 1:
	default:
		c.Reason = reasonAmbiguous
		return c, -1, nil
	}
	idx := matches[0]
	c.Subject = before.Elements[idx].Ref
	if sensitiveConflict(before.Elements, idx) {
		return Check{}, -1, errcode.New(errcode.PolicyDenied, sensitiveMsg)
	}
	return c, idx, nil
}

func sensitiveBounds(els []distiller.Element) []driver.Bounds {
	var out []driver.Bounds
	for _, e := range els {
		if e.Sensitive {
			out = append(out, e.Bounds)
		}
	}
	slices.SortFunc(out, func(a, b driver.Bounds) int { return slices.Compare(a[:], b[:]) })
	return out
}

func round4(x float64) float64 { return math.Round(x*1e4) / 1e4 }

// EvaluateVisual compares the subject's crop with the approved baseline. It returns an outcome with Crop set
// whenever a crop was made, also together with an error (BASELINE_NOT_FOUND), so the runner can record a candidate.
func EvaluateVisual(p Predicate, ev VisualEvidence, baselinesDir string) (VisualOutcome, error) {
	p, err := p.Normalize()
	if err != nil {
		return VisualOutcome{}, err
	}
	chk, idx, err := PrecheckVisual(p, ev.Before, ev.Policy)
	if err != nil || idx < 0 {
		return VisualOutcome{Check: chk}, err
	}
	subject := ev.Before.Elements[idx]
	changed := errcode.New(errcode.PreconditionFailed, "the screen changed during the capture")
	if ev.After == nil || !ev.After.Complete || ev.After.Viewport != ev.Before.Viewport ||
		ev.After.AppID != ev.Before.AppID || ev.After.Context != ev.Before.Context {
		return VisualOutcome{}, changed
	}
	am := selector.Find(p.Selector, ev.After.Elements)
	if len(am) != 1 || ev.After.Elements[am[0]].Bounds != subject.Bounds {
		return VisualOutcome{}, changed
	}
	if ev.Policy == "masked" && !slices.Equal(sensitiveBounds(ev.Before.Elements), sensitiveBounds(ev.After.Elements)) {
		return VisualOutcome{}, errcode.New(errcode.PolicyDenied, "masking could not be established")
	}
	if sensitiveConflict(ev.After.Elements, am[0]) {
		return VisualOutcome{}, errcode.New(errcode.PolicyDenied, sensitiveMsg)
	}

	img, err := decodePNGCapped(ev.PNG)
	if err != nil {
		return VisualOutcome{}, errcode.New(errcode.DriverError, "the driver returned an image that is not a PNG")
	}
	vp := ev.Before.Viewport
	imgW, imgH := img.Bounds().Dx(), img.Bounds().Dy()
	if vp.Width <= 0 || vp.Height <= 0 {
		return VisualOutcome{}, errcode.New(errcode.DriverError, "the screenshot does not match the viewport")
	}
	sx, sy := float64(imgW)/float64(vp.Width), float64(imgH)/float64(vp.Height)
	if math.Abs(sx-sy) > 0.01 {
		return VisualOutcome{}, errcode.New(errcode.DriverError, "the screenshot does not match the viewport")
	}

	c := Check{Kind: KindVisualMatch, SnapshotID: ev.After.SnapshotID, Count: 1, Subject: ev.After.Elements[am[0]].Ref}
	crop, err := CropNRGBA(img, subject.Bounds, vp)
	if errors.Is(err, errOutside) {
		c.Reason = ReasonOutsideScreen
		return VisualOutcome{Check: c}, nil
	}
	if err != nil {
		return VisualOutcome{}, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, crop); err != nil {
		return VisualOutcome{}, errcode.Wrap(errcode.DriverError, "the crop could not be encoded", err)
	}
	sum := sha256.Sum256(buf.Bytes())
	out := VisualOutcome{
		Crop: buf.Bytes(),
		Sidecar: artifact.Sidecar{
			SchemaVersion: artifact.SidecarSchemaVersion, PNGSHA256: hex.EncodeToString(sum[:]),
			Platform: string(ev.Before.Platform), OS: ev.OS,
			Viewport: artifact.SidecarViewport{Width: vp.Width, Height: vp.Height, Scale: round4((sx + sy) / 2), Rotation: vp.Rotation},
			Locale:   ev.Before.Locale, LayoutDirection: ev.Before.LayoutDirection,
			App: artifact.SidecarApp{ID: ev.Before.AppID, Build: ev.AppBuild}, ScreenshotPolicy: ev.Policy,
		},
	}

	basePNG, baseSC, err := artifact.LoadBaseline(baselinesDir, p.Baseline)
	if err != nil {
		out.Check = c
		return out, err
	}
	if err := baseSC.Compatible(out.Sidecar); err != nil {
		c.Reason, c.Observed = ReasonEnvMismatch, err.Error()
		out.Check = c
		return out, nil
	}
	baseImg, err := decodePNGCapped(basePNG)
	if err != nil {
		return out, errcode.New(errcode.BaselineNotFound, fmt.Sprintf("baseline %s is not a PNG", p.Baseline))
	}
	base := toNRGBA(baseImg, baseImg.Bounds())
	if base.Rect.Dx() != crop.Rect.Dx() || base.Rect.Dy() != crop.Rect.Dy() {
		c.Reason = ReasonSizeMismatch
		c.Observed = fmt.Sprintf("baseline %dx%d, capture %dx%d", base.Rect.Dx(), base.Rect.Dy(), crop.Rect.Dx(), crop.Rect.Dy())
		out.Check = c
		return out, nil
	}
	diff, total, err := DiffNRGBA(base, crop)
	if err != nil {
		return out, err
	}
	out.DiffPixels, out.TotalPixels = diff, total
	ratio := float64(diff) / float64(total)
	limit := DefaultMaxDiffRatio
	if p.MaxDiffRatio != nil {
		limit = *p.MaxDiffRatio
	}
	c.Satisfied = ratio <= limit
	c.Observed = fmt.Sprintf("diff %.4f (%d/%d px)", ratio, diff, total)
	if !c.Satisfied {
		c.Reason = reasonMismatch
	}
	out.Check = c
	return out, nil
}

// maxVisualPixels caps the decoded size of a screenshot or baseline.
const maxVisualPixels = 64 << 20

// decodePNGCapped decodes b after reading its header, refusing an image over maxVisualPixels.
func decodePNGCapped(b []byte) (image.Image, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxVisualPixels {
		return nil, fmt.Errorf("image %dx%d exceeds the %d pixel cap", cfg.Width, cfg.Height, maxVisualPixels)
	}
	return png.Decode(bytes.NewReader(b))
}

var errOutside = errors.New("crop is outside the screenshot")

// toNRGBA copies r of img into a new NRGBA with origin (0,0), converting every pixel to canonical 8-bit NRGBA.
func toNRGBA(img image.Image, r image.Rectangle) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := 0; y < r.Dy(); y++ {
		for x := 0; x < r.Dx(); x++ {
			out.SetNRGBA(x, y, color.NRGBAModel.Convert(img.At(r.Min.X+x, r.Min.Y+y)).(color.NRGBA))
		}
	}
	return out
}

// CropNRGBA crops img to b scaled by (img width / vp.Width, img height / vp.Height): x0 = floor(l*sx),
// y0 = floor(t*sy), x1 = ceil(r*sx), y1 = ceil(b*sy). The result is a new NRGBA with origin (0,0). A rectangle
// that is empty or not fully inside img is an error.
func CropNRGBA(img image.Image, b driver.Bounds, vp driver.Viewport) (*image.NRGBA, error) {
	if vp.Width <= 0 || vp.Height <= 0 {
		return nil, errors.New("viewport has no size")
	}
	ib := img.Bounds()
	sx, sy := float64(ib.Dx())/float64(vp.Width), float64(ib.Dy())/float64(vp.Height)
	r := image.Rect(
		int(math.Floor(float64(b[0])*sx)), int(math.Floor(float64(b[1])*sy)),
		int(math.Ceil(float64(b[2])*sx)), int(math.Ceil(float64(b[3])*sy)),
	).Add(ib.Min)
	if r.Empty() || !r.In(ib) {
		return nil, errOutside
	}
	return toNRGBA(img, r), nil
}

// DiffNRGBA counts pixels whose 4 NRGBA bytes differ; the dimensions must be equal.
func DiffNRGBA(a, b *image.NRGBA) (diff, total int, err error) {
	w, h := a.Rect.Dx(), a.Rect.Dy()
	if w != b.Rect.Dx() || h != b.Rect.Dy() {
		return 0, 0, fmt.Errorf("image sizes differ: %dx%d and %dx%d", w, h, b.Rect.Dx(), b.Rect.Dy())
	}
	for y := 0; y < h; y++ {
		ra := a.Pix[y*a.Stride : y*a.Stride+4*w]
		rb := b.Pix[y*b.Stride : y*b.Stride+4*w]
		for x := 0; x < 4*w; x += 4 {
			if ra[x] != rb[x] || ra[x+1] != rb[x+1] || ra[x+2] != rb[x+2] || ra[x+3] != rb[x+3] {
				diff++
			}
		}
	}
	return diff, w * h, nil
}
