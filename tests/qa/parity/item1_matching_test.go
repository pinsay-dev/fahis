package parity

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/runner"
)

// textStep asserts that element t has text expected, with an optional extra predicate line (e.g. "match: exact").
func textStep(id, expected, extra string) string {
	s := fmt.Sprintf("  - id: %s\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: t}\n        expected: %q\n", id, expected)
	if extra != "" {
		s += "        " + extra + "\n"
	}
	return s
}

// checkField reads check.<name> from a step's JSON result.
func checkField(t *testing.T, tr *runner.TestResult, id, name string) string {
	t.Helper()
	c, _ := stepJSON(t, tr, id)["check"].(map[string]any)
	v, _ := c[name].(string)
	return v
}

// withTextMatch sets fahis.config.json's textMatch (T303) through JSON, so this file compiles before T303.
func withTextMatch(t *testing.T, cfg config.Config, profile string) config.Config {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["textMatch"] = profile
	raw, _ = json.Marshal(m)
	var out config.Config
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if err := out.Validate(); err != nil {
		t.Fatalf("config with textMatch %q: %v", profile, err)
	}
	return out
}

// TestQAParityItem1 — REQUEST item 1: Arabic text matching (contains/regex, Arabic-aware normalization on by
// default and switchable, digits script check, normalized-diff failure messages). PLAN § A.
func TestQAParityItem1(t *testing.T) {
	t.Run("parity item1 — ar is the default and folds Arabic variants", func(t *testing.T) {
		cases := []struct{ name, onScreen, expected string }{
			{"tashkeel", "مُسْتَخْدِمٌ جَدِيدٌ", "مستخدم جديد"},
			{"tatweel", "كلاسيـــك رايق", "كلاسيك رايق"},
			{"arabic-indic digits and marbuta", "الخطوة ١ من ٣", "الخطوه 1 من 3"},
			{"extended (Persian) digits", "۱۲۳", "123"},
			{"bidi marks", "\u200fتبوك ٢٤°\u200e", "تبوك 24°"},
			{"embedding controls", "\u202bنص\u202c \u2067ثان\u2069", "نص ثان"},
			{"alef forms", "إلغاء أو آمن ٱسم", "الغاء او امن اسم"},
			{"alef maqsura and farsi ya", "مستشفى ﻭ عربی", "مستشفي ﻭ عربي"},
			{"keheh", "کتاب", "كتاب"},
			{"superscript alef", "هٰذا", "هذا"},
			{"whitespace runs and nbsp, trimmed", "  مرحبا\u00a0\u00a0 \u202fبالعالم \n", "مرحبا بالعالم"},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				op := newOpener(screen(row(0, "t", c.onScreen)))
				tr := runSteps(t, options(t, op), "", textStep("check", c.expected, ""))
				mustPass(t, tr)
				if m := checkField(t, tr, "check", "match"); m != "ar" {
					t.Errorf("check.match = %q, want ar (the profile used is recorded)", m)
				}
			})
		}
	})

	t.Run("parity item1 — ar is not lenient beyond its folds", func(t *testing.T) {
		cases := []struct{ name, onScreen, expected string }{
			{"different letters", "سلام", "سلم"},
			{"ZWJ is kept", "ب\u200dت", "بت"},
			{"different number", "الخطوة ٢ من ٣", "الخطوة 1 من 3"},
			{"latin case", "Save", "save"},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				op := newOpener(screen(row(0, "t", c.onScreen)))
				tr := runSteps(t, options(t, op), "", textStep("check", c.expected, ""))
				mustFailAt(t, tr, "check", string(errcode.AssertionFailed))
			})
		}
	})

	t.Run("parity item1 — exact is one word away at every level", func(t *testing.T) {
		scr := screen(row(0, "t", "مُسْتَخْدِمٌ"))
		// per predicate
		tr := runSteps(t, options(t, newOpener(scr)), "", textStep("check", "مستخدم", "match: exact"))
		mustFailAt(t, tr, "check", string(errcode.AssertionFailed))
		if m := checkField(t, tr, "check", "match"); m != "exact" {
			t.Errorf("check.match = %q, want exact", m)
		}
		// per file (defaults.match): head() already has a defaults block, so set it through a variant header.
		p := write(t, t.TempDir(), "qa.fahis.yaml", strings.Replace(head(""), "  pollMs: 50\n", "  pollMs: 50\n  match: exact\n", 1)+textStep("check", "مستخدم", ""))
		res := runFiles(t, options(t, newOpener(scr)), p)
		mustFailAt(t, &res.Tests[0], "check", string(errcode.AssertionFailed))
		// per project (fahis.config.json textMatch)
		o := options(t, newOpener(scr))
		o.Config = withTextMatch(t, o.Config, "exact")
		tr = runSteps(t, o, "", textStep("check", "مستخدم", ""))
		mustFailAt(t, tr, "check", string(errcode.AssertionFailed))
		// a predicate's own match wins over the project's
		o = options(t, newOpener(scr))
		o.Config = withTextMatch(t, o.Config, "exact")
		mustPass(t, runSteps(t, o, "", textStep("check", "مستخدم", "match: ar")))
		// and the exact compare still passes on the identical text
		mustPass(t, runSteps(t, options(t, newOpener(scr)), "", textStep("check", "مُسْتَخْدِمٌ", "match: exact")))
	})

	t.Run("parity item1 — config textMatch must be a known profile", func(t *testing.T) {
		cfg := config.Defaults()
		raw, _ := json.Marshal(cfg)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		m["textMatch"] = "foo"
		raw, _ = json.Marshal(m)
		var bad config.Config
		if err := json.Unmarshal(raw, &bad); err == nil {
			if err := bad.Validate(); err == nil {
				t.Fatal(`textMatch "foo" accepted`)
			}
		}
	})

	t.Run("parity item1 — contains", func(t *testing.T) {
		scr := screen(row(0, "t", "قطعة عيّنة جديدة"))
		mustPass(t, runSteps(t, options(t, newOpener(scr)), "", "  - id: c\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: t}\n        contains: \"عينه\"\n"))
		tr := runSteps(t, options(t, newOpener(scr)), "", "  - id: c\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: t}\n        contains: \"قديمة\"\n")
		mustFailAt(t, tr, "c", string(errcode.AssertionFailed))
		// in a selector (wait + tap find the element by a part of its text)
		mustPass(t, runSteps(t, options(t, newOpener(scr)), "",
			"  - id: w\n    wait:\n      predicate:\n        kind: visible\n        selector: {text: {contains: \"عينة\"}}\n"+
				"  - id: tap\n    tap:\n      target: {selector: {text: {contains: \"عيّنة\"}}}\n"+textStep("check", "قطعة عينة جديدة", "")))
	})

	t.Run("parity item1 — regex", func(t *testing.T) {
		scr := screen(row(0, "t", "الخطوة ١ من ٣"), row(1, "cancel", "إلغاء"), row(2, "kl", "كلاسيـــك رايق"))
		pass := []string{
			`.*١ من ٣.*`,            // Arabic-Indic digits keep their meaning
			`الخطوه [٠-٩] من [٠-٩]`, // pattern literal normalized like the subject (ة → ه)
			`الخطوة.*`,
		}
		for _, re := range pass {
			tr := runSteps(t, options(t, newOpener(scr)), "", fmt.Sprintf("  - id: r\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: t}\n        regex: %q\n", re))
			if tr.Result != runner.Passed {
				t.Errorf("regex %q should match %q:\n%s", re, "الخطوة ١ من ٣", dump(tr))
			}
		}
		fail := []string{
			`.*1 من 3.*`, // digits are never folded in regex mode
			`[0-9]+`,
			`من`, // anchored full match
		}
		for _, re := range fail {
			tr := runSteps(t, options(t, newOpener(scr)), "", fmt.Sprintf("  - id: r\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: t}\n        regex: %q\n", re))
			if tr.Result != runner.Failed {
				t.Errorf("regex %q must not match %q:\n%s", re, "الخطوة ١ من ٣", dump(tr))
			}
		}
		// selector regex: Maestro's `text: "Cancel|إلغاء"` and a tatweel inside the pattern
		mustPass(t, runSteps(t, options(t, newOpener(scr)), "",
			"  - id: tap\n    tap:\n      target: {selector: {text: {regex: \"Cancel|الغاء\"}}}\n"+
				"  - id: kl\n    assert:\n      predicate:\n        kind: visible\n        selector: {text: {regex: \"كلاسيـك.*\"}}\n"))
		acts := newOpener(scr)
		mustPass(t, runSteps(t, options(t, acts), "", "  - id: tap\n    tap:\n      target: {selector: {text: {regex: \"Cancel|الغاء\"}}}\n"+textStep("check", "الخطوة ١ من ٣", "")))
		if got := acts.device(0).actions(); len(got) != 1 || got[0].Locator.ResourceID != "cancel" {
			t.Errorf("tap by regex dispatched %+v, want one tap on cancel", got)
		}
	})

	t.Run("parity item1 — id regex and variables in ids", func(t *testing.T) {
		scr := screen(row(0, "ar_step", "الخطوة ١ من ٣"), row(1, "t", "x"))
		mustPass(t, runSteps(t, options(t, newOpener(scr)), "",
			"  - id: v\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceIdRegex: \"ar_step|ar_nothing\"}\n"))
		mustPass(t, runSteps(t, options(t, newOpener(scr)), "variables: {item: step}\n",
			"  - id: v\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceId: \"ar_${item}\"}\n"+
				"  - id: v2\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceIdRegex: \"ar_${item}|none\"}\n"+
				"  - id: v3\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: ar_step}\n        contains: \"${item}\"\n"+
				"        negate: true\n"))
		tr := runSteps(t, options(t, newOpener(scr)), "", "  - id: v\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceIdRegex: \"ar_.*x\"}\n")
		if tr.Result != runner.Failed {
			t.Errorf("an id regex with no match passed:\n%s", dump(tr))
		}
	})

	t.Run("parity item1 — negate", func(t *testing.T) {
		scr := screen(row(0, "t", "ملابس عمل"))
		mustPass(t, runSteps(t, options(t, newOpener(scr)), "", textStep("n", "ملابس رياضة", "negate: true")))
		tr := runSteps(t, options(t, newOpener(scr)), "", textStep("n", "مَلابِس عمل", "negate: true"))
		sr := mustFailAt(t, tr, "n", string(errcode.AssertionFailed))
		if !strings.Contains(sr.Message, "negate") {
			t.Errorf("negated failure message %q does not say negate", sr.Message)
		}
	})

	t.Run("parity item1 — failure shows the normalized diff", func(t *testing.T) {
		scr := screen(row(0, "t", "الخطوة ٢ من ٣"))
		tr := runSteps(t, options(t, newOpener(scr)), "", textStep("check", "الخطوة ١ من ٣", ""))
		sr := mustFailAt(t, tr, "check", string(errcode.AssertionFailed))
		detail := checkField(t, tr, "check", "detail")
		// arabic.Explain (T300): raw → normalized for both sides, then the first difference in the normalized strings.
		for _, want := range []string{"match ar", "الخطوة ١ من ٣", "الخطوه 1 من 3", "الخطوه 2 من 3",
			"first difference at character 8", "U+0031 DIGIT ONE", "U+0032 DIGIT TWO"} {
			if !strings.Contains(detail, want) {
				t.Errorf("check.detail lacks %q:\n%s", want, detail)
			}
			if !strings.Contains(sr.Message, want) {
				t.Errorf("step message (what the report shows) lacks %q:\n%s", want, sr.Message)
			}
		}
	})

	t.Run("parity item1 — not found shows the nearest candidates", func(t *testing.T) {
		scr := screen(row(0, "a", "مستخدم جديد"), row(1, "b", "إعدادات الحساب"), row(2, "c", "تسجيل الخروج"))
		tr := runSteps(t, options(t, newOpener(scr)), "", "  - id: tap\n    tap:\n      target: {selector: {text: {value: \"مستخدم جدد\"}}}\n"+okAssert)
		sr := mustFailAt(t, tr, "tap", string(errcode.ElementNotFound))
		// an action's not-found puts the candidates in the step's detail (the report prints it under the message)
		shown := sr.Message + "\n" + sr.Detail
		if !strings.Contains(shown, "nearest") || !strings.Contains(shown, "مستخدم جديد") {
			t.Errorf("not-found report lacks the nearest candidate:\n%s", shown)
		}
		if strings.Contains(shown, "تسجيل الخروج") {
			t.Errorf("a far candidate (edit distance > 40%%) was listed:\n%s", shown)
		}
	})

	t.Run("parity item1 — invalid text matches are refused", func(t *testing.T) {
		pred := func(body string) string {
			return "  - id: p\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: t}\n" + body
		}
		sel := func(text string) string {
			return "  - id: s\n    assert:\n      predicate:\n        kind: visible\n        selector: {text: " + text + "}\n"
		}
		mustBeInvalid(t, "", pred("        expected: a\n        contains: a\n"), "exactly one of expected, contains, regex")
		mustBeInvalid(t, "", pred("        contains: \"\"\n"), "contains")
		mustBeInvalid(t, "", pred("        regex: \"(\"\n"), "invalid regex")
		mustBeInvalid(t, "", pred(fmt.Sprintf("        regex: %q\n", strings.Repeat("a", 1025))), "regex")
		mustBeInvalid(t, "", sel(`{value: a, regex: a}`), "exactly one of value, contains, regex")
		mustBeInvalid(t, "", sel(`{contains: ""}`), "contains")
		mustBeInvalid(t, "", sel(`{regex: "[a-"}`), "invalid regex")
		mustBeInvalid(t, "", "  - id: s\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceId: a, resourceIdRegex: a}\n", "must not set both")
		mustBeInvalid(t, "", "  - id: s\n    assert:\n      predicate:\n        kind: visible\n        selector: {accessibilityId: a, accessibilityIdRegex: a}\n", "must not set both")
		mustBeInvalid(t, "", pred("        expected: a\n        match: arabic\n"), "match")
		mustBeInvalid(t, "", "  - id: s\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceId: t}\n        negate: true\n", "negate")
	})
}

