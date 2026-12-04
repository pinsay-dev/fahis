package assertion

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

func digitsEl(id, text string) distiller.Element {
	return rtlEl(id, text, driver.Bounds{0, 0, 10, 10})
}

func digitsPred(t *testing.T, expected string, mod func(*Predicate)) Predicate {
	t.Helper()
	p := Predicate{Kind: KindDigits, Expected: StringExpected(expected)}
	if mod != nil {
		mod(&p)
	}
	return p
}

func TestDigits(t *testing.T) {
	sys := digitsEl("clock", "12:30")
	sys.Package = "com.android.systemui"
	app := func(e distiller.Element) distiller.Element { e.Package = "dev.app"; return e }
	onlyApp := func(pkg string) bool { return pkg == "dev.app" }
	// iOS: an Adjustable "Other" inside the scroll view, labelled "Vertical scroll bar, 3 pages", value "0%".
	scrollBar := digitsEl("scroll", "0%")
	scrollBar.Name, scrollBar.ScrollIndicator = "Vertical scroll bar, 3 pages", true
	secret := digitsEl("pin", "1234")
	secret.Sensitive = true

	tests := []struct {
		name       string
		els        []distiller.Element
		pred       Predicate
		opts       Options
		wantOK     bool
		wantReason string
		wantCount  int
		detail     []string
		noDetail   []string
	}{
		{name: "indic passes", els: []distiller.Element{digitsEl("a", "الخطوة ١ من ٣")}, pred: digitsPred(t, "arabic_indic", nil), wantOK: true},
		{name: "latin digits fail", els: []distiller.Element{digitsEl("a", "الخطوة 1 من 3")}, pred: digitsPred(t, "arabic_indic", nil),
			wantReason: "mismatch", wantCount: 1, detail: []string{"a ", "U+0031 DIGIT ONE at character 7"}},
		{name: "persian fails arabic_indic", els: []distiller.Element{digitsEl("a", "۱")}, pred: digitsPred(t, "arabic_indic", nil), wantReason: "mismatch", wantCount: 1},
		{name: "persian fails latin", els: []distiller.Element{digitsEl("a", "۱")}, pred: digitsPred(t, "latin", nil), wantReason: "mismatch", wantCount: 1},
		{name: "latin forbids indic", els: []distiller.Element{digitsEl("a", "٢٤°")}, pred: digitsPred(t, "latin", nil), wantReason: "mismatch", wantCount: 1},
		{name: "latin passes", els: []distiller.Element{digitsEl("a", "24°")}, pred: digitsPred(t, "latin", nil), wantOK: true},
		{name: "system ui ignored", els: []distiller.Element{sys, app(digitsEl("a", "٣"))}, pred: digitsPred(t, "arabic_indic", nil),
			opts: Options{AllowsApp: onlyApp}, wantOK: true},
		{name: "system ui counted with nil AllowsApp", els: []distiller.Element{sys}, pred: digitsPred(t, "arabic_indic", nil),
			wantReason: "mismatch", wantCount: 1, detail: []string{"clock"}},
		{name: "scroll indicator ignored", els: []distiller.Element{scrollBar, digitsEl("a", "٣")}, pred: digitsPred(t, "arabic_indic", nil), wantOK: true},
		{name: "scroll indicator ignored, real digit still flagged", els: []distiller.Element{scrollBar, digitsEl("a", "الخطوة 1")},
			pred: digitsPred(t, "arabic_indic", nil), wantReason: "mismatch", wantCount: 1, detail: []string{"a "}, noDetail: []string{"scroll"}},
		{name: "except regex", els: []distiller.Element{digitsEl("a", "CC BY 4.0")},
			pred: digitsPred(t, "arabic_indic", func(p *Predicate) { p.Except = []selector.TextMatch{*selector.RegexText(`CC BY 4\.0`, "")} }), wantOK: true},
		{name: "except contains", els: []distiller.Element{digitsEl("a", "الإصدار 1.2")},
			pred: digitsPred(t, "arabic_indic", func(p *Predicate) { p.Except = []selector.TextMatch{*selector.ContainsText("الإصدار", "")} }), wantOK: true},
		{name: "sensitive ignored", els: []distiller.Element{secret}, pred: digitsPred(t, "arabic_indic", nil), wantOK: true},
		{name: "sensitive never in detail", els: []distiller.Element{secret, digitsEl("b", "7")}, pred: digitsPred(t, "arabic_indic", nil),
			wantReason: "mismatch", wantCount: 1, noDetail: []string{"1234", "pin"}},
		{name: "selector scopes the subtree",
			els: func() []distiller.Element {
				root := digitsEl("root", "")
				root.ParentIndex = -1
				in := digitsEl("in", "5")
				in.ParentIndex = 0
				out := digitsEl("out", "6")
				out.ParentIndex = -1
				return []distiller.Element{root, in, out}
			}(),
			pred:       digitsPred(t, "arabic_indic", func(p *Predicate) { p.Selector = selector.Selector{Atom: selector.Atom{ResourceID: "root"}} }),
			wantReason: "mismatch", wantCount: 1, detail: []string{"in "}, noDetail: []string{"out"}},
		{name: "selector not found", els: []distiller.Element{digitsEl("a", "1")},
			pred:       digitsPred(t, "arabic_indic", func(p *Predicate) { p.Selector = selector.Selector{Atom: selector.Atom{ResourceID: "nope"}} }),
			wantReason: "not_found"},
		{name: "more than five", els: func() []distiller.Element {
			var els []distiller.Element
			for i := 0; i < 7; i++ {
				els = append(els, digitsEl("e", "1"))
			}
			return els
		}(), pred: digitsPred(t, "arabic_indic", nil), wantReason: "mismatch", wantCount: 7, detail: []string{"… and 2 more"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sn := snap(driver.Android, tt.els...)
			sn.Trusted = true
			c, err := Evaluate(tt.pred, sn, tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			if c.Satisfied != tt.wantOK || c.Reason != tt.wantReason || (tt.wantCount != 0 && c.Count != tt.wantCount) {
				t.Fatalf("got satisfied=%v reason=%q count=%d detail=%q", c.Satisfied, c.Reason, c.Count, c.Detail)
			}
			for _, s := range tt.detail {
				if !strings.Contains(c.Detail, s) {
					t.Errorf("detail %q lacks %q", c.Detail, s)
				}
			}
			for _, s := range tt.noDetail {
				if strings.Contains(c.Detail, s) {
					t.Errorf("detail %q contains %q", c.Detail, s)
				}
			}
		})
	}
}

func TestDigitsPredicateJSON(t *testing.T) {
	var p Predicate
	if err := json.Unmarshal([]byte(`{"kind":"digits","expected":"arabic_indic"}`), &p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Normalize(); err != nil {
		t.Fatalf("normalize: %v", err)
	}
	for _, in := range []string{
		`{"kind":"digits","expected":"roman"}`,
		`{"kind":"digits"}`,
		`{"kind":"text","selector":{"role":"text"},"expected":"a","except":[{"value":"x"}]}`,
		`{"kind":"exists"}`,
	} {
		var q Predicate
		if err := json.Unmarshal([]byte(in), &q); err != nil {
			wantInvalid(t, err)
			continue
		}
		_, err := q.Normalize()
		wantInvalid(t, err)
	}
}

// A worker-deserialized snapshot loses ParentIndex-independent trust: digits refuses it instead of evaluating
// incomplete evidence.
func TestDigitsRefusesUntrustedSnapshot(t *testing.T) {
	root := digitsEl("root", "")
	root.ParentIndex = -1
	inner := digitsEl("in", "الخطوة 1")
	inner.ParentIndex = 0
	sn := snap(driver.Android, root, inner)
	sn.Trusted = true
	raw, err := json.Marshal(sn)
	if err != nil {
		t.Fatal(err)
	}
	var back snapshot.Snapshot
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.Trusted {
		t.Fatal("Trusted survived a JSON round trip")
	}
	p := digitsPred(t, "arabic_indic", func(p *Predicate) { p.Selector = selector.Selector{ResourceID: "root"} })
	_, err = Evaluate(p, &back, Options{})
	if ec, ok := errcode.As(err); !ok || ec.Code != errcode.UnsupportedCapability {
		t.Fatalf("got %v, want UNSUPPORTED_CAPABILITY", err)
	}
	if _, err := Evaluate(p, sn, Options{}); err != nil {
		t.Fatalf("local snapshot: %v", err)
	}
}
