package testspec

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const fixtureDir = "../../testdata/testspec"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixtureDir, name+".fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fixtures maps every file to the parse error it must produce ("" = parses) and to the JSON Schema verdict
// on its shape: "valid", "invalid", or "-" when the rejection is not about shape (parser rule or semantics).
var fixtures = []struct{ name, wantErr, schema string }{
	{"arabic_login", "", "valid"},
	{"valid_minimal", "", "valid"},
	{"valid_expand", "", "valid"},
	{"valid_draft_without_assertion", "", "valid"},
	{"valid_draft_clear_data_ios", "", "valid"},
	{"invalid_duplicate_key", `duplicate key "name"`, "-"},
	{"invalid_unknown_top_field", `unknown member "colour"`, "invalid"},
	{"invalid_unknown_step_field", `unknown member "flaky"`, "invalid"},
	{"invalid_case_confusable_field", `differs from "name" only by case`, "invalid"},
	{"invalid_custom_tag", "tag !custom is not allowed", "-"},
	{"invalid_binary_tag", "tag !!binary is not allowed", "-"},
	{"invalid_anchor_alias", "anchors are not allowed", "-"},
	{"invalid_merge_key", "merge keys are not allowed", "-"},
	{"invalid_two_documents", "more than one YAML document", "-"},
	{"invalid_step_two_actions", "exactly one action field (found 2)", "invalid"},
	{"invalid_step_no_action", "exactly one action field (found 0)", "invalid"},
	{"invalid_duplicate_step_id", `duplicate step id "a"`, "-"},
	{"invalid_finally_tap", "only terminate and press_dpad", "invalid"},
	{"invalid_fill_text_and_secret", "exactly one of text or secret", "invalid"},
	{"invalid_fill_no_text_no_secret", "exactly one of text or secret", "invalid"},
	{"invalid_secret_env_in_yaml", `unknown member "secretEnv"`, "invalid"},
	{"invalid_ref_target", "selectors only (ref is not allowed)", "invalid"},
	{"invalid_undeclared_variable", "${nope} is not declared", "-"},
	{"invalid_undeclared_secret", `secret "pw" is not declared`, "-"},
	{"invalid_app_in_string", "$app is only allowed as the whole appId", "-"},
	{"invalid_step_platform_not_declared", `platform "ios" is not declared`, "-"},
	{"invalid_validated_without_assertion", "platform android has no required assertion", "-"},
	{"invalid_clear_data_tvos", "clear_data is not supported on tvos", "-"},
	{"valid_clear_data_ios", "", "valid"},
}

func TestFixtures(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join(fixtureDir, "*.fahis.yaml"))
	if len(files) != len(fixtures) {
		t.Fatalf("%d fixture files, %d table rows", len(files), len(fixtures))
	}
	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			path := filepath.Join(fixtureDir, fx.name+".fahis.yaml")
			got, err := ParseFile(path, "")
			if fx.wantErr == "" {
				if err != nil {
					t.Fatalf("want ok, got %v", err)
				}
				if got == nil {
					t.Fatal("nil test")
				}
				return
			}
			if err == nil {
				t.Fatalf("want error containing %q, got none", fx.wantErr)
			}
			var ee *errcode.Error
			if !asErr(err, &ee) || ee.Code != errcode.InvalidInput {
				t.Fatalf("want INVALID_INPUT, got %v", err)
			}
			if !strings.Contains(err.Error(), fx.wantErr) {
				t.Fatalf("want %q in %v", fx.wantErr, err)
			}
			if !strings.Contains(err.Error(), fx.name+".fahis.yaml") {
				t.Fatalf("error does not name the file: %v", err)
			}
		})
	}
}

func asErr(err error, target **errcode.Error) bool {
	return errors.As(err, target)
}

func TestPositionsInErrors(t *testing.T) {
	_, err := Parse(fixture(t, "invalid_duplicate_key"), "x.fahis.yaml")
	if err == nil || !strings.Contains(err.Error(), "x.fahis.yaml:7:1:") {
		t.Fatalf("want line:column, got %v", err)
	}
}

