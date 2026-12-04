// Package distiller converts raw platform observations into compact schema-1 elements (SPEC §8.1, §8.2).
package distiller

import "github.com/pinsay-dev/fahis/internal/driver"

// Role is a schema-1 element role.
type Role string

// Roles (SPEC §8.1). Platform roles stay internal evidence.
const (
	RoleButton          Role = "button"
	RoleInput           Role = "input"
	RoleText            Role = "text"
	RoleHeading         Role = "heading"
	RoleLink            Role = "link"
	RoleCheckbox        Role = "checkbox"
	RoleRadio           Role = "radio"
	RoleSwitch          Role = "switch"
	RoleImage           Role = "image"
	RoleList            Role = "list"
	RoleListItem        Role = "list_item"
	RoleScrollContainer Role = "scroll_container"
	RoleContainer       Role = "container"
	RoleUnknown         Role = "unknown"
)

// Valid reports whether r is a schema role.
func (r Role) Valid() bool {
	switch r {
	case RoleButton, RoleInput, RoleText, RoleHeading, RoleLink, RoleCheckbox, RoleRadio, RoleSwitch,
		RoleImage, RoleList, RoleListItem, RoleScrollContainer, RoleContainer, RoleUnknown:
		return true
	}
	return false
}

// Element is one schema-1 element (SPEC §10.1 Element). Fields tagged `json:"-"` live only in the trusted
// process: they are never serialized, logged or persisted.
type Element struct {
	Ref             string        `json:"ref"` // set by snapshot
	Key             string        `json:"key"` // set by snapshot
	Role            Role          `json:"role"`
	Name            string        `json:"name,omitempty"`
	Text            string        `json:"text,omitempty"`
	ResourceID      string        `json:"resourceId,omitempty"`
	AccessibilityID string        `json:"accessibilityId,omitempty"`
	Bounds          driver.Bounds `json:"bounds"`
	Enabled         bool          `json:"enabled"`
	Visible         bool          `json:"visible"`
	Focusable       *bool         `json:"focusable,omitempty"`
	Focused         *bool         `json:"focused,omitempty"`
	Checked         *bool         `json:"checked,omitempty"`
	Selected        *bool         `json:"selected,omitempty"`
	LayoutDirection string        `json:"layoutDirection,omitempty"` // "ltr"/"rtl"; omitted when unknown (D51)
	DirectionSource string        `json:"directionSource,omitempty"` // "platform", "dom", "explicit"
	Sensitive       bool          `json:"sensitive"`
	HasBidiControls bool          `json:"hasBidiControls,omitempty"` // true only when detected; never for sensitive
	MixedScript     bool          `json:"mixedScript,omitempty"`     // true only when detected; never for sensitive
	ParentKey       string        `json:"parentKey,omitempty"`       // set by snapshot from ParentIndex
	Truncated       bool          `json:"truncated,omitempty"`
	Actions         []string      `json:"actions"` // never nil; empty slice when none

	// Trusted-process only.
	FullName    string `json:"-"` // untruncated Name when Truncated
	FullText    string `json:"-"` // untruncated Text when Truncated
	ParentIndex int    `json:"-"` // index of the nearest retained ancestor in the element list, -1 for none
	IDRedacted  bool   `json:"-"` // an ID field was redacted; the compiler must not export it as a locator
	Handle      string `json:"-"` // driver-native handle from RawNode.Handle
	// TreePath and DrawingPath are aligned paths over the raw tree (pruned nodes included), root to node: the child
	// index in the raw parent and the node's drawing order (RawNode.DrawingOrder, 0 = unknown). Nil when the raw tree
	// is deeper than MaxPathDepth (no evidence). Used to rank overlapping views.
	TreePath    []int  `json:"-"`
	DrawingPath []int  `json:"-"`
	Package     string `json:"-"` // owning application package from RawNode.Package; "" when unknown
	// ScrollIndicator marks a system scroll indicator (RawNode.ScrollIndicator); see IsScrollIndicator.
	ScrollIndicator bool     `json:"-"`
	Identity        Identity `json:"-"`
}

// Identity is conservative evidence used by snapshot to compute keys and correspondence (SPEC §8.4).
// The distiller fills it:
//   - Class: RawNode.Class.
//   - ResourceID, AccessibilityID, Role: as in the element.
//   - AncestorPath: for each retained ancestor from the root, Role + "|" + (AccessibilityID, else ResourceID).
//   - SiblingIndex: position among retained elements with the same ParentIndex (0-based).
//   - Name, Text: the full original values. snapshot ignores them when the element is sensitive, and
//     redact clears them for sensitive elements.
//   - Bounds: as in the element.
type Identity struct {
	Class           string
	ResourceID      string
	AccessibilityID string
	Role            Role
	AncestorPath    []string
	SiblingIndex    int
	Name            string
	Text            string
	Bounds          driver.Bounds
}

// MaxPathDepth caps TreePath/DrawingPath.
const MaxPathDepth = 256

// IsScrollIndicator reports whether el is a system scroll indicator (iOS draws one as an element with a localized
// label and a percentage value): system chrome, never the app's own text, and it changes whenever the page scrolls.
func IsScrollIndicator(el Element) bool { return el.ScrollIndicator }
