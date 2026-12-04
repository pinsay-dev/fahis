package redact

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// Regression tests for REVIEW-p1-core-gpt.md findings 1-6. All values are synthetic.

const (
	synthSecret = "SYNTHETIC_SECRET"
	synthSecond = "SECOND_SECRET"
	synthChild  = "CHILD_SECRET"
)

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return out
}

// mustElements runs Elements and fails the test on error.
func mustElements(t *testing.T, els []distiller.Element, p Policy) int {
	t.Helper()
	n, err := Elements(els, p)
	if err != nil {
		t.Fatalf("Elements: %v", err)
	}
	return n
}

// identityValues lists every string an element carries as identity evidence (snapshot key input).
func identityValues(el distiller.Element) []string {
	id := el.Identity
	vals := []string{id.Class, id.ResourceID, id.AccessibilityID, string(id.Role), id.Name, id.Text}
	return append(vals, id.AncestorPath...)
}

// assertAbsent fails when any of secrets appears in the JSON output or in any element's identity evidence.
func assertAbsent(t *testing.T, els []distiller.Element, secrets ...string) {
	t.Helper()
	out := mustJSON(t, els)
	for _, s := range secrets {
		if bytes.Contains(out, []byte(s)) {
			t.Errorf("%q survived in JSON: %s", s, out)
		}
		for i, el := range els {
			for _, v := range identityValues(el) {
				if strings.Contains(v, s) {
					t.Errorf("%q survived in els[%d] identity evidence %q", s, i, v)
				}
			}
		}
	}
}

// Finding 1: a sensitive element must not publish its own sensitive value as its name.
func TestSensitiveElementOwnValueAsName(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleInput, Sensitive: true, Text: synthSecret, Name: synthSecret, ParentIndex: -1, Actions: []string{},
			Identity: distiller.Identity{Name: synthSecret, Text: synthSecret}},
		{Role: distiller.RoleInput, Sensitive: true, Name: "Password", Text: "OTHER_SECRET", ParentIndex: -1, Actions: []string{},
			Identity: distiller.Identity{Name: "Password", Text: "OTHER_SECRET"}},
	}
	mustElements(t, els, Policy{})
	assertAbsent(t, els, synthSecret, "OTHER_SECRET")
	if els[0].Name != Replacement {
		t.Errorf("els[0].Name = %q, want %q", els[0].Name, Replacement)
	}
	if els[1].Name != "Password" {
		t.Errorf("unrelated label changed: els[1].Name = %q, want %q", els[1].Name, "Password")
	}
}

// Finding 1: a receiver already sensitive (configured ID, ancestry) still gets an exposed name replaced.
func TestAlreadySensitiveDuplicateReceiver(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleInput, Sensitive: true, Text: synthSecret, ParentIndex: -1, Actions: []string{}},
		{Role: distiller.RoleText, ResourceID: "app:id/private", AccessibilityID: "private", Name: synthSecret, ParentIndex: -1, Actions: []string{}},
		{Role: distiller.RoleContainer, AccessibilityID: "box", ParentIndex: -1, Actions: []string{}},
		{Role: distiller.RoleText, Name: synthSecret, FullName: synthSecret, ParentIndex: 2, Actions: []string{}},
	}
	mustElements(t, els, Policy{SensitiveIDs: []string{"private", "box"}})
	assertAbsent(t, els, synthSecret)
	for _, i := range []int{1, 3} {
		if !els[i].Sensitive || els[i].Name != Replacement {
			t.Errorf("els[%d] = sensitive %v name %q, want sensitive with name %q", i, els[i].Sensitive, els[i].Name, Replacement)
		}
	}
}

// Finding 2: duplicate exposure propagates to descendants and secondary duplicates (fixed point).
func TestDuplicateExposureClosure(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleInput, Sensitive: true, Text: synthSecret, ParentIndex: -1, Actions: []string{}},       // A
		{Role: distiller.RoleContainer, Name: synthSecret, Text: synthSecond, ParentIndex: -1, Actions: []string{}}, // B
		{Role: distiller.RoleText, Text: synthChild, ParentIndex: 1, Actions: []string{}},                           // C, child of B
		{Role: distiller.RoleText, Text: synthSecond, ParentIndex: -1, Actions: []string{}},                         // D
	}
	mustElements(t, els, Policy{})
	for i := range els {
		if !els[i].Sensitive {
			t.Errorf("els[%d].Sensitive = false, want true", i)
		}
	}
	assertAbsent(t, els, synthSecret, synthSecond, synthChild)
}