func TestSpecExampleIsByteForByte(t *testing.T) {
	spec, err := os.ReadFile("../../SPEC.md")
	if err != nil {
		t.Skip("SPEC.md not found")
	}
	s := string(spec)
	i := strings.Index(s, "### 11.2 Example")
	j := strings.Index(s[i:], "```yaml\n") + i + len("```yaml\n")
	k := strings.Index(s[j:], "\n```") + j + 1
	if got := string(fixture(t, "arabic_login")); got != s[j:k] {
		t.Fatal("arabic_login.fahis.yaml differs from SPEC §11.2")
	}
}

func TestArabicLoginParsedShape(t *testing.T) {
	tt, err := Parse(fixture(t, "arabic_login"), "arabic_login")
	if err != nil {
		t.Fatal(err)
	}
	if tt.Name != "Arabic login" || tt.Status != StatusValidated || len(tt.Steps) != 7 || len(tt.Finally) != 1 {
		t.Fatalf("unexpected: %+v", tt)
	}
	if tt.Secrets["password"] != "FAHIS_DEMO_PASSWORD" || tt.Steps[2].Secret != "password" {
		t.Fatal("secret not mapped")
	}
	if tt.Defaults != (Defaults{10000, 10000, 200, arabic.Exact, nil}) || tt.Setup != (Setup{ResetNone, true, ""}) {
		t.Fatalf("defaults/setup: %+v %+v", tt.Defaults, tt.Setup)
	}
	if tt.Steps[0].Action.Op != action.OpWait || tt.Steps[5].Action.Predicate.Match != arabic.Exact {
		t.Fatal("ops/match wrong")
	}
	if issues := tt.Validate(true); issues != nil {
		t.Fatalf("issues: %v", issues)
	}
}

func TestDraftWithoutAssertion(t *testing.T) {
	tt, err := Parse(fixture(t, "valid_draft_without_assertion"), "d")
	if err != nil {
		t.Fatal(err)
	}
	for _, strict := range []bool{true, false} {
		issues := tt.Validate(strict)
		if len(issues) != 1 || issues[0].Message != "platform android has no required assertion: add an assert step that always runs on android and is not optional (a wait does not count)" {
			t.Fatalf("strict=%v: %v", strict, issues)
		}
	}
	tt, err = Parse(fixture(t, "valid_draft_clear_data_ios"), "d")
	if err != nil {
		t.Fatal(err)
	}
	if issues := tt.Validate(true); len(issues) != 0 {
		t.Fatalf("clear_data on ios is allowed: %v", issues)
	}
}

func TestOptionalAssertAndWaitDoNotCount(t *testing.T) {
	src := `schemaVersion: 1
name: T
status: draft
platforms: [android, ios]
app: {android: a.b, ios: a.b}
steps:
  - id: w
    wait:
      predicate: {kind: exists, selector: {accessibilityId: x}}
  - id: o
    optional: true
    assert:
      predicate: {kind: exists, selector: {accessibilityId: x}}
  - id: i
    platforms: [ios]
    assert:
      predicate: {kind: exists, selector: {accessibilityId: x}}
finally:
  - id: f
    terminate: {appId: "$app"}
`
	tt, err := Parse([]byte(src), "t")
	if err != nil {
		t.Fatal(err)
	}
	issues := tt.Validate(true)
	if len(issues) != 1 || !strings.Contains(issues[0].Message, "platform android") {
		t.Fatalf("issues: %v", issues)
	}
}

