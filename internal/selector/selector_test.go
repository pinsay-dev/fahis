package selector

import (
	"slices"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func boolPtr(v bool) *bool { return &v }

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		sel     Selector
		wantErr bool
	}{
		{
			name:    "empty selector",
			sel:     Selector{},
			wantErr: true,
		},
		{
			name: "within alone rejected",
			sel: Selector{
				Within: &Atom{Role: string(distiller.RoleButton)},
			},
			wantErr: true,
		},
		{
			name: "state alone rejected",
			sel: Selector{
				State: &State{Enabled: boolPtr(true)},
			},
			wantErr: true,
		},
		{
			name: "within and state without atom rejected",
			sel: Selector{
				Within: &Atom{Role: string(distiller.RoleContainer)},
				State:  &State{Enabled: boolPtr(true)},
			},
			wantErr: true,
		},
		{
			name: "invalid role",
			sel: Selector{
				Atom: Atom{Role: "not_a_role"},
			},
			wantErr: true,
		},
		{
			name: "invalid text profile",
			sel: Selector{
				Atom: Atom{Text: &TextMatch{Value: "ok", Match: arabic.Profile("bogus")}},
			},
			wantErr: true,
		},
		{
			name: "invalid name profile",
			sel: Selector{
				Atom: Atom{Name: &TextMatch{Value: "ok", Match: arabic.Profile("bogus")}},
			},
			wantErr: true,
		},
		{
			name: "empty within rejected",
			sel: Selector{
				Atom:   Atom{Role: string(distiller.RoleButton)},
				Within: &Atom{},
			},
			wantErr: true,
		},
		{
			name: "within invalid role rejected",
			sel: Selector{
				Atom:   Atom{Role: string(distiller.RoleButton)},
				Within: &Atom{Role: "bogus"},
			},
			wantErr: true,
		},
		{
			name: "empty state rejected",
			sel: Selector{
				Atom:  Atom{Role: string(distiller.RoleButton)},
				State: &State{},
			},
			wantErr: true,
		},
		{
			name: "valid resourceId only",
			sel:  Selector{Atom: Atom{ResourceID: "com.app:id/ok"}},
		},
		{
			name: "valid accessibilityId only",
			sel:  Selector{Atom: Atom{AccessibilityID: "submit_btn"}},
		},
		{
			name: "valid role only",
			sel:  Selector{Atom: Atom{Role: string(distiller.RoleButton)}},
		},
		{
			name: "valid text with default profile",
			sel:  Selector{Atom: Atom{Text: &TextMatch{Value: "Save"}}},
		},
		{
			name: "valid name with ar-search",
			sel:  Selector{Atom: Atom{Name: &TextMatch{Value: "احمد", Match: arabic.ARSearch}}},
		},
		{
			name: "valid full selector",
			sel: Selector{
				Atom:   Atom{Role: string(distiller.RoleButton), Text: &TextMatch{Value: "OK", Match: arabic.NFC}},
				Within: &Atom{Role: string(distiller.RoleContainer)},
				State:  &State{Enabled: boolPtr(true)},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.sel.Validate()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Validate() = nil, want INVALID_INPUT")
				}
				if got := errcode.CodeOf(err); got != errcode.InvalidInput {
					t.Fatalf("Validate() code = %q, want %q", got, errcode.InvalidInput)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() unexpected error: %v", err)
			}
		})
	}
}