// Finding 3: pruning keeps a sensitive-ID wrapper so its single retained child is redacted.
func TestDistillRedactPrunedSensitiveIDAncestor(t *testing.T) {
	ids := []string{"private_section"}
	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: driver.Viewport{Width: 1080, Height: 2400},
		Root: &driver.RawNode{
			Class: "android.widget.FrameLayout", ResourceID: "app:id/private_section",
			Bounds: driver.Bounds{0, 0, 1080, 2400}, Enabled: true,
			Children: []*driver.RawNode{
				{Class: "android.widget.TextView", Text: synthSecret, Bounds: driver.Bounds{0, 0, 500, 100}, Enabled: true},
			},
		},
	}
	res, err := distiller.Distill(obs, distiller.Options{SensitiveIDs: ids})
	if err != nil {
		t.Fatalf("Distill: %v", err)
	}
	mustElements(t, res.Elements, Policy{SensitiveIDs: ids})
	assertAbsent(t, res.Elements, synthSecret)
	if len(res.Elements) != 2 || !res.Elements[1].Sensitive {
		t.Fatalf("elements = %+v, want kept wrapper and sensitive child", res.Elements)
	}
}

// Finding 3: pruning keeps a secure-metadata wrapper so its single retained child is redacted.
func TestDistillRedactPrunedPasswordAncestor(t *testing.T) {
	obs := &driver.RawObservation{
		Platform: driver.Android,
		Viewport: driver.Viewport{Width: 1080, Height: 2400},
		Root: &driver.RawNode{
			Class: "android.widget.FrameLayout", Password: true,
			Bounds: driver.Bounds{0, 0, 1080, 2400}, Enabled: true,
			Children: []*driver.RawNode{
				{Class: "android.widget.TextView", Text: synthSecret, Bounds: driver.Bounds{0, 0, 500, 100}, Enabled: true},
			},
		},
	}
	res, err := distiller.Distill(obs, distiller.Options{})
	if err != nil {
		t.Fatalf("Distill: %v", err)
	}
	mustElements(t, res.Elements, Policy{})
	assertAbsent(t, res.Elements, synthSecret)
	if len(res.Elements) != 2 || !res.Elements[1].Sensitive {
		t.Fatalf("elements = %+v, want kept wrapper and sensitive child", res.Elements)
	}
}

// Finding 4: values learned from sensitive elements are redacted inside both ID fields.
func TestKnownValuesInsideIDs(t *testing.T) {
	t.Run("metadata_derived", func(t *testing.T) {
		els := []distiller.Element{
			{Role: distiller.RoleInput, Sensitive: true, Text: synthSecret, ParentIndex: -1, Actions: []string{}},
			{Role: distiller.RoleButton, ResourceID: "app:id/" + synthSecret, AccessibilityID: synthSecret, ParentIndex: -1, Actions: []string{},
				Identity: distiller.Identity{ResourceID: "app:id/" + synthSecret, AccessibilityID: synthSecret}},
			{Role: distiller.RoleButton, AccessibilityID: "x_" + synthSecret + "_y", ParentIndex: -1, Actions: []string{},
				Identity: distiller.Identity{AccessibilityID: "x_" + synthSecret + "_y"}},
		}
		mustElements(t, els, Policy{})
		assertAbsent(t, els, synthSecret)
		for _, i := range []int{1, 2} {
			if !els[i].IDRedacted {
				t.Errorf("els[%d].IDRedacted = false, want true", i)
			}
		}
		if els[1].ResourceID != Replacement || els[1].AccessibilityID != Replacement || els[2].AccessibilityID != Replacement {
			t.Errorf("IDs not replaced: %+v %+v", els[1], els[2])
		}
	})
	t.Run("configured_id_derived", func(t *testing.T) {
		els := []distiller.Element{
			{Role: distiller.RoleText, AccessibilityID: "pin_box", Text: synthSecond, ParentIndex: -1, Actions: []string{}},
			{Role: distiller.RoleButton, ResourceID: "app:id/btn_" + synthSecond, ParentIndex: -1, Actions: []string{},
				Identity: distiller.Identity{ResourceID: "app:id/btn_" + synthSecond}},
			{Role: distiller.RoleButton, AccessibilityID: synthSecond + "_go", ParentIndex: -1, Actions: []string{},
				Identity: distiller.Identity{AccessibilityID: synthSecond + "_go"}},
		}
		mustElements(t, els, Policy{SensitiveIDs: []string{"pin_box"}})
		assertAbsent(t, els, synthSecond)
		if !els[1].IDRedacted || !els[2].IDRedacted {
			t.Errorf("IDRedacted = (%v, %v), want both true", els[1].IDRedacted, els[2].IDRedacted)
		}
	})
}

