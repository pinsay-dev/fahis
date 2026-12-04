package healer

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/safefs"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

const srcName = "login.fahis.yaml"

func sel(role, aid string) selector.Selector {
	return selector.Selector{Atom: selector.Atom{Role: role, AccessibilityID: aid}}
}

func submitProposal(newAID string) Proposal {
	return Proposal{StepID: "submit", OldSelector: sel("button", "login-submit"), NewSelector: sel("button", newAID),
		Score: 0.9, Confidence: High, Evidence: []string{"x"}}
}

// setup writes the fixture source into a temp dir and returns the dir, the bytes and a one-proposal patch.
func setup(t *testing.T) (string, []byte, *Patch) {
	t.Helper()
	dir := t.TempDir()
	src := readFixture(t, "login.fahis.yaml")
	if err := os.WriteFile(filepath.Join(dir, srcName), src, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, src, &Patch{SchemaVersion: 1, SourcePath: srcName, SourceSha256: sha256Hex(src),
		Proposals: []Proposal{submitProposal("submit-login")}}
}

func unchanged(t *testing.T, dir string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(dir, srcName))
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("source changed (err %v)", err)
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".tmp-*")); len(m) != 0 {
		t.Fatalf("temp files left: %v", m)
	}
}

func wantCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	if errcode.CodeOf(err) != code || err == nil {
		t.Fatalf("err = %v, want %s", err, code)
	}
}

func parseFile(t *testing.T, dir string) *testspec.Test {
	t.Helper()
	tt, err := testspec.ParseFile(filepath.Join(dir, srcName), "")
	if err != nil {
		t.Fatal(err)
	}
	return tt
}

func TestApplyChangesOnlyTheSelector(t *testing.T) {
	dir, src, p := setup(t)
	before := parseFile(t, dir)
	res, err := Apply(p, ApplyOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Written || res.OldSha256 != p.SourceSha256 || res.NewSha256 == res.OldSha256 || !reflect.DeepEqual(res.Steps, []string{"submit"}) {
		t.Fatalf("result: %+v", res)
	}
	got, _ := os.ReadFile(filepath.Join(dir, srcName))
	if sha256Hex(got) != res.NewSha256 || bytes.Equal(got, src) {
		t.Fatal("file does not match the reported hash")
	}
	if !strings.Contains(string(got), "# keep me") || !strings.Contains(string(got), "submit-login") || strings.Contains(string(got), "login-submit") {
		t.Fatalf("rewritten file:\n%s", got)
	}
	after := parseFile(t, dir)
	want := sel("button", "submit-login")
	if !reflect.DeepEqual(*after.Steps[3].Action.Target.Selector, want) {
		t.Fatalf("selector: %+v", after.Steps[3].Action.Target.Selector)
	}
	after.Steps[3].Action.Target.Selector = before.Steps[3].Action.Target.Selector
	if !reflect.DeepEqual(before, after) {
		t.Fatal("more than the selector changed")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ".tmp-*")); len(m) != 0 {
		t.Fatalf("temp files left: %v", m)
	}
	// The old patch no longer applies: the hash moved.
	_, err = Apply(p, ApplyOptions{Dir: dir})
	wantCode(t, err, errcode.PreconditionFailed)
}

func TestApplyKeepsFillTextAndSecret(t *testing.T) {
	dir, src, p := setup(t)
	p.Proposals = []Proposal{
		{StepID: "pass", OldSelector: sel("input", "password"), NewSelector: sel("input", "pw"), Score: 1, Confidence: High, Evidence: []string{}},
		{StepID: "user", OldSelector: sel("input", "user"), NewSelector: sel("input", "login-user"), Score: 1, Confidence: High, Evidence: []string{}},
	}
	res, err := Apply(p, ApplyOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Steps, []string{"pass", "user"}) {
		t.Fatalf("steps: %v", res.Steps)
	}
	after, before := parseFile(t, dir), testspecParse(t, src)
	if after.Steps[2].Secret != "password" || after.Steps[1].Action.Text == nil || *after.Steps[1].Action.Text != "alice" {
		t.Fatalf("fill lost its text or secret: %+v %+v", after.Steps[1], after.Steps[2])
	}
	if after.Steps[1].Action.Target.Selector.AccessibilityID != "login-user" || after.Steps[2].Action.Target.Selector.AccessibilityID != "pw" {
		t.Fatal("selectors not patched")
	}
	if !reflect.DeepEqual(before.Secrets, after.Secrets) {
		t.Fatal("secrets changed")
	}
}

