package reporter

import (
	"encoding/xml"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/pinsay-dev/fahis/internal/runner"
)

type junitSuites struct {
	XMLName  xml.Name     `xml:"testsuites"`
	Name     string       `xml:"name,attr"`
	Tests    int          `xml:"tests,attr"`
	Failures int          `xml:"failures,attr"`
	Errors   int          `xml:"errors,attr"`
	Skipped  int          `xml:"skipped,attr"`
	Time     string       `xml:"time,attr"`
	Suites   []junitSuite `xml:"testsuite"`
}

type junitSuite struct {
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Errors   int         `xml:"errors,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Time     string      `xml:"time,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitCase struct {
	ClassName  string        `xml:"classname,attr"`
	Name       string        `xml:"name,attr"`
	Time       string        `xml:"time,attr"`
	Failure    *junitProblem `xml:"failure,omitempty"`
	Error      *junitProblem `xml:"error,omitempty"`
	Skipped    *junitSkipped `xml:"skipped,omitempty"`
	Properties junitProps    `xml:"properties"`
	SystemOut  string        `xml:"system-out,omitempty"`
}

type junitProblem struct {
	Type    string `xml:"type,attr"`
	Message string `xml:"message,attr"`
	Text    string `xml:",chardata"`
}

type junitSkipped struct {
	Message string `xml:"message,attr"`
}

type junitProps struct {
	Items []junitProp `xml:"property"`
}

type junitProp struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

