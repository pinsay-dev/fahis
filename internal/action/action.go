// Package action normalizes and resolves schema-1 actions against fresh snapshots (SPEC §9.2, §10.1, §13.4).
package action

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Action operation names (SPEC §9.2, §10.1).
const (
	OpTap       = "tap"
	OpLongPress = "long_press"
	OpFill      = "fill"
	OpSwipe     = "swipe"
	OpNavigate  = "navigate"
	OpPressDPad = "press_dpad"
	OpLaunch    = "launch"
	OpTerminate = "terminate"
	OpWait      = "wait"
	OpAssert    = "assert"

	OpOpenLink     = "open_link"
	OpPressKey     = "press_key"
	OpHideKeyboard = "hide_keyboard"
	OpEraseText    = "erase_text"
	OpClearState   = "clear_state"
	OpAddMedia     = "add_media"
)

// Default parameter values and bounds from SPEC §9.2 and §10.1.
const (
	DefaultLongPressDurationMs = 600
	MinLongPressDurationMs     = 100
	MaxLongPressDurationMs     = 5000

	DefaultSwipeDistance   = 0.6
	MinSwipeDistance       = 0.1
	MaxSwipeDistance       = 0.9
	DefaultSwipeDurationMs = 300
	MinSwipeDurationMs     = 50
	MaxSwipeDurationMs     = 5000

	DefaultMaxSwipes = 10
	MinMaxSwipes     = 1
	MaxMaxSwipes     = 50

	DefaultRepeat = 1
	MinRepeat     = 1
	MaxRepeat     = 20

	MaxFillBytes = 65536
	MaxIDLength  = 256

	MaxURLBytes   = 2048
	MinEraseChars = 1
	MaxEraseChars = 1000
	MaxMediaFiles = 10
	MaxMediaBytes = 50 << 20
)

// pressKeys is the key set of press_key; blockedLinkSchemes are refused by open_link; mediaExtensions are the
// add_media file types (lower case); permissionNames and permissionValues are the launch permissions.
var (
	pressKeys          = []string{"enter", "back", "home", "backspace", "tab", "search"}
	blockedLinkSchemes = []string{"file", "content", "javascript", "intent", "data"}
	mediaExtensions    = []string{".jpg", ".jpeg", ".png", ".gif", ".webp", ".mp4", ".mov"}
	permissionNames    = []string{"location", "camera", "microphone", "photos", "notifications", "contacts", "calendar"}
	permissionValues   = []string{"allow", "deny", "unset"}
)

// Input modes for fill (SPEC §9.2).
const (
	InputModeAuto    = "auto"
	InputModeSetText = "set_text"
	InputModeIME     = "ime"
)

var validSecretEnv = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Target identifies a subject by either a snapshot reference or a selector (SPEC §10.1 Target).
type Target struct {
	Ref      string             `json:"ref,omitempty"`
	Selector *selector.Selector `json:"selector,omitempty"`

	refPresent bool // "ref" was supplied in JSON (even as ""); never serialized
}

// rejectNulls fails with INVALID_INPUT when any member of the JSON object b is null, and returns the member names.
func rejectNulls(what string, b []byte) (map[string]json.RawMessage, error) {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(b, &members); err != nil || members == nil {
		return nil, errcode.New(errcode.InvalidInput, what+" must be a JSON object")
	}
	for name, raw := range members {
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return nil, errcode.New(errcode.InvalidInput, name+" must not be null")
		}
	}
	return members, nil
}

// UnmarshalJSON decodes a target strictly: null members are INVALID_INPUT and a supplied ref is remembered.
func (t *Target) UnmarshalJSON(b []byte) error {
	members, err := rejectNulls("target", b)
	if err != nil {
		return err
	}
	type plain Target // no methods
	var out plain
	if err := strictjson.Decode(b, &out, strictjson.Options{}); err != nil {
		return err
	}
	*t = Target(out)
	_, t.refPresent = members["ref"]
	return nil
}

// MarkPresent records the Go-named JSON members (for example "secretEnv") a decoder other than UnmarshalJSON saw,
// so Normalize rejects unused members even when their value is the zero value.
func (a *Action) MarkPresent(members ...string) {
	for _, m := range members {
		a.present |= actionMembers[m]
	}
}

