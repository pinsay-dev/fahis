package apple

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "apple", "synthetic", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func wantCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("want %s, got nil error", code)
	}
	if got := errcode.CodeOf(err); got != code {
		t.Fatalf("want %s, got %s: %v", code, got, err)
	}
}

// find returns the first node (depth first) whose class has the suffix.
func find(n *driver.RawNode, suffix string) []*driver.RawNode {
	var out []*driver.RawNode
	if strings.HasSuffix(n.Class, suffix) {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, find(c, suffix)...)
	}
	return out
}

func TestParseLoginAr(t *testing.T) {
	root, count, err := ParseSource(fixture(t, "ios_login_ar.xml"), SourceOptions{Scale: 3, Platform: driver.IOS})
	if err != nil {
		t.Fatal(err)
	}
	if count != 7 {
		t.Fatalf("nodes = %d, want 7", count)
	}
	if root.Class != "XCUIElementTypeApplication" || root.Bounds != (driver.Bounds{0, 0, 1179, 2556}) {
		t.Fatalf("root = %s %v", root.Class, root.Bounds)
	}
	title := find(root, "StaticText")[0]
	if title.Text != "تسجيل الدخول" || title.AccessibilityLabel != "تسجيل الدخول" || title.ResourceID != "" ||
		title.Bounds != (driver.Bounds{288, 540, 891, 642}) || title.Index != 0 {
		t.Fatalf("title = %+v", title)
	}
	email := find(root, "TextField")[0]
	if email.Class != "XCUIElementTypeTextField" || email.Hint != "البريد الإلكتروني" || !email.Editable || email.Password ||
		email.Bounds != (driver.Bounds{72, 780, 1107, 924}) || email.Index != 1 {
		t.Fatalf("email = %+v", email)
	}
	secure := find(root, "SecureTextField")[0]
	if !secure.Password || !secure.Editable || secure.Index != 2 {
		t.Fatalf("secure = %+v", secure)
	}
	btn := find(root, "Button")[0]
	if btn.ResourceID != "login_button" || btn.AccessibilityLabel != "دخول" || !btn.Clickable || !btn.Enabled ||
		btn.Displayed == nil || !*btn.Displayed || btn.Focused != nil || btn.Selected != nil ||
		btn.Bounds != (driver.Bounds{72, 1200, 1107, 1350}) || btn.LayoutDirection != "" || btn.Handle != "" {
		t.Fatalf("button = %+v", btn)
	}
}

func TestParseLoginEn(t *testing.T) {
	root, count, err := ParseSource(fixture(t, "ios_login_en.xml"), SourceOptions{Scale: 3, Platform: driver.IOS})
	if err != nil || count != 7 {
		t.Fatalf("count %d err %v", count, err)
	}
	title := find(root, "StaticText")[0]
	if title.Text != "Sign in" || title.Bounds != (driver.Bounds{288, 540, 891, 642}) {
		t.Fatalf("title = %+v", title)
	}
	if b := find(root, "Button")[0]; b.ResourceID != "login_button" || b.AccessibilityLabel != "Log in" {
		t.Fatalf("button = %+v", b)
	}
	if s := find(root, "SecureTextField")[0]; !s.Password || s.Hint != "Password" || s.ResourceID != "" {
		t.Fatalf("secure = %+v", s)
	}
}

func TestParseTVOSCards(t *testing.T) {
	root, count, err := ParseSource(fixture(t, "tvos_cards.xml"), SourceOptions{Scale: 1, Platform: driver.TVOS})
	if err != nil || count != 8 {
		t.Fatalf("count %d err %v", count, err)
	}
	cells := find(root, "Cell")
	if len(cells) != 6 {
		t.Fatalf("cells = %d", len(cells))
	}
	focused := 0
	for i, c := range cells {
		if c.Focused == nil || c.Selected == nil || *c.Selected || !c.Clickable || c.Index != i {
			t.Fatalf("cell %d = %+v", i, c)
		}
		if *c.Focused {
			focused++
			if i != 1 {
				t.Fatalf("focused cell index %d, want 1", i)
			}
		}
	}
	if focused != 1 {
		t.Fatalf("focused cells = %d", focused)
	}
	if c := cells[1]; c.ResourceID != "card_2" || c.AccessibilityLabel != "Card 2" || c.Bounds != (driver.Bounds{360, 300, 640, 720}) {
		t.Fatalf("cell 2 = %+v", c)
	}
}

