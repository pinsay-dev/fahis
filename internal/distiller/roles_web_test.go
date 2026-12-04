package distiller

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func TestWebRoleFor(t *testing.T) {
	cases := []struct {
		name string
		n    driver.RawNode
		want Role
	}{
		{"editable", driver.RawNode{Class: "web:textbox", Editable: true}, RoleInput},
		{"textbox", driver.RawNode{Class: "web:textbox"}, RoleInput},
		{"searchbox", driver.RawNode{Class: "web:searchbox"}, RoleInput},
		{"combobox", driver.RawNode{Class: "web:combobox"}, RoleInput},
		{"checkbox", driver.RawNode{Class: "web:checkbox"}, RoleCheckbox},
		{"radio", driver.RawNode{Class: "web:radio"}, RoleRadio},
		{"switch", driver.RawNode{Class: "web:switch"}, RoleSwitch},
		{"button", driver.RawNode{Class: "web:button"}, RoleButton},
		{"link", driver.RawNode{Class: "web:link"}, RoleLink},
		{"img", driver.RawNode{Class: "web:img"}, RoleImage},
		{"heading role", driver.RawNode{Class: "web:heading"}, RoleHeading},
		{"heading flag", driver.RawNode{Class: "web:div", Heading: true}, RoleHeading},
		{"list", driver.RawNode{Class: "web:list"}, RoleList},
		{"listitem", driver.RawNode{Class: "web:listitem"}, RoleListItem},
		{"scrollable", driver.RawNode{Class: "web:div", Scrollable: true}, RoleScrollContainer},
		{"clickable", driver.RawNode{Class: "web:div", Clickable: true}, RoleButton},
		{"text", driver.RawNode{Class: "web:p", Text: "x"}, RoleText},
		{"container", driver.RawNode{Class: "web:div"}, RoleContainer},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := c.n
			if got := webRoleFor(&n, RoleUnknown); got != c.want {
				t.Fatalf("got %s want %s", got, c.want)
			}
		})
	}
}

func TestDistillTizenDirectionSourceDom(t *testing.T) {
	yes := true
	obs := &driver.RawObservation{
		Platform: driver.Tizen, Context: driver.ContextWeb,
		Viewport: driver.Viewport{Width: 1280, Height: 720, Unit: "px"},
		Root: &driver.RawNode{Class: "web:html", Enabled: true, Displayed: &yes, LayoutDirection: "rtl",
			Bounds: driver.Bounds{0, 0, 1280, 720},
			Children: []*driver.RawNode{{Class: "web:button", Text: "x", Enabled: true, Displayed: &yes, Clickable: true,
				LayoutDirection: "rtl", Bounds: driver.Bounds{10, 10, 100, 50}}}},
		NodeCount: 2,
	}
	res, err := Distill(obs, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var sawButton bool
	for _, e := range res.Elements {
		if e.DirectionSource != "dom" || e.LayoutDirection != "rtl" {
			t.Fatalf("element %s: source %q dir %q", e.Role, e.DirectionSource, e.LayoutDirection)
		}
		if e.Role == RoleButton {
			sawButton = true
		}
	}
	if !sawButton {
		t.Fatalf("no button in %+v", res.Elements)
	}
}
