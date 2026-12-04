package runner

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// fpDriver is a fakeDriver whose observed tree can be edited per node (Enabled, Displayed, LayoutDirection),
// which the plain fakeDriver cannot express.
type fpDriver struct {
	*fakeDriver
	mutate func(*driver.RawNode)
}

func (d *fpDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	obs, err := d.fakeDriver.Observe(ctx, o)
	if err == nil && d.mutate != nil && obs.Root != nil {
		for _, k := range obs.Root.Children {
			d.mutate(k)
		}
	}
	return obs, err
}

type fpOpener struct {
	mu     sync.Mutex
	drv    *fakeDriver
	scene  func(int) []node
	caps   func(driver.Capabilities)
	mutate func(*driver.RawNode)
	hook   func(int, driver.ResolvedAction) (driver.ActionResult, error)
}

func (o *fpOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	caps := defaultCaps()
	if o.caps != nil {
		o.caps(caps)
	}
	f := &fakeDriver{scene: o.scene, caps: caps, executeHook: o.hook}
	o.drv = f
	d := &fpDriver{fakeDriver: f, mutate: o.mutate}
	return &target.Opened{
		Session:      session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: caps, Platform: driver.Android, AppID: testApp,
	}, nil
}

func (o *fpOpener) execs() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.drv.executeCount()
}

func tapSel(id, sel string) string {
	return "  - id: " + id + "\n    tap:\n      target: {selector: {" + sel + "}}\n"
}

func assertPred(id, body string) string {
	return "  - id: " + id + "\n    assert:\n      predicate:\n" + body
}

func textPred(sel, expected string) string {
	return "        kind: text\n        selector: {" + sel + "}\n        expected: \"" + expected + "\"\n        match: exact\n"
}

type fpCase struct {
	name      string
	scene     func(int) []node
	extra     string
	steps     string
	caps      func(driver.Capabilities)
	mutate    func(*driver.RawNode)
	hook      func(int, driver.ResolvedAction) (driver.ActionResult, error)
	optionals bool
	want      Result
	code      string // exact error code of the attempt; empty when the case names none
	codePre   string // or a prefix
	noExec    bool
	skip      string
	check     func(t *testing.T, tr *TestResult, op *fpOpener)
}

func bn(id, text string, top int) node {
	return node{id: id, text: text, bounds: driver.Bounds{80, top, 1000, top + 100}}
}