func TestParseRejects(t *testing.T) {
	opts := SourceOptions{Scale: 1}
	_, _, err := ParseSource(fixture(t, "dtd.xml"), opts)
	wantCode(t, err, errcode.InvalidInput)
	_, _, err = ParseSource(fixture(t, "not_xcui.xml"), opts)
	wantCode(t, err, errcode.DriverError)

	for name, in := range map[string]string{
		"empty":       "",
		"not xml":     "hello",
		"two roots":   `<XCUIElementTypeOther/><XCUIElementTypeOther/>`,
		"unclosed":    `<XCUIElementTypeOther>`,
		"pi":          `<XCUIElementTypeOther><?php x ?></XCUIElementTypeOther>`,
		"text before": `hi <XCUIElementTypeOther/>`,
		"entity":      `<XCUIElementTypeOther name="&foo;"/>`,
	} {
		if _, _, err := ParseSource([]byte(in), opts); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: code %s err %v", name, errcode.CodeOf(err), err)
		}
	}
}

func TestParseLimits(t *testing.T) {
	opts := SourceOptions{Scale: 1}
	_, _, err := ParseSource(make([]byte, MaxSourceBytes+1), opts)
	wantCode(t, err, errcode.ResourceLimit)

	many := func(n int) []byte {
		return []byte("<XCUIElementTypeApplication>" + strings.Repeat("<XCUIElementTypeOther/>", n-1) + "</XCUIElementTypeApplication>")
	}
	if _, c, err := ParseSource(many(MaxSourceElements), opts); err != nil || c != MaxSourceElements {
		t.Fatalf("50000 elements: %d %v", c, err)
	}
	_, _, err = ParseSource(many(MaxSourceElements+1), opts)
	wantCode(t, err, errcode.ResourceLimit)

	deep := func(n int) []byte {
		return []byte(strings.Repeat("<XCUIElementTypeOther>", n) + strings.Repeat("</XCUIElementTypeOther>", n))
	}
	if _, _, err := ParseSource(deep(MaxSourceDepth), opts); err != nil {
		t.Fatalf("depth 256: %v", err)
	}
	_, _, err = ParseSource(deep(MaxSourceDepth+1), opts)
	wantCode(t, err, errcode.ResourceLimit)
}

func TestParseScale(t *testing.T) {
	for _, s := range []float64{0, 5, -1, 4.01} {
		_, _, err := ParseSource(fixture(t, "ios_login_en.xml"), SourceOptions{Scale: s})
		wantCode(t, err, errcode.InvalidInput)
	}
	if _, _, err := ParseSource(fixture(t, "ios_login_en.xml"), SourceOptions{Scale: 4}); err != nil {
		t.Fatal(err)
	}
}

func TestParseAttributes(t *testing.T) {
	opts := SourceOptions{Scale: 2}
	for _, attr := range []string{"x", "y", "width", "height"} {
		_, _, err := ParseSource([]byte(`<XCUIElementTypeOther `+attr+`="abc"/>`), opts)
		wantCode(t, err, errcode.DriverError)
		if !strings.Contains(err.Error(), `"`+attr+`"`) {
			t.Errorf("error does not name %s: %v", attr, err)
		}
	}
	_, _, err := ParseSource([]byte(`<XCUIElementTypeOther x="NaN"/>`), opts)
	wantCode(t, err, errcode.DriverError)
	_, _, err = ParseSource([]byte(`<XCUIElementTypeOther index="1.5"/>`), opts)
	wantCode(t, err, errcode.DriverError)
	if !strings.Contains(err.Error(), `"index"`) {
		t.Errorf("error does not name index: %v", err)
	}

	// negatives clamp to 0, half rounds away from zero, sibling position is the default index
	root, _, err := ParseSource([]byte(`<XCUIElementTypeOther>`+
		`<XCUIElementTypeOther x="-10" y="-1" width="30" height="0.25"/>`+
		`<XCUIElementTypeOther x="0.25" y="0.75" width="1" height="1" enabled="false" visible="false"/>`+
		`<XCUIElementTypeSwitch value="1"/><XCUIElementTypeSwitch value="0"/><XCUIElementTypeScrollView/><XCUIElementTypeLink/>`+
		`</XCUIElementTypeOther>`), opts)
	if err != nil {
		t.Fatal(err)
	}
	k := root.Children
	if k[0].Bounds != (driver.Bounds{0, 0, 40, 0}) || k[0].Index != 0 {
		t.Fatalf("k0 = %v idx %d", k[0].Bounds, k[0].Index)
	}
	if k[1].Bounds != (driver.Bounds{1, 2, 3, 4}) || k[1].Index != 1 || k[1].Enabled || *k[1].Displayed {
		t.Fatalf("k1 = %+v", k[1])
	}
	if !k[2].Checkable || !k[2].Clickable || k[2].Checked == nil || !*k[2].Checked || k[3].Checked == nil || *k[3].Checked {
		t.Fatalf("switches = %+v %+v", k[2], k[3])
	}
	if !k[4].Scrollable || !k[5].Clickable {
		t.Fatal("scroll/link flags")
	}
}