func TestRawRejections(t *testing.T) {
	valid := string(fixture(t, "valid_minimal"))
	cases := map[string][]byte{
		"invalid UTF-8":      append([]byte("schemaVersion: 1\nname: \xff\xfe\n"), valid...),
		"oversize":           []byte(valid + "# " + strings.Repeat("x", MaxBytes) + "\n"),
		"not a mapping":      []byte("- a\n- b\n"),
		"empty":              []byte(""),
		"nan":                []byte(strings.Replace(valid, "name: T", "name: T\nvariables: {a: .nan}", 1)),
		"number as string":   []byte(strings.Replace(valid, "name: T", "name: 123", 1)),
		"timestamp":          []byte(strings.Replace(valid, "name: T", "name: 2024-01-01", 1)),
		"non-scalar key":     []byte(strings.Replace(valid, "name: T", "? [a]\n: b\nname: T", 1)),
		"explicit null step": []byte(strings.Replace(valid, "steps:", "steps: ~\nx:", 1)),
	}
	for name, data := range cases {
		if _, err := Parse(data, "raw"); err == nil {
			t.Errorf("%s: want error", name)
		} else if e, ok := err.(*errcode.Error); !ok || e.Code != errcode.InvalidInput {
			t.Errorf("%s: want INVALID_INPUT, got %v", name, err)
		}
	}
}

func TestBOMAllowed(t *testing.T) {
	data := append([]byte("\xEF\xBB\xBF"), fixture(t, "valid_minimal")...)
	if _, err := Parse(data, "bom"); err != nil {
		t.Fatal(err)
	}
}

func TestStepLimit(t *testing.T) {
	build := func(n int) []byte {
		var b strings.Builder
		b.WriteString("schemaVersion: 1\nname: T\nstatus: draft\nplatforms: [android]\napp: {android: a.b}\nsteps:\n")
		for i := 0; i < n; i++ {
			b.WriteString("  - {id: s" + strconv.Itoa(i) + ", tap: {target: {selector: {accessibilityId: x}}}}\n")
		}
		return []byte(b.String())
	}
	if _, err := Parse(build(MaxSteps), "n"); err != nil {
		t.Fatalf("%d steps: %v", MaxSteps, err)
	}
	if _, err := Parse(build(MaxSteps+1), "n"); err == nil || !strings.Contains(err.Error(), "2000 steps") {
		t.Fatalf("2001 steps: %v", err)
	}
}

func TestDepthLimit(t *testing.T) {
	nest := func(n int) []byte {
		return []byte("schemaVersion: 1\nx: " + strings.Repeat("[", n) + strings.Repeat("]", n) + "\n")
	}
	// Top-level mapping is depth 1, so a flow sequence of n adds n levels.
	if _, err := Parse(nest(MaxDepth), "d"); err == nil || !strings.Contains(err.Error(), "nesting exceeds") {
		t.Fatalf("depth 65: %v", err)
	}
	// Depth 64 passes the depth rule and then fails as an unknown field, not as nesting.
	if _, err := Parse(nest(MaxDepth-1), "d"); err == nil || strings.Contains(err.Error(), "nesting exceeds") {
		t.Fatalf("depth 64: %v", err)
	}
}