// Validate checks that t specifies exactly one of ref or selector.
func (t *Target) Validate() error {
	if t == nil {
		return errcode.New(errcode.InvalidInput, "target is required")
	}
	if t.refPresent && t.Ref == "" {
		return errcode.New(errcode.InvalidInput, "ref must not be empty")
	}
	hasRef := t.Ref != ""
	hasSel := t.Selector != nil
	if hasRef == hasSel {
		return errcode.New(errcode.InvalidInput, "target must set exactly one of ref or selector")
	}
	if hasRef {
		if len(t.Ref) > MaxIDLength {
			return errcode.New(errcode.InvalidInput, "target ref exceeds maximum length")
		}
		return nil
	}
	return t.Selector.Validate()
}

// Predicate is the §10.1 Predicate of wait and assert actions: the assertion package's type, so MCP, YAML tests
// and the runner share one closed field matrix.
type Predicate = assertion.Predicate

// Wait bounds (SPEC §10.1 Action, §11.4).
const (
	MaxWaitTimeoutMs = 120000
	MinPollMs        = 50
	MaxPollMs        = 5000
	MaxStableForMs   = 30000
)

// SwipeUntil makes a swipe repeat until Selector is visible (YAML tests only). Fully (default true) also
// requires the element's bounds to lie inside the viewport.
type SwipeUntil struct {
	Selector selector.Selector `json:"selector"`
	Fully    *bool             `json:"fully,omitempty"`
}

// Action is a schema-1 action request (SPEC §10.1 Action).
type Action struct {
	Op           string     `json:"op"`
	Target       *Target    `json:"target,omitempty"`
	Text         *string    `json:"text,omitempty"`
	SecretEnv    string     `json:"secretEnv,omitempty"`
	Replace      *bool      `json:"replace,omitempty"`
	InputMode    string     `json:"inputMode,omitempty"`
	DurationMs   *int       `json:"durationMs,omitempty"`
	Distance     *float64   `json:"distance,omitempty"`
	Direction    string     `json:"direction,omitempty"`
	ForwardSwipe string     `json:"forwardSwipe,omitempty"`
	Key          string     `json:"key,omitempty"`
	Repeat       *int       `json:"repeat,omitempty"`
	AppID        string     `json:"appId,omitempty"`
	Predicate    *Predicate `json:"predicate,omitempty"`
	TimeoutMs    *int       `json:"timeoutMs,omitempty"`
	PollMs       *int       `json:"pollMs,omitempty"`
	StableForMs  *int       `json:"stableForMs,omitempty"`

	URL         string               `json:"url,omitempty"`
	Chars       *int                 `json:"chars,omitempty"`
	Files       []string             `json:"files,omitempty"`
	MediaRoot   string               `json:"-"` // add_media: absolute folder Files are relative to; set by ConfineMedia callers
	Permissions map[string]string    `json:"permissions,omitempty"`
	ClearState  *bool                `json:"clearState,omitempty"`
	Arguments   map[string]LaunchArg `json:"arguments,omitempty"`

	Until     *SwipeUntil `json:"until,omitempty"`
	MaxSwipes *int        `json:"maxSwipes,omitempty"`

	present fieldMask // members supplied in JSON; never serialized
}

// actionMembers maps each optional JSON member of Action to its bit.
var actionMembers = map[string]fieldMask{
	"target": fieldTarget, "text": fieldText, "secretEnv": fieldSecretEnv, "replace": fieldReplace,
	"inputMode": fieldInputMode, "durationMs": fieldDurationMs, "distance": fieldDistance,
	"direction": fieldDirection, "forwardSwipe": fieldForwardSwipe, "key": fieldKey, "repeat": fieldRepeat,
	"appId": fieldAppID, "predicate": fieldPredicate, "timeoutMs": fieldTimeoutMs, "pollMs": fieldPollMs,
	"stableForMs": fieldStableForMs, "url": fieldURL, "chars": fieldChars, "files": fieldFiles,
	"permissions": fieldPermissions, "clearState": fieldClearState, "until": fieldUntil, "maxSwipes": fieldMaxSwipes,
	"arguments": fieldArguments,
}

// UnmarshalJSON decodes an action strictly: null members and unknown members are INVALID_INPUT, and the set of
// supplied members is remembered so Normalize rejects unused ones even when empty.
func (a *Action) UnmarshalJSON(b []byte) error {
	members, err := rejectNulls("action", b)
	if err != nil {
		return err
	}
	var present fieldMask
	for name := range members {
		present |= actionMembers[name]
	}
	type plain Action // no methods
	var out plain
	if err := strictjson.Decode(b, &out, strictjson.Options{}); err != nil {
		return err
	}
	*a = Action(out)
	a.present = present
	return nil
}

