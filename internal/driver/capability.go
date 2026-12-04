package driver

import (
	"fmt"
	"sort"
)

// CapabilityName is a capability from SPEC §4.3.
type CapabilityName string

// Capability names (SPEC §4.3). Unknown names are unsupported.
const (
	CapTree              CapabilityName = "tree"
	CapTap               CapabilityName = "tap"
	CapLongPress         CapabilityName = "long_press"
	CapFill              CapabilityName = "fill"
	CapUnicodeInput      CapabilityName = "unicode_input"
	CapPhysicalSwipe     CapabilityName = "physical_swipe"
	CapLogicalNavigation CapabilityName = "logical_navigation"
	CapDPad              CapabilityName = "dpad"
	CapFocus             CapabilityName = "focus"
	CapScreenshot        CapabilityName = "screenshot"
	CapVideo             CapabilityName = "video"
	CapLayoutDirection   CapabilityName = "layout_direction"
	CapDOM               CapabilityName = "dom"
	CapAppInstall        CapabilityName = "app_install"
	CapAppReset          CapabilityName = "app_reset"
	CapDeepLink          CapabilityName = "deep_link"
	CapKeyPress          CapabilityName = "key_press"
	CapMediaPush         CapabilityName = "media_push"
	CapPermissions       CapabilityName = "permissions"
)

// AllCapabilities lists every known capability name in SPEC order.
func AllCapabilities() []CapabilityName {
	return []CapabilityName{CapTree, CapTap, CapLongPress, CapFill, CapUnicodeInput, CapPhysicalSwipe,
		CapLogicalNavigation, CapDPad, CapFocus, CapScreenshot, CapVideo, CapLayoutDirection, CapDOM,
		CapAppInstall, CapAppReset, CapDeepLink, CapKeyPress, CapMediaPush, CapPermissions}
}

// CapabilityStatus is supported, limited or unsupported.
type CapabilityStatus string

// Capability statuses.
const (
	StatusSupported   CapabilityStatus = "supported"
	StatusLimited     CapabilityStatus = "limited"
	StatusUnsupported CapabilityStatus = "unsupported"
)

// Capability describes one capability of the actual device, OS, adapter and app context.
type Capability struct {
	Status CapabilityStatus `json:"status"`
	Reason string           `json:"reason,omitempty"`
}

// Supported returns a supported capability.
func Supported() Capability { return Capability{Status: StatusSupported} }

// Limited returns a limited capability; reason is required.
func Limited(reason string) Capability { return Capability{Status: StatusLimited, Reason: reason} }

// Unsupported returns an unsupported capability; reason is required.
func Unsupported(reason string) Capability {
	return Capability{Status: StatusUnsupported, Reason: reason}
}

// Capabilities maps names to capabilities.
type Capabilities map[CapabilityName]Capability

// Known reports whether n is a SPEC §4.3 capability name.
func Known(n CapabilityName) bool {
	for _, k := range AllCapabilities() {
		if k == n {
			return true
		}
	}
	return false
}

// Get returns the named capability. Unknown names are unsupported even when present in the map;
// absent known names are unsupported.
func (c Capabilities) Get(n CapabilityName) Capability {
	if !Known(n) {
		return Unsupported("unknown capability")
	}
	if v, ok := c[n]; ok {
		return v
	}
	return Unsupported("capability not reported by the driver")
}

// Validate rejects unknown names and checks statuses and that limited/unsupported entries carry a reason.
func (c Capabilities) Validate() error {
	names := make([]string, 0, len(c))
	for n := range c {
		names = append(names, string(n))
	}
	sort.Strings(names)
	for _, n := range names {
		if !Known(CapabilityName(n)) {
			return fmt.Errorf("unknown capability %q", n)
		}
		v := c[CapabilityName(n)]
		switch v.Status {
		case StatusSupported:
		case StatusLimited, StatusUnsupported:
			if v.Reason == "" {
				return fmt.Errorf("capability %s: %s requires a reason", n, v.Status)
			}
		default:
			return fmt.Errorf("capability %s: unknown status %q", n, v.Status)
		}
	}
	return nil
}
