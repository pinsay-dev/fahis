package testspec

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func t327Doc(step string) string {
	return t323Head + "  - id: s\n" + step + t306Assert
}

// T327 N1: a regex that holds a capture reference is compiled after the substitution: a captured value that
// makes the pattern invalid fails the step INVALID_INPUT, in every regex field.
func TestT327ResolvedRegexAlwaysCompiled(t *testing.T) {
	for name, step := range map[string]string{
		"resourceIdRegex":      "    tap: {target: {selector: {resourceIdRegex: \"${c}\"}}}\n",
		"accessibilityIdRegex": "    tap: {target: {selector: {accessibilityIdRegex: \"${c}\"}}}\n",
		"text regex":           "    tap: {target: {selector: {text: {regex: \"${c}\"}}}}\n",
		"name regex":           "    tap: {target: {selector: {name: {regex: \"${c}\"}}}}\n",
		"within id regex":      "    tap: {target: {selector: {accessibilityId: a, within: {resourceIdRegex: \"${c}\"}}}}\n",
		"predicate regex":      "    assert: {predicate: {kind: text, selector: {accessibilityId: a}, regex: \"${c}\"}}\n",
		"negated predicate":    "    assert: {predicate: {kind: text, selector: {accessibilityId: a}, regex: \"${c}\", negate: true}}\n",
	} {
		t.Run(name, func(t *testing.T) {
			tst, err := Parse([]byte(t327Doc(step)), "m")
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			steps, _, err := tst.Expand("android")
			if err != nil {
				t.Fatal(err)
			}
			if !steps[0].Captures {
				t.Fatal("step lost its capture reference")
			}
			if _, err := ExpandCaptures(steps[0], map[string]string{"c": "ok"}); err != nil {
				t.Fatalf("valid value: %v", err)
			}
			// The captured text itself holds ${x}: it is inserted as it is, never re-scanned, and must compile.
			_, err = ExpandCaptures(steps[0], map[string]string{"c": "[${x}"})
			if err == nil || errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "invalid regex") {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// A neutral literal that would break the pattern (a repetition count) skips the parse-time shape check only.
func TestT327NeutralLiteralInRepetitionCount(t *testing.T) {
	tst, err := Parse([]byte(t327Doc("    tap: {target: {selector: {text: {regex: \"a{${c}}\"}}}}\n")), "m")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	steps, _, err := tst.Expand("android")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ExpandCaptures(steps[0], map[string]string{"c": "2"})
	if err != nil || got.Action.Target.Selector.Text.Regex != "a{2}" {
		t.Fatalf("got %+v err %v", got, err)
	}
	if _, err := ExpandCaptures(steps[0], map[string]string{"c": "2,1"}); err == nil || errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("err = %v", err)
	}
}

// A repeat's while template is checked the same way.
func TestT327WhileRegexResolved(t *testing.T) {
	doc := t323Head + "  - id: loop\n    repeat:\n      times: 2\n      while: {kind: text, selector: {accessibilityId: a}, regex: \"${c}\"}\n      steps:\n" +
		"        - id: x\n          tap: {target: {selector: {accessibilityId: a}}}\n" + t306Assert
	tst, err := Parse([]byte(doc), "m")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	steps, _, err := tst.Expand("android")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExpandPredicateCaptures(steps[0].Block.While, map[string]string{"c": "[${x}"}); err == nil || errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("err = %v", err)
	}
	if _, err := ExpandPredicateCaptures(steps[0].Block.While, map[string]string{"c": "ok"}); err != nil {
		t.Fatal(err)
	}
}
