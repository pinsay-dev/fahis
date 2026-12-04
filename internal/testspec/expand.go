package testspec

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
)

// namePattern is the shape of variable names, secret names and environment variable names.
var namePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// appRef is the placeholder that stands for the platform's app ID; it is valid only as a whole appId.
const appRef = "$app"

// Expand returns the steps and cleanup steps for one platform with variables substituted (single pass), $app
// resolved and fill.secret turned into SecretEnv (the environment variable NAME; secret values are never read
// here). Every returned action has been normalized with real values.
func (t *Test) Expand(p driver.Platform) (steps, finally []Step, err error) {
	declared := false
	for _, d := range t.Platforms {
		if d == p {
			declared = true
		}
	}
	if !declared {
		return nil, nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("platform %s is not declared by the test", p))
	}
	if steps, err = t.expandList(t.Steps, p); err != nil {
		return nil, nil, err
	}
	if finally, err = t.expandList(t.Finally, p); err != nil {
		return nil, nil, err
	}
	return steps, finally, nil
}

func (t *Test) expandList(list []Step, p driver.Platform) ([]Step, error) {
	var out []Step
	for _, s := range list {
		if !s.appliesTo(p) {
			continue
		}
		e, err := t.expandStep(s, p, false)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// appliesTo reports whether the step runs on p.
func (s Step) appliesTo(p driver.Platform) bool {
	if s.Platforms == nil {
		return true
	}
	for _, q := range s.Platforms {
		if q == p {
			return true
		}
	}
	return false
}

// expandStep expands one step; with noDir (parsing bytes that have no folder) add_media files are not checked
// against the disk: Expand does that once the test has a Dir.
func (t *Test) expandStep(s Step, p driver.Platform, noDir bool) (Step, error) {
	fail := func(err error) (Step, error) {
		return Step{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("step %q (%s): %s", s.ID, p, errMessage(err)))
	}
	a := cloneAction(s.Action)
	err := mapStrings(&a, func(v string) (string, error) { return expandString(v, t.Variables) })
	if err != nil {
		return fail(err)
	}
	if a.AppID == appRef || (a.AppID == "" && (a.Op == action.OpOpenLink || a.Op == action.OpClearState)) {
		a.AppID = t.App[p]
	}
	if a.Op == action.OpAddMedia && !(noDir && t.Dir == "") {
		if err := a.Normalize(); err != nil {
			return fail(err)
		}
		files, err := action.ConfineMedia(t.Dir, a.Files)
		if err != nil {
			return fail(err)
		}
		a.Files = files
	}
	if s.Secret != "" {
		env, ok := t.Secrets[s.Secret]
		if !ok {
			return fail(errcode.New(errcode.InvalidInput, fmt.Sprintf("secret %q is not declared", s.Secret)))
		}
		a.SecretEnv = env
	}
	if a.Op == action.OpWait {
		if a.TimeoutMs == nil {
			v := t.Defaults.WaitTimeoutMs
			a.TimeoutMs = &v
		}
		if a.PollMs == nil {
			v := t.Defaults.PollMs
			a.PollMs = &v
		}
	}
	if err := a.Normalize(); err != nil {
		return fail(err)
	}
	s.Action = a
	return s, nil
}

// errMessage returns the message of an errcode error, or the error text.
func errMessage(err error) string {
	if e, ok := err.(*errcode.Error); ok {
		return e.Message
	}
	return err.Error()
}

// expandString replaces ${name} with the declared variable's value in one pass: replacement text is never
// re-scanned, and $${ yields a literal ${. A "${" without "}" or with an invalid or undeclared name fails.
func expandString(s string, vars map[string]string) (string, error) {
	if !strings.Contains(s, "${") {
		return s, nil
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "$${"):
			b.WriteString("${")
			i += 3
		case strings.HasPrefix(s[i:], "${"):
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				return "", errcode.New(errcode.InvalidInput, "unterminated ${ in value")
			}
			name := s[i+2 : i+end]
			if !namePattern.MatchString(name) {
				return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid variable name %q in ${...}", name))
			}
			v, ok := vars[name]
			if !ok {
				return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("variable ${%s} is not declared", name))
			}
			b.WriteString(v)
			i += end + 1
		default:
			b.WriteByte(s[i])
			i++
		}
		if b.Len() > action.MaxFillBytes {
			return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("expanded value exceeds %d bytes", action.MaxFillBytes))
		}
	}
	return b.String(), nil
}