func testspecParse(t *testing.T, b []byte) *testspec.Test {
	t.Helper()
	tt, err := testspec.ParseBytes(b, srcName, "")
	if err != nil {
		t.Fatal(err)
	}
	return tt
}

func TestApplyCheckWritesNothing(t *testing.T) {
	dir, src, p := setup(t)
	chk, err := Apply(p, ApplyOptions{Dir: dir, Check: true})
	if err != nil || chk.Written {
		t.Fatalf("check: %+v %v", chk, err)
	}
	unchanged(t, dir, src)
	real, err := Apply(p, ApplyOptions{Dir: dir})
	if err != nil || real.NewSha256 != chk.NewSha256 {
		t.Fatalf("check hash %s, written hash %s (%v)", chk.NewSha256, real.NewSha256, err)
	}
}

func TestApplySelectsOneProposalPerStep(t *testing.T) {
	dir, src, p := setup(t)
	p.Proposals = append(p.Proposals, submitProposal("submit-2"), submitProposal("submit-3"))
	_, err := Apply(p, ApplyOptions{Dir: dir})
	wantCode(t, err, errcode.InvalidInput)
	if !strings.Contains(err.Error(), "step submit has 3 proposals; keep one or pass --choose submit=N") {
		t.Fatalf("message: %v", err)
	}
	for _, c := range []map[string]int{{"submit": 0}, {"submit": 4}, {"submit": 1, "ghost": 1}, {"ghost": 1}} {
		_, err = Apply(p, ApplyOptions{Dir: dir, Choose: c})
		wantCode(t, err, errcode.InvalidInput)
	}
	unchanged(t, dir, src)
	if _, err = Apply(p, ApplyOptions{Dir: dir, Choose: map[string]int{"submit": 2}}); err != nil {
		t.Fatal(err)
	}
	if got := parseFile(t, dir).Steps[3].Action.Target.Selector.AccessibilityID; got != "submit-2" {
		t.Fatalf("chose %s", got)
	}
	// A single-proposal step takes --choose 1 only.
	dir, src, p = setup(t)
	_, err = Apply(p, ApplyOptions{Dir: dir, Choose: map[string]int{"submit": 2}})
	wantCode(t, err, errcode.InvalidInput)
	if _, err = Apply(p, ApplyOptions{Dir: dir, Choose: map[string]int{"submit": 1}}); err != nil {
		t.Fatal(err)
	}
	_ = src
}

