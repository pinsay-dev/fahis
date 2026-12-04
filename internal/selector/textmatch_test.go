package selector

import (
	"encoding/json"
	"testing"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestTextMatchJSONRoundTrip(t *testing.T) {
	for _, in := range []string{
		`{"value":"x"}`, `{"value":""}`, `{"contains":"x","match":"exact"}`, `{"regex":".*x.*","match":"ar"}`,
	} {
		var tm TextMatch
		if err := json.Unmarshal([]byte(in), &tm); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		out, err := json.Marshal(tm)
		if err != nil || string(out) != in {
			t.Fatalf("round trip %s -> %s (%v)", in, out, err)
		}
	}
}

func TestTextMatchInvalid(t *testing.T) {
	for _, in := range []string{
		`{}`, `{"value":"a","contains":"a"}`, `{"contains":""}`, `{"regex":"("}`, `{"regex":""}`,
		`{"value":null}`, `{"value":"a","match":null}`, `{"value":"a","match":"fuzzy"}`, `{"value":"a","extra":1}`,
	} {
		var s Selector
		err := json.Unmarshal([]byte(`{"text":`+in+`}`), &s)
		if err == nil {
			err = s.Validate()
		}
		if code := errcode.CodeOf(err); code != errcode.InvalidInput {
			t.Errorf("%s: code %q err %v", in, code, err)
		}
	}
}

func TestTextMatchMatches(t *testing.T) {
	tests := []struct {
		name string
		tm   *TextMatch
		obs  string
		want bool
	}{
		{"regex arabic digits", RegexText(`.*١ من ٣.*`, ""), "الخطوة ١ من ٣", true},
		{"regex arabic digits vs latin", RegexText(`.*١ من ٣.*`, ""), "الخطوة 1 من 3", false},
		{"regex tatweel", RegexText(`.*كلاسيك رايق.*`, ""), "كلاسيـك رايق", true},
		{"regex ignore case", RegexText(`(?i).*(guest|skip).*`, ""), "Skip for now", true},
		{"regex is anchored", RegexText(`skip`, arabic.Exact), "skip for now", false},
		{"contains shadda", ContainsText("عينة", ""), "قطعة عيّنة", true},
		{"contains miss", ContainsText("زيت", ""), "قطعة عيّنة", false},
		{"equals default ar", Equals("الخطوة 1", ""), "الخطوة ١", true},
		{"equals exact", Equals("a", arabic.Exact), "A", false},
	}
	for _, tt := range tests {
		if got := tt.tm.Matches(tt.obs); got != tt.want {
			t.Errorf("%s: got %v", tt.name, got)
		}
	}
}
