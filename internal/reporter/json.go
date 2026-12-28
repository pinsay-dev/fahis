// Package reporter renders a finished run as the canonical JSON run record and as JUnit XML (SPEC §17.5, §18).
package reporter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/orchestrator"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// SchemaVersion is the version of the run record.
const SchemaVersion = 1

// Record is the canonical machine result of one run. Field order is the serialization order.
type Record struct {
	SchemaVersion int                   `json:"schemaVersion"`
	RunID         string                `json:"runId"`
	FahisVersion  string                `json:"fahisVersion"`
	StartedAt     time.Time             `json:"startedAt"`
	DurationMs    int64                 `json:"durationMs"`
	ExitCode      int                   `json:"exitCode"`
	Privacy       runner.Privacy        `json:"privacy"`
	Summary       Summary               `json:"summary"`
	Tests         []Test                `json:"tests"`
	Scheduling    *orchestrator.Summary `json:"scheduling,omitempty"`
}

// Summary counts tests by result.
type Summary struct {
	Total               int `json:"total"`
	Passed              int `json:"passed"`
	Failed              int `json:"failed"`
	Flaky               int `json:"flaky"`
	Skipped             int `json:"skipped"`
	InfrastructureError int `json:"infrastructureError"`
}

// Device identifies the device of a test.
type Device struct {
	Serial string `json:"serial,omitempty"`
	OS     string `json:"os,omitempty"`
	Model  string `json:"model,omitempty"`
	Mode   string `json:"mode,omitempty"`   // tizen: "devtools" (a browser) or "sdb" (a TV)
	Engine string `json:"engine,omitempty"` // the web engine driven, e.g. "Chrome/63.0.3239.0"

	Name         string `json:"name,omitempty"`
	Provider     string `json:"provider,omitempty"`
	SessionID    string `json:"sessionId,omitempty"`
	DashboardURL string `json:"dashboardUrl,omitempty"`
}

// App identifies the app under test.
type App struct {
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
}

// Repair is the selector repair status; Phase 3 fills it.
type Repair struct {
	Status    string `json:"status"`
	StepID    string `json:"stepId,omitempty"`
	StateFile string `json:"stateFile,omitempty"`
}

// Test is one test on one target.
type Test struct {
	Path                       string              `json:"path"`
	Name                       string              `json:"name"`
	SHA256                     string              `json:"sha256"`
	Target                     string              `json:"target,omitempty"`
	Platform                   string              `json:"platform,omitempty"`
	Device                     *Device             `json:"device,omitempty"`
	App                        App                 `json:"app"`
	Result                     runner.Result       `json:"result"`
	ExitCode                   int                 `json:"exitCode"`
	RequiredAssertionsExecuted int                 `json:"requiredAssertionsExecuted"`
	Capabilities               []string            `json:"capabilities"`
	CleanupError               string              `json:"cleanupError,omitempty"`
	Attempts                   []Attempt           `json:"attempts"`
	Repair                     Repair              `json:"repair"`
	Artifacts                  []runner.Artifact   `json:"artifacts"`
	Expectation                *runner.Expectation `json:"expectation,omitempty"`
}

// Attempt is one execution of a test.
type Attempt struct {
	Number     int              `json:"number"`
	Result     runner.Result    `json:"result"`
	ErrorCode  string           `json:"errorCode,omitempty"`
	StartedAt  time.Time        `json:"startedAt"`
	DurationMs int64            `json:"durationMs"`
	Steps      []Step           `json:"steps"`
	Warnings   []string         `json:"warnings,omitempty"`
	Evidence   *runner.Evidence `json:"evidence,omitempty"`
}

// Step is one step of an attempt. Outcome is the dispatch certainty (confirmed, failed, unknown, not_started).
type Step struct {
	ID         string           `json:"id"`
	Op         string           `json:"op"`
	Status     string           `json:"status"`
	ErrorCode  string           `json:"errorCode,omitempty"`
	Message    string           `json:"message,omitempty"`
	Outcome    string           `json:"outcome,omitempty"`
	DurationMs int64            `json:"durationMs"`
	Check      *assertion.Check `json:"check,omitempty"`
	Cleanup    bool             `json:"cleanup,omitempty"`
	// Control flow: why a step was skipped, a repeat's passes and stop reason, copy_text's captured value.
	Reason     string `json:"reason,omitempty"`
	Iterations int    `json:"iterations,omitempty"`
	StopReason string `json:"stopReason,omitempty"`
	Value      string `json:"value,omitempty"`
	// Failure evidence: what the step expected, what was there, the check's detail lines.
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
	Detail   string `json:"detail,omitempty"`
	// Warnings the driver reported for the step (for example a permission that was skipped).
	Warnings []string `json:"warnings,omitempty"`
	// What a measure_response or measure_layers step measured.
	Response *runner.ResponseResult `json:"response,omitempty"`
	Layers   *runner.LayersResult   `json:"layers,omitempty"`
}