func TestApplyRefusesChangedSource(t *testing.T) {
	dir, src, p := setup(t)
	changed := append(append([]byte{}, src...), []byte("\n# edited\n")...)
	if err := os.WriteFile(filepath.Join(dir, srcName), changed, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Apply(p, ApplyOptions{Dir: dir})
	wantCode(t, err, errcode.PreconditionFailed)
	unchanged(t, dir, changed)
}

func TestApplyRefusesDifferentOldSelector(t *testing.T) {
	dir, src, p := setup(t)
	p.Proposals[0].OldSelector = sel("button", "something-else")
	_, err := Apply(p, ApplyOptions{Dir: dir})
	wantCode(t, err, errcode.PreconditionFailed)
	unchanged(t, dir, src)
}

func TestApplyRefusesNonTargetSteps(t *testing.T) {
	for _, id := range []string{"home-shown", "pause", "open", "bye"} {
		dir, src, p := setup(t)
		p.Proposals = []Proposal{{StepID: id, OldSelector: sel("", "home"), NewSelector: sel("", "other"), Score: 1, Confidence: High, Evidence: []string{}}}
		_, err := Apply(p, ApplyOptions{Dir: dir})
		wantCode(t, err, errcode.InvalidInput)
		unchanged(t, dir, src)
	}
	dir, src, p := setup(t)
	p.Proposals[0].StepID = "no-such-step"
	_, err := Apply(p, ApplyOptions{Dir: dir})
	wantCode(t, err, errcode.PreconditionFailed)
	unchanged(t, dir, src)
}

func TestApplyCannotWeakenMatching(t *testing.T) {
	dir, src, p := setup(t)
	for _, ns := range []selector.Selector{
		{Atom: selector.Atom{Role: "button", Text: &selector.TextMatch{Value: "x", Match: arabic.ARSearch}}},
		{Atom: selector.Atom{Role: "button", Name: &selector.TextMatch{Value: "x", Match: arabic.ARLegacy}}},
		{Atom: selector.Atom{Role: "button"}, Within: &selector.Atom{Text: &selector.TextMatch{Value: "x", Match: arabic.ARSearch}}},
	} {
		p.Proposals[0].NewSelector = ns
		_, err := Apply(p, ApplyOptions{Dir: dir})
		wantCode(t, err, errcode.InvalidInput)
		if !strings.Contains(err.Error(), "weaken") {
			t.Fatalf("message: %v", err)
		}
	}
	unchanged(t, dir, src)

	// The same lossy profile in the same field is not a weakening.
	lossy := strings.Replace(string(src), "accessibilityId: login-submit # the old id", "text: {value: Sign in, match: ar-search} # old", 1)
	lossy = strings.Replace(lossy, "          role: button\n", "          role: button\n", 1)
	if err := os.WriteFile(filepath.Join(dir, srcName), []byte(lossy), 0o644); err != nil {
		t.Fatal(err)
	}
	old := parseFile(t, dir).Steps[3].Action.Target.Selector
	p.SourceSha256 = sha256Hex([]byte(lossy))
	p.Proposals[0].OldSelector = *old
	p.Proposals[0].NewSelector = selector.Selector{Atom: selector.Atom{Role: "button", Text: &selector.TextMatch{Value: "Log in", Match: arabic.ARSearch}}}
	if _, err := Apply(p, ApplyOptions{Dir: dir}); err != nil {
		t.Fatal(err)
	}
}

func TestApplyRefusesSymlinkAndEscapingPaths(t *testing.T) {
	dir, src, p := setup(t)
	target := filepath.Join(dir, "real.fahis.yaml")
	if err := os.Rename(filepath.Join(dir, srcName), target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, srcName)); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("symlinks need privileges on Windows")
		}
		t.Fatal(err)
	}
	_, err := Apply(p, ApplyOptions{Dir: dir})
	wantCode(t, err, errcode.InvalidInput)
	if got, _ := os.ReadFile(target); !bytes.Equal(got, src) {
		t.Fatal("target changed")
	}
	for _, sp := range []string{"../x.fahis.yaml", "/abs.fahis.yaml", "a/../../x.fahis.yaml"} {
		p.SourcePath = sp
		_, err := Apply(p, ApplyOptions{Dir: dir})
		wantCode(t, err, errcode.InvalidInput)
	}
	// A directory symlink that leaves the working directory is refused too.
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, srcName), src, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(dir, "link")); err == nil {
		p.SourcePath = "link/" + srcName
		_, err := Apply(p, ApplyOptions{Dir: dir})
		wantCode(t, err, errcode.InvalidInput)
		if got, _ := os.ReadFile(filepath.Join(out, srcName)); !bytes.Equal(got, src) {
			t.Fatal("outside file changed")
		}
	}
}

func TestApplyFailedReplaceLeavesSourceAndNoTemp(t *testing.T) {
	dir, src, p := setup(t)
	old := rename
	rename = func(*safefs.Root, string, string) error { return errors.New("held open") }
	defer func() { rename = old }()
	_, err := Apply(p, ApplyOptions{Dir: dir})
	wantCode(t, err, errcode.DriverError)
	unchanged(t, dir, src)
}

