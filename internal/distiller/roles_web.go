package distiller

import (
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// webRoleFor maps a TV web DOM node (Class "web:<aria role or tag>") to a schema role.
func webRoleFor(n *driver.RawNode, parentRole Role) Role {
	_ = parentRole
	r := strings.TrimPrefix(n.Class, "web:")
	if n.Editable || r == "textbox" || r == "searchbox" || r == "combobox" {
		return RoleInput
	}
	switch r {
	case "checkbox":
		return RoleCheckbox
	case "radio":
		return RoleRadio
	case "switch":
		return RoleSwitch
	case "button":
		return RoleButton
	case "link":
		return RoleLink
	case "img":
		return RoleImage
	}
	if r == "heading" || n.Heading {
		return RoleHeading
	}
	switch r {
	case "list":
		return RoleList
	case "listitem":
		return RoleListItem
	}
	if n.Scrollable {
		return RoleScrollContainer
	}
	if n.Clickable {
		return RoleButton
	}
	if n.Text != "" {
		return RoleText
	}
	return RoleContainer
}