func TestFindEachFieldAloneAndAND(t *testing.T) {
	els := []distiller.Element{
		{
			Role:            distiller.RoleButton,
			ResourceID:      "com.app:id/login",
			AccessibilityID: "login_btn",
			Text:            "Sign in",
			Name:            "Sign in button",
			Enabled:         true,
			Visible:         true,
			ParentIndex:     -1,
		},
		{
			Role:            distiller.RoleButton,
			ResourceID:      "com.app:id/cancel",
			AccessibilityID: "cancel_btn",
			Text:            "Cancel",
			Name:            "Cancel button",
			Enabled:         true,
			Visible:         true,
			ParentIndex:     -1,
		},
		{
			Role:            distiller.RoleInput,
			ResourceID:      "com.app:id/email",
			AccessibilityID: "email_input",
			Text:            "user@example.com",
			Name:            "Email",
			Enabled:         true,
			Visible:         true,
			ParentIndex:     -1,
		},
	}

	tests := []struct {
		name string
		sel  Selector
		want []int
	}{
		{
			name: "resourceId alone",
			sel:  Selector{Atom: Atom{ResourceID: "com.app:id/login"}},
			want: []int{0},
		},
		{
			name: "accessibilityId alone",
			sel:  Selector{Atom: Atom{AccessibilityID: "cancel_btn"}},
			want: []int{1},
		},
		{
			name: "role alone returns all in order",
			sel:  Selector{Atom: Atom{Role: string(distiller.RoleButton)}},
			want: []int{0, 1},
		},
		{
			name: "text alone",
			sel:  Selector{Atom: Atom{Text: &TextMatch{Value: "user@example.com"}}},
			want: []int{2},
		},
		{
			name: "name alone",
			sel:  Selector{Atom: Atom{Name: &TextMatch{Value: "Email"}}},
			want: []int{2},
		},
		{
			name: "AND matches when all fields hold",
			sel: Selector{Atom: Atom{
				Role:       string(distiller.RoleButton),
				ResourceID: "com.app:id/login",
				Text:       &TextMatch{Value: "Sign in"},
			}},
			want: []int{0},
		},
		{
			name: "AND fails when one field differs",
			sel: Selector{Atom: Atom{
				Role:       string(distiller.RoleButton),
				ResourceID: "com.app:id/login",
				Text:       &TextMatch{Value: "Cancel"},
			}},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Find(tc.sel, els)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("Find() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestWithin(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleContainer, ResourceID: "root", ParentIndex: -1},
		{Role: distiller.RoleList, ResourceID: "list_a", ParentIndex: 0},
		{Role: distiller.RoleListItem, ResourceID: "item_1", ParentIndex: 1},
		{Role: distiller.RoleButton, Text: "Open", ParentIndex: 2},
		{Role: distiller.RoleList, ResourceID: "list_b", ParentIndex: 0},
		{Role: distiller.RoleButton, Text: "Open", ParentIndex: 4},
	}

	// Match button inside list_a (grandparent)
	sel := Selector{
		Atom:   Atom{Role: string(distiller.RoleButton), Text: &TextMatch{Value: "Open"}},
		Within: &Atom{ResourceID: "list_a"},
	}
	idx, err := Resolve(sel, els)
	if err != nil {
		t.Fatalf("Resolve() unexpected error: %v", err)
	}
	if idx != 3 {
		t.Fatalf("Resolve() = %d, want 3", idx)
	}

	// Match button inside list_b (direct parent)
	selB := Selector{
		Atom:   Atom{Role: string(distiller.RoleButton), Text: &TextMatch{Value: "Open"}},
		Within: &Atom{ResourceID: "list_b"},
	}
	idx, err = Resolve(selB, els)
	if err != nil {
		t.Fatalf("Resolve() unexpected error: %v", err)
	}
	if idx != 5 {
		t.Fatalf("Resolve() = %d, want 5", idx)
	}

	// Element itself does not count as its own ancestor
	selfWithin := Selector{
		Atom:   Atom{ResourceID: "list_a"},
		Within: &Atom{ResourceID: "list_a"},
	}
	if got := Find(selfWithin, els); len(got) != 0 {
		t.Fatalf("Find(selfWithin) = %v, want empty", got)
	}
}

func TestStateWithNilValues(t *testing.T) {
	els := []distiller.Element{
		{
			Role:        distiller.RoleCheckbox,
			Text:        "Opt A",
			Enabled:     true,
			Visible:     true,
			Focused:     nil,
			Checked:     nil,
			Selected:    nil,
			ParentIndex: -1,
		},
		{
			Role:        distiller.RoleCheckbox,
			Text:        "Opt B",
			Enabled:     true,
			Visible:     false,
			Focused:     boolPtr(true),
			Checked:     boolPtr(false),
			Selected:    boolPtr(true),
			ParentIndex: -1,
		},
		{
			Role:        distiller.RoleCheckbox,
			Text:        "Opt C",
			Enabled:     false,
			Visible:     true,
			Focused:     boolPtr(false),
			Checked:     boolPtr(true),
			Selected:    boolPtr(false),
			ParentIndex: -1,
		},
	}

	// Nil Checked does not match Checked=false or Checked=true
	gotFalse := Find(Selector{
		Atom:  Atom{Role: string(distiller.RoleCheckbox)},
		State: &State{Checked: boolPtr(false)},
	}, els)
	if !slices.Equal(gotFalse, []int{1}) {
		t.Fatalf("Checked=false matched %v, want [1]", gotFalse)
	}

	gotTrue := Find(Selector{
		Atom:  Atom{Role: string(distiller.RoleCheckbox)},
		State: &State{Checked: boolPtr(true)},
	}, els)
	if !slices.Equal(gotTrue, []int{2}) {
		t.Fatalf("Checked=true matched %v, want [2]", gotTrue)
	}

	// Nil Focused does not match Focused=false
	gotFocusedFalse := Find(Selector{
		Atom:  Atom{Role: string(distiller.RoleCheckbox)},
		State: &State{Focused: boolPtr(false)},
	}, els)
	if !slices.Equal(gotFocusedFalse, []int{2}) {
		t.Fatalf("Focused=false matched %v, want [2]", gotFocusedFalse)
	}

	// Nil Selected does not match Selected=false
	gotSelectedFalse := Find(Selector{
		Atom:  Atom{Role: string(distiller.RoleCheckbox)},
		State: &State{Selected: boolPtr(false)},
	}, els)
	if !slices.Equal(gotSelectedFalse, []int{2}) {
		t.Fatalf("Selected=false matched %v, want [2]", gotSelectedFalse)
	}

	// Enabled and Visible combined
	gotEnabledVisible := Find(Selector{
		Atom:  Atom{Role: string(distiller.RoleCheckbox)},
		State: &State{Enabled: boolPtr(true), Visible: boolPtr(true)},
	}, els)
	if !slices.Equal(gotEnabledVisible, []int{0}) {
		t.Fatalf("Enabled=true&Visible=true matched %v, want [0]", gotEnabledVisible)
	}
}

func TestArabicSearchMatch(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleText, Text: "أحمد", ParentIndex: -1},
	}

	// Exact does not match
	_, err := Resolve(Selector{
		Atom: Atom{Text: &TextMatch{Value: "احمد", Match: arabic.Exact}},
	}, els)
	if code := errcode.CodeOf(err); code != errcode.ElementNotFound {
		t.Fatalf("exact Resolve code = %q, want %q", code, errcode.ElementNotFound)
	}

	// ar-search matches "احمد" against "أحمد"
	idx, err := Resolve(Selector{
		Atom: Atom{Text: &TextMatch{Value: "احمد", Match: arabic.ARSearch}},
	}, els)
	if err != nil {
		t.Fatalf("ar-search Resolve unexpected error: %v", err)
	}
	if idx != 0 {
		t.Fatalf("ar-search Resolve = %d, want 0", idx)
	}
}

