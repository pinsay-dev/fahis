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
// here). Every returned action has been normalized with real values. Blocks are expanded recursively: a step's
// platforms filter applies inside them, a run_flow whose when.platform omits p is dropped, flow params are
// substituted, and ${capture} references stay in place (Step.Captures marks the steps that hold one).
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
	c := t.newCtx(p, false)
	if steps, err = c.list(t.Steps, nil); err != nil {
		return nil, nil, err
	}
	if finally, err = c.list(t.Finally, nil); err != nil {
		return nil, nil, err
	}
	return steps, finally, nil
}

// expCtx is one Expand pass: the test, the platform, whether the test has no folder (parsed from bytes), and
// the declared capture names.
type expCtx struct {
	t     *Test
	p     driver.Platform
	noDir bool
	caps  map[string]bool
}

func (t *Test) newCtx(p driver.Platform, noDir bool) *expCtx {
	caps := make(map[string]bool, len(t.Captures))
	for _, n := range t.Captures {
		caps[n] = true
	}
	return &expCtx{t: t, p: p, noDir: noDir, caps: caps}
}

// list expands the steps of one list in scope params (nil outside a flow call).
func (c *expCtx) list(list []Step, params map[string]string) ([]Step, error) {
	var out []Step
	for _, s := range list {
		if !s.appliesTo(c.p) {
			continue
		}
		var (
			e    Step
			keep = true
			err  error
		)
		switch {
		case s.Block != nil:
			e, keep, err = c.block(s, params)
		case s.CopyText != nil:
			e, err = c.copyText(s, params)
		case s.Response != nil:
			e, err = c.response(s, params)
		case s.Layers != nil:
			e = s // nothing in it to expand
		default:
			e, err = c.step(s, params)
		}
		if err != nil {
			return nil, err
		}
		if keep {
			out = append(out, e)
		}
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

func (c *expCtx) fail(s Step, err error) (Step, error) {
	return Step{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("step %q (%s): %s", s.ID, c.p, errMessage(err)))
}

// strs builds the string expander of one step in scope params: it sets *used when a ${capture} stays in a string.
func (c *expCtx) strs(params map[string]string, used *bool, placeholder bool) func(string, bool) (string, error) {
	r := resolver{vars: c.t.Variables, params: params, captures: c.caps, placeholder: placeholder}
	return func(v string, captureOK bool) (string, error) { return r.expand(v, captureOK, used) }
}

// step expands one action step; with noDir (parsing bytes that have no folder) add_media files are not checked
// against the disk: Expand does that once the test has a Dir.
func (c *expCtx) step(s Step, params map[string]string) (Step, error) {
	t, p := c.t, c.p
	a := cloneAction(s.Action)
	used := false
	if err := mapStrings(&a, c.strs(params, &used, false)); err != nil {
		return c.fail(s, err)
	}
	if a.AppID == appRef || (a.AppID == "" && (a.Op == action.OpOpenLink || a.Op == action.OpClearState)) {
		a.AppID = t.App[p]
	}
	if a.Op == action.OpAddMedia && !(c.noDir && t.Dir == "") {
		if err := c.normalizeDeferred(&a); err != nil {
			return c.fail(s, err)
		}
		mediaRoot, files, err := action.ConfineMedia(t.Dir, a.Files)
		if err != nil {
			return c.fail(s, err)
		}
		a.MediaRoot, a.Files = mediaRoot, files
	}
	if s.Secret != "" {
		env, ok := t.Secrets[s.Secret]
		if !ok {
			return c.fail(s, errcode.New(errcode.InvalidInput, fmt.Sprintf("secret %q is not declared", s.Secret)))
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
	if used {
		// Validate with a stand-in for each capture value: the real value only exists at run time.
		v := cloneAction(s.Action)
		var u bool
		if err := mapStrings(&v, c.strs(params, &u, true)); err != nil {
			return c.fail(s, err)
		}
		if a.AppID != "" {
			v.AppID = a.AppID
		}
		v.TimeoutMs, v.PollMs = a.TimeoutMs, a.PollMs
		c.neutralRegexes(&v, &a)
		if err := v.Normalize(); err != nil {
			return c.fail(s, err)
		}
	}
	if err := c.normalizeDeferred(&a); err != nil {
		return c.fail(s, err)
	}
	s.Action = a
	s.Captures = used
	return s, nil
}

// copyText expands a copy_text step's target.
func (c *expCtx) copyText(s Step, params map[string]string) (Step, error) {
	used := false
	ct := *s.CopyText
	tg, err := c.target(ct.Target, params, &used)
	if err != nil {
		return c.fail(s, err)
	}
	ct.Target = tg
	s.CopyText = &ct
	s.Captures = used
	return s, nil
}

// response expands a measure_response step's in selector (measure_layers has nothing to expand). The parsed
// Response is copied, never changed.
func (c *expCtx) response(s Step, params map[string]string) (Step, error) {
	r := *s.Response
	r.Keys = slices.Clone(r.Keys)
	if r.In != nil {
		used := false
		tg, err := c.target(action.Target{Selector: r.In}, params, &used)
		if err != nil {
			return c.fail(s, err)
		}
		r.In = tg.Selector
		s.Captures = used
	}
	s.Response = &r
	return s, nil
}

// target expands and validates a selector-only target.
func (c *expCtx) target(t action.Target, params map[string]string, used *bool) (action.Target, error) {
	a := cloneAction(action.Action{Target: &t})
	if err := mapStrings(&a, c.strs(params, used, false)); err != nil {
		return action.Target{}, err
	}
	if *used {
		v := cloneAction(action.Action{Target: &t})
		var u bool
		if err := mapStrings(&v, c.strs(params, &u, true)); err != nil {
			return action.Target{}, err
		}
		c.neutralRegexes(&v, &a)
		if err := v.Target.Validate(); err != nil {
			return action.Target{}, err
		}
	}
	if err := c.validateDeferred(&a, func(x *action.Action) error { return x.Target.Validate() }); err != nil {
		return action.Target{}, err
	}
	return *a.Target, nil
}

// selectorOf expands and validates a when selector.
func (c *expCtx) selectorOf(sel *selector.Selector, params map[string]string, used *bool) (*selector.Selector, error) {
	tg, err := c.target(action.Target{Selector: sel}, params, used)
	if err != nil {
		return nil, err
	}
	return tg.Selector, nil
}

// block expands a run_flow or repeat step. keep is false when the block is dropped for the platform.
func (c *expCtx) block(s Step, params map[string]string) (Step, bool, error) {
	b := *s.Block
	if b.When != nil && b.When.platforms != nil && !slices.Contains(b.When.platforms, c.p) {
		return Step{}, false, nil
	}
	used := false
	wrap := func(err error) (Step, bool, error) {
		_, e := c.fail(s, err)
		return Step{}, false, e
	}
	inner := params
	switch b.Kind {
	case BlockRunFlow:
		if b.When != nil {
			w := Condition{}
			var err error
			if b.When.Visible != nil {
				if w.Visible, err = c.selectorOf(b.When.Visible, params, &used); err != nil {
					return wrap(err)
				}
			}
			if b.When.Absent != nil {
				if w.Absent, err = c.selectorOf(b.When.Absent, params, &used); err != nil {
					return wrap(err)
				}
			}
			if w.Visible == nil && w.Absent == nil {
				b.When = nil
			} else {
				b.When = &w
			}
		}
		if b.params != nil {
			// Param values use the caller's scope and variables only.
			inner = make(map[string]string, len(b.params))
			for k, v := range b.params {
				var u bool
				r := resolver{vars: c.t.Variables, params: params, captures: c.caps}
				e, err := r.expand(v, false, &u)
				if err != nil {
					if strings.Contains(errMessage(err), "cannot be used here") {
						err = errcode.New(errcode.InvalidInput, fmt.Sprintf("flow param %q: params cannot use captures", k))
					}
					return wrap(err)
				}
				inner[k] = e
			}
		}
	case BlockRepeat:
		if b.While != nil {
			a := cloneAction(action.Action{Op: action.OpAssert, Predicate: b.While})
			if err := mapStrings(&a, c.strs(params, &used, false)); err != nil {
				return wrap(err)
			}
			v := cloneAction(action.Action{Op: action.OpAssert, Predicate: b.While})
			var u bool
			if err := mapStrings(&v, c.strs(params, &u, true)); err != nil {
				return wrap(err)
			}
			c.neutralRegexes(&v, &a)
			if err := v.Normalize(); err != nil {
				return wrap(err)
			}
			if err := c.normalizeDeferred(&a); err != nil {
				return wrap(err)
			}
			b.While = a.Predicate
		}
	}
	kids, err := c.list(b.Steps, inner)
	if err != nil {
		return Step{}, false, err
	}
	b.Steps = kids
	b.params = nil
	s.Block = &b
	s.Captures = used
	return s, true, nil
}

var captureRefPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// neutral replaces each ${name} of a declared capture in s with the literal x.
func (c *expCtx) neutral(s string) string {
	return captureRefPattern.ReplaceAllStringFunc(s, func(m string) string {
		if c.caps[m[2:len(m)-1]] {
			return "x"
		}
		return m
	})
}

// neutralRegex returns the stand-in the parser validates in place of a regex string that holds a declared
// capture reference (the real pattern is never compiled before substitution), and whether s holds one. When x
// would make an otherwise valid pattern invalid (e.g. inside a repetition count) the stand-in is just "x": the
// shape check is skipped for that string only.
func (c *expCtx) neutralRegex(s string) (string, bool) {
	n := c.neutral(s)
	if n == s {
		return s, false
	}
	if _, err := regexp.Compile("^(?:" + n + ")$"); err != nil {
		return "x", true
	}
	return n, true
}

// regexFields lists every regex string of a (selector id regexes, text and name regexes, predicate regex and
// except regexes) in a fixed order.
func regexFields(a *action.Action) []*string {
	var out []*string
	for _, sel := range selectorsOf(a) {
		for _, at := range atomsOf(sel) {
			out = append(out, &at.ResourceIDRegex, &at.AccessibilityIDRegex)
			for _, tm := range []*selector.TextMatch{at.Text, at.Name, at.Label} {
				if tm != nil {
					out = append(out, &tm.Regex)
				}
			}
		}
	}
	if p := a.Predicate; p != nil {
		if p.Regex != nil {
			out = append(out, p.Regex)
		}
		for i := range p.Except {
			out = append(out, &p.Except[i].Regex)
		}
	}
	return out
}

// neutralRegexes sets each regex string of v (a private clone of a with the same shape) to the stand-in for the
// matching string of real that holds a declared capture reference.
func (c *expCtx) neutralRegexes(v, real *action.Action) {
	rf, vf := regexFields(real), regexFields(v)
	for i := range rf {
		if n, ok := c.neutralRegex(*rf[i]); ok {
			*vf[i] = n
		}
	}
}

// normalizeDeferred normalizes a as Normalize does, except that a regex string holding a declared capture
// reference is checked through its stand-in and keeps its real text: ExpandCaptures compiles it once the
// reference has its value.
func (c *expCtx) normalizeDeferred(a *action.Action) error {
	n := cloneAction(*a)
	c.neutralRegexes(&n, a)
	if err := n.Normalize(); err != nil {
		return err
	}
	rf, nf := regexFields(a), regexFields(&n)
	for i := range rf {
		*nf[i] = *rf[i]
	}
	*a = n
	return nil
}

// validateDeferred runs check on a copy of a whose deferred regex strings are replaced by their stand-ins.
func (c *expCtx) validateDeferred(a *action.Action, check func(*action.Action) error) error {
	n := cloneAction(*a)
	c.neutralRegexes(&n, a)
	return check(&n)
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
	return resolver{vars: vars}.expand(s, false, new(bool))
}

// resolver expands ${name} in one pass. A name resolves to the flow call's param, else the test's variable,
// else (when declared as a capture) stays in place. placeholder replaces a capture reference with "x" instead,
// to validate a string whose real value only exists at run time.
type resolver struct {
	vars, params map[string]string
	captures     map[string]bool
	placeholder  bool
}

func (r resolver) isCapture(name string) bool {
	if !r.captures[name] {
		return false
	}
	_, isParam := r.params[name]
	_, isVar := r.vars[name]
	return !isParam && !isVar
}

// expand expands s. captureOK says whether this field may hold a ${capture}; *used is set when s keeps one. In a
// string that keeps a capture reference, $${ and inserted text containing ${ are refused: the runner expands
// that string again with the capture values.
func (r resolver) expand(s string, captureOK bool, used *bool) (string, error) {
	if !strings.Contains(s, "${") {
		return s, nil
	}
	keeps := false
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "$${"):
			i += 3
		case strings.HasPrefix(s[i:], "${"):
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				return "", errcode.New(errcode.InvalidInput, "unterminated ${ in value")
			}
			if name := s[i+2 : i+end]; namePattern.MatchString(name) && r.isCapture(name) {
				if !captureOK {
					return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("capture ${%s} cannot be used here (captures are allowed in fill text, selectors and assert/wait/while text values only)", name))
				}
				keeps = true
			}
			i += end + 1
		default:
			i++
		}
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "$${"):
			if keeps {
				return "", errcode.New(errcode.InvalidInput, "a value that uses a capture cannot contain $${")
			}
			b.WriteString("${")
			i += 3
		case strings.HasPrefix(s[i:], "${"):
			end := strings.IndexByte(s[i:], '}')
			name := s[i+2 : i+end]
			if !namePattern.MatchString(name) {
				return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid variable name %q in ${...}", name))
			}
			switch v, ok := r.lookup(name); {
			case ok:
				if keeps && strings.Contains(v, "${") {
					return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("${%s} holds \"${\", which a value that uses a capture cannot contain", name))
				}
				b.WriteString(v)
			case r.isCapture(name):
				if r.placeholder {
					b.WriteString("x")
				} else {
					b.WriteString("${" + name + "}")
				}
			default:
				return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("variable ${%s} is not declared", name))
			}
			i += end + 1
		default:
			b.WriteByte(s[i])
			i++
		}
		if b.Len() > action.MaxFillBytes {
			return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("expanded value exceeds %d bytes", action.MaxFillBytes))
		}
	}
	if keeps {
		*used = true
	}
	return b.String(), nil
}

