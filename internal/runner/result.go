package runner

import (
	"time"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/healer"
	"github.com/pinsay-dev/fahis/internal/orchestrator"
)

// Result is the outcome of an attempt or a test (SPEC §12.3).
type Result string

// Results.
const (
	Passed              Result = "passed"
	Failed              Result = "failed"
	Skipped             Result = "skipped"
	Flaky               Result = "flaky"
	InfrastructureError Result = "infrastructure_error"
)

// Step statuses.
const (
	StepPassed  = "passed"
	StepFailed  = "failed"
	StepSkipped = "skipped"
	StepNotRun  = "not_run"
)

// codeCancelled is the error code recorded for an attempt stopped by cancellation (SIGINT): none, the catalog has
// no such code.
const codeCancelled = ""

// StepResult is what one step did. Outcome is the mutation outcome of a dispatched action (confirmed, failed,
// unknown) or not_started; it is empty for waits and assertions.
type StepResult struct {
	ID         string           `json:"id"`
	Op         string           `json:"op"`
	Status     string           `json:"status"`
	ErrorCode  string           `json:"errorCode,omitempty"`
	Message    string           `json:"message,omitempty"`
	Outcome    string           `json:"outcome,omitempty"`
	DurationMs int64            `json:"durationMs"`
	Check      *assertion.Check `json:"check,omitempty"`
	Cleanup    bool             `json:"cleanup,omitempty"`
	Warnings   []string         `json:"warnings,omitempty"`
	// Control flow (T307): Reason is why a step was skipped (when_false, absent); Iterations and StopReason
	// describe a repeat (StopReason while_false | times); Value is what copy_text captured.
	Reason     string `json:"reason,omitempty"`
	Iterations int    `json:"iterations,omitempty"`
	StopReason string `json:"stopReason,omitempty"`
	Value      string `json:"value,omitempty"`
	// Failure evidence (T313): what the step expected, what was there, and the check's detail lines.
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
	Detail   string `json:"detail,omitempty"`
	// Response is what a measure_response step measured (set on failures too).
	Response *ResponseResult `json:"response,omitempty"`
	// Layers is what a measure_layers step read.
	Layers *LayersResult `json:"layers,omitempty"`
}

// Attempt is one execution of a test, setup to cleanup.
type Attempt struct {
	Number     int          `json:"number"`
	Result     Result       `json:"result"`
	Steps      []StepResult `json:"steps"`
	ErrorCode  string       `json:"errorCode,omitempty"`
	Started    time.Time    `json:"started"`
	DurationMs int64        `json:"durationMs"`
	// Warnings are what the session noted while opening (target.Opened.Warnings), e.g. a replaced automation
	// helper or an unavailable IME.
	Warnings []string `json:"warnings,omitempty"`
	// Evidence is what Fahis did up to a failed step (privacy.failureKeys on); nil otherwise.
	Evidence *Evidence `json:"evidence,omitempty"`
}

// TestResult is one test on one target.
type TestResult struct {
	Path                       string          `json:"path"`
	Name                       string          `json:"name"`
	SHA256                     string          `json:"sha256"`
	Target                     string          `json:"target,omitempty"`
	Platform                   driver.Platform `json:"platform,omitempty"`
	AppID                      string          `json:"appId,omitempty"`
	Result                     Result          `json:"result"`
	Attempts                   []Attempt       `json:"attempts"`
	RequiredAssertionsExecuted int             `json:"requiredAssertionsExecuted"`
	CleanupError               string          `json:"cleanupError,omitempty"`
	Capabilities               []string        `json:"capabilities,omitempty"`
	Device                     *Device         `json:"device,omitempty"`
	Artifacts                  []Artifact      `json:"artifacts,omitempty"`
	ExitCode                   int             `json:"exitCode"`
	Expectation                *Expectation    `json:"expectation,omitempty"`
	Repair                     *RepairRef      `json:"repair,omitempty"`
	HealState                  *healer.State   `json:"-"` // written by the CLI to Repair.StateFile
}

// RepairRef points at the recorded failure state of a test's final attempt (SPEC §12.5: proposal only).
type RepairRef struct {
	Status    string `json:"status"` // "available"
	StepID    string `json:"stepId"`
	StateFile string `json:"stateFile"` // "healing/<test index>.json", relative to the run directory
}

// Device identifies the device a test ran on; fields the target cannot report stay empty.
type Device struct {
	Serial string `json:"serial,omitempty"`
	OS     string `json:"os,omitempty"`
	Model  string `json:"model,omitempty"`
	Mode   string `json:"mode,omitempty"`   // tizen: "devtools" (a browser) or "sdb" (a TV); "" elsewhere
	Engine string `json:"engine,omitempty"` // the web engine driven, e.g. a DevTools Browser string "Chrome/63.0.3239.0"

	Name         string `json:"name,omitempty"`         // cloud catalog name, e.g. "Galaxy S23"
	Provider     string `json:"provider,omitempty"`     // "testingbot"; "" for local and worker devices
	SessionID    string `json:"sessionId,omitempty"`    // the provider's session id
	DashboardURL string `json:"dashboardUrl,omitempty"` // the provider's page for the session
}

// Artifact is a stored file of a test (screenshot, video, ...), identified by hash.
type Artifact struct {
	ArtifactID string `json:"artifactId"`
	MimeType   string `json:"mimeType"`
	SHA256     string `json:"sha256"`
	Size       int64  `json:"size"`
	Kind       string `json:"kind,omitempty"` // "baseline_candidate" (T50); "" for older records
	Path       string `json:"path,omitempty"` // slash path relative to the run dir
	StepID     string `json:"stepId,omitempty"`
	Expired    bool   `json:"expired,omitempty"` // set by `fahis report` when the file was pruned
}

// Privacy is the capture policy a run used (SPEC §17.5).
type Privacy struct {
	Screenshots        string `json:"screenshots"`
	FailureScreenshots string `json:"failureScreenshots"`
	Video              bool   `json:"video"`
}

// RunResult is one `fahis run`.
type RunResult struct {
	RunID        string       `json:"runId"`
	Started      time.Time    `json:"started"`
	DurationMs   int64        `json:"durationMs"`
	Tests        []TestResult `json:"tests"`
	ExitCode     int          `json:"exitCode"`
	FahisVersion string       `json:"fahisVersion"`
	Privacy      Privacy      `json:"privacy"`
	// Scheduling is the resource scheduler's plan, decisions and telemetry sources (SPEC §15).
	Scheduling *orchestrator.Summary `json:"scheduling,omitempty"`
	// SecretValues are the values of the allowed secret environment variables; the reporter scrubs them from
	// every text. Never serialized.
	SecretValues []string `json:"-"`
}