func TestDistillLoginAr(t *testing.T) {
	root, count, err := ParseSource(fixture(t, "ios_login_ar.xml"), SourceOptions{Scale: 3, Platform: driver.IOS})
	if err != nil {
		t.Fatal(err)
	}
	obs := &driver.RawObservation{
		Platform: driver.IOS, AppID: "com.example.demo", Context: driver.ContextNative,
		Viewport: driver.Viewport{Width: 1179, Height: 2556, Unit: "px"},
		Root:     root, NodeCount: count,
	}
	res, err := distiller.Distill(obs, distiller.Options{})
	if err != nil {
		t.Fatal(err)
	}
	roles := map[distiller.Role]int{}
	var secure *distiller.Element
	for i, e := range res.Elements {
		roles[e.Role]++
		if e.Role == distiller.RoleInput && e.Sensitive {
			secure = &res.Elements[i]
		}
	}
	if roles[distiller.RoleInput] != 2 || roles[distiller.RoleButton] != 1 || roles[distiller.RoleText] != 1 {
		t.Fatalf("roles = %v in %+v", roles, res.Elements)
	}
	if secure == nil {
		t.Fatalf("no sensitive input in %+v", res.Elements)
	}
	sensitive := 0
	for _, e := range res.Elements {
		if e.Sensitive {
			sensitive++
		}
	}
	if sensitive != 1 {
		t.Fatalf("sensitive elements = %d, want 1", sensitive)
	}
}

func TestParseSourceErrorsHideContent(t *testing.T) {
	const secret = "review-only-secret-7f81"
	for name, in := range map[string]string{
		"bad entity in secure field": `<XCUIElementTypeSecureTextField value="&` + secret + `;"/>`,
		"mismatched tags":            `<XCUIElementTypeApplication><XCUIElementTypeOther>` + secret + `</XCUIElementTypeButton></XCUIElementTypeApplication>`,
		"unterminated attr":          `<XCUIElementTypeTextField value="` + secret,
		"bad name":                   `<XCUIElementTypeOther ` + secret + `=1/>`,
		"bad index":                  `<XCUIElementTypeOther index="` + secret + `"/>`,
		"bad number":                 `<XCUIElementTypeOther x="` + secret + `"/>`,
		"foreign element":            `<` + secret + `/>`,
	} {
		_, _, err := ParseSource([]byte(in), SourceOptions{Scale: 1})
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "7f81") {
			t.Errorf("%s: error leaks content: %v", name, err)
		}
	}
	_, _, err := ParseSource([]byte(`<XCUIElementTypeApplication></Wrong>`), SourceOptions{Scale: 1})
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "malformed WDA source XML near byte ") {
		t.Fatalf("%v", err)
	}
}

func TestParseAppiumAUT(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "appium_source_ios26.xml"))
	if err != nil {
		t.Fatal(err)
	}
	root, n, err := ParseSource(b, SourceOptions{Scale: 3, Platform: driver.IOS})
	if err != nil {
		t.Fatal(err)
	}
	if root.Class != "XCUIElementTypeApplication" || n != 29 {
		t.Fatalf("root %s, %d nodes; want XCUIElementTypeApplication, 29", root.Class, n)
	}
	for _, bad := range []string{`<AppiumAUT/>`, `<AppiumAUT><XCUIElementTypeA/><XCUIElementTypeB/></AppiumAUT>`, `<AppiumAUT>x<XCUIElementTypeA/></AppiumAUT>`} {
		if _, _, err := ParseSource([]byte(bad), SourceOptions{Scale: 1, Platform: driver.IOS}); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: want INVALID_INPUT, got %v", bad, err)
		}
	}
	if _, _, err := ParseSource([]byte(`<AppiumAUT><XCUIElementTypeA><AppiumAUT/></XCUIElementTypeA></AppiumAUT>`), SourceOptions{Scale: 1, Platform: driver.IOS}); err == nil {
		t.Error("nested AppiumAUT accepted")
	}
}

