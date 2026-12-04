package healer

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// submitEvidence: the step targeted accessibilityId login-submit, recorded at index 3 in the form.
func submitEvidence() Evidence {
	fp := &testspec.Fingerprint{AccessibilityID: "login-submit", Role: "button", Text: "تسجيل الدخول", Match: "exact",
		Ancestors: []string{"form", "screen"}, Order: 3, Bounds: [4]float64{0.1, 0.75, 0.9, 0.8}}
	return EvidenceFrom(selector.Selector{Atom: selector.Atom{AccessibilityID: "login-submit"}}, fp)
}

func TestRankRenamedIDIsHigh(t *testing.T) {
	snap := loginScreen()
	snap.Elements[3].AccessibilityID = "login_submit" // small rename; a full reorder scores low by design
	st := StateFrom(snap, "submit", "ELEMENT_NOT_FOUND")
	cands, conf, err := Rank(submitEvidence(), st, testApp)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) == 0 || cands[0].Key != "k_submit" {
		t.Fatalf("candidates %+v", cands)
	}
	if conf != High {
		t.Fatalf("confidence %s, score %v, comps %+v", conf, cands[0].Score, cands[0].Components)
	}
	if cands[0].NewSelector.AccessibilityID != "login_submit" {
		t.Fatalf("new selector %+v", cands[0].NewSelector)
	}
	if cands, conf, _ := Rank(submitEvidence(), StateFrom(loginScreen(), "submit", "ELEMENT_NOT_FOUND"), testApp); conf != Low || cands[0].Key != "k_submit" {
		t.Fatalf("reordered id: conf %s first %s (want low, k_submit)", conf, cands[0].Key)
	}
	if cands[0].Evidence[0] != "compatible role button" || !strings.HasPrefix(cands[0].Evidence[1], "identifier similarity") {
		t.Fatalf("evidence %q", cands[0].Evidence)
	}
}

func TestRankNearIdenticalIsLow(t *testing.T) {
	st := StateFrom(snapOf(
		el("k_a", "button", "تسجيل الدخول", "", "submit-a", -1, driver.Bounds{100, 1500, 900, 1600}),
		el("k_b", "button", "تسجيل الدخول", "", "submit-b", -1, driver.Bounds{100, 1500, 900, 1600}),
	), "submit", "AMBIGUOUS_SELECTOR")
	ev := submitEvidence()
	ev.Ancestors, ev.HasOrder = nil, false
	cands, conf, err := Rank(ev, st, testApp)
	if err != nil || len(cands) != 2 {
		t.Fatalf("%v %+v", err, cands)
	}
	if conf != Low {
		t.Fatalf("confidence %s for near-identical candidates", conf)
	}
}

func TestRankFilters(t *testing.T) {
	snap := loginScreen()
	snap.Elements[4].Visible = false // help button invisible
	st := StateFrom(snap, "submit", "ELEMENT_NOT_FOUND")
	cands, _, err := Rank(submitEvidence(), st, testApp)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cands {
		if c.Key == "k_help" || c.Key == "k_user" || c.Key == "k_form" {
			t.Fatalf("incompatible candidate %s", c.Key)
		}
	}
	ev := submitEvidence()
	ev.Role = ""
	if cands, _, _ := Rank(ev, st, testApp); len(cands) != 0 {
		t.Fatal("no role must give no candidates")
	}
}

func TestRankAtMostThreeAndTiesByKey(t *testing.T) {
	var els = snapOf(
		el("k_d", "button", "x", "", "d", -1, driver.Bounds{}),
		el("k_b", "button", "x", "", "b", -1, driver.Bounds{}),
		el("k_c", "button", "x", "", "c", -1, driver.Bounds{}),
		el("k_a", "button", "x", "", "a", -1, driver.Bounds{}),
	)
	st := StateFrom(els, "s", "ELEMENT_NOT_FOUND")
	ev := Evidence{Old: selector.Selector{Atom: selector.Atom{AccessibilityID: "zz"}}, Role: "button"}
	cands, conf, err := Rank(ev, st, testApp)
	if err != nil || len(cands) != MaxCandidates {
		t.Fatalf("%v %d", err, len(cands))
	}
	if cands[0].Key != "k_a" || cands[1].Key != "k_b" || cands[2].Key != "k_c" || conf != Low {
		t.Fatalf("order %s %s %s conf %s", cands[0].Key, cands[1].Key, cands[2].Key, conf)
	}
}

