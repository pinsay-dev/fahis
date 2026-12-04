package testspec

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

var stepIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// ParseFile reads and parses a .fahis.yaml or .fahis.yml file, reading at most MaxBytes+1 bytes.
func ParseFile(path string) (*Test, error) {
	if !strings.HasSuffix(path, ".fahis.yaml") && !strings.HasSuffix(path, ".fahis.yml") {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s: test files must end in .fahis.yaml or .fahis.yml", filepath.Base(path)))
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s: cannot open test file", path), err)
	}
	if !info.Mode().IsRegular() {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s is not a regular file", path))
	}
	f, err := os.OpenFile(path, os.O_RDONLY|openNonBlock, 0)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s: cannot open test file", path), err)
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s: cannot open test file", path), err)
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s changed while opening", path))
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s: cannot read test file", path), err)
	}
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s: cannot resolve the test file's folder", path), err)
	}
	return parse(data, path, dir)
}

// Parse strictly parses and statically validates one test file (SPEC §11.1-11.3). name is used in messages only.
// A validated test that fails Validate is rejected; a draft with findings parses and Validate reports them.
func Parse(data []byte, name string) (*Test, error) { return parse(data, name, "") }

// parse is Parse for a test whose file lives in dir ("" when it has none: add_media files are then checked when
// the test is expanded, which fails without a Dir).
func parse(data []byte, name, dir string) (*Test, error) {
	js, root, err := yamlToJSON(data, name)
	if err != nil {
		return nil, err
	}
	var f fileV1
	if err := strictjson.Decode(js, &f, strictjson.Options{MaxBytes: 4 << 20}); err != nil {
		msg := errMessage(err)
		var ee *errcode.Error
		if errors.As(err, &ee) && ee.Cause != nil {
			msg += ": " + ee.Cause.Error()
		}
		return nil, errcode.New(errcode.InvalidInput, name+": "+msg)
	}
	b := &builder{name: name, root: root, dir: dir}
	if err := b.checkPresence(); err != nil {
		return nil, err
	}
	t, err := b.build(&f)
	if err != nil {
		return nil, err
	}
	if t.Status == StatusValidated {
		if issues := t.Validate(true); len(issues) > 0 {
			parts := make([]string, len(issues))
			for i, is := range issues {
				parts[i] = is.String()
			}
			return nil, errcode.New(errcode.InvalidInput, name+": a validated test must pass static validation: "+strings.Join(parts, "; "))
		}
	}
	return t, nil
}

type builder struct {
	name string
	root *yaml.Node
	dir  string
}

// stepNode finds the YAML node of steps[i] or finally[i], or nil.
func (b *builder) stepNode(section string, i int) *yaml.Node {
	for j := 0; j+1 < len(b.root.Content); j += 2 {
		if b.root.Content[j].Value == section {
			if seq := b.root.Content[j+1]; seq.Kind == yaml.SequenceNode && i < len(seq.Content) {
				return seq.Content[i]
			}
		}
	}
	return nil
}

func (b *builder) fail(format string, args ...any) error {
	return yamlError(b.name, nil, format, args...)
}

