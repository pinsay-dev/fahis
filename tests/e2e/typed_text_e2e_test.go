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
	"time"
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
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw := evalInPage(ctx, port, `(function (r) { return JSON.stringify({L: r.left, T: r.top, R: r.right, B: r.bottom}); })(document.getElementById(`+jsonQ(id)+`).getBoundingClientRect())`)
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

// Markdown keeps the last key and the error that names the cause, also when later errors fill its last rows.
func TestTypedTextMarkdownKeepsTheCause(t *testing.T) {
	port := startTypedTextPage(t)
	rig := newTBRig(t)
	dir := typedTextProject(t, port, `{"failureScreenshots":"off","failureConsole":"errors"}`)
	s := &tbSteps{}
	s.dpad("SELECT")
	s.assert("{kind: exists, selector: {resourceId: not-there}}")
	r := runEvidence(t, rig, dir, writeEvidenceTest(t, dir, "cause.fahis.yaml", "cause", s, ""), "--report", "md")
	files := findFiles(t, r.out, ".md")
	if len(files) != 1 {
		t.Fatalf("Markdown reports: %v", files)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s", b)
	for _, want := range []string{"key sent: SELECT", "the link was refused", "rows not shown", "still waiting, step N"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the Markdown lacks %q", want)
		}
	}
	if strings.Contains(string(b), "still waiting, step A") {
		t.Error("a row in the middle is there: the rows have no limit")
	}
}

// A field without an id is saved by its place, never by the text in it, so the saved test runs again with another text.
func TestTypedTextSavedTest(t *testing.T) {
	t.Setenv("FAHIS_E2E_SECRET", "quokka-secret-42")
	port := startTypedTextPage(t)
	rig := newTBRig(t)
	dir := typedTextProject(t, port, `{"failureScreenshots":"masked"}`)
	m := startTBMCP(t, rig, dir)
	sid := m.session(true)
	field := map[string]any{"selector": map[string]any{"role": "input", "within": map[string]any{"resourceId": "only"}}}
	fill := func(target map[string]any, key, value string) {
		m.ok("execute_batch", map[string]any{"sessionId": sid, "actions": []any{map[string]any{"op": "fill", "target": target, key: value}}})
	}
	fill(field, "text", "first text")
	fill(map[string]any{"selector": map[string]any{"text": map[string]any{"value": "first text"}}}, "text", "second text")
	fill(field, "secretEnv", "FAHIS_E2E_SECRET")
	m.ok("assert_state", map[string]any{"sessionId": sid, "predicate": map[string]any{"kind": "exists", "selector": map[string]any{"resourceId": "free"}}})
	saved := m.ok("save_test", map[string]any{"sessionId": sid, "path": "saved.fahis.yaml", "name": "Saved"})
	m.ok("end_session", map[string]any{"sessionId": sid})
	b, err := os.ReadFile(filepath.Join(dir, "saved.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s\n%s", saved, b)
	steps, _, _ := strings.Cut(string(b), "fingerprints:")
	if n := strings.Count(steps, "first text"); n != 1 {
		t.Errorf("the first text is %d times in the steps, want only in its fill", n)
	}
	if strings.Contains(string(b), "quokka") {
		t.Error("the secret value is in the file")
	}
	if !strings.Contains(string(saved), `"validated"`) {
		t.Errorf("save_test: %s, want a validated test", saved)
	}
	changed := strings.Replace(string(b), "first text", "another text", 1)
	if err := os.WriteFile(filepath.Join(dir, "saved.fahis.yaml"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := rig.run(dir, "run", "saved.fahis.yaml", "--target", "tv", "--report", "json", "--output", t.TempDir()); r.code != 0 {
		t.Errorf("the saved test with another text: exit %d\n%s\n%s", r.code, r.stdout, r.stderr)
	}
}
