package testspec

import (
	"fmt"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// Issue is one static validation finding. StepID is empty for test-level findings.
type Issue struct{ StepID, Message string }

func (i Issue) String() string {
	if i.StepID != "" {
		return fmt.Sprintf("step %s: %s", i.StepID, i.Message)
	}
	return i.Message
}

// Validate runs the static rules of SPEC §11.3 and returns every finding (nil means valid): each declared
// platform needs one required assertion among the steps that apply to it (waits and cleanup steps never count),
// and Apple platforms cannot use setup.reset clear_data. The findings are the same for either value of strict;
// it states the caller's policy: strict (the CLI default) fails on any finding, non-strict reports a draft's
// findings and goes on. A validated test never has findings: Parse rejects it.
func (t *Test) Validate(strict bool) []Issue {
	_ = strict
	var issues []Issue
	for _, p := range t.Platforms {
		if !t.hasRequiredAssertion(p) {
			issues = append(issues, Issue{Message: fmt.Sprintf("platform %s has no required assertion", p)})
		}
	}
	if t.Setup.Reset == ResetClearData {
		for _, p := range t.Platforms {
			if p == driver.IOS || p == driver.TVOS {
				issues = append(issues, Issue{Message: fmt.Sprintf("setup.reset clear_data is not supported on %s", p)})
			}
		}
	}
	return issues
}

func (t *Test) hasRequiredAssertion(p driver.Platform) bool {
	for _, s := range t.Steps {
		if s.Action.Op == action.OpAssert && !s.Optional && s.appliesTo(p) {
			return true
		}
	}
	return false
}
