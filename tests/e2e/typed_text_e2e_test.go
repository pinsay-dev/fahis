//go:build e2e && !windows

package e2e

import (
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func startTypedTextPage(t *testing.T) string {
	t.Helper()
	page := url.URL{Scheme: "file", Path: filepath.Join(repoRoot(t), "tests", "e2e", "testdata", "typed-text", "index.html")}
	return startPageChrome(t, page, `document.body && document.body.getAttribute("data-ready")`, "1")
}

func typedTextProject(t *testing.T, port, privacy string) string {
	t.Helper()
	dir := t.TempDir()
	cfg := `{"schemaVersion":1,"language":"en","allowedApps":["FahisDemo0.demoweb"],"allowedSecretEnv":["FAHIS_E2E_SECRET"],` +
		`"privacy":` + privacy + `,"targets":{"tv":{"platform":"tizen","app":"FahisDemo0.demoweb","devtools":"http://127.0.0.1:` + port + `","page":"typed-text"}}}`
	if err := os.WriteFile(filepath.Join(dir, "fahis.config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// paintedPart is how much of element id's box is black in img, from 0 to 1.
func paintedPart(t *testing.T, port string, img image.Image, id string) float64 {
	t.Helper()
	var r struct{ L, T, R, B float64 }
	raw := evalInPage(context.Background(), port, `(function (r) { return JSON.stringify({L: r.left, T: r.top, R: r.right, B: r.bottom}); })(document.getElementById(`+jsonQ(id)+`).getBoundingClientRect())`)
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatalf("box of %s: %v %q", id, err, raw)
	}
	black, all := 0, 0
	for y := int(r.T) + 1; y < int(r.B)-1; y++ {
		for x := int(r.L) + 1; x < int(r.R)-1; x++ {
			all++
			if cr, cg, cb, _ := img.At(x, y).RGBA(); cr|cg|cb == 0 {
				black++
			}
		}
	}
	if all == 0 {
		t.Fatalf("%s has no box: %+v", id, r)
	}
	return float64(black) / float64(all)
}

// failurePicture decodes the run's one failure picture. With FAHIS_E2E_PICTURES set it keeps a copy there, to look at.
func failurePicture(t *testing.T, r evidenceRun, name string) image.Image {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(r.out, r.rec.RunID, "failures", "*.png"))
	if len(files) != 1 {
		t.Fatalf("%d failure pictures\n%s\n%s", len(files), r.res.stdout, r.raw)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("FAHIS_E2E_PICTURES"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, name+".png"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	img, err := png.Decode(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// The picture of a failed step hides what the run typed: in its field, also when the page groups or cuts it, and where the
// page repeats it. Everything else stays.
func TestTypedTextFailurePicture(t *testing.T) {
	t.Setenv("FAHIS_E2E_SECRET", "quokka-secret-42")
	for _, tc := range []struct {
		name, privacy string
		steps         func(*tbSteps)
		hidden, shown []string
	}{
		{"text", `{"failureScreenshots":"masked"}`, func(s *tbSteps) {
			s.fill("link", "https://media.example.test/zebra-7")
			s.fill("narrow", "long-code-1234567890-abcdef")
		}, []string{"link", "echo", "narrow"}, []string{"title", "grouped", "unused", "free"}},
		{"grouped", `{"failureScreenshots":"masked"}`, func(s *tbSteps) { s.fill("grouped", "5551234567") },
			[]string{"grouped"}, []string{"title", "link", "unused", "echo", "free"}},
		{"one letter", `{"failureScreenshots":"masked"}`, func(s *tbSteps) { s.fill("narrow", "e") },
			[]string{"narrow"}, []string{"title", "link", "unused", "echo", "free"}},
		{"secret", `{"failureScreenshots":"masked"}`, func(s *tbSteps) { s.add("fill: {target: {selector: " + sel("link") + "}, secret: pw}") },
			[]string{"link", "echo"}, []string{"title", "unused", "free"}},
		{"explicit", `{"failureScreenshots":"explicit","screenshots":"explicit"}`, func(s *tbSteps) { s.fill("link", "zebra-7") },
			nil, []string{"title", "link", "echo", "free"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port := startTypedTextPage(t)
			rig := newTBRig(t)
			dir := typedTextProject(t, port, tc.privacy)
			s := &tbSteps{}
			tc.steps(s)
			s.assert("{kind: exists, selector: {resourceId: not-there}}")
			r := runEvidence(t, rig, dir, writeConsoleTest(t, dir, "typed.fahis.yaml", "typed text", s, ""))
			img := failurePicture(t, r, "typed-"+strings.ReplaceAll(tc.name, " ", "-"))
			for _, id := range tc.hidden {
				if p := paintedPart(t, port, img, id); p < 1 {
					t.Errorf("%s: %.2f of it is painted, want all", id, p)
				}
			}
			for _, id := range tc.shown {
				if p := paintedPart(t, port, img, id); p > 0.5 {
					t.Errorf("%s: %.2f of it is painted, want it visible", id, p)
				}
			}
		})
	}
}