func TestArabicLegacyCollisionVsExact(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleText, Text: "مدرسة", ParentIndex: -1},
		{Role: distiller.RoleText, Text: "مدرسه", ParentIndex: -1},
	}

	// ar-legacy folds teh marbuta -> both match -> AMBIGUOUS_SELECTOR with normalization note
	idx, err := Resolve(Selector{
		Atom: Atom{Text: &TextMatch{Value: "مدرسة", Match: arabic.ARLegacy}},
	}, els)
	if idx != -1 {
		t.Fatalf("ar-legacy Resolve idx = %d, want -1", idx)
	}
	if code := errcode.CodeOf(err); code != errcode.AmbiguousSelector {
		t.Fatalf("ar-legacy Resolve code = %q, want %q", code, errcode.AmbiguousSelector)
	}
	msg := err.Error()
	if !strings.Contains(msg, "2") || !strings.Contains(msg, "normalization") {
		t.Fatalf("ar-legacy ambiguous message %q should mention count and normalization", msg)
	}

	// exact matches only "مدرسة"
	idx, err = Resolve(Selector{
		Atom: Atom{Text: &TextMatch{Value: "مدرسة", Match: arabic.Exact}},
	}, els)
	if err != nil {
		t.Fatalf("exact Resolve unexpected error: %v", err)
	}
	if idx != 0 {
		t.Fatalf("exact Resolve = %d, want 0", idx)
	}
}