// Policy controls which applications and secret environment variables an action may use.
type Policy struct {
	AllowedApps      []string
	AllowedSecretEnv []string
}

// AllowsApp reports whether appID is permitted by p.
func (p Policy) AllowsApp(appID string) bool {
	if appID == "" {
		return false
	}
	for _, a := range p.AllowedApps {
		if a == appID {
			return true
		}
	}
	return false
}

// AllowsSecretEnv reports whether envName is permitted by p.
func (p Policy) AllowsSecretEnv(envName string) bool {
	if envName == "" {
		return false
	}
	for _, e := range p.AllowedSecretEnv {
		if e == envName {
			return true
		}
	}
	return false
}

// Normalize validates a against SPEC §9.2 and §10.1, applies defaults in place,
// and rejects fields that do not belong to a.Op with INVALID_INPUT.
// wait and assert are validated here and never dispatched to a driver (P2-1).
func (a *Action) Normalize() error {
	if a == nil {
		return errcode.New(errcode.InvalidInput, "action is nil")
	}

	switch a.Op {
	case OpWait:
		if err := a.rejectFields(fieldPredicate | fieldTimeoutMs | fieldPollMs | fieldStableForMs); err != nil {
			return err
		}
		if err := a.normalizePredicate(); err != nil {
			return err
		}
		return a.checkWaitTiming()

	case OpAssert:
		if err := a.rejectFields(fieldPredicate); err != nil {
			return err
		}
		return a.normalizePredicate()
	case OpTap:
		if err := a.rejectFields(fieldTarget); err != nil {
			return err
		}
		return a.Target.Validate()

	case OpLongPress:
		if err := a.rejectFields(fieldTarget | fieldDurationMs); err != nil {
			return err
		}
		if err := a.Target.Validate(); err != nil {
			return err
		}
		if a.DurationMs == nil {
			d := DefaultLongPressDurationMs
			a.DurationMs = &d
		} else if *a.DurationMs < MinLongPressDurationMs || *a.DurationMs > MaxLongPressDurationMs {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("long_press durationMs must be between %d and %d", MinLongPressDurationMs, MaxLongPressDurationMs))
		}
		return nil

	case OpFill:
		if err := a.rejectFields(fieldTarget | fieldText | fieldSecretEnv | fieldReplace | fieldInputMode); err != nil {
			return err
		}
		if err := a.Target.Validate(); err != nil {
			return err
		}
		hasText := a.Text != nil
		hasSecret := a.SecretEnv != "" || a.present&fieldSecretEnv != 0
		if hasText == hasSecret {
			return errcode.New(errcode.InvalidInput, "fill requires exactly one of text or secretEnv")
		}
		if hasText && len(*a.Text) > MaxFillBytes {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("fill text exceeds %d bytes", MaxFillBytes))
		}
		if hasSecret && !validSecretEnv.MatchString(a.SecretEnv) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid secretEnv name %q", a.SecretEnv))
		}
		if a.Replace == nil {
			r := true
			a.Replace = &r
		}
		if a.present&fieldInputMode != 0 && a.InputMode == "" {
			return errcode.New(errcode.InvalidInput, "inputMode must not be empty")
		}
		if a.InputMode == "" {
			a.InputMode = InputModeAuto
		}
		switch a.InputMode {
		case InputModeAuto, InputModeSetText, InputModeIME:
		default:
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid fill inputMode %q", a.InputMode))
		}
		return nil

	case OpSwipe:
		if err := a.rejectFields(fieldTarget | fieldDirection | fieldDistance | fieldDurationMs | fieldUntil | fieldMaxSwipes); err != nil {
			return err
		}
		if err := a.normalizeUntil(); err != nil {
			return err
		}
		switch a.Direction {
		case "left", "right", "up", "down":
		default:
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("swipe direction must be left, right, up, or down (got %q)", a.Direction))
		}
		if a.Target != nil {
			if err := a.Target.Validate(); err != nil {
				return err
			}
		}
		if a.Distance == nil {
			d := DefaultSwipeDistance
			a.Distance = &d
		} else if math.IsNaN(*a.Distance) || math.IsInf(*a.Distance, 0) || *a.Distance < MinSwipeDistance || *a.Distance > MaxSwipeDistance {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("swipe distance must be between %.1f and %.1f", MinSwipeDistance, MaxSwipeDistance))
		}
		if a.DurationMs == nil {
			d := DefaultSwipeDurationMs
			a.DurationMs = &d
		} else if *a.DurationMs < MinSwipeDurationMs || *a.DurationMs > MaxSwipeDurationMs {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("swipe durationMs must be between %d and %d", MinSwipeDurationMs, MaxSwipeDurationMs))
		}
		return nil

	case OpNavigate:
		if err := a.rejectFields(fieldTarget | fieldDirection | fieldForwardSwipe); err != nil {
			return err
		}
		if err := a.Target.Validate(); err != nil {
			return err
		}
		switch a.Direction {
		case "next", "back":
		default:
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("navigate direction must be next or back (got %q)", a.Direction))
		}
		if a.present&fieldForwardSwipe != 0 && a.ForwardSwipe == "" {
			return errcode.New(errcode.InvalidInput, "forwardSwipe must not be empty")
		}
		switch a.ForwardSwipe {
		case "", "left", "right":
		default:
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("navigate forwardSwipe must be left or right (got %q)", a.ForwardSwipe))
		}
		return nil

	case OpPressDPad:
		if err := a.rejectFields(fieldKey | fieldRepeat); err != nil {
			return err
		}
		switch a.Key {
		case "UP", "DOWN", "LEFT", "RIGHT", "SELECT", "BACK", "HOME",
			"RED", "GREEN", "YELLOW", "BLUE",
			"MEDIA_PLAY", "MEDIA_PAUSE", "MEDIA_PLAY_PAUSE", "MEDIA_STOP", "MEDIA_FAST_FORWARD", "MEDIA_REWIND", "MEDIA_NEXT", "MEDIA_PREVIOUS", "IME_DONE", "IME_CANCEL":
		default:
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid press_dpad key %q", a.Key))
		}
		if a.Repeat == nil {
			r := DefaultRepeat
			a.Repeat = &r
		} else if *a.Repeat < MinRepeat || *a.Repeat > MaxRepeat {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("press_dpad repeat must be between %d and %d", MinRepeat, MaxRepeat))
		}
		return nil

	case OpLaunch, OpTerminate:
		allowed := fieldAppID
		if a.Op == OpLaunch {
			allowed |= fieldClearState | fieldPermissions | fieldArguments
		}
		if err := a.rejectFields(allowed); err != nil {
			return err
		}
		if strings.TrimSpace(a.AppID) == "" {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s requires appId", a.Op))
		}
		if a.Op == OpLaunch {
			if err := a.checkPermissions(); err != nil {
				return err
			}
			return a.checkArguments()
		}
		return nil

	case OpOpenLink:
		if err := a.rejectFields(fieldURL | fieldAppID); err != nil {
			return err
		}
		if strings.TrimSpace(a.AppID) == "" {
			return errcode.New(errcode.InvalidInput, "open_link requires appId")
		}
		return checkLinkURL(a.URL)

	case OpPressKey:
		if err := a.rejectFields(fieldKey | fieldRepeat); err != nil {
			return err
		}
		if !slices.Contains(pressKeys, a.Key) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("press_key key must be one of %s (got %q)", strings.Join(pressKeys, ", "), a.Key))
		}
		if a.Repeat == nil {
			r := DefaultRepeat
			a.Repeat = &r
		} else if *a.Repeat < MinRepeat || *a.Repeat > MaxRepeat {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("press_key repeat must be between %d and %d", MinRepeat, MaxRepeat))
		}
		return nil

	case OpHideKeyboard:
		return a.rejectFields(0)

	case OpEraseText:
		if err := a.rejectFields(fieldTarget | fieldChars); err != nil {
			return err
		}
		if err := a.Target.Validate(); err != nil {
			return err
		}
		if a.Chars != nil && (*a.Chars < MinEraseChars || *a.Chars > MaxEraseChars) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("erase_text chars must be between %d and %d", MinEraseChars, MaxEraseChars))
		}
		return nil

	case OpClearState:
		if err := a.rejectFields(fieldAppID); err != nil {
			return err
		}
		if strings.TrimSpace(a.AppID) == "" {
			return errcode.New(errcode.InvalidInput, "clear_state requires appId")
		}
		return nil

	case OpAddMedia:
		if err := a.rejectFields(fieldFiles); err != nil {
			return err
		}
		if len(a.Files) < 1 || len(a.Files) > MaxMediaFiles {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media files must have 1 to %d entries", MaxMediaFiles))
		}
		for _, f := range a.Files {
			if strings.TrimSpace(f) == "" {
				return errcode.New(errcode.InvalidInput, "add_media files must not contain an empty path")
			}
		}
		return nil

	default:
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown action op %q", a.Op))
	}
}