// Finding 5: a redacted ancestor ID does not survive in descendants' ancestor paths.
func TestAncestorPathRebuiltAfterIDRedaction(t *testing.T) {
	obs := func() *driver.RawObservation {
		return &driver.RawObservation{
			Platform: driver.Android,
			Viewport: driver.Viewport{Width: 1080, Height: 2400},
			Root: &driver.RawNode{
				Class: "android.widget.LinearLayout", ResourceID: "app:id/" + synthSecret, Clickable: true,
				Bounds: driver.Bounds{0, 0, 1080, 2400}, Enabled: true,
				Children: []*driver.RawNode{
					{Class: "android.widget.Button", ResourceID: "app:id/ok", Text: "OK", Clickable: true,
						Bounds: driver.Bounds{0, 0, 500, 100}, Enabled: true},
					{Class: "android.widget.EditText", Editable: true, Password: true, Text: "LEARNED_SECRET",
						Bounds: driver.Bounds{0, 200, 500, 300}, Enabled: true},
					{Class: "android.view.View", ResourceID: "app:id/wrap_LEARNED_SECRET", Clickable: true,
						Bounds: driver.Bounds{0, 400, 500, 600}, Enabled: true,
						Children: []*driver.RawNode{
							{Class: "android.widget.TextView", Text: "Inside", Bounds: driver.Bounds{0, 400, 500, 500}, Enabled: true},
						}},
				},
			},
		}
	}
	res, err := distiller.Distill(obs(), distiller.Options{})
	if err != nil {
		t.Fatalf("Distill: %v", err)
	}
	if !strings.Contains(strings.Join(res.Elements[1].Identity.AncestorPath, ","), synthSecret) {
		t.Fatalf("setup: child path %v should carry the parent ID before redaction", res.Elements[1].Identity.AncestorPath)
	}
	mustElements(t, res.Elements, Policy{SecretValues: []string{synthSecret}})
	assertAbsent(t, res.Elements, synthSecret, "LEARNED_SECRET")
	if got, want := strings.Join(res.Elements[1].Identity.AncestorPath, ","), "button|"+Replacement; got != want {
		t.Errorf("child path = %q, want %q", got, want)
	}
	last := res.Elements[len(res.Elements)-1]
	if got, want := strings.Join(last.Identity.AncestorPath, ","), "button|"+Replacement+",button|"+Replacement; got != want {
		t.Errorf("grandchild path = %q, want %q", got, want)
	}
}

// Findings 1, 2, 4, 5: values learned only from sensitive elements (never in SecretValues) do not survive.
func TestNoLearnedValueSurvives(t *testing.T) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	rng := rand.New(rand.NewSource(7))
	randSecret := func() string {
		b := make([]byte, 8+rng.Intn(8))
		for i := range b {
			b[i] = alphabet[rng.Intn(len(alphabet))]
		}
		return "S" + string(b)
	}
	for iter := 0; iter < 300; iter++ {
		n := 2 + rng.Intn(12)
		els := make([]distiller.Element, n)
		for i := range els {
			parent := -1
			if i > 0 && rng.Intn(2) == 1 {
				parent = rng.Intn(i)
			}
			els[i] = distiller.Element{Role: distiller.RoleText, ParentIndex: parent, Actions: []string{}}
		}
		var configured []string
		var secrets []string
		// Seed sensitivity on distinct elements: secure metadata or a configured ID, each with its own secret text.
		seeded := make([]bool, n)
		var free []int
		for k := 0; k < 1+rng.Intn(3); k++ {
			i := rng.Intn(n)
			if seeded[i] {
				continue
			}
			seeded[i] = true
			sec := randSecret()
			secrets = append(secrets, sec)
			els[i].Text = sec
			els[i].Identity.Text = sec
			if rng.Intn(2) == 0 {
				els[i].Sensitive = true
			} else {
				id := "cfg_" + randSecret()
				els[i].AccessibilityID = id
				els[i].Identity.AccessibilityID = id
				configured = append(configured, id)
			}
		}
		for i := range els {
			if !seeded[i] {
				free = append(free, i)
			}
		}
		if len(free) == 0 {
			continue
		}
		// Expose secrets on other elements: exact names/texts, IDs containing them; exposed elements carry further
		// secrets.
		for k := 0; k < 1+rng.Intn(6) && len(free) > 0; k++ {
			pick := rng.Intn(len(free))
			el := &els[free[pick]]
			free = append(free[:pick], free[pick+1:]...) // each element is exposed once, so no anchor is overwritten
			sec := secrets[rng.Intn(len(secrets))]
			switch rng.Intn(5) {
			case 0:
				el.Name, el.Identity.Name = sec, sec
			case 1:
				if el.Text == "" {
					el.Text, el.Identity.Text = sec, sec
				}
			case 2:
				el.ResourceID = "app:id/x_" + sec
				el.Identity.ResourceID = el.ResourceID
			case 3:
				el.AccessibilityID = sec + "_btn"
				el.Identity.AccessibilityID = el.AccessibilityID
			case 4:
				el.Name, el.Identity.Name = sec, sec
				if el.Text == "" {
					next := randSecret()
					secrets = append(secrets, next)
					el.Text, el.Identity.Text = next, next
				}
			}
		}
		for i := range els {
			if pi := els[i].ParentIndex; pi >= 0 {
				els[i].Identity.AncestorPath = append(append([]string(nil), els[pi].Identity.AncestorPath...),
					string(els[pi].Role)+"|"+els[pi].AccessibilityID+els[pi].ResourceID)
			}
		}
		mustElements(t, els, Policy{SensitiveIDs: configured})
		assertAbsent(t, els, secrets...)
		if t.Failed() {
			t.Fatalf("iter %d failed", iter)
		}
	}
}

