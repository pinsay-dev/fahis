package redact

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"reflect"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

func boolPtr(b bool) *bool { return &b }

func TestPasswordElementRedactedAndFlagsCleared(t *testing.T) {
	els := []distiller.Element{
		{
			Role:            distiller.RoleInput,
			Name:            "Password",
			Text:            "s3cr3t!",
			FullText:        "s3cr3t!_untruncated",
			Sensitive:       true,
			HasBidiControls: true,
			MixedScript:     true,
			Truncated:       true,
			ParentIndex:     -1,
			Actions:         []string{"fill"},
			Identity: distiller.Identity{
				Role: distiller.RoleInput,
				Name: "Password",
				Text: "s3cr3t!_untruncated",
			},
		},
	}

	n := mustElements(t, els, Policy{})
	if n != 1 {
		t.Fatalf("Elements() = %d, want 1", n)
	}
	got := els[0]
	if !got.Sensitive {
		t.Error("Sensitive = false, want true")
	}
	if got.Name != "Password" {
		t.Errorf("Name = %q, want %q (label should stay readable)", got.Name, "Password")
	}
	if got.Text != Replacement {
		t.Errorf("Text = %q, want %q", got.Text, Replacement)
	}
	if got.FullText != "" {
		t.Errorf("FullText = %q, want empty", got.FullText)
	}
	if got.HasBidiControls {
		t.Error("HasBidiControls = true, want false")
	}
	if got.MixedScript {
		t.Error("MixedScript = true, want false")
	}
	if got.Truncated {
		t.Error("Truncated = true, want false")
	}
	if got.Identity.Name != "" || got.Identity.Text != "" {
		t.Errorf("Identity Name/Text not cleared: %+v", got.Identity)
	}
}

func TestConfiguredAccessibilityID(t *testing.T) {
	els := []distiller.Element{
		{
			Role:            distiller.RoleInput,
			Name:            "National ID",
			Text:            "1029384756",
			AccessibilityID: "national_id_field",
			ParentIndex:     -1,
			Actions:         []string{},
		},
	}

	n := mustElements(t, els, Policy{SensitiveIDs: []string{"national_id_field"}})
	if n != 1 {
		t.Fatalf("Elements() = %d, want 1", n)
	}
	if !els[0].Sensitive {
		t.Error("Sensitive = false, want true")
	}
	if els[0].Text != Replacement {
		t.Errorf("Text = %q, want %q", els[0].Text, Replacement)
	}
	if els[0].Name != "National ID" {
		t.Errorf("Name = %q, want %q", els[0].Name, "National ID")
	}
	if els[0].IDRedacted {
		t.Error("IDRedacted = true, want false")
	}
}

func TestConfiguredLabelNFC(t *testing.T) {
	// NFD "Cafe\u0301" vs NFC "Caf\u00e9"
	els := []distiller.Element{
		{
			Role:        distiller.RoleInput,
			Name:        "Cafe\u0301",
			Text:        "secret-pin",
			ParentIndex: -1,
			Actions:     []string{},
		},
	}

	n := mustElements(t, els, Policy{SensitiveLabels: []string{"Caf\u00e9"}})
	if n != 1 {
		t.Fatalf("Elements() = %d, want 1", n)
	}
	if !els[0].Sensitive {
		t.Error("Sensitive = false, want true")
	}
	if els[0].Text != Replacement {
		t.Errorf("Text = %q, want %q", els[0].Text, Replacement)
	}
	if els[0].Name != "Cafe\u0301" {
		t.Errorf("Name = %q, want %q", els[0].Name, "Cafe\u0301")
	}
}

func TestDescendantPropagationThreeLevels(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleContainer, ResourceID: "secret_box", ParentIndex: -1, Actions: []string{}},
		{Role: distiller.RoleContainer, Text: "level-1", ParentIndex: 0, Actions: []string{}},
		{Role: distiller.RoleContainer, Text: "level-2", ParentIndex: 1, Actions: []string{}},
		{Role: distiller.RoleText, Text: "level-3", HasBidiControls: true, MixedScript: true, ParentIndex: 2, Actions: []string{}},
	}

	n := mustElements(t, els, Policy{SensitiveIDs: []string{"secret_box"}})
	if n != 4 {
		t.Fatalf("Elements() = %d, want 4", n)
	}
	for i, el := range els {
		if !el.Sensitive {
			t.Errorf("els[%d].Sensitive = false, want true", i)
		}
		if i > 0 && el.Text != Replacement {
			t.Errorf("els[%d].Text = %q, want %q", i, el.Text, Replacement)
		}
		if el.HasBidiControls || el.MixedScript {
			t.Errorf("els[%d] flags not cleared", i)
		}
	}
}