func (r resolver) lookup(name string) (string, bool) {
	if v, ok := r.params[name]; ok {
		return v, true
	}
	v, ok := r.vars[name]
	return v, ok
}

// mapStrings applies f to every string where ${...} expands: fill text, selector id/text/name values (target,
// within, predicate selector and other), string predicate expected/contains/regex values, and the url, appId,
// files and except values, and launch argument string values. f's second argument says whether the field may hold a ${capture} (fill text,
// selectors and predicate expected/contains/regex only). a must be a private clone.
func mapStrings(a *action.Action, f func(string, bool) (string, error)) error {
	if a.Text != nil {
		v, err := f(*a.Text, true)
		if err != nil {
			return err
		}
		a.Text = &v
	}
	if a.URL != "" {
		if err := mapOne(&a.URL, false, f); err != nil {
			return err
		}
	}
	if a.AppID != "" && a.AppID != appRef {
		if err := mapOne(&a.AppID, false, f); err != nil {
			return err
		}
	}
	for i := range a.Files {
		if err := mapOne(&a.Files[i], false, f); err != nil {
			return err
		}
	}
	for _, k := range action.ArgKeys(a.Arguments) {
		v := a.Arguments[k]
		if v.String == nil {
			continue
		}
		if err := mapOne(v.String, false, f); err != nil {
			return err
		}
		a.Arguments[k] = v
	}
	for _, sel := range selectorsOf(a) {
		for _, at := range atomsOf(sel) {
			for _, s := range []*string{&at.ResourceID, &at.AccessibilityID, &at.ResourceIDRegex, &at.AccessibilityIDRegex} {
				if err := mapOne(s, true, f); err != nil {
					return err
				}
			}
			for _, tm := range []*selector.TextMatch{at.Text, at.Name, at.Label} {
				if tm == nil {
					continue
				}
				if err := mapText(tm, true, f); err != nil {
					return err
				}
			}
		}
	}
	if a.Predicate != nil {
		p := a.Predicate
		if p.Expected != nil && p.Expected.Str != nil {
			if err := mapOne(p.Expected.Str, true, f); err != nil {
				return err
			}
		}
		for _, s := range []*string{p.Contains, p.Regex} {
			if s == nil {
				continue
			}
			if err := mapOne(s, true, f); err != nil {
				return err
			}
		}
		for i := range p.Except {
			if err := mapText(&p.Except[i], false, f); err != nil {
				return err
			}
		}
	}
	return nil
}