func (b *builder) build(f *fileV1) (*Test, error) {
	t := &Test{Dir: b.dir}
	if len(f.Steps)+len(f.Finally) > MaxSteps {
		return nil, b.fail("more than %d steps in total", MaxSteps)
	}
	if f.SchemaVersion == nil || *f.SchemaVersion != 1 {
		return nil, b.fail("schemaVersion is required and must be 1")
	}
	t.SchemaVersion = 1
	if f.Name == nil || strings.TrimSpace(*f.Name) == "" {
		return nil, b.fail("name is required and must not be empty")
	}
	t.Name = *f.Name
	switch Status(f.Status) {
	case StatusDraft, StatusValidated:
		t.Status = Status(f.Status)
	default:
		return nil, b.fail("status is required and must be draft or validated")
	}
	seen := map[string]bool{}
	for _, tag := range f.Tags {
		if tag == "" || seen[tag] {
			return nil, b.fail("tags must be unique nonempty strings (got %q)", tag)
		}
		seen[tag] = true
	}
	t.Tags = f.Tags

	if len(f.Platforms) == 0 {
		return nil, b.fail("platforms is required and must not be empty")
	}
	declared := map[driver.Platform]bool{}
	for _, s := range f.Platforms {
		p := driver.Platform(s)
		if !p.Valid() {
			return nil, b.fail("unknown platform %q", s)
		}
		if declared[p] {
			return nil, b.fail("duplicate platform %q", s)
		}
		declared[p] = true
		t.Platforms = append(t.Platforms, p)
	}
	if len(f.App) != len(declared) {
		return nil, b.fail("app must list exactly one app ID for each declared platform")
	}
	t.App = map[driver.Platform]string{}
	for k, v := range f.App {
		p := driver.Platform(k)
		if !declared[p] {
			return nil, b.fail("app lists platform %q, which the test does not declare", k)
		}
		if strings.TrimSpace(v) == "" {
			return nil, b.fail("app ID for %s must not be empty", k)
		}
		t.App[p] = v
	}
	seen = map[string]bool{}
	for _, r := range f.Requires {
		c := driver.CapabilityName(r)
		if !driver.Known(c) {
			return nil, b.fail("unknown capability %q in requires", r)
		}
		if seen[r] {
			return nil, b.fail("duplicate capability %q in requires", r)
		}
		seen[r] = true
		t.Requires = append(t.Requires, c)
	}
	for k := range f.Variables {
		if !namePattern.MatchString(k) {
			return nil, b.fail("invalid variable name %q", k)
		}
		if k == "app" {
			return nil, b.fail("variable name \"app\" is reserved")
		}
	}
	t.Variables = f.Variables
	for k, env := range f.Secrets {
		if !namePattern.MatchString(k) {
			return nil, b.fail("invalid secret name %q", k)
		}
		if !namePattern.MatchString(env) {
			return nil, b.fail("secret %q names an invalid environment variable %q", k, env)
		}
	}
	t.Secrets = f.Secrets

	if err := b.defaults(f, t); err != nil {
		return nil, err
	}
	switch {
	case f.Setup == nil:
		t.Setup = Setup{Reset: ResetNone, Launch: true}
	default:
		t.Setup = Setup{Reset: f.Setup.Reset, Launch: true}
		if t.Setup.Reset == "" {
			t.Setup.Reset = ResetNone
		}
		if t.Setup.Reset != ResetNone && t.Setup.Reset != ResetClearData {
			return nil, b.fail("setup.reset must be none or clear_data (got %q)", f.Setup.Reset)
		}
		if f.Setup.Launch != nil {
			t.Setup.Launch = *f.Setup.Launch
		}
	}

	if len(f.Steps) == 0 {
		return nil, b.fail("steps is required and must not be empty")
	}
	ids := map[string]bool{}
	for i := range f.Steps {
		s, err := b.step("steps", i, &f.Steps[i], t, declared, ids, false)
		if err != nil {
			return nil, err
		}
		t.Steps = append(t.Steps, s)
	}
	for i := range f.Finally {
		s, err := b.step("finally", i, &f.Finally[i], t, declared, ids, true)
		if err != nil {
			return nil, err
		}
		t.Finally = append(t.Finally, s)
	}

	stepIDs := map[string]bool{}
	for _, s := range t.Steps {
		stepIDs[s.ID] = true
	}
	for id, fp := range f.Fingerprints {
		if !stepIDs[id] {
			return nil, b.fail("fingerprints key %q is not a step id", id)
		}
		if err := checkFingerprint(fp); err != nil {
			return nil, b.fail("fingerprint %q: %v", id, err)
		}
	}
	t.Fingerprints = f.Fingerprints

	// Every step must expand and normalize with the real values on every platform it runs on, so no expansion
	// error can appear after a successful parse.
	for _, p := range t.Platforms {
		for _, sec := range []struct {
			name string
			list []Step
		}{{"steps", t.Steps}, {"finally", t.Finally}} {
			for i, s := range sec.list {
				if !s.appliesTo(p) {
					continue
				}
				if _, err := t.expandStep(s, p, b.dir == ""); err != nil {
					return nil, yamlError(b.name, b.stepNode(sec.name, i), "%s", errMessage(err))
				}
			}
		}
	}
	return t, nil
}

