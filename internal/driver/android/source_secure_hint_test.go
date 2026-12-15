package android

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
)

// Attributes as UIA2 reports them on API 34 (live probe, 2026-12-15): an empty secure EditText has text = hint and
// showing-hint="true"; after typing, text is the masked value and showing-hint="false".
const (
	secureEmptyAttrs = `class="android.widget.EditText" package="com.example.app" text="Password" hint="Password" password="true" showing-hint="true" enabled="true" focusable="true" clickable="true" displayed="true"`
	secureTypedAttrs = `class="android.widget.EditText" package="com.example.app" text="s3cr3tvalue" hint="Password" password="true" showing-hint="false" enabled="true" focusable="true" clickable="true" displayed="true"`
	plainEmptyAttrs  = `class="android.widget.EditText" package="com.example.app" text="Email" hint="Email" password="false" showing-hint="true" enabled="true" focusable="true" clickable="true" displayed="true"`
)

func parseOne(t *testing.T, attrs string) *driver.RawNode {
	t.Helper()
	xmlInput := `<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>
<hierarchy rotation="0" width="1080" height="2400">
  <android.widget.FrameLayout class="android.widget.FrameLayout" package="com.example.app" bounds="[0,0][1080,2400]" enabled="true" displayed="true">
    <android.widget.EditText ` + attrs + ` bounds="[52,608][1027,734]" />
  </android.widget.FrameLayout>
</hierarchy>`
	root, _, _, err := ParseSource(strings.NewReader(xmlInput), SourceLimits{})
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	return root
}

func editText(root *driver.RawNode) *driver.RawNode {
	return root.Children[0].Children[0]
}

func TestParseSource_SecureFieldHint(t *testing.T) {
	tests := []struct {
		name     string
		attrs    string
		wantText string
	}{
		{"empty secure field shows its hint", secureEmptyAttrs, ""},
		{"empty secure field without showing-hint, text equals hint", strings.Replace(secureEmptyAttrs, ` showing-hint="true"`, "", 1), ""},
		{"typed secure field", secureTypedAttrs, "s3cr3tvalue"},
		{"typed secure field without showing-hint", strings.Replace(secureTypedAttrs, ` showing-hint="false"`, "", 1), "s3cr3tvalue"},
		{"secure field, showing-hint false wins over text equal to hint", strings.Replace(secureEmptyAttrs, `showing-hint="true"`, `showing-hint="false"`, 1), "Password"},
		{"non-secure field unchanged", plainEmptyAttrs, "Email"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			n := editText(parseOne(t, tc.attrs))
			if n.Text != tc.wantText {
				t.Errorf("Text = %q, want %q", n.Text, tc.wantText)
			}
			if n.Hint == "" {
				t.Errorf("Hint = %q, want kept", n.Hint)
			}
		})
	}
}

func distillRedact(t *testing.T, root *driver.RawNode) []distiller.Element {
	t.Helper()
	obs := &driver.RawObservation{
		Platform: driver.Android,
		AppID:    "com.example.app",
		Context:  driver.ContextNative,
		Viewport: driver.Viewport{Width: 1080, Height: 2400, Unit: "px"},
		Root:     root,
	}
	res, err := distiller.Distill(obs, distiller.Options{})
	if err != nil {
		t.Fatalf("Distill: %v", err)
	}
	if _, err := redact.Elements(res.Elements, redact.Policy{}); err != nil {
		t.Fatalf("redact.Elements: %v", err)
	}
	return res.Elements
}

func TestSecureFieldHintLabelResolves(t *testing.T) {
	els := distillRedact(t, parseOne(t, secureEmptyAttrs))
	idx, err := selector.Resolve(selector.Selector{Atom: selector.Atom{Label: &selector.TextMatch{Value: "Password"}}}, els)
	if err != nil {
		t.Fatalf("label Password: %v (elements %+v)", err, els)
	}
	if !els[idx].Sensitive {
		t.Errorf("resolved element is not sensitive: %+v", els[idx])
	}
	if els[idx].Name == redact.Replacement || els[idx].Name != "Password" {
		t.Errorf("Name = %q, want %q", els[idx].Name, "Password")
	}
}

func TestSecureFieldTypedValueStillRedacted(t *testing.T) {
	els := distillRedact(t, parseOne(t, secureTypedAttrs))
	found := false
	for _, e := range els {
		if strings.Contains(e.Text, "s3cr3tvalue") || strings.Contains(e.Name, "s3cr3tvalue") || strings.Contains(e.FullText, "s3cr3tvalue") {
			t.Fatalf("typed value leaked: %+v", e)
		}
		if e.Sensitive && e.Text == redact.Replacement {
			found = true
		}
	}
	if !found {
		t.Fatalf("no sensitive element with redacted text: %+v", els)
	}
}
