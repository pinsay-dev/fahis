package runner

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const visualStep = `  - id: look
    assert:
      predicate:
        kind: visual_match
        selector: {accessibilityId: title}
        baseline: shots/title.png
`

// screenPNG is a 1080x2400 white screen with a two-colour pattern in the title's bounds; extra marks n pixels black.
func screenPNG(t *testing.T, n int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 1080, 2400))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	for y := 200; y < 300; y++ {
		for x := 80; x < 1000; x++ {
			c := color.NRGBA{0x1E, 0x88, 0xE5, 0xFF}
			if x >= 540 {
				c = color.NRGBA{0xFB, 0x8C, 0x00, 0xFF}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	for i := 0; i < n; i++ {
		img.SetNRGBA(80+i%920, 200+i/920, color.NRGBA{0, 0, 0, 0xFF})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func visualOpener(shot []byte) *fakeOpener {
	return &fakeOpener{newDrv: func(int) *fakeDriver {
		caps := defaultCaps()
		caps[driver.CapScreenshot] = driver.Supported()
		return &fakeDriver{scene: staticScene(titleNode), caps: caps, screenshot: shot}
	}}
}

func visualOptions(t *testing.T, op *fakeOpener, policy string, record bool) Options {
	o := testOptions(op)
	o.Config.Privacy.Screenshots = policy
	o.Config.BaselinesDir = t.TempDir()
	o.RunsDir = t.TempDir()
	o.RecordBaselines = record
	return o
}

func runVisual(t *testing.T, o Options) (*RunResult, *TestResult) {
	t.Helper()
	p := writeTest(t, t.TempDir(), "v.fahis.yaml", "", visualStep+stopApp)
	res, err := Run(t.Context(), []string{p}, o)
	if err != nil {
		t.Fatal(err)
	}
	return res, &res.Tests[0]
}

func candidate(t *testing.T, o Options, res *RunResult, tr *TestResult) string {
	t.Helper()
	if len(tr.Artifacts) != 1 || tr.Artifacts[0].Kind != "baseline_candidate" || tr.Artifacts[0].StepID != "look" {
		t.Fatalf("artifacts = %+v", tr.Artifacts)
	}
	a := tr.Artifacts[0]
	if a.MimeType != "image/png" || a.Size == 0 || len(a.SHA256) != 64 || !artifactIDOK(a.ArtifactID) {
		t.Fatalf("artifact = %+v", a)
	}
	dir := filepath.Join(o.RunsDir, res.RunID)
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(a.Path))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "candidates", "a0001", "shots", "title.json")); err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(filepath.Join(dir, filepath.FromSlash(a.Path)))
}

func artifactIDOK(id string) bool { return len(id) == 20 && id[:4] == "art_" }

// approve copies a candidate's PNG and sidecar into the baselines directory, as a reviewer would.
func approve(t *testing.T, candDir, baselines string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(baselines, "shots"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"title.png", "title.json"} {
		b, err := os.ReadFile(filepath.Join(candDir, f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(baselines, "shots", f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestVisualMissingBaselineRecordsCandidate(t *testing.T) {
	op := visualOpener(screenPNG(t, 0))
	o := visualOptions(t, op, "masked", true)
	res, tr := runVisual(t, o)
	if tr.Result != Failed || tr.ExitCode != errcode.ExitTestFailure {
		t.Fatalf("result = %s exit %d, want failed 1: %+v", tr.Result, tr.ExitCode, lastAttempt(tr).Steps)
	}
	if sr := stepByID(lastAttempt(tr), "look"); sr == nil || sr.ErrorCode != string(errcode.BaselineNotFound) || sr.Check == nil {
		t.Fatalf("step = %+v", sr)
	}
	candidate(t, o, res, tr)
	if tr.RequiredAssertionsExecuted != 1 {
		t.Fatalf("required = %d", tr.RequiredAssertionsExecuted)
	}
}

func TestVisualMatchPassesWithoutCandidate(t *testing.T) {
	shot := screenPNG(t, 0)
	rec := visualOptions(t, visualOpener(shot), "masked", true)
	res, tr := runVisual(t, rec)
	cand := candidate(t, rec, res, tr)

	op := visualOpener(shot)
	o := visualOptions(t, op, "masked", false)
	approve(t, cand, o.Config.BaselinesDir)
	res2, tr2 := runVisual(t, o)
	if tr2.Result != Passed || len(tr2.Artifacts) != 0 {
		t.Fatalf("result = %s artifacts %+v: %+v", tr2.Result, tr2.Artifacts, lastAttempt(tr2).Steps)
	}
	if _, err := os.Stat(filepath.Join(o.RunsDir, res2.RunID, "candidates")); !os.IsNotExist(err) {
		t.Fatalf("no candidate without the flag: %v", err)
	}
}

func TestVisualMismatchRecordsCandidateAndStaysFailed(t *testing.T) {
	rec := visualOptions(t, visualOpener(screenPNG(t, 0)), "masked", true)
	res, tr := runVisual(t, rec)
	cand := candidate(t, rec, res, tr)

	// 4600 of 92000 pixels (5%) differ.
	o := visualOptions(t, visualOpener(screenPNG(t, 4600)), "masked", true)
	approve(t, cand, o.Config.BaselinesDir)
	res2, tr2 := runVisual(t, o)
	if tr2.Result != Failed {
		t.Fatalf("result = %s: %+v", tr2.Result, lastAttempt(tr2).Steps)
	}
	sr := stepByID(lastAttempt(tr2), "look")
	if sr.ErrorCode != string(errcode.AssertionFailed) || sr.Check == nil || sr.Check.Reason != "mismatch" || !contains(sr.Message, "diff 0.0500") {
		t.Fatalf("step = %+v", sr)
	}
	candidate(t, o, res2, tr2)
}

func TestVisualPolicyOffTakesNoScreenshot(t *testing.T) {
	op := visualOpener(screenPNG(t, 0))
	o := visualOptions(t, op, "off", true)
	res, tr := runVisual(t, o)
	if tr.Result != Failed {
		t.Fatalf("result = %s", tr.Result)
	}
	sr := stepByID(lastAttempt(tr), "look")
	if sr.ErrorCode != string(errcode.PolicyDenied) || tr.ExitCode != errcode.ExitSecurity {
		t.Fatalf("step = %+v exit %d", sr, tr.ExitCode)
	}
	if n := op.driverAt(0).shots; n != 0 {
		t.Fatalf("%d screenshots taken under policy off", n)
	}
	if len(tr.Artifacts) != 0 {
		t.Fatalf("artifacts = %+v", tr.Artifacts)
	}
	if _, err := os.Stat(filepath.Join(o.RunsDir, res.RunID, "candidates")); !os.IsNotExist(err) {
		t.Fatal("no candidate may be written when the policy denies")
	}
}

func TestVisualInvalidBaselinePathTakesNoScreenshot(t *testing.T) {
	op := visualOpener(screenPNG(t, 0))
	o := visualOptions(t, op, "masked", true)
	step := strings.Replace(visualStep, "shots/title.png", "../x.png", 1)
	p := writeTest(t, t.TempDir(), "v.fahis.yaml", "", step+stopApp)
	res, err := Run(t.Context(), []string{p}, o)
	if err != nil {
		t.Fatal(err)
	}
	tr := &res.Tests[0]
	if tr.Result != Failed {
		t.Fatalf("result = %s", tr.Result)
	}
	sr := stepByID(lastAttempt(tr), "look")
	if sr == nil || sr.ErrorCode != string(errcode.InvalidInput) {
		t.Fatalf("step = %+v", sr)
	}
	if n := op.driverAt(0).shots; n != 0 {
		t.Fatalf("%d screenshots taken", n)
	}
}