func (b *builder) defaults(f *fileV1, t *Test) error {
	t.Defaults = Defaults{
		ActionTimeoutMs: DefaultActionTimeoutMs, WaitTimeoutMs: DefaultWaitTimeoutMs, PollMs: DefaultPollMs,
	}
	d := f.Defaults
	if d == nil {
		return nil
	}
	timeout := func(field string, v *int, dst *int) error {
		if v == nil {
			return nil
		}
		if *v < 0 || *v > action.MaxWaitTimeoutMs {
			return b.fail("defaults.%s %d is outside 0..%d", field, *v, action.MaxWaitTimeoutMs)
		}
		*dst = *v
		return nil
	}
	if err := timeout("actionTimeoutMs", d.ActionTimeoutMs, &t.Defaults.ActionTimeoutMs); err != nil {
		return err
	}
	if err := timeout("waitTimeoutMs", d.WaitTimeoutMs, &t.Defaults.WaitTimeoutMs); err != nil {
		return err
	}
	if d.PollMs != nil {
		if *d.PollMs < action.MinPollMs || *d.PollMs > action.MaxPollMs {
			return b.fail("defaults.pollMs %d is outside %d..%d", *d.PollMs, action.MinPollMs, action.MaxPollMs)
		}
		t.Defaults.PollMs = *d.PollMs
	}
	if d.Match != "" {
		m, err := arabic.ParseProfile(d.Match)
		if err != nil {
			return b.fail("defaults.match: %s", errMessage(err))
		}
		t.Defaults.Match = m
	}
	return nil
}

func checkFingerprint(fp Fingerprint) error {
	if fp.Order < 0 {
		return errors.New("order must not be negative")
	}
	for _, v := range fp.Bounds {
		if v < 0 || v > 1 {
			return errors.New("bounds must be within 0..1")
		}
	}
	if fp.Match != "" {
		if _, err := arabic.ParseProfile(fp.Match); err != nil {
			return errors.New("match is not a known profile")
		}
	}
	return nil
}

// step converts one decoded step into a Step, enforcing the §11.1 and §11.3 step rules.
func (b *builder) step(section string, i int, s *stepV1, t *Test, declared map[driver.Platform]bool, ids map[string]bool, cleanup bool) (Step, error) {
	n := b.stepNode(section, i)
	fail := func(format string, args ...any) error { return yamlError(b.name, n, format, args...) }

	if !stepIDPattern.MatchString(s.ID) {
		return Step{}, fail("step id %q is required and must match %s", s.ID, stepIDPattern)
	}
	if ids[s.ID] {
		return Step{}, fail("duplicate step id %q", s.ID)
	}
	ids[s.ID] = true
	out := Step{ID: s.ID, Description: s.Description, Optional: s.Optional}

	if s.Platforms != nil {
		if len(s.Platforms) == 0 {
			return Step{}, fail("step %q: platforms must not be empty when present", s.ID)
		}
		out.Platforms = []driver.Platform{}
		seen := map[driver.Platform]bool{}
		for _, ps := range s.Platforms {
			p := driver.Platform(ps)
			if !declared[p] {
				return Step{}, fail("step %q: platform %q is not declared by the test", s.ID, ps)
			}
			if seen[p] {
				return Step{}, fail("step %q: duplicate platform %q", s.ID, ps)
			}
			seen[p] = true
			out.Platforms = append(out.Platforms, p)
		}
	}

	var op string
	var body *bodyV1
	count := 0
	for _, a := range s.actions() {
		if a.body != nil {
			op, body = a.op, a.body
			count++
		}
	}
	if count != 1 {
		return Step{}, fail("step %q must have exactly one action field (found %d)", s.ID, count)
	}
	if cleanup && op != action.OpTerminate && op != action.OpPressDPad {
		return Step{}, fail("finally step %q: only terminate and press_dpad are allowed (got %s)", s.ID, op)
	}

	bn := b.bodyNode(n, op)
	if tn := mapValue(bn, "target"); tn != nil && mapValue(tn, "ref") != nil {
		return Step{}, yamlError(b.name, tn, "targets in test files use selectors only (ref is not allowed)")
	}
	a := action.Action{
		Op: op, Target: body.Target, Text: body.Text, Replace: body.Replace, InputMode: body.InputMode,
		DurationMs: body.DurationMs, Distance: body.Distance, Direction: body.Direction,
		ForwardSwipe: body.ForwardSwipe, Key: body.Key, Repeat: body.Repeat, AppID: body.AppID,
		Predicate: body.Predicate, TimeoutMs: body.TimeoutMs, PollMs: body.PollMs, StableForMs: body.StableForMs,
		URL: body.URL, Chars: body.Chars, Files: body.Files, Permissions: body.Permissions, ClearState: body.ClearState,
	}
	secretPresent := false
	if bn != nil {
		for i := 0; i+1 < len(bn.Content); i += 2 {
			if k := bn.Content[i].Value; k == "secret" {
				secretPresent = true
			} else {
				a.MarkPresent(k)
			}
		}
	}
	if secretPresent && body.Secret == "" {
		return Step{}, yamlError(b.name, mapValue(bn, "secret"), "secret must not be empty")
	}
	if op == action.OpFill {
		hasText, hasSecret := body.Text != nil, body.Secret != ""
		if hasText == hasSecret {
			return Step{}, fail("step %q: fill requires exactly one of text or secret", s.ID)
		}
		if hasSecret {
			if _, ok := t.Secrets[body.Secret]; !ok {
				return Step{}, fail("step %q: secret %q is not declared in secrets", s.ID, body.Secret)
			}
			out.Secret = body.Secret
		}
	} else if secretPresent {
		return Step{}, fail("step %q: secret is only allowed on fill", s.ID)
	}
	if strings.Contains(a.AppID, appRef) && a.AppID != appRef {
		return Step{}, fail("step %q: $app is only allowed as the whole appId", s.ID)
	}
	if t.Defaults.Match != "" {
		inheritMatch(&a, t.Defaults.Match)
	}
	out.Action = a
	return out, nil
}