func TestApplyKeepsPermissionBits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits")
	}
	dir, _, p := setup(t)
	if err := os.Chmod(filepath.Join(dir, srcName), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(p, ApplyOptions{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, srcName)); fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
}

func TestReplaceFileRechecksTheHash(t *testing.T) {
	dir, src, _ := setup(t)
	s, err := sourceFile(dir, srcName)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = replaceFile(s, srcName, strings.Repeat("0", 64), []byte("x"), 0o644)
	wantCode(t, err, errcode.PreconditionFailed)
	unchanged(t, dir, src)
}

func TestApplyScalarsSurviveTheReencode(t *testing.T) {
	for _, v := range []string{"true", "123", "null", "a: b", "# c", "- x", "مرحبا", "line one", "'q'", `"dq"`, "0x1f", "1e3", "~", " pad ", "${x}", "$${x}"} {
		dir, src, p := setup(t)
		p.Proposals[0].NewSelector = selector.Selector{Atom: selector.Atom{Role: "button", Name: &selector.TextMatch{Value: v, Match: arabic.NFC}}}
		_, err := Apply(p, ApplyOptions{Dir: dir})
		if err != nil {
			// Refusing is fine (variables are checked by the parser); a silent change is not.
			unchanged(t, dir, src)
			continue
		}
		got := parseFile(t, dir).Steps[3].Action.Target.Selector
		if got.Name == nil || got.Name.Value != v || got.Name.Match != arabic.NFC {
			t.Fatalf("%q came back as %+v", v, got.Name)
		}
	}
}

func TestGuardRejectsMoreThanSelectors(t *testing.T) {
	_, src, _ := setup(t)
	old := testspecParse(t, src)
	byID := map[string]selector.Selector{"submit": sel("button", "submit-login")}
	good, err := rewrite(src, byID)
	if err != nil {
		t.Fatal(err)
	}
	if err := guard(old, good, srcName, "", byID); err != nil {
		t.Fatal(err)
	}
	edits := map[string][2]string{
		"assertion": {"kind: exists\n        selector: {accessibilityId: home}\n  - id: bye", "kind: exists\n        selector: {accessibilityId: other}\n  - id: bye"},
		"wait":      {"timeoutMs: 500", "timeoutMs: 1"},
		"app id":    {"android: dev.pinsay.fahis.demo", "android: dev.evil.app"},
		"secret":    {"FAHIS_PASSWORD", "FAHIS_OTHER"},
		"text":      {"text: alice", "text: mallory"},
		"other sel": {"accessibilityId: user}", "accessibilityId: other}"},
		"status":    {"status: validated", "status: draft"},
	}
	for name, e := range edits {
		bad := strings.Replace(string(good), e[0], e[1], 1)
		if bad == string(good) {
			t.Errorf("%s: edit did not apply", name)
			continue
		}
		if err := guard(old, []byte(bad), srcName, "", byID); err == nil {
			t.Errorf("%s: guard accepted a change beyond the selector", name)
		}
	}
	if err := guard(old, good, srcName, "", map[string]selector.Selector{"submit": sel("button", "different")}); err == nil {
		t.Error("guard accepted a selector other than the proposal")
	}
	if err := guard(old, []byte("not: [valid"), srcName, "", byID); err == nil {
		t.Error("guard accepted unparsable output")
	}
}

