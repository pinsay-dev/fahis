package reporter

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

const t324Warning = "permission android.permission.CAMERA is not requested by the app; skipped"

func warnedT() runner.TestResult {
	tr := passedT()
	tr.Attempts[0].Steps[0].Warnings = []string{t324Warning}
	return tr
}

func TestWarningsPersistEverywhere(t *testing.T) {
	rec := BuildRecord(run(warnedT()))
	if got := rec.Tests[0].Attempts[0].Steps[0].Warnings; len(got) != 1 || got[0] != t324Warning {
		t.Fatalf("record warnings = %v", got)
	}
	js, err := rec.MarshalCanonical()
	if err != nil || !strings.Contains(string(js), `"warnings": [`) || !strings.Contains(string(js), t324Warning) {
		t.Fatalf("run.json lacks the warning: %v\n%s", err, js)
	}
	if strings.Contains(string(mustJSON(t, BuildRecord(run(passedT())))), "warnings") {
		t.Fatal("a step without warnings writes the member")
	}
	html, err := RenderHTML(rec, RenderOptions{Lang: i18n.EN})
	if err != nil || !strings.Contains(string(html), "warning: <bdi>"+t324Warning+"</bdi>") {
		t.Fatalf("html lacks the warning: %v", err)
	}
	s := parseJUnit(t, run(warnedT()))
	if c := s.Suites[0].Cases[0]; !strings.Contains(c.SystemOut, "warning: step s1: "+t324Warning) {
		t.Fatalf("junit system-out = %q", c.SystemOut)
	}
	failed := failedT()
	failed.Attempts[0].Steps[0].Warnings = []string{t324Warning}
	c := parseJUnit(t, run(failed)).Suites[0].Cases[0]
	if c.Failure == nil || !strings.Contains(c.Failure.Text, t324Warning) {
		t.Fatalf("junit failure text lacks the warning: %+v", c.Failure)
	}
}

func mustJSON(t *testing.T, r *Record) []byte {
	t.Helper()
	b, err := r.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBuildRecordScrubsWarningsAndCheckDetail(t *testing.T) {
	const secret = "syn-secret-4412"
	tr := passedT()
	st := &tr.Attempts[0].Steps[1]
	st.Warnings = []string{"saw " + secret}
	st.Detail = "expected " + secret
	st.Check = &assertion.Check{Kind: assertion.KindText, Detail: "expected " + secret, Observed: secret}
	res := run(tr)
	res.SecretValues = []string{secret}
	js := string(mustJSON(t, BuildRecord(res)))
	if strings.Contains(js, secret) {
		t.Fatalf("run.json leaks the secret:\n%s", js)
	}
	if !strings.Contains(js, `"detail": "expected [REDACTED]"`) || !strings.Contains(js, "saw [REDACTED]") {
		t.Fatalf("scrubbed values missing:\n%s", js)
	}
}

func TestBuildRecordKeepsAttemptWarningsScrubbed(t *testing.T) {
	const secret = "syn-secret-9921"
	tr := passedT()
	tr.Attempts[0].Warnings = []string{"replaced the automation helper x", "saw " + secret}
	res := run(tr)
	res.SecretValues = []string{secret}
	js := string(mustJSON(t, BuildRecord(res)))
	if strings.Contains(js, secret) {
		t.Fatalf("run.json leaks the secret:\n%s", js)
	}
	var doc struct {
		Tests []struct {
			Attempts []struct {
				Warnings []string `json:"warnings"`
				Steps    []struct {
					Warnings []string `json:"warnings"`
				} `json:"steps"`
			} `json:"attempts"`
		} `json:"tests"`
	}
	if err := json.Unmarshal([]byte(js), &doc); err != nil {
		t.Fatal(err)
	}
	got := doc.Tests[0].Attempts[0].Warnings
	if want := []string{"replaced the automation helper x", "saw [REDACTED]"}; !slices.Equal(got, want) {
		t.Fatalf("attempt warnings = %q, want %q", got, want)
	}
	for _, s := range doc.Tests[0].Attempts[0].Steps {
		if len(s.Warnings) != 0 {
			t.Fatalf("attempt warnings copied onto a step: %q", s.Warnings)
		}
	}
}

func TestBuildRecordOmitsEmptyAttemptWarnings(t *testing.T) {
	js := string(mustJSON(t, BuildRecord(run(passedT()))))
	if strings.Contains(js, `"warnings"`) {
		t.Fatalf("empty warnings written:\n%s", js)
	}
}
