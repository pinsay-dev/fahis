package strictjson

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

type inner struct {
	Value string `json:"value"`
}

type base struct {
	ID string `json:"id"`
}

type outer struct {
	base
	Name  string           `json:"name"`
	Items []inner          `json:"items"`
	ByKey map[string]inner `json:"byKey"`
	Ptr   *inner           `json:"ptr,omitempty"`
	Skip  string           `json:"-"`
}

func TestDecode(t *testing.T) {
	ok := `{"id":"a","name":"فاحص","items":[{"value":"x"}],"byKey":{"k":{"value":"y"}},"ptr":{"value":"z"}}`
	var o outer
	if err := Decode([]byte(ok), &o, Options{}); err != nil {
		t.Fatal(err)
	}
	if o.ID != "a" || o.Name != "فاحص" || o.Items[0].Value != "x" || o.ByKey["k"].Value != "y" || o.Ptr.Value != "z" {
		t.Fatalf("decoded %+v", o)
	}
}

func TestRejects(t *testing.T) {
	cases := map[string]string{
		"duplicate top":     `{"name":"a","name":"b"}`,
		"duplicate nested":  `{"items":[{"value":"a","value":"b"}]}`,
		"case confusable":   `{"Name":"a"}`,
		"case nested":       `{"ptr":{"Value":"a"}}`,
		"unknown":           `{"extra":1}`,
		"unknown in map":    `{"byKey":{"k":{"other":1}}}`,
		"ignored field set": `{"Skip":"x"}`,
		"trailing":          `{"name":"a"} {}`,
		"malformed":         `{"name":`,
		"wrong type":        `{"name":1}`,
	}
	for name, in := range cases {
		var o outer
		err := Decode([]byte(in), &o, Options{})
		e, ok := errcode.As(err)
		if !ok || e.Code != errcode.InvalidInput {
			t.Errorf("%s: got %v, want INVALID_INPUT", name, err)
		}
	}
}

func TestLimits(t *testing.T) {
	var v map[string]any
	big := `{"a":"` + strings.Repeat("x", 100) + `"}`
	if err := Decode([]byte(big), &v, Options{MaxBytes: 50}); err == nil {
		t.Fatal("size limit not enforced")
	}
	deep := strings.Repeat("[", 70) + strings.Repeat("]", 70)
	var a any
	if err := Decode([]byte(deep), &a, Options{}); err == nil {
		t.Fatal("depth limit not enforced")
	}
	if err := Decode([]byte(`{}`), v, Options{}); err == nil {
		t.Fatal("non-pointer accepted")
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(`{"id":"a","name":"b","items":[{"value":"x"}]}`)
	f.Add(`{"name":"a","name":"b"}`)
	f.Add(`[[[[{}]]]]`)
	f.Fuzz(func(t *testing.T, s string) {
		var o outer
		_ = Decode([]byte(s), &o, Options{})
	})
}

type shadowNested struct {
	Value string `json:"value"`
}

type shadowEmbedded struct {
	Item any `json:"item"`
}

type shadowFirst struct {
	Item shadowNested `json:"item"`
	shadowEmbedded
}

type shadowLast struct {
	shadowEmbedded
	Item shadowNested `json:"item"`
}

type ambA struct {
	X string
}

type ambB struct {
	X string
}

type ambiguous struct {
	ambA
	ambB
}

type Recursive struct {
	*Recursive
	Name string `json:"name"`
}

func TestShadowingFollowsEncodingJSON(t *testing.T) {
	bad := []byte(`{"item":{"Value":"accepted"}}`)
	var a shadowFirst
	if err := Decode(bad, &a, Options{}); err == nil {
		t.Fatal("case-confusable member inside the dominant field accepted (direct field first)")
	}
	var b shadowLast
	if err := Decode(bad, &b, Options{}); err == nil {
		t.Fatal("case-confusable member inside the dominant field accepted (direct field last)")
	}
	var c shadowFirst
	if err := Decode([]byte(`{"item":{"value":"ok"}}`), &c, Options{}); err != nil || c.Item.Value != "ok" {
		t.Fatalf("valid shadowed decode failed: %v", err)
	}
	var d ambiguous
	if err := Decode([]byte(`{"X":"1"}`), &d, Options{}); err == nil {
		t.Fatal("ambiguous embedded member accepted (encoding/json ignores it, so it is unknown)")
	}
}

func TestRecursiveEmbeddingTerminates(t *testing.T) {
	var r Recursive
	if err := Decode([]byte(`{"name":"a"}`), &r, Options{}); err != nil || r.Name != "a" {
		t.Fatalf("recursive embedding: %v", err)
	}
	if err := Decode([]byte(`{}`), &r, Options{}); err != nil {
		t.Fatal(err)
	}
}

type diamondShared struct {
	Item any `json:"item"`
}

type diamondLeft struct{ diamondShared }

type diamondRight struct{ diamondShared }

type diamond struct {
	diamondLeft
	diamondRight
	Other shadowNested `json:"ITEM"`
}

type diamondNoFallback struct {
	diamondLeft
	diamondRight
}

func TestDiamondEmbedding(t *testing.T) {
	var d diamond
	if err := Decode([]byte(`{"item":{"Value":"accepted"}}`), &d, Options{}); err == nil {
		t.Fatal("eliminated diamond member accepted through case-folding")
	}
	var ok diamond
	if err := Decode([]byte(`{"ITEM":{"value":"x"}}`), &ok, Options{}); err != nil || ok.Other.Value != "x" {
		t.Fatalf("exact dominant member rejected: %v", err)
	}
	var n diamondNoFallback
	if err := Decode([]byte(`{"item":1}`), &n, Options{}); err == nil {
		t.Fatal("ambiguous diamond member accepted")
	}
}

func TestAllowUnknownFields(t *testing.T) {
	opts := Options{AllowUnknownFields: true}
	var o outer
	if err := Decode([]byte(`{"name":"a","extra":{"x":1},"items":[{"value":"v","more":true}]}`), &o, opts); err != nil {
		t.Fatalf("unknown members rejected with the option: %v", err)
	}
	if o.Name != "a" || o.Items[0].Value != "v" {
		t.Fatalf("decoded %+v", o)
	}
	if err := Decode([]byte(`{"name":"a","extra":1}`), &o, Options{}); err == nil {
		t.Fatal("unknown member accepted without the option")
	}
	for name, in := range map[string]string{
		"duplicate top":     `{"name":"a","name":"b"}`,
		"duplicate nested":  `{"items":[{"value":"a","value":"b"}]}`,
		"duplicate unknown": `{"extra":{"k":1,"k":2}}`,
		"case twin top":     `{"Name":"a"}`,
		"case twin nested":  `{"items":[{"Value":"a"}]}`,
	} {
		err := Decode([]byte(in), &o, opts)
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: %v", name, err)
		}
	}
}