// ScrubPolicy is the secret-value policy BuildRecord scrubs texts with; the CLI uses it for the healing state.
func ScrubPolicy(r *runner.RunResult) redact.Policy {
	return redact.Policy{SecretValues: r.SecretValues}
}

// BuildRecord converts a run result into the canonical record, scrubbing the run's secret values from every text.
func BuildRecord(r *runner.RunResult) *Record {
	pol := ScrubPolicy(r)
	scrub := func(s string) string { return redact.Text(s, pol) }
	rec := &Record{
		SchemaVersion: SchemaVersion, RunID: r.RunID, FahisVersion: r.FahisVersion, StartedAt: r.Started.UTC(),
		DurationMs: r.DurationMs, ExitCode: r.ExitCode, Privacy: r.Privacy, Tests: []Test{}, Scheduling: r.Scheduling,
	}
	for _, t := range r.Tests {
		rt := Test{
			Path: t.Path, Name: scrub(t.Name), SHA256: t.SHA256, Target: t.Target, Platform: string(t.Platform),
			App: App{ID: t.AppID}, Result: t.Result, ExitCode: t.ExitCode,
			RequiredAssertionsExecuted: t.RequiredAssertionsExecuted,
			Capabilities:               sortedCopy(t.Capabilities), CleanupError: scrub(t.CleanupError),
			Attempts: []Attempt{}, Repair: Repair{Status: "none"}, Artifacts: []runner.Artifact{},
		}
		if t.Repair != nil {
			rt.Repair = Repair{Status: t.Repair.Status, StepID: t.Repair.StepID, StateFile: t.Repair.StateFile}
		}
		if t.Device != nil {
			rt.Device = &Device{Serial: t.Device.Serial, OS: t.Device.OS, Model: t.Device.Model, Mode: t.Device.Mode, Engine: scrub(t.Device.Engine), Name: t.Device.Name,
				Provider: t.Device.Provider, SessionID: t.Device.SessionID, DashboardURL: t.Device.DashboardURL}
		}
		rt.Artifacts = append(rt.Artifacts, t.Artifacts...)
		if t.Expectation != nil {
			x := *t.Expectation
			x.ActualMessage, x.MessageContains = scrub(x.ActualMessage), scrub(x.MessageContains)
			rt.Expectation = &x
		}
		for _, a := range t.Attempts {
			ra := Attempt{Number: a.Number, Result: a.Result, ErrorCode: a.ErrorCode, StartedAt: a.Started.UTC(),
				DurationMs: a.DurationMs, Warnings: scrubAll(a.Warnings, scrub), Steps: []Step{},
				Evidence: copyEvidence(a.Evidence, scrub)}
			for _, s := range a.Steps {
				check := s.Check
				if check != nil {
					c := *check
					c.Observed, c.Detail = scrub(c.Observed), scrub(c.Detail)
					check = &c
				}
				ra.Steps = append(ra.Steps, Step{ID: s.ID, Op: s.Op, Status: s.Status, ErrorCode: s.ErrorCode,
					Message: scrub(s.Message), Outcome: s.Outcome, DurationMs: s.DurationMs, Check: check, Cleanup: s.Cleanup,
					Reason: s.Reason, Iterations: s.Iterations, StopReason: s.StopReason, Value: scrub(s.Value),
					Expected: scrub(s.Expected), Actual: scrub(s.Actual), Detail: scrub(s.Detail),
					Warnings: scrubAll(s.Warnings, scrub), Response: copyResponse(s.Response, scrub), Layers: copyLayers(s.Layers, scrub)})
			}
			rt.Attempts = append(rt.Attempts, ra)
		}
		rec.Tests = append(rec.Tests, rt)
		rec.Summary.Total++
		switch t.Result {
		case runner.Passed:
			rec.Summary.Passed++
		case runner.Failed:
			rec.Summary.Failed++
		case runner.Flaky:
			rec.Summary.Flaky++
		case runner.Skipped:
			rec.Summary.Skipped++
		case runner.InfrastructureError:
			rec.Summary.InfrastructureError++
		}
	}
	return rec
}

