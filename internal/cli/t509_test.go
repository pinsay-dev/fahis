package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func TestPrintRunReportPaths(t *testing.T) {
	res := &runner.RunResult{RunID: "run_x", Tests: []runner.TestResult{{Path: "a.fahis.yaml", Name: "a", Result: runner.Passed}}}
	dir := filepath.Join("runs", "run_x")
	written := []string{filepath.Join(dir, "run.json"), filepath.Join(dir, "report.html"), filepath.Join(dir, "report.md")}
	for lang, want := range map[i18n.Lang][2]string{i18n.EN: {"report: ", "summary: "}, i18n.AR: {"التقرير: ", "الملخص: "}} {
		var out bytes.Buffer
		(&app{stdout: &out, lang: lang}).printRun(reporter.BuildRecord(res), written[0], written...)
		if !strings.HasSuffix(out.String(), "\n"+want[0]+written[1]+"\n"+want[1]+written[2]+"\n") {
			t.Fatalf("%s: %q", lang, out.String())
		}
	}
	var out bytes.Buffer
	(&app{stdout: &out, lang: i18n.EN}).printRun(reporter.BuildRecord(res), written[0], written[0])
	if strings.Contains(out.String(), "report:") {
		t.Fatalf("a run without html prints a report path: %q", out.String())
	}
}

func TestRunReportDefaultIncludesHTML(t *testing.T) {
	f := (&app{}).newRunCmd().Flags().Lookup("report")
	if f == nil || f.DefValue != "[json,junit,html]" {
		t.Fatalf("--report default = %v", f)
	}
}