// RenderJUnit renders the record as JUnit XML. Flaky tests are failures (never a plain pass), infrastructure
// failures are errors, and a skipped test stays skipped and carries its required-assertion count: a skip is
// never coverage. Tests keep the run's order; suites follow the first appearance of each target.
func RenderJUnit(rec *Record) ([]byte, error) {
	all := junitSuites{Name: "fahis"}
	index := map[string]int{}
	for _, t := range rec.Tests {
		key := t.Target
		if key == "" {
			key = "unassigned"
		}
		i, ok := index[key]
		if !ok {
			i = len(all.Suites)
			index[key] = i
			all.Suites = append(all.Suites, junitSuite{Name: key, Cases: []junitCase{}})
		}
		c := junitCaseOf(t)
		s := &all.Suites[i]
		s.Cases = append(s.Cases, c)
		s.Tests++
		switch {
		case c.Failure != nil:
			s.Failures++
		case c.Error != nil:
			s.Errors++
		case c.Skipped != nil:
			s.Skipped++
		}
	}
	for i := range all.Suites {
		s := &all.Suites[i]
		all.Tests += s.Tests
		all.Failures += s.Failures
		all.Errors += s.Errors
		all.Skipped += s.Skipped
	}
	all.Time = seconds(rec.DurationMs)
	for i := range all.Suites {
		all.Suites[i].Time = seconds(suiteMs(rec, all.Suites[i].Name))
	}
	out, err := xml.MarshalIndent(all, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

func suiteMs(rec *Record, name string) int64 {
	var ms int64
	for _, t := range rec.Tests {
		key := t.Target
		if key == "" {
			key = "unassigned"
		}
		if key == name {
			ms += testMs(t)
		}
	}
	return ms
}

func testMs(t Test) int64 {
	var ms int64
	for _, a := range t.Attempts {
		ms += a.DurationMs
	}
	return ms
}

func seconds(ms int64) string { return strconv.FormatFloat(float64(ms)/1000, 'f', 3, 64) }

func className(p string) string {
	p = path.Clean(strings.ReplaceAll(p, "\\", "/"))
	for _, ext := range []string{".fahis.yaml", ".fahis.yml", ".yaml", ".yml"} {
		if strings.HasSuffix(p, ext) {
			p = strings.TrimSuffix(p, ext)
			break
		}
	}
	return strings.ReplaceAll(strings.Trim(p, "/"), "/", ".")
}

func junitCaseOf(t Test) junitCase {
	ms := testMs(t)
	c := junitCase{ClassName: className(t.Path), Name: t.Name, Time: seconds(ms)}
	props := []junitProp{
		{"fahis.result", string(t.Result)},
		{"fahis.attempts", strconv.Itoa(len(t.Attempts))},
		{"fahis.requiredAssertionsExecuted", strconv.Itoa(t.RequiredAssertionsExecuted)},
	}
	if t.CleanupError != "" {
		props = append(props, junitProp{"fahis.cleanupError", t.CleanupError})
	}
	if x := t.Expectation; x != nil && x.Matched {
		props = append(props,
			junitProp{"fahis.expected.step", x.Step}, junitProp{"fahis.expected.errorCode", x.ErrorCode},
			junitProp{"fahis.actual.step", x.ActualStep}, junitProp{"fahis.actual.errorCode", x.ActualCode},
			junitProp{"fahis.actual.message", x.ActualMessage})
	}
	c.Properties = junitProps{Items: props}
	code, msg := failingStep(t)
	warns := warningText(t)
	if t.Result == runner.Passed || t.Result == runner.Skipped {
		c.SystemOut = expectedCounts(t) + warns
	}
	switch t.Result {
	case runner.Failed:
		if code == "" {
			code = "FAILED"
		}
		c.Failure = &junitProblem{Type: code, Message: msg, Text: detail(t) + warns}
	case runner.Flaky:
		c.Failure = &junitProblem{Type: "FLAKY", Message: fmt.Sprintf("passed only after %d attempts: %s", len(t.Attempts), msg), Text: detail(t) + warns}
	case runner.InfrastructureError:
		if code == "" {
			code = "INFRASTRUCTURE_ERROR"
		}
		c.Error = &junitProblem{Type: code, Message: msg, Text: detail(t) + warns}
	case runner.Skipped:
		m := "optional step unsupported"
		if len(t.Attempts) == 0 {
			m = "test not run"
		}
		c.Skipped = &junitSkipped{Message: m}
	}
	return c
}

// failingStep returns the code and message of the first failed step of the first attempt that did not pass.
func failingStep(t Test) (code, msg string) {
	for _, a := range t.Attempts {
		if a.Result == runner.Passed {
			continue
		}
		for _, s := range a.Steps {
			if s.Status == runner.StepFailed {
				return s.ErrorCode, "step " + s.ID + ": " + s.Message
			}
		}
		return a.ErrorCode, "attempt " + strconv.Itoa(a.Number) + " " + string(a.Result)
	}
	return "", ""
}

// warningText lists the warnings of every step of every attempt, one "warning: step <id>: <text>" line each.
func warningText(t Test) string {
	var b strings.Builder
	for _, a := range t.Attempts {
		for _, s := range a.Steps {
			for _, w := range s.Warnings {
				fmt.Fprintf(&b, "warning: step %s: %s\n", s.ID, w)
			}
		}
	}
	return b.String()
}

// expectedCounts is one line of sent-key counts for each attempt that failed as expected. Such a test passes, so
// detail does not show them.
func expectedCounts(t Test) string {
	if t.Expectation == nil || !t.Expectation.Matched {
		return ""
	}
	var b strings.Builder
	for _, a := range t.Attempts {
		if a.Evidence != nil {
			fmt.Fprintf(&b, "attempt %d: %s\n", a.Number, evidenceCountLine(a.Evidence))
		}
	}
	return b.String()
}

// detail lists every failed step of every attempt that did not pass.
func detail(t Test) string {
	var b strings.Builder
	for _, a := range t.Attempts {
		if a.Result == runner.Passed {
			continue
		}
		fmt.Fprintf(&b, "attempt %d: %s %s\n", a.Number, a.Result, a.ErrorCode)
		for _, s := range a.Steps {
			if s.Status == runner.StepFailed {
				fmt.Fprintf(&b, "  step %s (%s): %s %s outcome=%s\n", s.ID, s.Op, s.ErrorCode, s.Message, s.Outcome)
				if a.Evidence != nil && a.Evidence.StepID == s.ID {
					fmt.Fprintf(&b, "    %s\n", evidenceCountLine(a.Evidence))
				}
				for _, l := range EvidenceLines(s) {
					fmt.Fprintf(&b, "    %s\n", l)
				}
				for _, l := range measureDetail(s) {
					fmt.Fprintf(&b, "    %s\n", l)
				}
				if a, ok := FailureShot(t, s.ID); ok {
					fmt.Fprintf(&b, "    screenshot: %s\n", a.Path)
				}
			}
		}
	}
	return b.String()
}

// evidenceCountLine is the one English line JUnit shows for the sent-key evidence before a failed step.
func evidenceCountLine(ev *runner.Evidence) string {
	if ev.Console == nil {
		return legacyEvidenceCountLine(ev)
	}
	var parts []string
	if k := evidenceKeysLine(ev); k != "" {
		parts = append(parts, k)
	}
	if c := evidenceConsoleLine(ev); c != "" {
		parts = append(parts, c)
	}
	if len(parts) == 0 {
		return ""
	}
	return "before the failure: " + strings.Join(parts, ", ")
}

func legacyEvidenceCountLine(ev *runner.Evidence) string {
	if ev.Keys == "unavailable" {
		return "before the failure: sent keys not available on a worker target"
	}
	if ev.Counts.Keys == 0 && ev.Counts.NotConfirmed == 0 {
		return "before the failure: no press_dpad or press_key sent"
	}
	noun := "keys"
	if ev.Counts.Keys == 1 {
		noun = "key"
	}
	s := fmt.Sprintf("before the failure: %d %s sent", ev.Counts.Keys, noun)
	if ev.Counts.NotConfirmed > 0 {
		s += fmt.Sprintf(", %d not confirmed", ev.Counts.NotConfirmed)
	}
	return s
}

func evidenceKeysLine(ev *runner.Evidence) string {
	switch ev.Keys {
	case "off":
		return ""
	case "unavailable":
		return "sent keys not available on a worker target"
	}
	if ev.Counts.Keys == 0 && ev.Counts.NotConfirmed == 0 {
		return "no press_dpad or press_key sent"
	}
	noun := "keys"
	if ev.Counts.Keys == 1 {
		noun = "key"
	}
	s := fmt.Sprintf("%d %s sent", ev.Counts.Keys, noun)
	if ev.Counts.NotConfirmed > 0 {
		s += fmt.Sprintf(", %d not confirmed", ev.Counts.NotConfirmed)
	}
	return s
}

func evidenceConsoleLine(ev *runner.Evidence) string {
	switch ev.Console.Status {
	case "read":
		noun := "page errors"
		if ev.Counts.PageErrors == 1 {
			noun = "page error"
		}
		return fmt.Sprintf("%d %s", ev.Counts.PageErrors, noun)
	case "failed":
		return "console not read"
	case "unsupported":
		return "console not recorded on this target"
	}
	return ""
}

// measureDetail lists what a failed measure_response or measure_layers step ran in: the slowdown, when it was asked
// for (only the asked rate before it was measured), and the browser.
func measureDetail(s Step) []string {
	var out []string
	browser := ""
	if r := s.Response; r != nil {
		browser = r.Browser
		if c := r.CPUSlowdown; c.Asked > 1 {
			if c.Measured == 0 {
				out = append(out, fmt.Sprintf("cpu slowdown: asked %dx", c.Asked))
			} else {
				out = append(out, fmt.Sprintf("cpu slowdown: asked %dx, measured %.1fx", c.Asked, c.Measured))
			}
		}
	}
	if l := s.Layers; l != nil {
		browser = l.Browser
	}
	if browser != "" {
		out = append(out, "browser: "+browser)
	}
	return out
}