func TestTwoIdenticalButtonsAmbiguousDespiteBounds(t *testing.T) {
	els := []distiller.Element{
		{
			Role:        distiller.RoleButton,
			Text:        "Continue",
			Bounds:      driver.Bounds{0, 0, 100, 40},
			Enabled:     true,
			Visible:     true,
			ParentIndex: -1,
		},
		{
			Role:        distiller.RoleButton,
			Text:        "Continue",
			Bounds:      driver.Bounds{0, 200, 300, 80},
			Enabled:     true,
			Visible:     true,
			ParentIndex: -1,
		},
	}

	idx, err := Resolve(Selector{
		Atom: Atom{
			Role: string(distiller.RoleButton),
			Text: &TextMatch{Value: "Continue"},
		},
	}, els)
	if idx != -1 {
		t.Fatalf("Resolve idx = %d, want -1", idx)
	}
	if code := errcode.CodeOf(err); code != errcode.AmbiguousSelector {
		t.Fatalf("Resolve code = %q, want %q", code, errcode.AmbiguousSelector)
	}
	if strings.Contains(err.Error(), "normalization") {
		t.Fatalf("exact duplicate error %q should not mention normalization", err.Error())
	}
}

func TestTruncatedElementMatchedByFullTextAndFullName(t *testing.T) {
	fullText := "This is a very long text that was truncated in the distilled output"
	fullName := "Full accessible name beyond truncation limit"
	els := []distiller.Element{
		{
			Role:        distiller.RoleText,
			Text:        "This is a very long...",
			FullText:    fullText,
			Name:        "Full accessible...",
			FullName:    fullName,
			Truncated:   true,
			ParentIndex: -1,
		},
	}

	idx, err := Resolve(Selector{
		Atom: Atom{Text: &TextMatch{Value: fullText}},
	}, els)
	if err != nil {
		t.Fatalf("Resolve by FullText unexpected error: %v", err)
	}
	if idx != 0 {
		t.Fatalf("Resolve by FullText = %d, want 0", idx)
	}

	// Truncated snippet alone should not match when FullText is present
	_, err = Resolve(Selector{
		Atom: Atom{Text: &TextMatch{Value: "This is a very long..."}},
	}, els)
	if code := errcode.CodeOf(err); code != errcode.ElementNotFound {
		t.Fatalf("Resolve by truncated text code = %q, want %q", code, errcode.ElementNotFound)
	}

	// FullName match
	idx, err = Resolve(Selector{
		Atom: Atom{Name: &TextMatch{Value: fullName}},
	}, els)
	if err != nil {
		t.Fatalf("Resolve by FullName unexpected error: %v", err)
	}
	if idx != 0 {
		t.Fatalf("Resolve by FullName = %d, want 0", idx)
	}
}

func TestResourceIDRegex(t *testing.T) {
	els := []distiller.Element{
		{ResourceID: "sign-in-apple", ParentIndex: -1},
		{ResourceID: "weather-pill", ParentIndex: -1},
		{ResourceID: "other", ParentIndex: -1},
	}
	sel := Selector{Atom: Atom{ResourceIDRegex: "sign-in-apple|weather-pill"}}
	if got := Find(sel, els); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("Find = %v", got)
	}
	if _, err := Resolve(sel, els); errcode.CodeOf(err) != errcode.AmbiguousSelector {
		t.Fatalf("both present: %v", err)
	}
	if idx, err := Resolve(sel, els[1:]); err != nil || idx != 0 {
		t.Fatalf("one present: %d %v", idx, err)
	}
	both := Selector{Atom: Atom{ResourceID: "a", ResourceIDRegex: "a"}}
	if err := both.Validate(); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("resourceId + resourceIdRegex: %v", err)
	}
	bad := Selector{Atom: Atom{AccessibilityIDRegex: "("}}
	if err := bad.Validate(); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("bad regex: %v", err)
	}
}