// TestQAParityDigits — REQUEST item 1 "a built-in no Latin digits on screen check" (PLAN § A `digits`; also
// ahead-of-Maestro item E2: scoped to the app's own elements, no status-bar false failures).
func TestQAParityDigits(t *testing.T) {
	digits := func(expected, extra string) string {
		s := "  - id: d\n    assert:\n      predicate:\n        kind: digits\n        expected: " + expected + "\n"
		if extra != "" {
			s += extra
		}
		return s
	}
	status := []el{
		{id: "clock", text: "12:30", pkg: systemPkg, bounds: [4]int{20, 0, 200, 60}},
		{id: "battery", text: "100%", label: "Battery 100 percent", pkg: systemPkg, bounds: [4]int{900, 0, 1060, 60}},
	}
	app := []el{row(0, "visits", "الزيارات ١٢"), row(1, "version_text", "الإصدار ١٫٢"), row(2, "title", "فاحص")}

	t.Run("parity item1 — digits arabic_indic passes on an Arabic screen, status bar ignored", func(t *testing.T) {
		mustPass(t, runSteps(t, options(t, newOpener(screen(append(append([]el{}, status...), app...)...))), "", digits("arabic_indic", "")))
	})

	t.Run("parity item1 — digits arabic_indic fails on a Latin digit and names it", func(t *testing.T) {
		bad := append(append([]el{}, status...), app[0], row(1, "version_text", "الإصدار 1.2"), app[2])
		tr := runSteps(t, options(t, newOpener(screen(bad...))), "", digits("arabic_indic", ""))
		sr := mustFailAt(t, tr, "d", string(errcode.AssertionFailed))
		for _, want := range []string{"version_text", "U+0031 DIGIT ONE", "الإصدار 1.2"} {
			if !strings.Contains(sr.Message, want) {
				t.Errorf("message lacks %q:\n%s", want, sr.Message)
			}
		}
		if strings.Contains(sr.Message, "12:30") {
			t.Errorf("the status bar clock was counted:\n%s", sr.Message)
		}
	})

	t.Run("parity item1 — digits: Persian digits fail both systems; latin forbids Arabic-Indic", func(t *testing.T) {
		persian := screen(row(0, "p", "۱۲"))
		mustFailAt(t, runSteps(t, options(t, newOpener(persian)), "", digits("arabic_indic", "")), "d", string(errcode.AssertionFailed))
		mustFailAt(t, runSteps(t, options(t, newOpener(persian)), "", digits("latin", "")), "d", string(errcode.AssertionFailed))
		tr := runSteps(t, options(t, newOpener(screen(row(0, "n", "Total ٣")))), "", digits("latin", ""))
		sr := mustFailAt(t, tr, "d", string(errcode.AssertionFailed))
		if !strings.Contains(sr.Message, "U+0663") {
			t.Errorf("message lacks U+0663:\n%s", sr.Message)
		}
		mustPass(t, runSteps(t, options(t, newOpener(screen(row(0, "n", "Total 3")))), "", digits("latin", "")))
	})

	t.Run("parity item1 — digits: except and selector scope", func(t *testing.T) {
		bad := append(append([]el{}, app[0]), row(1, "version_text", "الإصدار 1.2"), row(2, "sku", "SKU 99"))
		mustPass(t, runSteps(t, options(t, newOpener(screen(bad...))), "",
			digits("arabic_indic", "        except:\n          - {contains: \"1.2\"}\n          - {regex: \"SKU [0-9]+\"}\n")))
		mustFailAt(t, runSteps(t, options(t, newOpener(screen(bad...))), "",
			digits("arabic_indic", "        except:\n          - {contains: \"1.2\"}\n")), "d", string(errcode.AssertionFailed))
		mustPass(t, runSteps(t, options(t, newOpener(screen(bad...))), "",
			digits("arabic_indic", "        selector: {resourceId: visits}\n")))
	})

	t.Run("parity item1 — digits: invalid forms refused", func(t *testing.T) {
		mustBeInvalid(t, "", digits("roman", ""), "expected")
		mustBeInvalid(t, "", "  - id: d\n    assert:\n      predicate:\n        kind: digits\n", "expected")
		mustBeInvalid(t, "", "  - id: d\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: t}\n        expected: a\n        except:\n          - {contains: a}\n", "except")
	})
}
