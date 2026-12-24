package reporter

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

// MDFile is the short Markdown summary file name inside a run directory.
const MDFile = "report.md"

// RenderMarkdown renders the short Markdown summary of a run: the counts, one table row per test and one block per
// failed or infrastructure_error test with its first failed step and failure screenshot (a path relative to the run
// directory). Language and labels follow the HTML report's catalog.
func RenderMarkdown(rec *Record, o RenderOptions) ([]byte, error) {
	lang := o.Lang
	if lang == "" {
		lang = i18n.AR
	}
	tbl, ok := htmlText[lang]
	if !ok {
		lang, tbl = i18n.AR, htmlText[i18n.AR]
	}
	val := func(s string) string { return Value(lang, s) }
	s := rec.Summary
	var b strings.Builder
	fmt.Fprintf(&b, "# %s %s\n", tbl["md.title"], rec.RunID)
	infra := val(string(runner.InfrastructureError))
	if lang == i18n.EN {
		infra = "infrastructure error"
	}
	fmt.Fprintf(&b, "%d %s · %d %s · %d %s · %d %s · %d %s (%s)\n\n",
		s.Passed, val("passed"), s.Failed, val("failed"), s.Flaky, val("flaky"), s.InfrastructureError, infra, s.Skipped, val("skipped"),
		mdDuration(rec.DurationMs))
	fmt.Fprintf(&b, "| %s | %s | %s |\n|---|---|---|\n", tbl["md.test"], tbl["md.result"], tbl["duration"])
	for _, t := range rec.Tests {
		var ms int64
		for _, a := range t.Attempts {
			ms += a.DurationMs
		}
		fmt.Fprintf(&b, "| %s | %s | %s |\n", mdCell(mdTestName(t)), mdCell(val(string(t.Result))), mdDuration(ms))
	}
	cloudLabel := "Cloud"
	if lang == i18n.AR {
		cloudLabel = "السحابة"
	}
	sessionLabel := "session"
	if lang == i18n.AR {
		sessionLabel = "الجلسة"
	}
	first := true
	for _, t := range rec.Tests {
		d := t.Device
		if d == nil || d.Provider != "testingbot" {
			continue
		}
		if first {
			b.WriteString("\n")
			first = false
		}
		line := fmt.Sprintf("- %s: TestingBot — %s (%s) · %s %s", cloudLabel, mdLine(d.Name), mdLine(d.OS), sessionLabel, mdLine(d.SessionID))
		if d.DashboardURL != "" {
			line += " · " + mdLine(d.DashboardURL)
		}
		b.WriteString(line + "\n")
	}
	for _, t := range rec.Tests {
		if t.Result != runner.Failed && t.Result != runner.InfrastructureError {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n", mdLine(mdTestName(t)))
		if len(t.Attempts) == 0 {
			continue
		}
		for _, st := range t.Attempts[len(t.Attempts)-1].Steps {
			if st.Status != string(runner.StepFailed) {
				continue
			}
			fmt.Fprintf(&b, "%s %s: %s — %s\n", tbl["md.step"], mdLine(st.ID), mdLine(st.Op), mdLine(st.Message))
			if shot, ok := FailureShot(t, st.ID); ok && shot.Path != "" && !shot.Expired {
				fmt.Fprintf(&b, "![%s](%s)\n", mdLine(mdTestName(t)), path.Clean(shot.Path))
			}
			break
		}
	}
	measureMarkdown(&b, tbl, rec)
	timelineMarkdown(&b, tbl, lang, rec)
	return []byte(b.String()), nil
}

func mdTestName(t Test) string {
	if t.Name != "" {
		return t.Name
	}
	return t.Path
}

func mdDuration(ms int64) string { return (time.Duration(ms) * time.Millisecond).String() }

func mdLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func mdCell(s string) string { return strings.ReplaceAll(mdLine(s), "|", `\|`) }
