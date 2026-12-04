package reporter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func evidenceRun(t *testing.T, failurePolicy string) (*runner.RunResult, []byte) {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b.Bytes())
	tr := failedT()
	tr.Attempts[0].Steps[1].Expected = `text accessibilityId="title" expected "x" (match ar)`
	tr.Attempts[0].Steps[1].Actual = "y"
	tr.Attempts[0].Steps[1].Detail = "nearest: <b>z</b>"
	tr.Artifacts = []runner.Artifact{{ArtifactID: "art_f", MimeType: "image/png", SHA256: hex.EncodeToString(sum[:]), Size: int64(b.Len()),
		Kind: "failure_screenshot", Path: "failures/art_f.png", StepID: "a1"}}
	r := run(tr)
	r.Privacy = runner.Privacy{Screenshots: "off", FailureScreenshots: failurePolicy}
	return r, b.Bytes()
}

func TestJUnitCarriesEvidence(t *testing.T) {
	r, _ := evidenceRun(t, "masked")
	out, err := RenderJUnit(BuildRecord(r))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"expected: text accessibilityId=", "actual: y", "nearest:", "screenshot: failures/art_f.png"} {
		if !strings.Contains(string(out), w) {
			t.Errorf("junit missing %q", w)
		}
	}
}

func TestHTMLShowsEvidenceAndThumbnail(t *testing.T) {
	r, data := evidenceRun(t, "masked")
	out, err := RenderHTML(BuildRecord(r), RenderOptions{Lang: i18n.EN, LoadArtifact: func(runner.Artifact) ([]byte, error) { return data, nil }})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, w := range []string{"expected: <bdi>text accessibilityId=", "actual: <bdi>y</bdi>", `class="shot"`, "data:image/png;base64,", "nearest: &lt;b&gt;z&lt;/b&gt;"} {
		if !strings.Contains(s, w) {
			t.Errorf("html missing %q", w)
		}
	}
	if strings.Contains(s, "<b>z</b>") {
		t.Error("detail not escaped")
	}
	// Policy off: the image is not embedded (an old or off record shows the note instead).
	r2, data2 := evidenceRun(t, "off")
	out2, _ := RenderHTML(BuildRecord(r2), RenderOptions{Lang: i18n.EN, LoadArtifact: func(runner.Artifact) ([]byte, error) { return data2, nil }})
	if strings.Contains(string(out2), "data:image/png") {
		t.Error("image embedded with failureScreenshots off")
	}
}