func mapOne(s *string, captureOK bool, f func(string, bool) (string, error)) error {
	v, err := f(*s, captureOK)
	if err != nil {
		return err
	}
	*s = v
	return nil
}

// mapText expands the value, contains and regex of a text match in place.
func mapText(tm *selector.TextMatch, captureOK bool, f func(string, bool) (string, error)) error {
	for _, s := range []*string{&tm.Value, &tm.Contains, &tm.Regex} {
		if err := mapOne(s, captureOK, f); err != nil {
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
	if a.Until != nil {
		out = append(out, &a.Until.Selector)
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
	if a.Arguments != nil {
		m := make(map[string]action.LaunchArg, len(a.Arguments))
		for k, v := range a.Arguments {
			if v.String != nil {
				s := *v.String
				v.String = &s
			}
			m[k] = v
		}
		a.Arguments = m
	}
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
	if a.Until != nil {
		u := *a.Until
		u.Selector = *cloneSelector(&u.Selector)
		a.Until = &u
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
	if a.Label != nil {
		l := *a.Label
		a.Label = &l
	}
	return a
}

// ExpandCaptures returns a copy of s with every ${name} of its capture-bearing strings replaced by the value in
// values (single pass: inserted text is never re-scanned), then validated again. It is what the runner calls just
// before dispatching a step with Captures set. A capture without a value fails with INVALID_INPUT "capture ${x} is
// not set yet". For a block only its when selectors and its while predicate are expanded; its child steps are
// expanded when they run. Only the fields that may hold a capture are touched (fill text, selector and predicate
// text values, ids); a literal "${x}" elsewhere is left as it is.
func ExpandCaptures(s Step, values map[string]string) (Step, error) {
	f := func(v string, captureOK bool) (string, error) {
		if !captureOK {
			return v, nil
		}
		return substituteCaptures(v, values)
	}
	fail := func(err error) (Step, error) {
		return Step{}, errcode.New(errcode.CodeOf(err), fmt.Sprintf("step %q: %s", s.ID, errMessage(err)))
	}
	switch {
	case s.Block != nil:
		b := *s.Block
		if b.When != nil {
			w := *b.When
			for _, sel := range []**selector.Selector{&w.Visible, &w.Absent} {
				if *sel == nil {
					continue
				}
				a := cloneAction(action.Action{Target: &action.Target{Selector: *sel}})
				if err := mapStrings(&a, f); err != nil {
					return fail(err)
				}
				if err := a.Target.Validate(); err != nil {
					return fail(err)
				}
				*sel = a.Target.Selector
			}
			b.When = &w
		}
		if b.While != nil {
			a := cloneAction(action.Action{Op: action.OpAssert, Predicate: b.While})
			if err := mapStrings(&a, f); err != nil {
				return fail(err)
			}
			if err := a.Normalize(); err != nil {
				return fail(err)
			}
			b.While = a.Predicate
		}
		s.Block = &b
	case s.CopyText != nil:
		ct := *s.CopyText
		a := cloneAction(action.Action{Target: &ct.Target})
		if err := mapStrings(&a, f); err != nil {
			return fail(err)
		}
		if err := a.Target.Validate(); err != nil {
			return fail(err)
		}
		ct.Target = *a.Target
		s.CopyText = &ct
	case s.Response != nil:
		r := *s.Response
		r.Keys = slices.Clone(r.Keys)
		if r.In != nil {
			a := cloneAction(action.Action{Target: &action.Target{Selector: r.In}})
			if err := mapStrings(&a, f); err != nil {
				return fail(err)
			}
			if err := a.Target.Validate(); err != nil {
				return fail(err)
			}
			r.In = a.Target.Selector
		}
		s.Response = &r
	case s.Layers != nil:
	default:
		a := cloneAction(s.Action)
		if err := mapStrings(&a, f); err != nil {
			return fail(err)
		}
		if err := a.Normalize(); err != nil {
			return fail(err)
		}
		s.Action = a
	}
	s.Captures = false
	return s, nil
}

// ExpandPredicateCaptures returns a copy of p (a repeat block's while predicate template) with its ${name}
// references replaced by values, validated again, as ExpandCaptures does for the block. The runner calls it
// before each evaluation of the condition, so a capture a pass changed is seen by the next one.
func ExpandPredicateCaptures(p *action.Predicate, values map[string]string) (*action.Predicate, error) {
	s, err := ExpandCaptures(Step{Block: &Block{Kind: BlockRepeat, While: p}}, values)
	if err != nil {
		return nil, err
	}
	return s.Block.While, nil
}

// substituteCaptures replaces each ${name} of v with values[name].
func substituteCaptures(v string, values map[string]string) (string, error) {
	if !strings.Contains(v, "${") {
		return v, nil
	}
	var b strings.Builder
	for i := 0; i < len(v); {
		if strings.HasPrefix(v[i:], "${") {
			if end := strings.IndexByte(v[i:], '}'); end > 0 {
				if name := v[i+2 : i+end]; namePattern.MatchString(name) {
					val, ok := values[name]
					if !ok {
						return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("capture ${%s} is not set yet", name))
					}
					b.WriteString(val)
					i += end + 1
					continue
				}
			}
		}
		b.WriteByte(v[i])
		i++
		if b.Len() > action.MaxFillBytes {
			return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("expanded value exceeds %d bytes", action.MaxFillBytes))
		}
	}
	return b.String(), nil
}