func TestDuplicateExposure(t *testing.T) {
	els := []distiller.Element{
		{
			Role:        distiller.RoleInput,
			Name:        "Password",
			Text:        "hunter2",
			Sensitive:   true,
			ParentIndex: -1,
			Actions:     []string{},
		},
		{
			Role:        distiller.RoleText,
			Name:        "Echo",
			Text:        "hunter2",
			ParentIndex: -1,
			Actions:     []string{},
		},
		{
			Role:        distiller.RoleText,
			Name:        "hunter2",
			FullName:    "hunter2",
			ParentIndex: -1,
			Actions:     []string{},
		},
	}

	n := mustElements(t, els, Policy{})
	if n != 3 {
		t.Fatalf("Elements() = %d, want 3", n)
	}
	if !els[1].Sensitive || els[1].Text != Replacement || els[1].Name != "Echo" {
		t.Errorf("duplicate TextView = %+v", els[1])
	}
	if !els[2].Sensitive || els[2].Name != Replacement || els[2].FullName != "" {
		t.Errorf("duplicate Name element = %+v", els[2])
	}
}

func TestSecretInsideResourceID(t *testing.T) {
	els := []distiller.Element{
		{
			Role:        distiller.RoleButton,
			Name:        "Submit",
			ResourceID:  "com.app:id/btn_tok998877_ok",
			ParentIndex: -1,
			Actions:     []string{"tap"},
		},
	}

	n := mustElements(t, els, Policy{SecretValues: []string{"tok998877"}})
	if n != 1 {
		t.Fatalf("Elements() = %d, want 1", n)
	}
	if els[0].ResourceID != Replacement {
		t.Errorf("ResourceID = %q, want %q", els[0].ResourceID, Replacement)
	}
	if !els[0].IDRedacted {
		t.Error("IDRedacted = false, want true")
	}
	if els[0].Name != "Submit" {
		t.Errorf("Name = %q, want %q", els[0].Name, "Submit")
	}
}

func TestTextLongestFirst(t *testing.T) {
	p := Policy{SecretValues: []string{"abc", "abcdef", ""}}
	if got := Text("token=abcdef!", p); got != "token=[REDACTED]!" {
		t.Errorf("Text() = %q, want %q", got, "token=[REDACTED]!")
	}
	if got := Text("token=abc!", p); got != "token=[REDACTED]!" {
		t.Errorf("Text() = %q, want %q", got, "token=[REDACTED]!")
	}
}

func TestEmailAndPhoneDetection(t *testing.T) {
	input := "Email user.name+1@example.com or call ٠٥٠ ١٢٣ ٤٥٦٧ or +966 50 123 4567 (short 123-4567)"

	// Disabled: untouched.
	if got := Text(input, Policy{}); got != input {
		t.Errorf("disabled Text() = %q, want unchanged", got)
	}

	// Email only.
	wantEmail := "Email [REDACTED] or call ٠٥٠ ١٢٣ ٤٥٦٧ or +966 50 123 4567 (short 123-4567)"
	if got := Text(input, Policy{DetectEmail: true}); got != wantEmail {
		t.Errorf("email-only Text() = %q, want %q", got, wantEmail)
	}

	// Phone only (Arabic-Indic and international redacted; 7-digit left alone).
	wantPhone := "Email user.name+1@example.com or call [REDACTED] or [REDACTED] (short 123-4567)"
	if got := Text(input, Policy{DetectPhone: true}); got != wantPhone {
		t.Errorf("phone-only Text() = %q, want %q", got, wantPhone)
	}

	// Both via Elements.
	els := []distiller.Element{
		{
			Role:        distiller.RoleText,
			Name:        "Contact ٠٥٠ ١٢٣ ٤٥٦٧",
			Text:        "user@example.org",
			ParentIndex: -1,
			Actions:     []string{},
		},
	}
	n := mustElements(t, els, Policy{DetectEmail: true, DetectPhone: true})
	if n != 1 {
		t.Fatalf("Elements() = %d, want 1", n)
	}
	if els[0].Name != "Contact [REDACTED]" || els[0].Text != Replacement {
		t.Errorf("els[0] = Name:%q Text:%q", els[0].Name, els[0].Text)
	}
}

func TestNewWriterSplitAcrossWrites(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf, Policy{SecretValues: []string{"my-secret-token"}})

	if n, err := w.Write([]byte("line1 my-sec")); err != nil || n != 12 {
		t.Fatalf("Write 1 = (%d, %v)", n, err)
	}
	if buf.Len() != 0 {
		t.Fatalf("buffer flushed before newline: %q", buf.String())
	}
	if n, err := w.Write([]byte("ret-token end\npartial my-secret-token")); err != nil || n != 37 {
		t.Fatalf("Write 2 = (%d, %v)", n, err)
	}
	if got, want := buf.String(), "line1 [REDACTED] end\n"; got != want {
		t.Fatalf("after Write 2: %q, want %q", got, want)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("Close() error: %v", err)
	}
	if got, want := buf.String(), "line1 [REDACTED] end\npartial [REDACTED]"; got != want {
		t.Fatalf("after Close: %q, want %q", got, want)
	}
}

