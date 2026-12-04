// Package testspec parses, validates and expands Fahis YAML tests (SPEC §11): a strict YAML reader that produces
// one canonical in-memory form (Test) shared by the compiler, the runner and the MCP tools.
package testspec

import (
	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// Status is a test's lifecycle state.
type Status string

// Statuses.
const (
	StatusDraft     Status = "draft"
	StatusValidated Status = "validated"
)

// Setup reset modes.
const (
	ResetNone      = "none"
	ResetClearData = "clear_data"
)

// Defaults holds timing and matching defaults (SPEC §11.1). The timings are never zero after Parse; Match is ""
// when the file omits defaults.match, until ApplyProjectMatch fills it from the project's textMatch.
type Defaults struct {
	ActionTimeoutMs int
	WaitTimeoutMs   int
	PollMs          int
	Match           arabic.Profile
}

// Setup holds the app reset and launch rules.
type Setup struct {
	Reset  string // ResetNone (default) | ResetClearData
	Launch bool   // default true
}

// Step is one test step. Action.Op is set from the step's action key; Text and selector strings still contain
// ${...} placeholders and appId may be "$app": Expand resolves them.
type Step struct {
	ID          string
	Description string
	Platforms   []driver.Platform // nil = all declared platforms
	Optional    bool
	Action      action.Action
	Secret      string // fill.secret name, "" otherwise; declared in Test.Secrets
}

// Fingerprint is the §12.4 evidence the compiler records for a step.
type Fingerprint struct {
	ResourceID      string     `json:"resourceId,omitempty"`
	AccessibilityID string     `json:"accessibilityId,omitempty"`
	Role            string     `json:"role,omitempty"`
	Text            string     `json:"text,omitempty"` // never for sensitive elements
	Match           string     `json:"match,omitempty"`
	Ancestors       []string   `json:"ancestors,omitempty"`
	Order           int        `json:"order"`
	Bounds          [4]float64 `json:"bounds"` // normalized 0..1 left, top, right, bottom
	Build           string     `json:"build,omitempty"`
	Redacted        bool       `json:"redacted,omitempty"`
}

// Test is the canonical form of a .fahis.yaml file.
type Test struct {
	SchemaVersion int
	Name          string
	Status        Status
	Tags          []string
	Platforms     []driver.Platform
	App           map[driver.Platform]string
	Requires      []driver.CapabilityName
	Variables     map[string]string
	Secrets       map[string]string // secret name -> environment variable name
	Defaults      Defaults
	Setup         Setup
	Steps         []Step
	Finally       []Step // only terminate and press_dpad
	Fingerprints  map[string]Fingerprint

	// Dir is the folder of the test file (absolute), set by the loaders that read a test from a path; add_media
	// files are relative to it. Empty for a test parsed from bytes.
	Dir string
}

// Defaults applied when a file omits them (SPEC §11.1).
const (
	DefaultActionTimeoutMs = 10000
	DefaultWaitTimeoutMs   = 10000
	DefaultPollMs          = 200
)

// fileV1 mirrors the §11.1 top-level shape for strict decoding.
type fileV1 struct {
	SchemaVersion *int                   `json:"schemaVersion"`
	Name          *string                `json:"name"`
	Status        string                 `json:"status"`
	Tags          []string               `json:"tags"`
	Platforms     []string               `json:"platforms"`
	App           map[string]string      `json:"app"`
	Requires      []string               `json:"requires"`
	Variables     map[string]string      `json:"variables"`
	Secrets       map[string]string      `json:"secrets"`
	Defaults      *defaultsV1            `json:"defaults"`
	Setup         *setupV1               `json:"setup"`
	Steps         []stepV1               `json:"steps"`
	Finally       []stepV1               `json:"finally"`
	Fingerprints  map[string]Fingerprint `json:"fingerprints"`
}

type defaultsV1 struct {
	ActionTimeoutMs *int   `json:"actionTimeoutMs"`
	WaitTimeoutMs   *int   `json:"waitTimeoutMs"`
	PollMs          *int   `json:"pollMs"`
	Match           string `json:"match"`
}

type setupV1 struct {
	Reset  string `json:"reset"`
	Launch *bool  `json:"launch"`
}

// stepV1 is one step: common fields plus one pointer per action key.
type stepV1 struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Platforms   []string `json:"platforms"`
	Optional    bool     `json:"optional"`

	Tap       *bodyV1 `json:"tap"`
	LongPress *bodyV1 `json:"long_press"`
	Fill      *bodyV1 `json:"fill"`
	Swipe     *bodyV1 `json:"swipe"`
	Navigate  *bodyV1 `json:"navigate"`
	PressDPad *bodyV1 `json:"press_dpad"`
	Launch    *bodyV1 `json:"launch"`
	Terminate *bodyV1 `json:"terminate"`
	Wait      *bodyV1 `json:"wait"`
	Assert    *bodyV1 `json:"assert"`

	OpenLink   *bodyV1 `json:"open_link"`
	PressKey   *bodyV1 `json:"press_key"`
	EraseText  *bodyV1 `json:"erase_text"`
	ClearState *bodyV1 `json:"clear_state"`
	AddMedia   *bodyV1 `json:"add_media"`
}

