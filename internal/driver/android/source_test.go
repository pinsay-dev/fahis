package android

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func syntheticFixturePath(name string) string {
	return filepath.Join("..", "..", "..", "testdata", "android", "synthetic", name)
}

func readSyntheticFixture(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(syntheticFixturePath(name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

func assertBoolPtr(t *testing.T, name string, got *bool, want bool) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s = nil, want %v", name, want)
	}
	if *got != want {
		t.Fatalf("*%s = %v, want %v", name, *got, want)
	}
}

func TestParseSource_LoginAR(t *testing.T) {
	data := readSyntheticFixture(t, "login_ar.xml")
	root, meta, count, err := ParseSource(bytes.NewReader(data), SourceLimits{})
	if err != nil {
		t.Fatalf("ParseSource(login_ar.xml) error: %v", err)
	}
	if meta != (SourceMeta{Width: 1080, Height: 2400, Rotation: 0}) {
		t.Fatalf("meta = %+v, want {Width:1080 Height:2400 Rotation:0}", meta)
	}
	if count != 7 {
		t.Fatalf("node count = %d, want 7", count)
	}
	if root.Class != "hierarchy" {
		t.Fatalf("root.Class = %q, want hierarchy", root.Class)
	}
	if len(root.Children) != 1 || len(root.Children[0].Children) != 1 {
		t.Fatalf("unexpected tree depth: root children=%d", len(root.Children))
	}

	items := root.Children[0].Children[0].Children
	if len(items) != 4 {
		t.Fatalf("LinearLayout children = %d, want 4", len(items))
	}

	title := items[0]
	if title.Text != "تسجيل الدخول" {
		t.Errorf("title.Text = %q, want %q", title.Text, "تسجيل الدخول")
	}
	if !title.Heading {
		t.Errorf("title.Heading = false, want true")
	}
	if title.Bounds != (driver.Bounds{96, 240, 984, 340}) {
		t.Errorf("title.Bounds = %v, want [96 240 984 340]", title.Bounds)
	}
	assertBoolPtr(t, "title.Displayed", title.Displayed, true)

	user := items[1]
	if user.ResourceID != "dev.pinsay.fahis.demo.nativeapp:id/user" {
		t.Errorf("user.ResourceID = %q", user.ResourceID)
	}
	if user.Hint != "اسم المستخدم" {
		t.Errorf("user.Hint = %q, want %q", user.Hint, "اسم المستخدم")
	}
	if !user.Editable {
		t.Errorf("user.Editable = false, want true")
	}
	if user.Password {
		t.Errorf("user.Password = true, want false")
	}
	assertBoolPtr(t, "user.Focused", user.Focused, false)

	pass := items[2]
	if pass.ResourceID != "dev.pinsay.fahis.demo.nativeapp:id/password" {
		t.Errorf("pass.ResourceID = %q", pass.ResourceID)
	}
	if !pass.Password || !pass.Editable {
		t.Errorf("pass Password=%v Editable=%v, want true/true", pass.Password, pass.Editable)
	}
	if pass.Text != "••••" {
		t.Errorf("pass.Text = %q, want %q", pass.Text, "••••")
	}

	btn := items[3]
	if btn.ResourceID != "dev.pinsay.fahis.demo.nativeapp:id/login" {
		t.Errorf("btn.ResourceID = %q", btn.ResourceID)
	}
	if btn.Text != "دخول" {
		t.Errorf("btn.Text = %q, want %q", btn.Text, "دخول")
	}
	if !btn.Clickable || btn.Editable {
		t.Errorf("btn Clickable=%v Editable=%v, want true/false", btn.Clickable, btn.Editable)
	}
	if btn.Index != 3 {
		t.Errorf("btn.Index = %d, want 3", btn.Index)
	}
}

func TestParseSource_LoginEN(t *testing.T) {
	data := readSyntheticFixture(t, "login_en.xml")
	root, meta, count, err := ParseSource(bytes.NewReader(data), SourceLimits{})
	if err != nil {
		t.Fatalf("ParseSource(login_en.xml) error: %v", err)
	}
	if meta != (SourceMeta{Width: 1080, Height: 2400, Rotation: 0}) {
		t.Fatalf("meta = %+v, want {Width:1080 Height:2400 Rotation:0}", meta)
	}
	if count != 7 {
		t.Fatalf("node count = %d, want 7", count)
	}
	items := root.Children[0].Children[0].Children
	if items[0].Text != "Sign In" || !items[0].Heading {
		t.Errorf("title = %+v", items[0])
	}
	if items[1].Hint != "Username" || !items[1].Editable {
		t.Errorf("user = %+v", items[1])
	}
	if items[2].Text != "••••" || !items[2].Password {
		t.Errorf("pass = %+v", items[2])
	}
	if items[3].Text != "Sign in" || !items[3].Clickable {
		t.Errorf("btn = %+v", items[3])
	}
}

func TestParseSource_MixedBidi(t *testing.T) {
	data := readSyntheticFixture(t, "mixed_bidi.xml")
	root, _, count, err := ParseSource(bytes.NewReader(data), SourceLimits{})
	if err != nil {
		t.Fatalf("ParseSource(mixed_bidi.xml) error: %v", err)
	}
	if count != 5 {
		t.Fatalf("node count = %d, want 5", count)
	}
	items := root.Children[0].Children[0].Children
	if len(items) != 2 {
		t.Fatalf("children = %d, want 2", len(items))
	}
	if items[0].Text != "رقم الطلب: ORD-123" {
		t.Errorf("items[0].Text = %q, want %q", items[0].Text, "رقم الطلب: ORD-123")
	}
	wantRLM := "\u200Fمرحبا"
	if items[1].Text != wantRLM {
		t.Errorf("items[1].Text = %q (%x), want %q (%x)", items[1].Text, []byte(items[1].Text), wantRLM, []byte(wantRLM))
	}
	if items[1].Focused != nil || items[1].Checked != nil || items[1].Selected != nil {
		t.Errorf("expected nil tri-state pointers when absent, got focused=%v checked=%v selected=%v",
			items[1].Focused, items[1].Checked, items[1].Selected)
	}
}

func TestParseSource_FlutterSparse(t *testing.T) {
	data := readSyntheticFixture(t, "flutter_sparse.xml")
	root, _, count, err := ParseSource(bytes.NewReader(data), SourceLimits{})
	if err != nil {
		t.Fatalf("ParseSource(flutter_sparse.xml) error: %v", err)
	}
	if count != 4 {
		t.Fatalf("node count = %d, want 4", count)
	}
	wrapper := root.Children[0].Children[0]
	if wrapper.Class != "android.view.View" || wrapper.AccessibilityLabel != "" {
		t.Errorf("wrapper = %+v", wrapper)
	}
	btn := wrapper.Children[0]
	if btn.ResourceID != "login-submit" {
		t.Errorf("btn.ResourceID = %q, want login-submit", btn.ResourceID)
	}
	if btn.AccessibilityLabel != "Login" {
		t.Errorf("btn.AccessibilityLabel = %q, want Login", btn.AccessibilityLabel)
	}
	if !btn.Clickable {
		t.Errorf("btn.Clickable = false, want true")
	}
	if btn.Bounds != (driver.Bounds{120, 1000, 960, 1140}) {
		t.Errorf("btn.Bounds = %v", btn.Bounds)
	}
}

func TestParseSource_AttributeMappingEdgeCases(t *testing.T) {
	xmlInput := `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="90">
  <CustomView text="  keep spaces  " unknown-attr="ignored" editable="true" bounds="[1,2][3,4]" />
  <node class="android.widget.AutoCompleteTextView" bounds="[0,0][10,10]" />
</hierarchy>`
	root, meta, count, err := ParseSource(strings.NewReader(xmlInput), SourceLimits{})
	if err != nil {
		t.Fatalf("ParseSource error: %v", err)
	}
	if meta != (SourceMeta{Rotation: 90}) {
		t.Fatalf("meta = %+v, want {Rotation:90}", meta)
	}
	if count != 3 {
		t.Fatalf("count = %d, want 3", count)
	}
	c0 := root.Children[0]
	if c0.Class != "CustomView" {
		t.Errorf("c0.Class = %q, want CustomView", c0.Class)
	}
	if c0.Text != "  keep spaces  " {
		t.Errorf("c0.Text = %q, want byte-exact spaces", c0.Text)
	}
	if !c0.Editable {
		t.Errorf("c0.Editable = false, want true via editable=true")
	}
	if c0.Displayed != nil {
		t.Errorf("c0.Displayed = %v, want nil", c0.Displayed)
	}
	c1 := root.Children[1]
	if !c1.Editable {
		t.Errorf("c1.Editable = false, want true for AutoCompleteTextView")
	}
}

func TestParseSource_MalformedAndDTD(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		wantSub string
	}{
		{name: "malformed", fixture: "malformed.xml", wantSub: "malformed"},
		{name: "dtd", fixture: "dtd.xml", wantSub: "DTD"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := readSyntheticFixture(t, tc.fixture)
			root, _, count, err := ParseSource(bytes.NewReader(data), SourceLimits{})
			if err == nil {
				t.Fatalf("expected error for %s, got root=%v count=%d", tc.fixture, root, count)
			}
			if got := errcode.CodeOf(err); got != errcode.DriverError {
				t.Errorf("CodeOf(err) = %s, want %s (err=%v)", got, errcode.DriverError, err)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("err = %q, want substring %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestParseSource_MalformedBounds(t *testing.T) {
	xmlInput := `<hierarchy><node bounds="[0,0][100]" /></hierarchy>`
	_, _, _, err := ParseSource(strings.NewReader(xmlInput), SourceLimits{})
	if err == nil {
		t.Fatalf("expected error for malformed bounds")
	}
	if got := errcode.CodeOf(err); got != errcode.DriverError {
		t.Errorf("CodeOf(err) = %s, want %s", got, errcode.DriverError)
	}
}

func TestParseSource_NodeLimit(t *testing.T) {
	var buf bytes.Buffer
	buf.Grow(50001 * 5)
	buf.WriteString("<hierarchy>")
	for range 50001 {
		buf.WriteString("<n/>")
	}
	buf.WriteString("</hierarchy>")

	root, _, count, err := ParseSource(&buf, SourceLimits{})
	if err == nil {
		t.Fatalf("expected node limit error, got root=%v count=%d", root, count)
	}
	if got := errcode.CodeOf(err); got != errcode.DriverError {
		t.Errorf("CodeOf(err) = %s, want %s", got, errcode.DriverError)
	}
	if !strings.Contains(err.Error(), "node limit") {
		t.Errorf("err = %q, want node limit message", err.Error())
	}
}

func TestParseSource_SizeLimit(t *testing.T) {
	const limit = 8 << 20
	data := make([]byte, limit+1)
	copy(data, "<hierarchy>")
	for i := len("<hierarchy>"); i < len(data); i++ {
		data[i] = ' '
	}

	root, _, count, err := ParseSource(bytes.NewReader(data), SourceLimits{})
	if err == nil {
		t.Fatalf("expected size limit error, got root=%v count=%d", root, count)
	}
	if got := errcode.CodeOf(err); got != errcode.DriverError {
		t.Errorf("CodeOf(err) = %s, want %s", got, errcode.DriverError)
	}
	if !strings.Contains(err.Error(), "8 MiB") {
		t.Errorf("err = %q, want 8 MiB message", err.Error())
	}
}

func FuzzParseSource(f *testing.F) {
	fixtures := []string{
		"login_ar.xml",
		"login_en.xml",
		"mixed_bidi.xml",
		"flutter_sparse.xml",
		"malformed.xml",
		"dtd.xml",
	}
	for _, name := range fixtures {
		f.Add(readSyntheticFixture(f, name))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		root, _, count, err := ParseSource(bytes.NewReader(data), SourceLimits{})
		if err != nil {
			if root != nil {
				t.Fatalf("returned both root and error: %v", err)
			}
			return
		}
		if root == nil || count <= 0 {
			t.Fatalf("returned nil error with root=%v count=%d", root, count)
		}
	})
}

// Finding 14: conflicting duplicate attributes and content outside the root are DRIVER_ERROR.
func TestParseSource_StrictDuplicatesAndOutsideContent(t *testing.T) {
	const head = `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>`
	node := `<android.widget.EditText index="0" class="android.widget.EditText" bounds="[0,0][10,10]" password="true" password="false"/>`
	cases := map[string]string{
		"conflicting password attributes": head + `<hierarchy rotation="0">` + node + `</hierarchy>`,
		"duplicate root attribute":        head + `<hierarchy rotation="0" rotation="1"></hierarchy>`,
		"duplicate namespaced attribute":  head + `<hierarchy xmlns:a="urn:x" a:k="1" a:k="2"></hierarchy>`,
		"trailing text after root":        head + `<hierarchy rotation="0"></hierarchy>trailing`,
		"text before root":                head + `junk<hierarchy rotation="0"></hierarchy>`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			root, _, _, err := ParseSource(strings.NewReader(doc), SourceLimits{})
			if errcode.CodeOf(err) != errcode.DriverError {
				t.Fatalf("ParseSource = %+v, %v; want DRIVER_ERROR", root, err)
			}
		})
	}
	// Whitespace outside the root is fine, as is the same local name in different namespaces.
	ok := head + "\n<hierarchy rotation=\"0\" xmlns:a=\"urn:x\" a:rotation=\"1\">" + `<android.widget.EditText index="0" class="android.widget.EditText" bounds="[0,0][10,10]" password="true"/>` + "</hierarchy>\n  "
	if _, _, _, err := ParseSource(strings.NewReader(ok), SourceLimits{}); err != nil {
		t.Fatalf("valid source: %v", err)
	}
}

func TestParseSource_HierarchyRootBounds(t *testing.T) {
	cases := []struct {
		name, xml string
		want      driver.Bounds
	}{
		{"declared size", `<hierarchy width="1080" height="2400"><node bounds="[0,0][10,10]" /></hierarchy>`, driver.Bounds{0, 0, 1080, 2400}},
		{"union of children", `<hierarchy><node bounds="[5,6][100,200]" /><node bounds="[0,50][40,300]" /></hierarchy>`, driver.Bounds{0, 6, 100, 300}},
		{"no sized children", `<hierarchy><node bounds="[5,5][5,5]" /></hierarchy>`, driver.Bounds{}},
	}
	for _, tc := range cases {
		root, _, _, err := ParseSource(strings.NewReader(tc.xml), SourceLimits{})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if root.Bounds != tc.want {
			t.Errorf("%s: root.Bounds = %v, want %v", tc.name, root.Bounds, tc.want)
		}
	}
}

const edgeToEdgeSource = `<hierarchy index="0" class="hierarchy" rotation="0" width="1080" height="2201"><android.widget.FrameLayout index="0" package="com.example" class="android.widget.FrameLayout" bounds="[0,0][1080,2400]" displayed="true" enabled="true"><android.widget.TextView index="0" package="com.example" class="android.widget.TextView" text="terms" bounds="[42,2247][1038,2295]" displayed="true" enabled="true"/></android.widget.FrameLayout></hierarchy>`

func TestParseSourceEdgeToEdgeRootCoversWindow(t *testing.T) {
	root, meta, _, err := ParseSource(strings.NewReader(edgeToEdgeSource), SourceLimits{})
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	if root.Bounds != (driver.Bounds{0, 0, 1080, 2400}) {
		t.Fatalf("root.Bounds = %v, want [0 0 1080 2400]", root.Bounds)
	}
	if meta.Height != 2201 {
		t.Fatalf("meta.Height = %d, want 2201", meta.Height)
	}

	inside := strings.Replace(edgeToEdgeSource, "[0,0][1080,2400]", "[0,0][1080,2000]", 1)
	inside = strings.Replace(inside, "[42,2247][1038,2295]", "[42,100][1038,200]", 1)
	root, _, _, err = ParseSource(strings.NewReader(inside), SourceLimits{})
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	if root.Bounds != (driver.Bounds{0, 0, 1080, 2201}) {
		t.Fatalf("root.Bounds = %v, want [0 0 1080 2201]", root.Bounds)
	}
}

func TestParseSource_DrawingOrder(t *testing.T) {
	xmlInput := `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0">
  <node class="a" drawing-order="3" bounds="[0,0][10,10]" />
  <node class="b" bounds="[0,0][10,10]" />
  <node class="c" drawing-order="x" bounds="[0,0][10,10]" />
</hierarchy>`
	root, _, _, err := ParseSource(strings.NewReader(xmlInput), SourceLimits{})
	if err != nil {
		t.Fatal(err)
	}
	got := []int{root.Children[0].DrawingOrder, root.Children[1].DrawingOrder, root.Children[2].DrawingOrder}
	if got[0] != 3 || got[1] != 0 || got[2] != 0 {
		t.Fatalf("DrawingOrder = %v, want [3 0 0]", got)
	}
}