// copyEvidence copies the sent-key evidence deeply and scrubs the key names. Step ids stay as they are in Step.ID, so the reports find the failed step.
func copyEvidence(in *runner.Evidence, scrub func(string) string) *runner.Evidence {
	if in == nil {
		return nil
	}
	out := *in
	if in.Cut != nil {
		c := *in.Cut
		out.Cut = &c
	}
	if in.Console != nil {
		c := *in.Console
		out.Console = &c
	}
	if in.Rows != nil {
		out.Rows = make([]runner.EvidenceRow, len(in.Rows))
		for i, r := range in.Rows {
			nr := r
			nr.Key = scrub(r.Key)
			nr.Keys = scrubAll(r.Keys, scrub)
			nr.Text = scrub(r.Text)
			nr.Places = scrubAll(r.Places, scrub)
			if r.Confirmed != nil {
				v := *r.Confirmed
				nr.Confirmed = &v
			}
			if r.ReplyMs != nil {
				v := *r.ReplyMs
				nr.ReplyMs = &v
			}
			if r.LastAt != nil {
				v := *r.LastAt
				nr.LastAt = &v
			}
			if r.LastBeforeMs != nil {
				v := *r.LastBeforeMs
				nr.LastBeforeMs = &v
			}
			out.Rows[i] = nr
		}
	}
	return &out
}

// copyResponse copies a measure_response result deeply and scrubs the texts that name the page: the browser and
// the watched element.
func copyResponse(in *runner.ResponseResult, scrub func(string) string) *runner.ResponseResult {
	if in == nil {
		return nil
	}
	out := *in
	out.Browser, out.In = scrub(in.Browser), scrub(in.In)
	if in.Rounds != nil {
		out.Rounds = make([]runner.RoundResult, len(in.Rounds))
		for i, r := range in.Rounds {
			if r.Keys == nil {
				continue
			}
			out.Rounds[i].Keys = make([]runner.KeyResult, len(r.Keys))
			for j, k := range r.Keys {
				k.MedianMs, k.FastestMs, k.SlowestMs = copyFloat(k.MedianMs), copyFloat(k.FastestMs), copyFloat(k.SlowestMs)
				k.P10Ms, k.P90Ms = copyFloat(k.P10Ms), copyFloat(k.P90Ms)
				out.Rounds[i].Keys[j] = k
			}
		}
	}
	return &out
}

func copyFloat(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// copyLayers copies a measure_layers result deeply and scrubs the browser, and the reasons and element
// names of the layers.
func copyLayers(in *runner.LayersResult, scrub func(string) string) *runner.LayersResult {
	if in == nil {
		return nil
	}
	out := *in
	out.Browser = scrub(in.Browser)
	if in.Largest != nil {
		out.Largest = make([]runner.LayerResult, len(in.Largest))
		for i, l := range in.Largest {
			if len(l.Reasons) > 0 {
				l.Reasons = scrubAll(l.Reasons, scrub)
			}
			l.Tag, l.ID = scrub(l.Tag), scrub(l.ID)
			l.Classes = scrubAll(l.Classes, scrub)
			out.Largest[i] = l
		}
	}
	return &out
}

func scrubAll(in []string, scrub func(string) string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = scrub(s)
	}
	return out
}

func sortedCopy(in []string) []string {
	out := append([]string{}, in...)
	slices.Sort(out)
	return out
}

// MarshalCanonical renders the record canonically: fixed field order, two-space indent, LF, trailing newline.
func (r *Record) MarshalCanonical() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// maxRecordBytes bounds a run record read from disk.
const maxRecordBytes = 64 << 20

// ParseRecord reads a run record of at most 64 MiB, strictly: duplicate or case-confusable members, unknown
// fields and trailing data are INVALID_INPUT; a longer input is RESOURCE_LIMIT. Other schema versions are refused.
func ParseRecord(rd io.Reader) (*Record, error) {
	data, err := io.ReadAll(io.LimitReader(rd, maxRecordBytes+1))
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "read run record", err)
	}
	if len(data) > maxRecordBytes {
		return nil, errcode.New(errcode.ResourceLimit, "run record exceeds 64 MiB")
	}
	var r Record
	if err := strictjson.Decode(data, &r, strictjson.Options{MaxBytes: maxRecordBytes}); err != nil {
		return nil, err
	}
	if r.SchemaVersion != SchemaVersion {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported run record schemaVersion %d", r.SchemaVersion))
	}
	return &r, nil
}