type refusing struct{}

func (*refusing) UnmarshalJSON([]byte) error {
	return errcode.New(errcode.InvalidInput, "refusing.field: a dedicated message")
}

type plainRefusing struct{}

func (*plainRefusing) UnmarshalJSON([]byte) error { return errTest }

var errTest = &testErr{}

type testErr struct{}

func (*testErr) Error() string { return "plain error" }

func TestUnmarshalerCodedErrorKeepsItsMessage(t *testing.T) {
	var v struct {
		R refusing `json:"r"`
	}
	err := Decode([]byte(`{"r":{"k":"v"}}`), &v, Options{})
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.InvalidInput || e.Message != "refusing.field: a dedicated message" {
		t.Fatalf("err = %v, want the unmarshaler's own INVALID_INPUT message", err)
	}

	var p struct {
		R plainRefusing `json:"r"`
	}
	err = Decode([]byte(`{"r":{}}`), &p, Options{})
	e, ok = errcode.As(err)
	if !ok || e.Code != errcode.InvalidInput || e.Message != "JSON does not match the schema" {
		t.Fatalf("err = %v, want the generic schema message for an uncoded error", err)
	}
}

type otherCoded struct{}

func (*otherCoded) UnmarshalJSON([]byte) error {
	return errcode.New(errcode.PreconditionFailed, "not an input error")
}

func TestUnmarshalerOtherCodeStaysInvalidInput(t *testing.T) {
	var v struct {
		R otherCoded `json:"r"`
	}
	err := Decode([]byte(`{"r":{}}`), &v, Options{})
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.InvalidInput || e.Message != "JSON does not match the schema" {
		t.Fatalf("err = %v, want INVALID_INPUT with the generic message", err)
	}
}

func TestIsUnknownMember(t *testing.T) {
	var v struct {
		A int `json:"a"`
	}
	for in, want := range map[string]bool{`{"a":1}`: false, `{"b":1}`: true, `{"A":1}`: false, `{"a":1,"a":2}`: false, `{`: false} {
		if err := Decode([]byte(in), &v, Options{}); IsUnknownMember(err) != want {
			t.Errorf("%s: %v, want %v", in, err, want)
		}
	}
}

type suggestSelector struct {
	AccessibilityID string `json:"accessibilityId"`
	Text            string `json:"text"`
	ResourceID      string `json:"resourceId"`
}

// An unknown member close to a field of the type says which one; a field that is present already is not suggested.
func TestUnknownMemberSuggestsTheCloseField(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`{"txt":"Login"}`, `unknown member "txt" at $ (did you mean "text"?)`},
		{`{"zzqqxx":"Login"}`, `unknown member "zzqqxx" at $`},
		{`{"txt":"a","text":"b"}`, `unknown member "txt" at $`},
	} {
		var v suggestSelector
		err := Decode([]byte(tc.in), &v, Options{})
		if err == nil || !IsUnknownMember(err) {
			t.Fatalf("%s: %v, want an unknown member", tc.in, err)
		}
		if e, _ := errcode.As(err); e.Message != tc.want {
			t.Errorf("%s: message %q, want %q", tc.in, e.Message, tc.want)
		}
	}
}
