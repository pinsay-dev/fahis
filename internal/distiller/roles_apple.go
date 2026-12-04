package distiller

import (
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// appleRoleFor maps an XCUIElementType to a role (SPEC §8.2).
func appleRoleFor(n *driver.RawNode, parentRole Role) Role {
	t := strings.TrimPrefix(n.Class, "XCUIElementType")
	switch t {
	case "TextField", "SecureTextField", "SearchField", "TextView":
		return RoleInput
	case "Button", "Key", "Tab", "MenuItem":
		return RoleButton
	case "Link":
		return RoleLink
	case "StaticText":
		return RoleText
	case "Image", "Icon":
		return RoleImage
	case "Switch", "Toggle":
		return RoleSwitch
	case "CheckBox":
		return RoleCheckbox
	case "RadioButton":
		return RoleRadio
	case "Table", "CollectionView":
		return RoleList
	case "Cell":
		return RoleListItem
	case "ScrollView":
		return RoleScrollContainer
	}
	if n.Clickable {
		return RoleButton
	}
	if t == "Other" && (n.Text != "" || n.AccessibilityLabel != "") {
		return RoleText
	}
	return RoleContainer
}