func TestParseFileRules(t *testing.T) {
	dir := t.TempDir()
	if _, err := ParseFile(filepath.Join(dir, "a.yaml"), ""); err == nil || !strings.Contains(err.Error(), ".fahis.yaml") {
		t.Fatalf("extension: %v", err)
	}
	p := filepath.Join(dir, "a.fahis.yml")
	if err := os.WriteFile(p, fixture(t, "valid_minimal"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseFile(p, ""); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(dir, "big.fahis.yaml")
	if err := os.WriteFile(big, []byte(strings.Repeat("#", MaxBytes+10)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseFile(big, ""); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversize: %v", err)
	}
	if _, err := ParseFile(dir+"/dir.fahis.yaml", ""); err == nil {
		t.Fatal("missing file")
	}
	bad := filepath.Join(dir, "bad.fahis.yaml")
	if err := os.WriteFile(bad, []byte("name: \xff\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseFile(bad, ""); err == nil || !strings.Contains(err.Error(), "UTF-8") {
		t.Fatalf("utf8: %v", err)
	}
}

func TestExpand(t *testing.T) {
	tt, err := Parse(fixture(t, "valid_expand"), "e")
	if err != nil {
		t.Fatal(err)
	}
	steps, finally, err := tt.Expand(driver.IOS)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 4 || len(finally) != 1 {
		t.Fatalf("ios: %d steps, %d finally", len(steps), len(finally))
	}
	// Single pass: variable a is "${b}", and that text is not scanned again.
	if got := *steps[0].Action.Text; got != "${b}" {
		t.Fatalf("single-pass: got %q", got)
	}
	// Arabic value unchanged byte for byte, in a selector, and with the inherited profile.
	if tm := steps[0].Action.Target.Selector.Text; tm.Value != "مستخدم تجريبي" || tm.Match != arabic.ARSearch {
		t.Fatalf("arabic selector: %+v", tm)
	}
	if got := *steps[3].Action.Predicate.Expected.Str; got != "مستخدم تجريبي" {
		t.Fatalf("expected: %q", got)
	}
	if steps[3].Action.Predicate.Match != arabic.ARSearch {
		t.Fatalf("predicate match: %q", steps[3].Action.Predicate.Match)
	}
	// Secret: env var NAME only, text empty.
	if s := steps[1]; s.Action.SecretEnv != "PW_ENV" || s.Action.Text != nil || s.Secret != "pw" {
		t.Fatalf("secret: %+v", s)
	}
	// $${ escape.
	if got := *steps[2].Action.Text; got != "cost ${a}" {
		t.Fatalf("escape: %q", got)
	}
	// $app per platform.
	if finally[0].Action.AppID != "dev.example.ios" {
		t.Fatalf("app: %q", finally[0].Action.AppID)
	}
	steps, finally, err = tt.Expand(driver.Android)
	if err != nil || len(steps) != 3 || finally[0].Action.AppID != "dev.example.android" {
		t.Fatalf("android: %v %d %+v", err, len(steps), finally)
	}
	// The IR itself keeps the placeholders.
	if *tt.Steps[0].Action.Text != "${a}" || tt.Finally[0].Action.AppID != "$app" {
		t.Fatal("Expand modified the IR")
	}
	if _, _, err := tt.Expand(driver.Tizen); err == nil {
		t.Fatal("undeclared platform must fail")
	}
}

func TestExpandString(t *testing.T) {
	vars := map[string]string{"a": "${b}", "b": "x", "ar": "مرحبًا"}
	ok := map[string]string{
		"plain":       "plain",
		"${a}":        "${b}",
		"$${a}":       "${a}",
		"$$${a}":      "$${a}",
		"x${b}y${b}":  "xxyx",
		"$ {b}":       "$ {b}",
		"${ar} ${ar}": "مرحبًا مرحبًا",
		"ي${b}ي":      "يxي",
	}
	for in, want := range ok {
		if got, err := expandString(in, vars); err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"${a", "${}", "${1a}", "${no}", "${a b}", "${app}"} {
		if _, err := expandString(in, vars); err == nil {
			t.Errorf("%q: want error", in)
		}
	}
	big := map[string]string{"v": strings.Repeat("x", 40000)}
	if _, err := expandString("${v}${v}", big); err == nil {
		t.Error("oversize expansion must fail")
	}
}

func TestVariableRules(t *testing.T) {
	base := string(fixture(t, "valid_minimal"))
	for name, repl := range map[string]string{
		"app variable":      "variables: {app: x}\nsteps:",
		"bad variable name": "variables: {\"a-b\": x}\nsteps:",
		"bad secret env":    "secrets: {a: \"B-C\"}\nsteps:",
		"bad secret name":   "secrets: {\"a b\": B}\nsteps:",
	} {
		if _, err := Parse([]byte(strings.Replace(base, "steps:", repl, 1)), name); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestExpansionIsCheckedAtParse(t *testing.T) {
	// A variable that makes fill text exceed the action limit must fail at Parse, not at Expand.
	src := "schemaVersion: 1\nname: T\nstatus: draft\nplatforms: [android]\napp: {android: a.b}\nvariables:\n  v: \"" +
		strings.Repeat("x", 40000) + "\"\nsteps:\n  - id: f\n    fill:\n      target: {selector: {accessibilityId: x}}\n      text: \"${v}${v}\"\n"
	if _, err := Parse([]byte(src), "big"); err == nil {
		t.Fatal("want error")
	}
}

// T73: nulls, empty values, ref targets and missing fingerprint members are refused; omitted match inherits.
func TestRejectsNullEmptyAndUnusedFields(t *testing.T) {
	head := "schemaVersion: 1\nname: T\nstatus: draft\nplatforms: [android]\napp: {android: a.b}\n"
	const sel = "{accessibilityId: x}"
	cases := []struct{ name, src, want string }{
		{"two action keys one null", head + "steps:\n  - id: a\n    tap: {target: {selector: " + sel + "}}\n    swipe: ~\n", "null is not allowed"},
		{"empty action value", head + "steps:\n  - id: a\n    tap: {target: {selector: " + sel + "}}\n    swipe:\n", "null is not allowed"},
		{"ref empty", head + "steps:\n  - id: a\n    tap: {target: {ref: \"\", selector: " + sel + "}}\n", "selectors only (ref is not allowed)"},
		{"ref set", head + "steps:\n  - id: a\n    tap: {target: {ref: \"snap_0001:1\"}}\n", "selectors only (ref is not allowed)"},
		{"tap secret empty", head + "steps:\n  - id: a\n    tap: {target: {selector: " + sel + "}, secret: \"\"}\n", "secret"},
		{"tap direction empty", head + "steps:\n  - id: a\n    tap: {target: {selector: " + sel + "}, direction: \"\"}\n", "not allowed"},
		{"fill inputMode empty", head + "steps:\n  - id: a\n    fill: {target: {selector: " + sel + "}, text: x, inputMode: \"\"}\n", "inputMode must not be empty"},
		{"navigate forwardSwipe empty", head + "steps:\n  - id: a\n    navigate: {target: {selector: " + sel + "}, direction: next, forwardSwipe: \"\"}\n", "forwardSwipe must not be empty"},
		{"tap timeoutMs null", head + "steps:\n  - id: a\n    tap: {target: {selector: " + sel + "}, timeoutMs: null}\n", "null is not allowed"},
		{"tap predicate null", head + "steps:\n  - id: a\n    tap: {target: {selector: " + sel + "}, predicate: ~}\n", "null is not allowed"},
		{"predicate match empty", head + "steps:\n  - id: a\n    assert: {predicate: {kind: text, selector: " + sel + ", expected: x, match: \"\"}}\n", "match must not be empty"},
		{"text match empty", head + "steps:\n  - id: a\n    tap: {target: {selector: {text: {value: x, match: \"\"}}}}\n", "match must not be empty"},
		{"name match empty", head + "steps:\n  - id: a\n    tap: {target: {selector: {name: {value: x, match: \"\"}}}}\n", "match must not be empty"},
		{"defaults match empty", head + "defaults: {match: \"\"}\nsteps:\n  - id: a\n    tap: {target: {selector: " + sel + "}}\n", "match must not be empty"},
		{"setup reset empty", head + "setup: {reset: \"\"}\nsteps:\n  - id: a\n    tap: {target: {selector: " + sel + "}}\n", "setup.reset must not be empty"},
		{"fingerprint no order", head + "steps:\n  - id: a\n    tap: {target: {selector: " + sel + "}}\nfingerprints:\n  a: {bounds: [0, 0, 1, 1]}\n", "order and bounds are required"},
		{"fingerprint no bounds", head + "steps:\n  - id: a\n    tap: {target: {selector: " + sel + "}}\nfingerprints:\n  a: {order: 0}\n", "order and bounds are required"},
	}
	for _, c := range cases {
		_, err := Parse([]byte(c.src), "t")
		var ee *errcode.Error
		if err == nil || !asErr(err, &ee) || ee.Code != errcode.InvalidInput || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want INVALID_INPUT containing %q, got %v", c.name, c.want, err)
		}
	}
}

func TestOmittedMatchStillInheritsDefault(t *testing.T) {
	src := "schemaVersion: 1\nname: T\nstatus: draft\nplatforms: [android]\napp: {android: a.b}\ndefaults: {match: ar-search}\n" +
		"steps:\n  - id: a\n    tap: {target: {selector: {text: {value: x}}}}\n" +
		"  - id: b\n    assert: {predicate: {kind: text, selector: {accessibilityId: x}, expected: y}}\n"
	tt, err := Parse([]byte(src), "t")
	if err != nil {
		t.Fatal(err)
	}
	if got := tt.Steps[0].Action.Target.Selector.Text.Match; got != arabic.ARSearch {
		t.Errorf("selector match = %q", got)
	}
	if got := tt.Steps[1].Action.Predicate.Match; got != arabic.ARSearch {
		t.Errorf("predicate match = %q", got)
	}
}

func TestMappingKeysMustBeStrings(t *testing.T) {
	const head = "schemaVersion: 1\nname: T\nstatus: draft\nplatforms: [android]\napp: {android: a.b}\n"
	const step = "steps:\n  - id: a\n    tap: {target: {selector: {text: {value: x}}}}\n"
	for _, k := range []string{"~", "null", "true", "1", "01"} {
		for where, src := range map[string]string{
			"top":  k + ": 1\n" + head + step,
			"step": head + "steps:\n  - id: a\n    " + k + ": 1\n    tap: {target: {selector: {text: {value: x}}}}\n",
		} {
			_, err := Parse([]byte(src), "t")
			var ee *errcode.Error
			if !asErr(err, &ee) || ee.Code != errcode.InvalidInput || !strings.Contains(err.Error(), "mapping keys must be strings") {
				t.Errorf("key %s (%s): want INVALID_INPUT mapping keys must be strings, got %v", k, where, err)
			}
		}
	}
	// No free-form map accepts "1" as a name (variable names are validated), so a quoted key is only shown
	// not to hit the key-type rule.
	if _, err := Parse([]byte(head+"variables: {\"1\": x}\n"+step), "t"); err != nil && strings.Contains(err.Error(), "mapping keys") {
		t.Errorf("quoted key rejected as non-string: %v", err)
	}
}

const projectMatchSrc = "schemaVersion: 1\nname: T\nstatus: draft\nplatforms: [android]\napp: {android: a.b}\nvariables: {item: x}\n%s" +
	"steps:\n  - id: a\n    tap: {target: {selector: {text: {value: x}, within: {name: {contains: y}}}}}\n" +
	"  - id: b\n    assert: {predicate: {kind: text, selector: {accessibilityId: x}, expected: y}}\n" +
	"  - id: c\n    assert: {predicate: {kind: digits, expected: latin, selector: {accessibilityId: x}, except: [{value: z}]}}\n" +
	"finally:\n  - id: f\n    terminate: {appId: \"$app\"}\n"

func TestApplyProjectMatch(t *testing.T) {
	for _, p := range []arabic.Profile{arabic.AR, arabic.Exact} {
		tt, err := Parse([]byte(strings.Replace(projectMatchSrc, "%s", "", 1)), "t")
		if err != nil {
			t.Fatal(err)
		}
		if tt.Defaults.Match != "" || tt.Steps[0].Action.Target.Selector.Text.Match != "" {
			t.Fatalf("Parse must leave match omitted: %q", tt.Defaults.Match)
		}
		tt.ApplyProjectMatch(p)
		sel := tt.Steps[0].Action.Target.Selector
		if tt.Defaults.Match != p || sel.Text.Match != p || sel.Within.Name.Match != p ||
			tt.Steps[1].Action.Predicate.Match != p || tt.Steps[2].Action.Predicate.Except[0].Match != p {
			t.Errorf("%s: profile not applied everywhere: %+v", p, tt.Steps)
		}
	}
	tt, err := Parse([]byte(strings.Replace(projectMatchSrc, "%s", "defaults: {match: nfc}\n", 1)), "t")
	if err != nil {
		t.Fatal(err)
	}
	tt.ApplyProjectMatch(arabic.Exact)
	if tt.Defaults.Match != arabic.NFC || tt.Steps[0].Action.Target.Selector.Text.Match != arabic.NFC {
		t.Errorf("file default must win: %q", tt.Defaults.Match)
	}
}

func TestExpandVariablesInIDsAndPatterns(t *testing.T) {
	const head = "schemaVersion: 1\nname: T\nstatus: draft\nplatforms: [android]\napp: {android: a.b}\nvariables: {item: milk}\nsteps:\n"
	tt, err := Parse([]byte(head+
		"  - id: a\n    tap: {target: {selector: {resourceId: \"tile-${item}\", accessibilityId: \"acc-${item}\"}}}\n"+
		"  - id: b\n    tap: {target: {selector: {resourceIdRegex: \"like-${item}|tile-${item}\", text: {contains: \"${item}!\"}}}}\n"+
		"  - id: c\n    assert: {predicate: {kind: text, selector: {text: {regex: \"${item}.*\"}}, expected: y}}\n"), "t")
	if err != nil {
		t.Fatal(err)
	}
	steps, _, err := tt.Expand(driver.Android)
	if err != nil {
		t.Fatal(err)
	}
	a, b, c := steps[0].Action.Target.Selector, steps[1].Action.Target.Selector, steps[2].Action.Predicate.Selector
	if a.ResourceID != "tile-milk" || a.AccessibilityID != "acc-milk" || b.ResourceIDRegex != "like-milk|tile-milk" ||
		b.Text.Contains != "milk!" || c.Text.Regex != "milk.*" {
		t.Fatalf("not expanded: %+v %+v %+v", a, b, c)
	}
	if tt.Steps[0].Action.Target.Selector.ResourceID != "tile-${item}" || tt.Steps[1].Action.Target.Selector.Text.Contains != "${item}!" {
		t.Fatal("Expand modified the IR")
	}
	// An undeclared variable in an id fails at Parse (which expands to check) and names the step.
	_, err = Parse([]byte(head+"  - id: bad-step\n    tap: {target: {selector: {resourceId: \"tile-${x}\"}}}\n"), "t")
	if err == nil || !strings.Contains(err.Error(), "bad-step") || !strings.Contains(err.Error(), "${x}") {
		t.Fatalf("want an error naming the step and variable, got %v", err)
	}
}

// A misspelled selector member gets the field it was probably meant to be, in the parser's own message.
func TestMisspelledSelectorMemberSuggestsTheField(t *testing.T) {
	src := "schemaVersion: 1\nname: t\nplatforms: [android]\nstatus: draft\nsteps:\n" +
		"  - id: t\n    tap: {target: {selector: {txt: Login}}}\n"
	_, err := Parse([]byte(src), "t.fahis.yaml")
	e, ok := errcode.As(err)
	if !ok {
		t.Fatalf("err = %v, want INVALID_INPUT", err)
	}
	if !strings.HasSuffix(e.Message, ` (did you mean "text"?)`) {
		t.Errorf("message %q does not end with the suggestion", e.Message)
	}
}

// A refused validated test carries its findings (with their i18n ids) in a ValidatedError, and errcode still sees
// the same message.
func TestValidatedRefusalKeepsTheFindings(t *testing.T) {
	src := "schemaVersion: 1\nname: t\nplatforms: [android]\napp:\n  android: com.example.app\nstatus: validated\nsteps:\n" +
		"  - id: t\n    tap: {target: {selector: {accessibilityId: Login}}}\n"
	_, err := Parse([]byte(src), "t.fahis.yaml")
	var ve *ValidatedError
	if !errors.As(err, &ve) || len(ve.Issues) != 1 {
		t.Fatalf("err = %v, want a ValidatedError with one finding", err)
	}
	is := ve.Issues[0]
	if is.ID != "validate.no_required_assertion" || len(is.Args) != 2 || is.Args[0] != driver.Android {
		t.Errorf("finding = %+v", is)
	}
	if want := "platform android has no required assertion: add an assert step that always runs on android and is not optional (a wait does not count)"; is.Message != want {
		t.Errorf("Message = %q", is.Message)
	}
	if e, _ := errcode.As(err); e == nil || !strings.HasSuffix(e.Message, ": a validated test must pass static validation: "+is.String()) {
		t.Errorf("errcode message = %v", err)
	}
}
