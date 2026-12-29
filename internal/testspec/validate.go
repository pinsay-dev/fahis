package testspec

import (
	"fmt"
	"regexp"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

// localePattern is the schemas/test.v1.schema.json pattern of setup.locale.
var localePattern = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// Issue is one static validation finding. StepID is empty for test-level findings. Message is the English text;
// ID and Args are its i18n message (the text of another language is i18n.T(lang, ID, Args...)).
type Issue struct {
	StepID, Message string
	ID              string
	Args            []any
}

// issue is the finding with the i18n message id and its arguments; Message is its English text.
func issue(id string, args ...any) Issue {
	return Issue{ID: id, Args: args, Message: i18n.T(i18n.EN, id, args...)}
}

func (i Issue) String() string {
	if i.StepID != "" {
		return fmt.Sprintf("step %s: %s", i.StepID, i.Message)
	}
	return i.Message
}

// Validate runs the static rules of SPEC §11.3 and returns every finding (nil means valid): each declared
// platform needs one required assertion among the steps that apply to it (waits and cleanup steps never count),
// and tvOS cannot use setup.reset clear_data. The findings are the same for either value of strict;
// it states the caller's policy: strict (the CLI default) fails on any finding, non-strict reports a draft's
// findings and goes on. A validated test never has findings: Parse rejects it.
func (t *Test) Validate(strict bool) []Issue {
	_ = strict
	var issues []Issue
	for _, p := range t.Platforms {
		if !t.hasRequiredAssertion(p) {
			issues = append(issues, issue("validate.no_required_assertion", p, p))
		}
	}
	if t.Setup.Reset == ResetClearData {
		for _, p := range t.Platforms {
			if p == driver.TVOS {
				issues = append(issues, issue("validate.clear_data_unsupported", p))
			}
		}
	}
	if t.Setup.Locale != "" {
		if !localePattern.MatchString(t.Setup.Locale) {
			issues = append(issues, issue("validate.locale_tag", t.Setup.Locale))
		}
		for _, p := range t.Platforms {
			if p != driver.Android && p != driver.IOS {
				issues = append(issues, issue("validate.locale_platform", p))
			}
		}
	}
	return issues
}

func (t *Test) hasRequiredAssertion(p driver.Platform) bool { return countsAssertion(t.Steps, p) }

// countsAssertion reports whether list holds a required assert (or a measure step with a limit) that runs on p and always runs: at the top
// level or inside run_flow blocks without when (recursively). Asserts inside a when block or a repeat do not
// count.
func countsAssertion(list []Step, p driver.Platform) bool {
	for _, s := range list {
		if !s.appliesTo(p) {
			continue
		}
		switch {
		case s.Block != nil:
			if s.Block.Kind == BlockRunFlow && s.Block.When == nil && countsAssertion(s.Block.Steps, p) {
				return true
			}
		case s.Action.Op == action.OpAssert && !s.Optional:
			return true
		case s.Response != nil && s.Response.LimitMs > 0 && !s.Optional:
			return true
		case s.Layers != nil && s.Layers.MaxLayers > 0 && !s.Optional:
			return true
		}
	}
	return false
}