func TestRankRefusesNonLocatorFailures(t *testing.T) {
	st := StateFrom(loginScreen(), "submit", "ELEMENT_NOT_FOUND")
	st.AppID = "com.android.launcher"
	if _, _, err := Rank(submitEvidence(), st, testApp); errcode.CodeOf(err) != errcode.PreconditionFailed {
		t.Fatalf("wrong app: %v", err)
	}
	st = StateFrom(loginScreen(), "submit", "WAIT_TIMEOUT")
	if _, _, err := Rank(submitEvidence(), st, testApp); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("wait timeout: %v", err)
	}
}

func TestRankDropsOldSelector(t *testing.T) {
	st := StateFrom(loginScreen(), "submit", "AMBIGUOUS_SELECTOR")
	ev := submitEvidence()
	ev.Old = selector.Selector{Atom: selector.Atom{AccessibilityID: "submit-login"}}
	cands, _, _ := Rank(ev, st, testApp)
	for _, c := range cands {
		if c.Key == "k_submit" {
			t.Fatal("candidate whose selector equals the old selector kept")
		}
	}
}

func TestRankSensitiveGetsNoTextSelector(t *testing.T) {
	snap := snapOf(el("k_pw", "input", "كلمة المرور", "hunter2", "", -1, driver.Bounds{}))
	snap.Elements[0].Sensitive = true
	st := StateFrom(snap, "pw", "ELEMENT_NOT_FOUND")
	if st.Elements[0].Name != "" || st.Elements[0].Text != "" {
		t.Fatal("sensitive text kept in state")
	}
	cands, _, _ := Rank(Evidence{Role: "input", Label: "كلمة المرور"}, st, testApp)
	if len(cands) != 0 {
		t.Fatalf("sensitive candidate without an id got a selector: %+v", cands)
	}
}

func TestSelectorEscapesVariables(t *testing.T) {
	st := StateFrom(snapOf(el("k", "button", "pay ${amount}", "", "", -1, driver.Bounds{})), "s", "ELEMENT_NOT_FOUND")
	cands, _, err := Rank(Evidence{Role: "button", Old: selector.Selector{Atom: selector.Atom{AccessibilityID: "x"}}}, st, testApp)
	if err != nil || len(cands) != 1 || cands[0].NewSelector.Name.Value != "pay $${amount}" {
		t.Fatalf("%v %+v", err, cands)
	}
}

func TestStateRoundTripAndStrictDecode(t *testing.T) {
	st := StateFrom(loginScreen(), "submit", "ELEMENT_NOT_FOUND")
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodeState(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Elements) != len(st.Elements) || back.Elements[3].AccessibilityID != "submit-login" {
		t.Fatalf("round trip %+v", back)
	}
	for _, bad := range []string{
		strings.Replace(string(data), `"schemaVersion":1`, `"schemaVersion":2`, 1),
		strings.Replace(string(data), `"stepId"`, `"extra":1,"stepId"`, 1),
		strings.Replace(string(data), `"parentIndex":1`, `"parentIndex":4`, 1),
	} {
		if _, err := DecodeState([]byte(bad)); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("accepted bad state: %v", err)
		}
	}
}

func TestStateKeepsShortNameForTruncated(t *testing.T) {
	snap := loginScreen()
	snap.Elements[1].AccessibilityID = ""
	snap.Elements[1].Name = "نموذج…"
	snap.Elements[1].FullName = "نموذج تسجيل الدخول الطويل"
	st := StateFrom(snap, "s", "ELEMENT_NOT_FOUND")
	if st.Elements[1].Name != "نموذج تسجيل الدخول الطويل" || st.Elements[1].ShortName != "نموذج…" {
		t.Fatalf("%+v", st.Elements[1])
	}
	if got := ancestorLabels(st.DistillerElements(), 3); got[0] != "نموذج…" {
		t.Fatalf("ancestor label %q", got)
	}
}