// inheritMatch applies a profile to every omitted match of a (action.Action.InheritMatch). a is freshly decoded
// and private.
func inheritMatch(a *action.Action, m arabic.Profile) { a.InheritMatch(m) }

// mapValue returns the value node of key in the mapping n, or nil when n is not a mapping or lacks the key.
func mapValue(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

// bodyNode finds the YAML mapping of the action body of the step node n for op, or nil.
func (b *builder) bodyNode(n *yaml.Node, op string) *yaml.Node {
	if v := mapValue(n, op); v != nil && v.Kind == yaml.MappingNode {
		return v
	}
	return nil
}

// checkPresence applies the rules that depend on which members the file wrote: an explicit empty match or
// setup.reset, and the fingerprint members that have no default (SPEC §11.1, §11.3). Omitted members still
// take their defaults; only a written empty value is refused.
func (b *builder) checkPresence() error {
	var walk func(n *yaml.Node) error
	walk = func(n *yaml.Node) error {
		switch n.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(n.Content); i += 2 {
				k, v := n.Content[i], n.Content[i+1]
				if k.Value == "match" && v.Kind == yaml.ScalarNode && v.Value == "" {
					return yamlError(b.name, v, "match must not be empty")
				}
				if err := walk(v); err != nil {
					return err
				}
			}
		case yaml.SequenceNode:
			for _, c := range n.Content {
				if err := walk(c); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, section := range []string{"defaults", "steps", "finally", "fingerprints"} {
		if v := mapValue(b.root, section); v != nil {
			if err := walk(v); err != nil {
				return err
			}
		}
	}
	if v := mapValue(mapValue(b.root, "setup"), "reset"); v != nil && v.Kind == yaml.ScalarNode && v.Value == "" {
		return yamlError(b.name, v, "setup.reset must not be empty")
	}
	if fps := mapValue(b.root, "fingerprints"); fps != nil && fps.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(fps.Content); i += 2 {
			fp := fps.Content[i+1]
			if mapValue(fp, "order") == nil || mapValue(fp, "bounds") == nil {
				return yamlError(b.name, fp, "fingerprint %q: order and bounds are required", fps.Content[i].Value)
			}
		}
	}
	return nil
}