// mapStrings applies f to every string where ${...} expands: fill text, selector text/name values (target,
// within, predicate selector and other) and string predicate expected values. a must be a private clone.
func mapStrings(a *action.Action, f func(string) (string, error)) error {
	if a.Text != nil {
		v, err := f(*a.Text)
		if err != nil {
			return err
		}
		a.Text = &v
	}
	if a.URL != "" {
		if err := mapOne(&a.URL, f); err != nil {
			return err
		}
	}
	if a.AppID != "" && a.AppID != appRef {
		if err := mapOne(&a.AppID, f); err != nil {
			return err
		}
	}
	for i := range a.Files {
		if err := mapOne(&a.Files[i], f); err != nil {
			return err
		}
	}
	for _, sel := range selectorsOf(a) {
		for _, at := range atomsOf(sel) {
			for _, s := range []*string{&at.ResourceID, &at.AccessibilityID, &at.ResourceIDRegex, &at.AccessibilityIDRegex} {
				if err := mapOne(s, f); err != nil {
					return err
				}
			}
			for _, tm := range []*selector.TextMatch{at.Text, at.Name} {
				if tm == nil {
					continue
				}
				if err := mapText(tm, f); err != nil {
					return err
				}
			}
		}
	}
	if a.Predicate != nil {
		p := a.Predicate
		if p.Expected != nil && p.Expected.Str != nil {
			if err := mapOne(p.Expected.Str, f); err != nil {
				return err
			}
		}
		for _, s := range []*string{p.Contains, p.Regex} {
			if s == nil {
				continue
			}
			if err := mapOne(s, f); err != nil {
				return err
			}
		}
		for i := range p.Except {
			if err := mapText(&p.Except[i], f); err != nil {
				return err
			}
		}
	}
	return nil
}

func mapOne(s *string, f func(string) (string, error)) error {
	v, err := f(*s)
	if err != nil {
		return err
	}
	*s = v
	return nil
}

// mapText expands the value, contains and regex of a text match in place.
func mapText(tm *selector.TextMatch, f func(string) (string, error)) error {
	for _, s := range []*string{&tm.Value, &tm.Contains, &tm.Regex} {
		if err := mapOne(s, f); err != nil {
			return err
		}
	}
	return nil
}

func selectorsOf(a *action.Action) []*selector.Selector {
	var out []*selector.Selector
	if a.Target != nil && a.Target.Selector != nil {
		out = append(out, a.Target.Selector)
	}
	if a.Predicate != nil {
		out = append(out, &a.Predicate.Selector)
		if a.Predicate.Other != nil {
			out = append(out, a.Predicate.Other)
		}
	}
	return out
}

func atomsOf(s *selector.Selector) []*selector.Atom {
	out := []*selector.Atom{&s.Atom}
	if s.Within != nil {
		out = append(out, s.Within)
	}
	return out
}

// cloneAction copies every part of a that mapStrings or the match default may modify.
func cloneAction(a action.Action) action.Action {
	a.Files = slices.Clone(a.Files)
	if a.Target != nil {
		t := *a.Target
		if t.Selector != nil {
			t.Selector = cloneSelector(t.Selector)
		}
		a.Target = &t
	}
	if a.Text != nil {
		v := *a.Text
		a.Text = &v
	}
	if a.Predicate != nil {
		p := *a.Predicate
		p.Selector = *cloneSelector(&p.Selector)
		if p.Other != nil {
			p.Other = cloneSelector(p.Other)
		}
		if p.Expected != nil {
			e := *p.Expected
			if e.Str != nil {
				v := *e.Str
				e.Str = &v
			}
			p.Expected = &e
		}
		if p.Contains != nil {
			v := *p.Contains
			p.Contains = &v
		}
		if p.Regex != nil {
			v := *p.Regex
			p.Regex = &v
		}
		p.Except = slices.Clone(p.Except)
		a.Predicate = &p
	}
	return a
}

func cloneSelector(s *selector.Selector) *selector.Selector {
	c := *s
	c.Atom = cloneAtom(s.Atom)
	if s.Within != nil {
		w := cloneAtom(*s.Within)
		c.Within = &w
	}
	return &c
}

func cloneAtom(a selector.Atom) selector.Atom {
	if a.Text != nil {
		t := *a.Text
		a.Text = &t
	}
	if a.Name != nil {
		n := *a.Name
		a.Name = &n
	}
	return a
}