type fieldMask uint32

const (
	fieldTarget fieldMask = 1 << iota
	fieldText
	fieldSecretEnv
	fieldReplace
	fieldInputMode
	fieldDurationMs
	fieldDistance
	fieldDirection
	fieldForwardSwipe
	fieldKey
	fieldRepeat
	fieldAppID
	fieldPredicate
	fieldTimeoutMs
	fieldPollMs
	fieldStableForMs
	fieldURL
	fieldChars
	fieldFiles
	fieldPermissions
	fieldClearState
	fieldUntil
	fieldMaxSwipes
	fieldArguments
)

func (a *Action) rejectFields(allowed fieldMask) error {
	checks := []struct {
		mask fieldMask
		name string
		set  bool
	}{
		{fieldTarget, "target", a.Target != nil || a.present&actionMembers["target"] != 0},
		{fieldText, "text", a.Text != nil || a.present&actionMembers["text"] != 0},
		{fieldSecretEnv, "secretEnv", a.SecretEnv != "" || a.present&actionMembers["secretEnv"] != 0},
		{fieldReplace, "replace", a.Replace != nil || a.present&actionMembers["replace"] != 0},
		{fieldInputMode, "inputMode", a.InputMode != "" || a.present&actionMembers["inputMode"] != 0},
		{fieldDurationMs, "durationMs", a.DurationMs != nil || a.present&actionMembers["durationMs"] != 0},
		{fieldDistance, "distance", a.Distance != nil || a.present&actionMembers["distance"] != 0},
		{fieldDirection, "direction", a.Direction != "" || a.present&actionMembers["direction"] != 0},
		{fieldForwardSwipe, "forwardSwipe", a.ForwardSwipe != "" || a.present&actionMembers["forwardSwipe"] != 0},
		{fieldKey, "key", a.Key != "" || a.present&actionMembers["key"] != 0},
		{fieldRepeat, "repeat", a.Repeat != nil || a.present&actionMembers["repeat"] != 0},
		{fieldAppID, "appId", a.AppID != "" || a.present&actionMembers["appId"] != 0},
		{fieldPredicate, "predicate", a.Predicate != nil || a.present&actionMembers["predicate"] != 0},
		{fieldTimeoutMs, "timeoutMs", a.TimeoutMs != nil || a.present&actionMembers["timeoutMs"] != 0},
		{fieldPollMs, "pollMs", a.PollMs != nil || a.present&actionMembers["pollMs"] != 0},
		{fieldStableForMs, "stableForMs", a.StableForMs != nil || a.present&actionMembers["stableForMs"] != 0},
		{fieldURL, "url", a.URL != "" || a.present&actionMembers["url"] != 0},
		{fieldChars, "chars", a.Chars != nil || a.present&actionMembers["chars"] != 0},
		{fieldFiles, "files", a.Files != nil || a.present&actionMembers["files"] != 0},
		{fieldPermissions, "permissions", a.Permissions != nil || a.present&actionMembers["permissions"] != 0},
		{fieldClearState, "clearState", a.ClearState != nil || a.present&actionMembers["clearState"] != 0},
		{fieldUntil, "until", a.Until != nil || a.present&actionMembers["until"] != 0},
		{fieldMaxSwipes, "maxSwipes", a.MaxSwipes != nil || a.present&actionMembers["maxSwipes"] != 0},
		{fieldArguments, "arguments", a.Arguments != nil || a.present&actionMembers["arguments"] != 0},
	}
	for _, c := range checks {
		if c.set && allowed&c.mask == 0 {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("field %q is not allowed for op %q", c.name, a.Op))
		}
	}
	return nil
}