// bodyV1 is an action body: the action.Action members minus op and secretEnv, plus secret.
type bodyV1 struct {
	Target       *action.Target    `json:"target"`
	Text         *string           `json:"text"`
	Secret       string            `json:"secret"`
	Replace      *bool             `json:"replace"`
	InputMode    string            `json:"inputMode"`
	DurationMs   *int              `json:"durationMs"`
	Distance     *float64          `json:"distance"`
	Direction    string            `json:"direction"`
	ForwardSwipe string            `json:"forwardSwipe"`
	Key          string            `json:"key"`
	Repeat       *int              `json:"repeat"`
	AppID        string            `json:"appId"`
	Predicate    *action.Predicate `json:"predicate"`
	TimeoutMs    *int              `json:"timeoutMs"`
	PollMs       *int              `json:"pollMs"`
	StableForMs  *int              `json:"stableForMs"`
	URL          string            `json:"url"`
	Chars        *int              `json:"chars"`
	Files        []string          `json:"files"`
	Permissions  map[string]string `json:"permissions"`
	ClearState   *bool             `json:"clearState"`
}

// actions lists the step's action bodies, set or not, in a fixed order.
func (s *stepV1) actions() []struct {
	op   string
	body *bodyV1
} {
	return []struct {
		op   string
		body *bodyV1
	}{
		{action.OpTap, s.Tap}, {action.OpLongPress, s.LongPress}, {action.OpFill, s.Fill},
		{action.OpSwipe, s.Swipe}, {action.OpNavigate, s.Navigate}, {action.OpPressDPad, s.PressDPad},
		{action.OpLaunch, s.Launch}, {action.OpTerminate, s.Terminate}, {action.OpWait, s.Wait},
		{action.OpAssert, s.Assert}, {action.OpOpenLink, s.OpenLink}, {action.OpPressKey, s.PressKey},
		{action.OpEraseText, s.EraseText}, {action.OpClearState, s.ClearState}, {action.OpAddMedia, s.AddMedia},
	}
}

// ApplyProjectMatch gives a test that omits defaults.match the project's profile p: it sets Defaults.Match and
// fills every omitted match profile of every step and cleanup step. A test with its own defaults.match is left
// unchanged.
func (t *Test) ApplyProjectMatch(p arabic.Profile) {
	if t.Defaults.Match != "" {
		return
	}
	t.Defaults.Match = p
	for i := range t.Steps {
		t.Steps[i].Action.InheritMatch(p)
	}
	for i := range t.Finally {
		t.Finally[i].Action.InheritMatch(p)
	}
}