func TestUntouchedElementUnchanged(t *testing.T) {
	untouched := distiller.Element{
		Ref:             "snap_1:1",
		Key:             "k_1234",
		Role:            distiller.RoleButton,
		Name:            "Sign in",
		Text:            "Sign in",
		ResourceID:      "com.app:id/login",
		AccessibilityID: "login_btn",
		Bounds:          driver.Bounds{10, 20, 100, 60},
		Enabled:         true,
		Visible:         true,
		Focusable:       boolPtr(true),
		Focused:         boolPtr(false),
		Checked:         boolPtr(false),
		Selected:        boolPtr(false),
		LayoutDirection: "ltr",
		DirectionSource: "platform",
		Sensitive:       false,
		HasBidiControls: true,
		MixedScript:     true,
		ParentKey:       "k_0001",
		Truncated:       true,
		Actions:         []string{"tap"},
		FullName:        "Sign in now",
		FullText:        "Sign in now",
		ParentIndex:     0,
		IDRedacted:      false,
		Handle:          "h_1",
		Identity: distiller.Identity{
			Class:           "android.widget.Button",
			ResourceID:      "com.app:id/login",
			AccessibilityID: "login_btn",
			Role:            distiller.RoleButton,
			AncestorPath:    []string{"container|root"},
			SiblingIndex:    0,
			Name:            "Sign in now",
			Text:            "Sign in now",
			Bounds:          driver.Bounds{10, 20, 100, 60},
		},
	}

	before := untouched
	before.Actions = append([]string(nil), untouched.Actions...)
	before.Identity.AncestorPath = append([]string(nil), untouched.Identity.AncestorPath...)

	root := distiller.Element{
		Role:            distiller.RoleContainer,
		AccessibilityID: "root",
		ParentIndex:     -1,
		Actions:         []string{},
		Identity:        distiller.Identity{Role: distiller.RoleContainer, AccessibilityID: "root"},
	}
	els := []distiller.Element{
		root,
		untouched,
		{
			Role:        distiller.RoleInput,
			Name:        "Password",
			Text:        "topsecret",
			Sensitive:   true,
			ParentIndex: -1,
			Actions:     []string{},
		},
	}

	n := mustElements(t, els, Policy{
		SensitiveIDs:    []string{"other_id"},
		SensitiveLabels: []string{"Other Label"},
		SecretValues:    []string{"unrelated_secret"},
		DetectEmail:     true,
		DetectPhone:     true,
	})
	if n != 1 {
		t.Fatalf("Elements() = %d, want 1", n)
	}
	if !reflect.DeepEqual(els[1], before) {
		t.Errorf("untouched element changed:\ngot:  %+v\nwant: %+v", els[1], before)
	}
}

func TestNoSecretSurvives(t *testing.T) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	rng := rand.New(rand.NewSource(1))

	randSecret := func() string {
		n := 4 + rng.Intn(13) // length 4..16
		b := make([]byte, n)
		for i := range b {
			b[i] = alphabet[rng.Intn(len(alphabet))]
		}
		return string(b)
	}

	for iter := 0; iter < 200; iter++ {
		numSecrets := 1 + rng.Intn(5)
		secrets := make([]string, numSecrets)
		for i := range secrets {
			secrets[i] = randSecret()
		}

		numEls := 1 + rng.Intn(10)
		els := make([]distiller.Element, numEls)
		for i := range els {
			parent := -1
			if i > 0 && rng.Intn(2) == 1 {
				parent = rng.Intn(i)
			}
			els[i] = distiller.Element{
				Role:        distiller.RoleText,
				ParentIndex: parent,
				Sensitive:   rng.Intn(4) == 0,
				Actions:     []string{},
			}
		}

		// Place each secret in one or more random fields of random elements.
		for _, sec := range secrets {
			placements := 1 + rng.Intn(3)
			for k := 0; k < placements; k++ {
				el := &els[rng.Intn(numEls)]
				val := sec
				if rng.Intn(2) == 1 {
					val = "pre_" + sec + "_post"
				}
				switch rng.Intn(6) {
				case 0:
					el.ResourceID = val
				case 1:
					el.AccessibilityID = val
				case 2:
					el.Name = val
				case 3:
					el.Text = val
				case 4:
					el.FullName = val
				case 5:
					el.FullText = val
				}
			}
		}

		p := Policy{
			SecretValues: secrets,
			DetectEmail:  rng.Intn(2) == 1,
			DetectPhone:  rng.Intn(2) == 1,
		}
		mustElements(t, els, p)

		out, err := json.Marshal(els)
		if err != nil {
			t.Fatalf("iter %d: json.Marshal failed: %v", iter, err)
		}
		for _, sec := range secrets {
			if len(sec) >= 4 && bytes.Contains(out, []byte(sec)) {
				t.Fatalf("iter %d: secret %q survived in JSON output: %s", iter, sec, string(out))
			}
		}
	}
}
