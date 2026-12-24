// Package testspec parses, validates and expands Fahis YAML tests (SPEC §11): a strict YAML reader that produces
// one canonical in-memory form (Test) shared by the compiler, the runner and the MCP tools.
package testspec

import (
	"bytes"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/strictjson"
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
	// ForegroundGuardMs is defaults.foregroundGuardMs: nil = DefaultForegroundGuardMs, 0 = off.
	ForegroundGuardMs *int
}

// Setup holds the app reset and launch rules.
type Setup struct {
	Reset  string // ResetNone (default) | ResetClearData
	Launch bool   // default true
	Locale string // BCP-47 app language set before launch; "" = leave the app's language alone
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

	// Exactly one of Action.Op != "", Block != nil, CopyText != nil, Response != nil, Layers != nil.
	Block           *Block
	CopyText        *CopyText
	Response        *Response
	Layers          *Layers
	SkipIfAbsent    bool
	AbsentTimeoutMs int  // 0 = not set (the runner default is DefaultAbsentTimeoutMs); only with SkipIfAbsent on non-wait steps
	Captures        bool // some string of this step (or its Condition/While) still holds ${capture} after Expand
}

// Block kinds.
const (
	BlockRunFlow = "run_flow"
	BlockRepeat  = "repeat"
)

// Control-flow limits.
const (
	MaxBlockDepth          = 8
	MaxRepeatTimes         = 100
	DefaultAbsentTimeoutMs = 3000
	MaxFlowFiles           = 100
)

// Block is a run_flow or repeat step. Its Steps come from the YAML (inline or the flow file); Expand returns
// them expanded for one platform.
type Block struct {
	Kind     string            // BlockRunFlow | BlockRepeat
	FlowFile string            // run_flow from a file: path relative to Test.Root, for messages; "" for inline
	FlowName string            // the flow file's name field
	When     *Condition        // run_flow only; nil = always
	Times    int               // repeat: 1..100
	While    *action.Predicate // repeat: optional, normalized
	Steps    []Step

	params map[string]string // run_flow file: the call's params as written (expanded by Expand in the caller's scope)
}

// Condition is a run_flow's when. After Expand exactly one of Visible, Absent is set (a platform condition is
// resolved by Expand: the block is dropped when the platform is not listed).
type Condition struct {
	Visible *selector.Selector
	Absent  *selector.Selector

	platforms []driver.Platform // when: {platform: [...]}, resolved by Expand
}

// CopyText is a copy_text step: read the target's text or name into a declared capture.
type CopyText struct {
	Target action.Target // selector only
	From   string        // "text" | "name"
	Into   string        // a declared capture name
}

// Measure step limits.
const (
	DefaultPresses  = 10
	MinPresses      = 5
	MaxPresses      = 50
	MaxResponseKeys = 4
	MaxCPUSlowdown  = 10
	MinLimitMs      = 50
	MaxLimitMs      = 2000
	MaxMaxLayers    = 10000
)

// Response is a measure_response step: the time from a key press to the first change on screen.
type Response struct {
	Keys        []string
	Presses     int                // 5..50
	CPUSlowdown int                // 1..10; 1 = no slowdown
	LimitMs     int                // 0 = no limit
	In          *selector.Selector // nil = the whole page
}

// Layers is a measure_layers step. MaxLayers 0 = no maximum.
type Layers struct{ MaxLayers int }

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

// Expectation declares a negative test (PLAN § F.1). Result is always "failed".
type Expectation struct {
	Result          string // "failed"
	Step            string // "" = any step
	ErrorCode       string // "" = any allowed code
	MessageContains string // "" = any message
}

// ExpectableCodes are the error codes an `expect` block may name: the failures a test or its app causes.
var ExpectableCodes = []string{
	"ELEMENT_NOT_FOUND", "AMBIGUOUS_SELECTOR", "ASSERTION_FAILED", "WAIT_TIMEOUT",
	"PRECONDITION_FAILED", "ACTION_TIMEOUT", "STALE_REFERENCE",
}

