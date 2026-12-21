package distiller

import (
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func simpleClass(class string) string {
	if i := strings.LastIndexByte(class, '.'); i >= 0 {
		return class[i+1:]
	}
	return class
}

func roleFor(platform driver.Platform, n *driver.RawNode, parentRole Role) Role {
	switch platform {
	case driver.Android, driver.AndroidTV:
		return androidRoleFor(n, parentRole)
	case driver.Tizen, driver.WebOS:
		return webRoleFor(n, parentRole)
	case driver.IOS, driver.TVOS:
		return appleRoleFor(n, parentRole)
	default:
		return RoleUnknown
	}
}

func androidRoleFor(n *driver.RawNode, parentRole Role) Role {
	cls := simpleClass(n.Class)

	if n.Editable || cls == "EditText" || cls == "AutoCompleteTextView" {
		return RoleInput
	}
	if cls == "CheckBox" || (n.Checkable && cls == "CheckedTextView") {
		return RoleCheckbox
	}
	if cls == "RadioButton" {
		return RoleRadio
	}
	switch cls {
	case "Switch", "SwitchCompat", "SwitchMaterial", "ToggleButton":
		return RoleSwitch
	}
	switch cls {
	case "Button", "ImageButton", "MaterialButton", "FloatingActionButton":
		return RoleButton
	}
	if n.Heading {
		return RoleHeading
	}
	switch cls {
	case "ListView", "RecyclerView", "GridView":
		return RoleList
	}
	if n.Scrollable {
		return RoleScrollContainer
	}
	if parentRole == RoleList {
		return RoleListItem
	}
	if cls == "ImageView" {
		if n.Clickable {
			return RoleButton
		}
		return RoleImage
	}
	if n.Checkable {
		return RoleCheckbox
	}
	if n.Clickable || n.LongClickable {
		return RoleButton
	}
	if n.Text != "" {
		return RoleText
	}
	return RoleContainer
}

// resolveTVFocusPath keeps focus on the deepest focused element. UIA2 reports every view on the focus path as
// focused (a Flutter host view stays focused while one of its cards owns the focus), so an element that has a
// focused descendant is the path to the focus subject, not a second subject (SPEC §10.3 get_focused_element).
// It runs on android-tv and TV web (tizen, webos): phones keep every reported focus.
func resolveTVFocusPath(elements []Element) {
	onPath := make([]bool, len(elements))
	for i := range elements {
		if elements[i].Focused == nil || !*elements[i].Focused {
			continue
		}
		for p := elements[i].ParentIndex; p >= 0 && p < len(elements); p = elements[p].ParentIndex {
			onPath[p] = true
		}
	}
	for i, path := range onPath {
		if path && elements[i].Focused != nil && *elements[i].Focused {
			f := false
			elements[i].Focused = &f
		}
	}
}