func swiftUIWrapperXML(wrapperAccessible, buttonRect string, extra string) []byte {
	acc := ` accessible="` + wrapperAccessible + `"`
	if wrapperAccessible == "" {
		acc = ""
	}
	return wrapperXML("Other", "back", "رجوع", acc, "Button", "back", "رجوع", buttonRect, extra)
}

// wrapperXML is a parent of class pc around one child of class cc (plus extra siblings inside the parent).
func wrapperXML(pc, pname, plabel, pacc, cc, cname, clabel, childRect, extra string) []byte {
	return []byte(`<AppiumAUT><XCUIElementTypeApplication type="XCUIElementTypeApplication" name="App" label="App" enabled="true" visible="true" accessible="false" x="0" y="0" width="393" height="852" index="0">` +
		`<XCUIElementType` + pc + ` type="XCUIElementType` + pc + `" name="` + pname + `" label="` + plabel + `" enabled="true" visible="true"` + pacc + ` x="313" y="63" width="60" height="36" index="0" traits="">` +
		`<XCUIElementType` + cc + ` type="XCUIElementType` + cc + `" name="` + cname + `" label="` + clabel + `" enabled="true" visible="true" accessible="true" ` + childRect + ` index="0" traits=""/>` +
		extra + `</XCUIElementType` + pc + `></XCUIElementTypeApplication></AppiumAUT>`)
}

func TestParseSourceSwiftUIWrapperKeepsOnlyChildIdentity(t *testing.T) {
	const same = `x="313" y="63" width="60" height="36"`
	const sibling = `<XCUIElementTypeStaticText type="XCUIElementTypeStaticText" name="x" label="x" enabled="true" visible="true" accessible="true" x="1" y="1" width="1" height="1" index="1"/>`
	cases := []struct {
		name                  string
		xml                   []byte
		parent, child         string
		parentKept, childKept bool
		id, label             string
	}{
		{"wrapper not accessible, same bounds", swiftUIWrapperXML("false", same, ""), "Other", "Button", false, true, "back", "رجوع"},
		{"wrapper accessible", swiftUIWrapperXML("true", same, ""), "Other", "Button", false, true, "back", "رجوع"},
		{"iOS 26.2 wrapper with no accessible attribute", swiftUIWrapperXML("", same, ""), "Other", "Button", false, true, "back", "رجوع"},
		{"StaticText wrapper", wrapperXML("StaticText", "back", "رجوع", "", "Button", "back", "رجوع", same, ""), "StaticText", "Button", false, true, "back", "رجوع"},
		{"Button over its own StaticText label", wrapperXML("Button", "login", "Login", ` accessible="true"`, "StaticText", "login", "Login", same, ""), "Button", "StaticText", true, true, "login", "Login"},
		{"Button inside Button", wrapperXML("Button", "back", "رجوع", ` accessible="true"`, "Button", "back", "رجوع", same, ""), "Button", "Button", false, true, "back", "رجوع"},
		{"different bounds", swiftUIWrapperXML("false", `x="313" y="63" width="50" height="36"`, ""), "Other", "Button", true, true, "back", "رجوع"},
		{"two children", swiftUIWrapperXML("false", same, sibling), "Other", "Button", true, true, "back", "رجوع"},
	}
	for _, c := range cases {
		root, _, err := ParseSource(c.xml, SourceOptions{Scale: 2})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		w, b := find(root, c.parent)[0], find(root, c.child)[0]
		if c.parent == c.child {
			b = find(w, c.child)[1]
		}
		for _, e := range []struct {
			who  string
			n    *driver.RawNode
			kept bool
		}{{"parent", w, c.parentKept}, {"child", b, c.childKept}} {
			kept := e.n.ResourceID == c.id && e.n.AccessibilityLabel == c.label
			if kept != e.kept || (!kept && (e.n.ResourceID != "" || e.n.AccessibilityLabel != "")) {
				t.Errorf("%s: %s = %q %q, want kept=%v", c.name, e.who, e.n.ResourceID, e.n.AccessibilityLabel, e.kept)
			}
		}
	}
}

