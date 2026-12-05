package reporter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func mdRecord() *Record {
	tr := failedT()
	tr.Name = "check|out"
	tr.Artifacts = []runner.Artifact{{ArtifactID: "art_f", MimeType: "image/png", Kind: "failure_screenshot", Path: "failures/art_f.png", StepID: "a1"}}
	return BuildRecord(run(passedT(), tr))
}

func TestMarkdownGoldens(t *testing.T) {
	for name, lang := range map[string]i18n.Lang{"summary.en.md": i18n.EN, "summary.ar.md": i18n.AR} {
		got, err := Render(mdRecord(), "md", RenderOptions{Lang: lang})
		if err != nil {
			t.Fatal(err)
		}
		golden(t, name, got)
	}
	got, _ := Render(mdRecord(), "md", RenderOptions{Lang: i18n.EN})
	for _, w := range []string{"check\\|out", "![check|out](failures/art_f.png)", "Step a1: assert — "} {
		if !strings.Contains(string(got), w) {
			t.Errorf("md lacks %q:\n%s", w, got)
		}
	}
}

func TestMarkdownWritten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run_1")
	files, err := Write(dir, run(passedT()), []string{"json", "md"}, RenderOptions{Lang: i18n.EN})
	if err != nil || len(files) != 2 || filepath.Base(files[1]) != MDFile {
		t.Fatalf("files=%v err=%v", files, err)
	}
	if b, _ := os.ReadFile(files[1]); !strings.HasPrefix(string(b), "# Fahis run ") {
		t.Fatalf("report.md = %q", b)
	}
}

func TestArabicHTMLValues(t *testing.T) {
	tr := failedT()
	tr.Attempts[0].Steps[0].Outcome = "confirmed"
	rec := BuildRecord(run(tr))
	ar, err := RenderHTML(rec, RenderOptions{Lang: i18n.AR})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"مؤكَّد", "لا يوجد", "متوقفة"} {
		if !strings.Contains(string(ar), w) {
			t.Errorf("ar html lacks %q", w)
		}
	}
	en, _ := RenderHTML(rec, RenderOptions{Lang: i18n.EN})
	for _, w := range []string{"<bdi>confirmed</bdi>", "<bdi>none</bdi>", "<bdi>off</bdi>"} {
		if !strings.Contains(string(en), w) {
			t.Errorf("en html lacks raw %q", w)
		}
	}
	if Value(i18n.AR, "bogus") != "bogus" {
		t.Error("an unknown value must stay raw")
	}
}

func TestArabicValuesCoverRealEnums(t *testing.T) {
	for _, v := range strings.Fields("passed failed flaky skipped infrastructure_error confirmed unknown not_started none available off masked explicit") {
		if Value(i18n.AR, v) == v {
			t.Errorf("%q has no Arabic translation", v)
		}
	}
}