// MaxExpectMessageBytes bounds expect.messageContains.
const MaxExpectMessageBytes = 1024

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
	Captures      []string     // declared runtime capture names
	Expect        *Expectation // a negative test (nil = a normal test)

	// Dir is the folder of the test file (absolute), set by the loaders that read a test from a path; add_media
	// files are relative to it. Empty for a test parsed from bytes.
	Dir string
	// Root is the confinement root of flow files (absolute): the project's folder when the loader knows it, else
	// Dir. Empty for a test parsed from bytes.
	Root string
}

// Defaults applied when a file omits them (SPEC §11.1).
const (
	DefaultActionTimeoutMs = 10000
	DefaultWaitTimeoutMs   = 10000
	DefaultPollMs          = 200

	// DefaultForegroundGuardMs is how long a foreign app may be in front before a step fails (T313).
	DefaultForegroundGuardMs = 3000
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
	Captures      []string               `json:"captures"`
	Expect        *struct {
		Result          string `json:"result"`
		Step            string `json:"step"`
		ErrorCode       string `json:"errorCode"`
		MessageContains string `json:"messageContains"`
	} `json:"expect"`
}

type defaultsV1 struct {
	ActionTimeoutMs *int   `json:"actionTimeoutMs"`
	WaitTimeoutMs   *int   `json:"waitTimeoutMs"`
	PollMs          *int   `json:"pollMs"`
	Match           string `json:"match"`

	ForegroundGuardMs *int `json:"foregroundGuardMs"`
}

type setupV1 struct {
	Reset  string `json:"reset"`
	Launch *bool  `json:"launch"`
	Locale string `json:"locale"`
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

	OpenLink     *bodyV1 `json:"open_link"`
	PressKey     *bodyV1 `json:"press_key"`
	HideKeyboard *bodyV1 `json:"hide_keyboard"`
	EraseText    *bodyV1 `json:"erase_text"`
	ClearState   *bodyV1 `json:"clear_state"`
	AddMedia     *bodyV1 `json:"add_media"`

	RunFlow      *runFlowV1  `json:"run_flow"`
	Repeat       *repeatV1   `json:"repeat"`
	CopyText     *copyTextV1 `json:"copy_text"`
	Response     *responseV1 `json:"measure_response"`
	Layers       *layersV1   `json:"measure_layers"`
	SkipIfAbsent bool        `json:"skipIfAbsent"`
	// AbsentTimeoutMs is a pointer so that "written" is known.
	AbsentTimeoutMs *int `json:"absentTimeoutMs"`
}

type runFlowV1 struct {
	File   string            `json:"file"`
	Steps  []stepV1          `json:"steps"`
	Params map[string]string `json:"params"`
	When   *whenV1           `json:"when"`
}

type whenV1 struct {
	Visible  *selector.Selector `json:"visible"`
	Absent   *selector.Selector `json:"absent"`
	Platform []string           `json:"platform"`
}

type repeatV1 struct {
	Times *int              `json:"times"`
	While *action.Predicate `json:"while"`
	Steps []stepV1          `json:"steps"`
}

type copyTextV1 struct {
	Target *action.Target `json:"target"`
	From   string         `json:"from"`
	Into   string         `json:"into"`
}

// The numbers are pointers so that a written 0 is refused and not taken for "absent".
type responseV1 struct {
	Keys        []string           `json:"keys"`
	Presses     *int               `json:"presses"`
	CPUSlowdown *int               `json:"cpuSlowdown"`
	LimitMs     *int               `json:"limitMs"`
	In          *selector.Selector `json:"in"`
}

type layersV1 struct {
	MaxLayers *int `json:"maxLayers"`
}

// flowFileV1 is a *.fahis-flow.yaml file.
type flowFileV1 struct {
	SchemaVersion *int                   `json:"schemaVersion"`
	Kind          string                 `json:"kind"`
	Name          *string                `json:"name"`
	Params        map[string]flowParamV1 `json:"params"`
	Steps         []stepV1               `json:"steps"`
}