// The source's directory is swapped for a symlink leaving the working directory after sourceFile validated it, and
// the outside file has the expected original hash: the replace must refuse, leaving the outside file untouched.
func TestHealApplyDirectorySwap(t *testing.T) {
	project, outside := t.TempDir(), t.TempDir()
	dir := filepath.Join(project, "tests")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	original := []byte("same synthetic source")
	if err := os.WriteFile(filepath.Join(dir, "x.fahis.yaml"), original, 0o600); err != nil {
		t.Fatal(err)
	}
	src, err := sourceFile(project, "tests/x.fahis.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err := os.Rename(dir, dir+".original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink: %v", err)
		}
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "x.fahis.yaml"), original, 0o600); err != nil {
		t.Fatal(err)
	}
	err = replaceFile(src, "tests/x.fahis.yaml", sha256Hex(original), []byte("changed outside"), 0o600)
	if err == nil {
		t.Fatal("replace followed a swapped directory")
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "x.fahis.yaml")); !bytes.Equal(b, original) {
		t.Fatalf("outside file changed: %q (err %v)", b, err)
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 1 {
		t.Fatalf("stray files outside: %v", ents)
	}
	if b, _ := os.ReadFile(filepath.Join(dir+".original", "x.fahis.yaml")); !bytes.Equal(b, original) {
		t.Fatalf("moved source changed: %q", b)
	}
}

// textSel is a {role: button, text} selector with the given profile ("" = omitted).
func textSel(v string, m arabic.Profile) selector.Selector {
	return selector.Selector{Atom: selector.Atom{Role: "button", Text: &selector.TextMatch{Value: v, Match: m}}}
}

// applyTextPatch applies old -> next to the submit step of the login fixture edited by edit.
func applyTextPatch(t *testing.T, edit func(string) string, old, next selector.Selector) error {
	t.Helper()
	dir, src := writeSource(t, edit)
	p := &Patch{SchemaVersion: 1, SourcePath: srcName, SourceSha256: sha256Hex(src), Proposals: []Proposal{{
		StepID: "submit", OldSelector: old, NewSelector: next, Score: 0.5, Confidence: Low, Evidence: []string{"x"}}}}
	_, err := Apply(p, ApplyOptions{Dir: dir})
	return err
}

var oldID = selector.Selector{Atom: selector.Atom{Role: "button", AccessibilityID: "login-submit"}}

func TestApplyDefaultProfileIsNotWeakening(t *testing.T) {
	noEdit := func(s string) string { return s }
	// id -> text at the test default (ar, nothing set) is allowed; an omitted match inherits it too.
	for _, m := range []arabic.Profile{arabic.AR, ""} {
		if err := applyTextPatch(t, noEdit, oldID, textSel("Sign in", m)); err != nil {
			t.Fatalf("match %q: %v", m, err)
		}
	}
	// id -> text with an explicit lossy profile other than the default is refused.
	err := applyTextPatch(t, noEdit, oldID, textSel("Sign in", arabic.ARSearch))
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "weaken") {
		t.Fatalf("ar-search under ar: %v", err)
	}
	// defaults.match: exact, a patch adding text ar is refused.
	err = applyTextPatch(t, withDefaultsMatch("exact"), oldID, textSel("Sign in", arabic.AR))
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "weaken") {
		t.Fatalf("ar under exact: %v", err)
	}
	// A step that chose exact is never loosened, even to the test's default.
	chose := func(s string) string {
		return strings.Replace(s, oldSubmit, "          role: button\n          text: {value: Sign in, match: exact}\n", 1)
	}
	err = applyTextPatch(t, chose, textSel("Sign in", arabic.Exact), textSel("Sign in", arabic.AR))
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "weaken") {
		t.Fatalf("exact -> ar: %v", err)
	}
}

func TestWeakensWithin(t *testing.T) {
	within := func(m arabic.Profile) selector.Selector {
		return selector.Selector{Atom: selector.Atom{Role: "button"}, Within: &selector.Atom{Text: &selector.TextMatch{Value: "x", Match: m}}}
	}
	base := selector.Selector{Atom: selector.Atom{Role: "button"}}
	if weakens(base, within(arabic.AR), arabic.AR) {
		t.Error("within at the default was refused")
	}
	if !weakens(base, within(arabic.ARSearch), arabic.AR) {
		t.Error("within ar-search under ar was allowed")
	}
	if !weakens(base, within(arabic.AR), arabic.Exact) {
		t.Error("within ar under exact was allowed")
	}
	if !weakens(within(arabic.Exact), within(arabic.AR), arabic.AR) {
		t.Error("within exact -> ar was allowed")
	}
}
