package driver

import "time"

// Bounds is [left, top, right, bottom] in screenshot pixels; right and bottom are exclusive.
type Bounds [4]int

// Width returns right - left (never negative).
func (b Bounds) Width() int { return max(0, b[2]-b[0]) }

// Height returns bottom - top (never negative).
func (b Bounds) Height() int { return max(0, b[3]-b[1]) }

// Area returns Width*Height.
func (b Bounds) Area() int { return b.Width() * b.Height() }

// Center returns the integer center point.
func (b Bounds) Center() (x, y int) { return b[0] + b.Width()/2, b[1] + b.Height()/2 }

// Intersects reports whether b and o share at least one pixel. Empty or reversed bounds never intersect.
func (b Bounds) Intersects(o Bounds) bool {
	return max(b[0], o[0]) < min(b[2], o[2]) && max(b[1], o[1]) < min(b[3], o[3])
}

// Valid reports nonnegative, ordered edges.
func (b Bounds) Valid() bool { return b[0] >= 0 && b[1] >= 0 && b[2] >= b[0] && b[3] >= b[1] }

// Viewport is the screenshot coordinate space (SPEC §8.1, schema Viewport).
type Viewport struct {
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Unit     string `json:"unit"`     // always "px"
	Rotation int    `json:"rotation"` // 0, 90, 180, 270
	Insets   [4]int `json:"insets"`   // left, top, right, bottom
}

// Context values.
const (
	ContextNative = "native"
	ContextWeb    = "web"
)

// RawObservation is one platform observation before distillation. It may contain sensitive values and
// never leaves the trusted process unredacted.
type RawObservation struct {
	Platform        Platform
	AppID           string // foreground application
	Context         string // ContextNative or ContextWeb
	Window          string // platform window/activity identity; a change invalidates references
	FrontWindow     string // Android: the id of the one window whose tree Root holds; "" when not reported
	Viewport        Viewport
	Locale          string // BCP 47, e.g. "ar-SA"; "" when unknown
	LayoutDirection string // "ltr", "rtl" or "" (unknown)
	Root            *RawNode
	NodeCount       int
	CapturedAt      time.Time
	Warnings        []string
	// AppCrash is set when the app under test's process ended or was replaced since the driver last saw it
	// (Android: a new pid, or none). It names what was seen, e.g. "process 1234 ended; Android restarted the app
	// as process 5678; java.lang.IllegalStateException". "" = no crash seen (or the driver cannot tell).
	AppCrash string
	// AppProcessChanged is true when AppCrash is set and the device's crash log was read and records no crash of the
	// ended process (Android: the app or Android ended it, e.g. an app that restarts itself). The messages then say the
	// app's process changed, not that it crashed. false with AppCrash set: a crash, or the driver cannot tell.
	AppProcessChanged bool
	// AppCrashUnread is true when the driver had to ask whether the app under test still runs and got no answer:
	// an empty AppCrash then says nothing.
	AppCrashUnread bool
}

// RawNode is platform-neutral evidence about one UI node. Tri-state values are pointers (nil = not reported).
type RawNode struct {
	Class              string // platform class, e.g. "android.widget.Button"
	Package            string
	DrawingOrder       int    // Android: UIA2 drawing-order among siblings (Z included); 0 = unknown
	ResourceID         string // Android resource-id verbatim; Apple/web accessibility identifier
	AccessibilityLabel string // Android content-desc, Apple label, DOM aria-label
	Text               string
	Hint               string
	Bounds             Bounds
	Index              int // index among raw siblings
	Enabled            bool
	Displayed          *bool
	Focusable          bool
	Focused            *bool
	Clickable          bool
	LongClickable      bool
	Checkable          bool
	Checked            *bool
	Selected           *bool
	Scrollable         bool
	Editable           bool
	Password           bool
	Heading            bool
	ScrollIndicator    bool   // Apple: a system scroll indicator (never the app's own element); Android and web leave it false
	LayoutDirection    string // "ltr", "rtl" or "" when the platform does not report it
	Handle             string // driver-native handle when the source exposes one
	Children           []*RawNode
}
