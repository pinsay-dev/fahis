package healer

import (
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

const testApp = "dev.pinsay.fahis.demo"

// el is a compact element literal for tests.
func el(key, role, name, text, aid string, parent int, b driver.Bounds) distiller.Element {
	return distiller.Element{Key: key, Role: distiller.Role(role), Name: name, Text: text, AccessibilityID: aid,
		ParentIndex: parent, Bounds: b, Visible: true, Enabled: true}
}

func snapOf(els ...distiller.Element) *snapshot.Snapshot {
	return &snapshot.Snapshot{
		Metadata: snapshot.Metadata{AppID: testApp, Context: "native",
			Viewport: driver.Viewport{Width: 1000, Height: 2000, Unit: "px"}},
		Complete: true,
		Elements: els,
	}
}

// loginScreen: a screen, a form inside it, and two buttons in the form.
func loginScreen() *snapshot.Snapshot {
	return snapOf(
		el("k_screen", "container", "", "", "screen", -1, driver.Bounds{0, 0, 1000, 2000}),
		el("k_form", "container", "", "", "form", 0, driver.Bounds{0, 200, 1000, 1800}),
		el("k_user", "input", "اسم المستخدم", "", "user", 1, driver.Bounds{100, 300, 900, 400}),
		el("k_submit", "button", "تسجيل الدخول", "", "submit-login", 1, driver.Bounds{100, 1500, 900, 1600}),
		el("k_help", "button", "مساعدة", "", "help", 0, driver.Bounds{100, 1850, 900, 1950}),
	)
}