// normalizeUntil validates a swipe's until and maxSwipes and applies their defaults (Fully true, MaxSwipes 10).
// maxSwipes is only allowed together with until.
func (a *Action) normalizeUntil() error {
	if a.Until == nil {
		if a.present&fieldUntil != 0 {
			return errcode.New(errcode.InvalidInput, "swipe until must not be empty")
		}
		if a.MaxSwipes != nil || a.present&fieldMaxSwipes != 0 {
			return errcode.New(errcode.InvalidInput, "swipe maxSwipes requires until")
		}
		return nil
	}
	if err := a.Until.Selector.Validate(); err != nil {
		return err
	}
	u := *a.Until
	if u.Fully == nil {
		f := true
		u.Fully = &f
	}
	a.Until = &u
	if a.MaxSwipes == nil {
		n := DefaultMaxSwipes
		a.MaxSwipes = &n
	} else if *a.MaxSwipes < MinMaxSwipes || *a.MaxSwipes > MaxMaxSwipes {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("swipe maxSwipes must be between %d and %d", MinMaxSwipes, MaxMaxSwipes))
	}
	return nil
}

// normalizePredicate requires a predicate and replaces it with its normalized copy.
func (a *Action) normalizePredicate() error {
	if a.Predicate == nil {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("action %q requires predicate", a.Op))
	}
	p, err := a.Predicate.Normalize()
	if err != nil {
		return err
	}
	a.Predicate = &p
	return nil
}