func TestNearest(t *testing.T) {
	els := []distiller.Element{
		{Text: "تسجيل الدخول", ParentIndex: -1},
		{Text: "الخطوة ١ من ٣", ParentIndex: -1},
		{Text: "الخطوة ١ من ٣", Sensitive: true, ParentIndex: -1},
	}
	got := Nearest(Selector{Atom: Atom{Text: Equals("الخطوة 2 من 3", "")}}, els, 3)
	if len(got) != 1 || got[0].Index != 1 || got[0].Field != "text" || got[0].Observed != "الخطوة ١ من ٣" || got[0].Explain == "" {
		t.Fatalf("Nearest = %+v", got)
	}
	empty := []distiller.Element{{Text: "", ParentIndex: -1}, {Text: "\u0640 ", ParentIndex: -1}, {Text: "ok", ParentIndex: -1}}
	if got := Nearest(Selector{Atom: Atom{Text: Equals("OK", "")}}, empty, 3); len(got) != 1 || got[0].Index != 2 {
		t.Fatalf("Nearest empty = %+v", got)
	}
	if got := Nearest(Selector{Atom: Atom{Text: Equals("\u0640 ", "")}}, empty, 3); got != nil {
		t.Fatalf("expected shorter than 2 runes returns nil: %+v", got)
	}
	if Nearest(Selector{Atom: Atom{Text: RegexText("x", "")}}, els, 3) != nil || Nearest(Selector{Atom: Atom{Role: "button"}}, els, 3) != nil {
		t.Fatal("regex and text-less selectors return nil")
	}
}

// TestFindWithinSingleChildIDContainer: `text "Add podcast" within resourceId toolbar` and `resourceId appbar`
// match on the distilled AntennaPod "Add podcast" shape (oss benchmark F6).
func TestFindWithinSingleChildIDContainer(t *testing.T) {
	raw := &driver.RawNode{
		Class: "android.widget.FrameLayout", Bounds: driver.Bounds{0, 0, 1080, 2400}, Enabled: true,
		Children: []*driver.RawNode{{
			Class: "android.widget.LinearLayout", ResourceID: "app:id/appbar",
			Bounds: driver.Bounds{0, 63, 1080, 210}, Enabled: true,
			Children: []*driver.RawNode{{
				Class: "android.view.ViewGroup", ResourceID: "app:id/toolbar",
				Bounds: driver.Bounds{0, 63, 1080, 210}, Enabled: true,
				Children: []*driver.RawNode{{
					Class: "android.widget.TextView", Text: "Add podcast",
					Bounds: driver.Bounds{42, 100, 500, 170}, Enabled: true,
				}},
			}},
		}},
	}
	res, err := distiller.Distill(&driver.RawObservation{Platform: driver.Android,
		Viewport: driver.Viewport{Width: 1080, Height: 2400, Unit: "px"}, Root: raw}, distiller.Options{})
	if err != nil {
		t.Fatal(err)
	}
	within := Selector{Atom: Atom{Text: &TextMatch{Value: "Add podcast"}}, Within: &Atom{ResourceID: "app:id/toolbar"}}
	if got := Find(within, res.Elements); len(got) != 1 || res.Elements[got[0]].Text != "Add podcast" {
		t.Fatalf("text within toolbar = %v, want the title", got)
	}
	for _, id := range []string{"app:id/appbar", "app:id/toolbar"} {
		if got := Find(Selector{Atom: Atom{ResourceID: id}}, res.Elements); len(got) != 1 {
			t.Fatalf("resourceId %s matched %v, want one element", id, got)
		}
	}
}

func labelEls() []distiller.Element {
	return []distiller.Element{
		{Role: distiller.RoleText, Text: "OnlyText", Visible: true, Enabled: true, ParentIndex: -1},
		{Role: distiller.RoleButton, Name: "OnlyName", Visible: true, Enabled: true, ParentIndex: -1},
		{Role: distiller.RoleInput, Name: "Email hint", Visible: true, Enabled: true, ParentIndex: -1},
	}
}

