package driver

import "time"

// ActionKind is a resolved, driver-level operation.
type ActionKind string

// Action kinds. Waits and assertions never reach a driver.
const (
	KindTap          ActionKind = "tap"
	KindLongPress    ActionKind = "long_press"
	KindFill         ActionKind = "fill"
	KindSwipe        ActionKind = "swipe"
	KindPressKey     ActionKind = "press_key"
	KindHideKeyboard ActionKind = "hide_keyboard"
	KindLaunch       ActionKind = "launch"
	KindTerminate    ActionKind = "terminate"

	KindOpenLink   ActionKind = "open_link"
	KindEraseText  ActionKind = "erase_text"
	KindClearState ActionKind = "clear_state"
	KindAddMedia   ActionKind = "add_media"
)

// ResolvedAction is an action whose subject was resolved against a fresh observation (SPEC §4.2, §8.3).
type ResolvedAction struct {
	Kind ActionKind

	// Freshness evidence: the observation the subject was resolved in.
	SnapshotID string
	CapturedAt time.Time
	AppID      string // expected foreground app
	Context    string
	Window     string

	// Subject. Handle is preferred; Point is the coordinate fallback from fresh Bounds and is recorded.
	Handle string
	Bounds Bounds
	Point  [2]int
	// Locator is the subject's native identity evidence from the same observation. A driver may use it to
	// look up a native handle when Handle is empty, and must accept a hit only when its bounds equal Bounds.
	Locator Locator

	// fill
	Text      string `json:"-"` // never logged; may be a secret value
	Secret    bool
	Replace   bool
	InputMode string // "auto", "set_text", "ime"

	// long_press, swipe
	DurationMs int
	From, To   [2]int // swipe start and end in screenshot pixels

	// press_key
	Key    string // UP, DOWN, LEFT, RIGHT, SELECT, BACK, HOME, MEDIA_*; press_key also ENTER, DEL, TAB, SEARCH
	Repeat int

	// launch, terminate, open_link, clear_state
	TargetApp AppID

	// open_link
	URL string `json:"-"` // may carry tokens; never logged

	// erase_text: characters to delete, 0 clears the whole field
	Chars int

	// add_media: Files are slash-separated names relative to MediaRoot (the absolute folder); the driver stages
	// their bytes with action.StageMedia at upload time.
	MediaRoot string   `json:"-"`
	Files     []string `json:"-"`

	// launch: permission name -> "allow" | "deny" | "unset"; ClearState resets the app's data first
	Permissions map[string]string
	ClearState  bool
	// launch: Arguments are passed to the app (Android intent extras, Apple launch arguments). Values may be
	// secrets: never logged.
	Arguments map[string]LaunchArg `json:"-"`
}

// Locator is native identity evidence for a resolved subject, copied from the element's identity
// (distiller.Identity). Empty fields are not used for lookup. Text is empty when the subject is sensitive.
type Locator struct {
	Class           string
	ResourceID      string
	AccessibilityID string
	Text            string `json:"-"` // may be user content; never logged
}

// Outcome of a dispatched action.
const (
	OutcomeConfirmed = "confirmed"
	OutcomeFailed    = "failed"
	OutcomeUnknown   = "unknown"
)

// Launch argument kinds.
const (
	LaunchArgString = "string"
	LaunchArgInt    = "int"
	LaunchArgBool   = "bool"
)

// LaunchArg is one resolved launch argument. Str holds a secret's value when Secret is true.
type LaunchArg struct {
	Kind   string
	Str    string `json:"-"`
	Int    int64
	Bool   bool
	Secret bool
}

// Verification of entered text.
const (
	VerificationVerified    = "verified"
	VerificationUnavailable = "unavailable"
	VerificationMismatch    = "mismatch"
)

// ActionResult reports what the driver did.
type ActionResult struct {
	Outcome         string // OutcomeConfirmed, OutcomeFailed, OutcomeUnknown
	Verification    string // fill only
	InputMode       string // fill only: the mode actually used
	UsedCoordinates bool   // true when Point was used instead of Handle
	DispatchedAt    time.Time
	Duration        time.Duration
	Warnings        []string // non-fatal notes of the action (for example a permission the app does not declare)
}

// WarnKeyboardStillShown starts the warning of a hide_keyboard that passed but left the on-screen keyboard shown
// (an iOS keyboard with no Done or Hide key). The runner reads it to hint at a target hidden under the keyboard.
const WarnKeyboardStillShown = "keyboard still shown"

// Image is a PNG screenshot in screenshot pixels.
type Image struct {
	PNG    []byte
	Width  int
	Height int
}