type flowParamV1 struct {
	Default *string `json:"default"` // nil = required
}

// bodyV1 is an action body: the action.Action members minus op and secretEnv, plus secret.
type bodyV1 struct {
	Target       *action.Target     `json:"target"`
	Text         *string            `json:"text"`
	Secret       string             `json:"secret"`
	Replace      *bool              `json:"replace"`
	InputMode    string             `json:"inputMode"`
	DurationMs   *int               `json:"durationMs"`
	Distance     *float64           `json:"distance"`
	Direction    string             `json:"direction"`
	ForwardSwipe string             `json:"forwardSwipe"`
	Key          string             `json:"key"`
	Repeat       *int               `json:"repeat"`
	AppID        string             `json:"appId"`
	Predicate    *action.Predicate  `json:"predicate"`
	TimeoutMs    *int               `json:"timeoutMs"`
	PollMs       *int               `json:"pollMs"`
	StableForMs  *int               `json:"stableForMs"`
	URL          string             `json:"url"`
	Chars        *int               `json:"chars"`
	Files        []string           `json:"files"`
	Permissions  map[string]string  `json:"permissions"`
	ClearState   *bool              `json:"clearState"`
	Arguments    map[string]argV1   `json:"arguments"`
	Until        *action.SwipeUntil `json:"until"`
	MaxSwipes    *int               `json:"maxSwipes"`
}

// argV1 is one launch argument in a test file: a string, an integer, a boolean, or {secret: <declared name>}.
type argV1 struct {
	Value  action.LaunchArg
	Secret string
}

func (v *argV1) UnmarshalJSON(b []byte) error {
	t := bytes.TrimSpace(b)
	if len(t) > 0 && t[0] == '{' {
		var o struct {
			Secret string `json:"secret"`
		}
		if err := strictjson.Decode(t, &o, strictjson.Options{}); err != nil || o.Secret == "" {
			return errcode.New(errcode.InvalidInput, "launch argument object must be {secret: <name declared in secrets>}")
		}
		*v = argV1{Secret: o.Secret}
		return nil
	}
	return v.Value.UnmarshalJSON(b)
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
		{action.OpAssert, s.Assert}, {action.OpOpenLink, s.OpenLink}, {action.OpPressKey, s.PressKey}, {action.OpHideKeyboard, s.HideKeyboard},
		{action.OpEraseText, s.EraseText}, {action.OpClearState, s.ClearState}, {action.OpAddMedia, s.AddMedia},
	}
}

// ApplyProjectMatch gives a test that omits defaults.match the project's profile p: it sets Defaults.Match and
// fills every omitted match profile of every step (blocks included: their steps, when selectors and while
// predicates) and cleanup step. A test with its own defaults.match is left unchanged.
func (t *Test) ApplyProjectMatch(p arabic.Profile) {
	if t.Defaults.Match != "" {
		return
	}
	t.Defaults.Match = p
	inheritSteps(t.Steps, p)
	inheritSteps(t.Finally, p)
}

func inheritSteps(list []Step, p arabic.Profile) {
	for i := range list {
		s := &list[i]
		s.Action.InheritMatch(p)
		if s.CopyText != nil {
			a := action.Action{Target: &s.CopyText.Target}
			a.InheritMatch(p)
		}
		if s.Response != nil && s.Response.In != nil {
			a := action.Action{Target: &action.Target{Selector: s.Response.In}}
			a.InheritMatch(p)
		}
		if b := s.Block; b != nil {
			if b.When != nil {
				for _, sel := range []*selector.Selector{b.When.Visible, b.When.Absent} {
					if sel != nil {
						a := action.Action{Target: &action.Target{Selector: sel}}
						a.InheritMatch(p)
					}
				}
			}
			if b.While != nil {
				a := action.Action{Predicate: b.While}
				a.InheritMatch(p)
			}
			inheritSteps(b.Steps, p)
		}
	}
}