func TestLabelMatchesTextOrName(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int
	}{
		{"text only", "OnlyText", 0},
		{"name only", "OnlyName", 1},
		{"hint of an input", "Email hint", 2},
		{"neither", "Nothing", -1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			idx, err := Resolve(Selector{Atom: Atom{Label: &TextMatch{Value: tc.value}}}, labelEls())
			if tc.want < 0 {
				if code := errcode.CodeOf(err); code != errcode.ElementNotFound {
					t.Fatalf("code = %q, want %q", code, errcode.ElementNotFound)
				}
				return
			}
			if err != nil || idx != tc.want {
				t.Fatalf("idx = %d, err = %v, want %d", idx, err, tc.want)
			}
		})
	}
}

func TestLabelControlAndItsOwnLabelResolveDeepest(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleButton, Name: "Continue", Visible: true, Enabled: true, ParentIndex: -1},
		{Role: distiller.RoleText, Text: "Continue", Visible: true, Enabled: true, ParentIndex: 0},
	}
	idx, err := Resolve(Selector{Atom: Atom{Label: &TextMatch{Value: "Continue"}}}, els)
	if err != nil || idx != 1 {
		t.Fatalf("label: idx = %d, err = %v, want 1", idx, err)
	}
	idx, err = Resolve(Selector{Atom: Atom{Name: &TextMatch{Value: "Continue"}}}, els)
	if err != nil || idx != 0 {
		t.Fatalf("name: idx = %d, err = %v, want 0", idx, err)
	}
}

func TestLabelSiblingsStayAmbiguous(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleText, Text: "Add", Visible: true, Enabled: true, ParentIndex: -1},
		{Role: distiller.RoleText, Text: "Add", Visible: true, Enabled: true, ParentIndex: -1},
	}
	_, err := Resolve(Selector{Atom: Atom{Label: &TextMatch{Value: "Add"}}}, els)
	if code := errcode.CodeOf(err); code != errcode.AmbiguousSelector {
		t.Fatalf("code = %q, want %q", code, errcode.AmbiguousSelector)
	}
}

func TestLabelLossyCollisionOnOneChainIsAmbiguous(t *testing.T) {
	els := []distiller.Element{
		{Role: distiller.RoleButton, Name: "أمل", Visible: true, Enabled: true, ParentIndex: -1},
		{Role: distiller.RoleText, Text: "امل", Visible: true, Enabled: true, ParentIndex: 0},
	}
	_, err := Resolve(Selector{Atom: Atom{Label: &TextMatch{Value: "امل", Match: arabic.AR}}}, els)
	if code := errcode.CodeOf(err); code != errcode.AmbiguousSelector {
		t.Fatalf("code = %q, want %q (err %v)", code, errcode.AmbiguousSelector, err)
	}
	if !strings.Contains(err.Error(), "normalization made distinct texts equal") {
		t.Fatalf("err = %v, want the normalization note", err)
	}
}

func TestLabelChainSurvivesWhitespaceAndBidiDifferences(t *testing.T) {
	for _, child := range []string{"Continue ", "\u200fContinue", "  Continue\u200e "} {
		els := []distiller.Element{
			{Role: distiller.RoleButton, Name: "Continue", Visible: true, Enabled: true, ParentIndex: -1},
			{Role: distiller.RoleText, Text: child, Visible: true, Enabled: true, ParentIndex: 0},
		}
		idx, err := Resolve(Selector{Atom: Atom{Label: &TextMatch{Value: "Continue", Match: arabic.AR}}}, els)
		if err != nil || idx != 1 {
			t.Fatalf("child %q: idx = %d, err = %v, want 1", child, idx, err)
		}
	}
}

func TestLabelValidate(t *testing.T) {
	if err := (Selector{Atom: Atom{Label: &TextMatch{Value: "x"}}}).Validate(); err != nil {
		t.Fatalf("label only: %v", err)
	}
	err := Selector{}.Validate()
	want := "selector must set at least one of resourceId, resourceIdRegex, accessibilityId, accessibilityIdRegex, role, text, name, label"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("empty selector err = %v, want %q", err, want)
	}
	err = (Selector{State: &State{Focused: boolPtr(true)}}).Validate()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("state-only selector err = %v, want %q", err, want)
	}
}