// checkWaitTiming checks the optional wait bounds; defaults are applied by the caller that waits.
func (a *Action) checkWaitTiming() error {
	bad := func(field string, v, lo, hi int) error {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("wait %s %d is outside %d..%d", field, v, lo, hi))
	}
	if a.TimeoutMs != nil && (*a.TimeoutMs < 0 || *a.TimeoutMs > MaxWaitTimeoutMs) {
		return bad("timeoutMs", *a.TimeoutMs, 0, MaxWaitTimeoutMs)
	}
	if a.PollMs != nil && (*a.PollMs < MinPollMs || *a.PollMs > MaxPollMs) {
		return bad("pollMs", *a.PollMs, MinPollMs, MaxPollMs)
	}
	if a.StableForMs != nil && (*a.StableForMs < 0 || *a.StableForMs > MaxStableForMs) {
		return bad("stableForMs", *a.StableForMs, 0, MaxStableForMs)
	}
	timeout := 10000
	if a.TimeoutMs != nil {
		timeout = *a.TimeoutMs
	}
	if a.StableForMs != nil && *a.StableForMs > timeout {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("wait stableForMs %d exceeds timeoutMs %d", *a.StableForMs, timeout))
	}
	return nil
}

// checkLinkURL validates an open_link URL: at most MaxURLBytes, a scheme that is not blocked, no ASCII
// whitespace or control characters.
func checkLinkURL(raw string) error {
	if raw == "" {
		return errcode.New(errcode.InvalidInput, "open_link requires url")
	}
	if len(raw) > MaxURLBytes {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("open_link url exceeds %d bytes", MaxURLBytes))
	}
	for i := 0; i < len(raw); i++ {
		if c := raw[i]; c <= ' ' || c == 0x7f {
			return errcode.New(errcode.InvalidInput, "open_link url must not contain whitespace or control characters")
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return errcode.New(errcode.InvalidInput, "open_link url must be a valid URL with a scheme")
	}
	if slices.Contains(blockedLinkSchemes, strings.ToLower(u.Scheme)) {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("open_link scheme %q is not allowed", u.Scheme))
	}
	return nil
}

// checkPermissions validates launch's permissions: 1 to len(permissionNames) entries, names and values from the sets.
func (a *Action) checkPermissions() error {
	if a.Permissions == nil && a.present&fieldPermissions == 0 {
		return nil
	}
	if len(a.Permissions) < 1 || len(a.Permissions) > len(permissionNames) {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("launch permissions must have 1 to %d entries", len(permissionNames)))
	}
	for name, v := range a.Permissions {
		if !slices.Contains(permissionNames, name) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("launch permission %q must be one of %s", name, strings.Join(permissionNames, ", ")))
		}
		if !slices.Contains(permissionValues, v) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("launch permission %s must be allow, deny or unset (got %q)", name, v))
		}
	}
	return nil
}

// HasMediaExtension reports whether name ends in an add_media extension (case-insensitive).
func HasMediaExtension(name string) bool {
	dot := strings.LastIndexByte(name, '.')
	return dot >= 0 && slices.Contains(mediaExtensions, strings.ToLower(name[dot:]))
}