// Finding 6: configured secrets are matched across newlines and Write boundaries.
func TestNewWriterMultilineSecrets(t *testing.T) {
	cases := []struct {
		name   string
		secret string
		writes []string
		want   string
	}{
		{"lf_one_write", "SYNTHETIC_FIRST\nSYNTHETIC_SECOND",
			[]string{"token=SYNTHETIC_FIRST\nSYNTHETIC_SECOND\n"}, "token=[REDACTED]\n"},
		{"crlf_one_write", "SYNTHETIC_FIRST\r\nSYNTHETIC_SECOND",
			[]string{"token=SYNTHETIC_FIRST\r\nSYNTHETIC_SECOND\r\n"}, "token=[REDACTED]\r\n"},
		{"lf_split_at_newline", "SYNTHETIC_FIRST\nSYNTHETIC_SECOND",
			[]string{"a SYNTHETIC_FIRST\n", "SYNTHETIC_SECOND b\n"}, "a [REDACTED] b\n"},
		{"crlf_split_inside_crlf", "SYNTHETIC_FIRST\r\nSYNTHETIC_SECOND",
			[]string{"a SYNTHETIC_FIRST\r", "\nSYNTHETIC_SEC", "OND b\r\n"}, "a [REDACTED] b\r\n"},
		{"partial_tail_at_close", "SYNTHETIC_FIRST\nSYNTHETIC_SECOND",
			[]string{"x\ntail SYNTHETIC_FIRST\n", "SYNTHETIC_SECOND"}, "x\ntail [REDACTED]"},
		{"prefix_only_at_close", "SYNTHETIC_FIRST\nSYNTHETIC_SECOND",
			[]string{"end SYNTHETIC_FIRST\nSYN"}, "end SYNTHETIC_FIRST\nSYN"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			w := NewWriter(&buf, Policy{SecretValues: []string{tc.secret}})
			for _, s := range tc.writes {
				if n, err := w.Write([]byte(s)); err != nil || n != len(s) {
					t.Fatalf("Write(%q) = (%d, %v)", s, n, err)
				}
				if bytes.Contains(buf.Bytes(), []byte("SYNTHETIC_FIRST\nSYNTHETIC_SECOND")) ||
					bytes.Contains(buf.Bytes(), []byte("SYNTHETIC_FIRST\r\nSYNTHETIC_SECOND")) {
					t.Fatalf("secret flushed before Close: %q", buf.String())
				}
			}
			if err := w.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
			if got := buf.String(); got != tc.want {
				t.Fatalf("output = %q, want %q", got, tc.want)
			}
		})
	}
}

// Line detectors still run per complete line after secret scrubbing.
func TestNewWriterDetectorsPerLine(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf, Policy{SecretValues: []string{"SYNTHETIC_TOKEN"}, DetectEmail: true})
	for _, s := range []string{"mail user@exa", "mple.com SYNTHETIC_", "TOKEN\nlast a@b.io"} {
		if _, err := w.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "mail [REDACTED] [REDACTED]\nlast [REDACTED]"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}