// layeredWrapperXML is the iOS 26.5 toolbar shape: a labelled Other, an anonymous Other with layerRect, then the control.
func layeredWrapperXML(pc, layerRect, layerAttrs, cc string) []byte {
	return []byte(`<AppiumAUT><XCUIElementTypeApplication type="XCUIElementTypeApplication" name="App" label="App" enabled="true" visible="true" accessible="false" x="0" y="0" width="393" height="852" index="0">` +
		`<XCUIElementType` + pc + ` type="XCUIElementType` + pc + `" name="back" label="رجوع" enabled="true" visible="true" accessible="false" x="313" y="63" width="60" height="36" index="0" traits="">` +
		`<XCUIElementTypeOther type="XCUIElementTypeOther" enabled="true" visible="true" accessible="false" ` + layerRect + layerAttrs + ` index="0" traits="">` +
		`<XCUIElementType` + cc + ` type="XCUIElementType` + cc + `" name="back" label="رجوع" enabled="true" visible="true" accessible="true" x="313" y="63" width="60" height="36" index="0" traits="Button"/>` +
		`</XCUIElementTypeOther></XCUIElementType` + pc + `></XCUIElementTypeApplication></AppiumAUT>`)
}

func TestParseSourceWrapperLooksThroughAnonymousLayer(t *testing.T) {
	cases := []struct {
		name                   string
		xml                    []byte
		pc, cc                 string
		outerKept, controlKept bool
	}{
		{"iOS 26.5 toolbar (live shape)", layeredWrapperXML("Other", `x="313" y="63" width="60" height="36"`, "", "Button"), "Other", "Button", false, true},
		{"layer with another frame", layeredWrapperXML("Other", `x="313" y="63" width="50" height="36"`, "", "Button"), "Other", "Button", true, true},
		{"Button over a layer over its StaticText", layeredWrapperXML("Button", `x="313" y="63" width="60" height="36"`, "", "StaticText"), "Button", "StaticText", true, true},
		{"layer with a value", layeredWrapperXML("Other", `x="313" y="63" width="60" height="36"`, ` value="confidential note"`, "Button"), "Other", "Button", true, true},
		{"layer with a placeholder", layeredWrapperXML("Other", `x="313" y="63" width="60" height="36"`, ` placeholderValue="note"`, "Button"), "Other", "Button", true, true},
		{"selected layer", layeredWrapperXML("Other", `x="313" y="63" width="60" height="36"`, ` selected="true"`, "Button"), "Other", "Button", true, true},
		{"focused layer", layeredWrapperXML("Other", `x="313" y="63" width="60" height="36"`, ` focused="true"`, "Button"), "Other", "Button", true, true},
	}
	for _, c := range cases {
		root, _, err := ParseSource(c.xml, SourceOptions{Scale: 2})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		outer, ctl := find(root, c.pc)[0], find(root, c.cc)[0]
		if c.pc == c.cc {
			ctl = find(root, c.cc)[1]
		}
		for _, e := range []struct {
			who  string
			n    *driver.RawNode
			kept bool
		}{{"outer", outer, c.outerKept}, {"control", ctl, c.controlKept}} {
			kept := e.n.ResourceID == "back" && e.n.AccessibilityLabel == "رجوع"
			if kept != e.kept || (!kept && (e.n.ResourceID != "" || e.n.AccessibilityLabel != "")) {
				t.Errorf("%s: %s = %q %q, want kept=%v", c.name, e.who, e.n.ResourceID, e.n.AccessibilityLabel, e.kept)
			}
		}
	}
}

func TestParseSourceIOS265ToolbarBackMatchesOnce(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "appium_source_ios26_5_toolbar.xml"))
	if err != nil {
		t.Fatal(err)
	}
	root, _, err := ParseSource(b, SourceOptions{Scale: 2})
	if err != nil {
		t.Fatal(err)
	}
	var got []*driver.RawNode
	var walk func(n *driver.RawNode)
	walk = func(n *driver.RawNode) {
		if n.ResourceID == "back" {
			got = append(got, n)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	if len(got) != 1 || got[0].Class != "XCUIElementTypeButton" {
		t.Fatalf("want exactly one back node of class XCUIElementTypeButton, got %d: %+v", len(got), got)
	}
}