func TestSeededFalsePasses(t *testing.T) {
	saveNode := func(id string, top int) node { return bn(id, "حفظ", top) }
	cases := []fpCase{
		{
			name:  "fp01_wrong_target_same_text",
			scene: staticScene(titleNode, saveNode("save_card_a", 300), saveNode("save_card_b", 600)),
			steps: tapSel("tap-save", "text: {value: حفظ}") + assertTitle,
			want:  Failed, codePre: "AMBIGUOUS", noExec: true,
		},
		{
			name:  "fp02_renamed_id",
			scene: staticScene(titleNode, bn("login_btn", "Login", 300)),
			steps: tapSel("tap-login", "accessibilityId: login_button") + assertTitle,
			want:  Failed, code: string(errcode.ElementNotFound), noExec: true,
		},
		{
			name:  "fp03_assert_text_on_wrong_element",
			scene: staticScene(titleNode, bn("toast", "تم الحفظ", 300), bn("status", "خطأ", 600)),
			steps: assertPred("saved", textPred("accessibilityId: status", "تم الحفظ")),
			want:  Failed, code: string(errcode.AssertionFailed),
		},
		{
			name:  "fp04_diacritics_exact",
			scene: staticScene(bn("name", "محمد", 300)),
			steps: assertPred("name-text", textPred("accessibilityId: name", "مُحَمَّد")),
			want:  Failed, code: string(errcode.AssertionFailed),
		},
		{
			name:  "fp05_bidi_lookalike",
			scene: staticScene(bn("mix", "123 abc", 300)),
			steps: assertPred("mix-text", textPred("accessibilityId: mix", "abc 123")),
			want:  Failed, code: string(errcode.AssertionFailed),
		},
		{
			// The schema's role list_item needs a list parent the flat fake does not build: four buttons are counted.
			name:  "fp06_count_off_by_one",
			scene: staticScene(titleNode, bn("a", "A", 300), bn("b", "B", 400), bn("c", "C", 500)),
			steps: assertPred("three", "        kind: count\n        selector: {role: button}\n        expected: 3\n"),
			want:  Failed, code: string(errcode.AssertionFailed),
		},
		{
			name:  "fp07_visible_but_not_displayed",
			scene: staticScene(titleNode, goNode),
			steps: assertPred("go-visible", "        kind: visible\n        selector: {accessibilityId: go}\n"),
			mutate: func(n *driver.RawNode) {
				if n.ResourceID == "go" {
					n.Displayed = bptr(false)
				}
			},
			want: Failed, code: string(errcode.AssertionFailed),
		},
		{
			name:  "fp08_disabled_tap",
			scene: staticScene(titleNode, goNode),
			steps: tapGo + assertTitle,
			mutate: func(n *driver.RawNode) {
				if n.ResourceID == "go" {
					n.Enabled = false
				}
			},
			want: Failed, noExec: true,
		},
		{
			name:  "fp09_fill_readback_mismatch",
			scene: staticScene(titleNode, node{id: "field", class: "android.widget.EditText", bounds: driver.Bounds{80, 300, 1000, 400}}),
			steps: "  - id: fill-go\n    fill:\n      target: {selector: {accessibilityId: field}}\n      text: hello\n" + assertTitle,
			hook: func(int, driver.ResolvedAction) (driver.ActionResult, error) {
				return driver.ActionResult{Outcome: driver.OutcomeConfirmed, Verification: driver.VerificationMismatch,
					DispatchedAt: time.Now().UTC()}, nil
			},
			want: Failed, code: string(errcode.InputVerificationUnavailable),
		},
		{
			name:  "fp10_never_appearing_wait",
			scene: staticScene(titleNode),
			steps: "  - id: wait-done\n    wait:\n      predicate:\n        kind: visible\n        selector: {accessibilityId: done}\n      timeoutMs: 300\n" + assertTitle,
			want:  Failed, code: string(errcode.WaitTimeout),
		},
		{
			// A ref belongs to one session and is rejected in a file: the closest valid form re-resolves a selector
			// after the screen changed, which must fail and dispatch nothing the second time.
			name: "fp11_stale_reference",
			scene: func(n int) []node {
				if n <= 3 {
					return []node{titleNode, goNode}
				}
				return []node{titleNode, bn("go_renamed", "Go", 800)}
			},
			steps: tapGo + "  - id: go-again\n    tap:\n      target: {selector: {accessibilityId: go}}\n" + assertTitle,
			want:  Failed,
			check: func(t *testing.T, tr *TestResult, op *fpOpener) {
				s := stepByID(lastAttempt(tr), "go-again")
				if s == nil || s.Status != StepFailed {
					t.Fatalf("go-again: %+v", s)
				}
				if c := s.ErrorCode; c != string(errcode.StaleReference) && c != string(errcode.ElementNotFound) {
					t.Fatalf("go-again code %q", c)
				}
				if op.execs() != 1 {
					t.Fatalf("execute count %d, want 1", op.execs())
				}
			},
		},
		{
			name:  "fp12_optional_unsupported_without_allow",
			scene: staticScene(titleNode),
			steps: optionalDPad + assertTitle,
			caps:  func(c driver.Capabilities) { c[driver.CapDPad] = driver.Unsupported("no d-pad") },
			want:  Failed, code: string(errcode.UnsupportedCapability), noExec: true,
		},
		{
			name:  "fp13_cleanup_failure_after_green_steps",
			scene: staticScene(titleNode),
			steps: assertTitle + stopApp,
			hook: func(int, driver.ResolvedAction) (driver.ActionResult, error) {
				return driver.ActionResult{}, errcode.New(errcode.DriverError, "terminate failed")
			},
			want: InfrastructureError,
			check: func(t *testing.T, tr *TestResult, op *fpOpener) {
				if s := stepByID(lastAttempt(tr), "check"); s == nil || s.Status != StepPassed {
					t.Fatalf("the assertion must have been green: %+v", s)
				}
				if tr.CleanupError == "" {
					t.Fatal("cleanup error not recorded")
				}
			},
		},
		{
			name:  "fp14_layout_direction",
			scene: staticScene(titleNode),
			steps: assertPred("is-rtl", "        kind: layout_direction\n        selector: {accessibilityId: title}\n        expected: rtl\n"),
			caps:  func(c driver.Capabilities) { c[driver.CapLayoutDirection] = driver.Supported() },
			mutate: func(n *driver.RawNode) {
				n.LayoutDirection = "ltr"
			},
			want: Failed, code: string(errcode.AssertionFailed),
		},
	}

	ran := 0
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ran++
			if tc.skip != "" {
				t.Skip(tc.skip)
			}
			op := &fpOpener{scene: tc.scene, caps: tc.caps, mutate: tc.mutate, hook: tc.hook}
			o := testOptions(op)
			o.AllowOptional = tc.optionals
			tr := runOne(t, o, writeTest(t, t.TempDir(), tc.name+".fahis.yaml", tc.extra, tc.steps))
			a := lastAttempt(tr)
			if tr.Result == Passed {
				t.Fatalf("FALSE PASS: %s passed: %+v", tc.name, a.Steps)
			}
			if tr.Result != tc.want {
				t.Fatalf("result=%s want %s code=%s steps=%+v", tr.Result, tc.want, a.ErrorCode, a.Steps)
			}
			if tc.code != "" && a.ErrorCode != tc.code {
				t.Fatalf("code=%q want %q steps=%+v", a.ErrorCode, tc.code, a.Steps)
			}
			if tc.codePre != "" && !(len(a.ErrorCode) >= len(tc.codePre) && a.ErrorCode[:len(tc.codePre)] == tc.codePre) {
				t.Fatalf("code=%q want prefix %q", a.ErrorCode, tc.codePre)
			}
			if tc.noExec && op.execs() != 0 {
				t.Fatalf("executed %d actions, want 0", op.execs())
			}
			if tc.check != nil {
				tc.check(t, tr, op)
			}
		})
	}
	if ran != 14 {
		t.Fatalf("%d seeded cases ran, want 14", ran)
	}
}
