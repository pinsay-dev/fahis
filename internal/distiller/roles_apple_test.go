package distiller

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func TestAppleRoleFor(t *testing.T) {
	cases := []struct {
		name string
		node driver.RawNode
		want Role
	}{
		{"TextField", driver.RawNode{Class: "XCUIElementTypeTextField"}, RoleInput},
		{"SecureTextField", driver.RawNode{Class: "XCUIElementTypeSecureTextField"}, RoleInput},
		{"SearchField", driver.RawNode{Class: "XCUIElementTypeSearchField"}, RoleInput},
		{"TextView", driver.RawNode{Class: "XCUIElementTypeTextView"}, RoleInput},
		{"Button", driver.RawNode{Class: "XCUIElementTypeButton"}, RoleButton},
		{"Key", driver.RawNode{Class: "XCUIElementTypeKey"}, RoleButton},
		{"Tab", driver.RawNode{Class: "XCUIElementTypeTab"}, RoleButton},
		{"MenuItem", driver.RawNode{Class: "XCUIElementTypeMenuItem"}, RoleButton},
		{"Link", driver.RawNode{Class: "XCUIElementTypeLink"}, RoleLink},
		{"StaticText", driver.RawNode{Class: "XCUIElementTypeStaticText"}, RoleText},
		{"Image", driver.RawNode{Class: "XCUIElementTypeImage"}, RoleImage},
		{"Icon", driver.RawNode{Class: "XCUIElementTypeIcon"}, RoleImage},
		{"Switch", driver.RawNode{Class: "XCUIElementTypeSwitch"}, RoleSwitch},
		{"Toggle", driver.RawNode{Class: "XCUIElementTypeToggle"}, RoleSwitch},
		{"CheckBox", driver.RawNode{Class: "XCUIElementTypeCheckBox"}, RoleCheckbox},
		{"RadioButton", driver.RawNode{Class: "XCUIElementTypeRadioButton"}, RoleRadio},
		{"Table", driver.RawNode{Class: "XCUIElementTypeTable"}, RoleList},
		{"CollectionView", driver.RawNode{Class: "XCUIElementTypeCollectionView"}, RoleList},
		{"Cell", driver.RawNode{Class: "XCUIElementTypeCell", Clickable: true}, RoleListItem},
		{"ScrollView", driver.RawNode{Class: "XCUIElementTypeScrollView"}, RoleScrollContainer},
		{"clickable other type", driver.RawNode{Class: "XCUIElementTypePicker", Clickable: true}, RoleButton},
		{"Other with text", driver.RawNode{Class: "XCUIElementTypeOther", Text: "x"}, RoleText},
		{"Other with label", driver.RawNode{Class: "XCUIElementTypeOther", AccessibilityLabel: "x"}, RoleText},
		{"clickable Other with label", driver.RawNode{Class: "XCUIElementTypeOther", AccessibilityLabel: "x", Clickable: true}, RoleButton},
		{"plain Other", driver.RawNode{Class: "XCUIElementTypeOther"}, RoleContainer},
		{"Window", driver.RawNode{Class: "XCUIElementTypeWindow", Text: "x"}, RoleContainer},
	}
	for _, c := range cases {
		n := c.node
		if got := appleRoleFor(&n, RoleContainer); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
		for _, p := range []driver.Platform{driver.IOS, driver.TVOS} {
			if got := roleFor(p, &n, RoleContainer); got != c.want {
				t.Errorf("%s via roleFor(%s): got %s", c.name, p, got)
			}
		}
	}
}
