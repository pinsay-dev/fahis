package testspec

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/safefs"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

var stepIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// ParseFile reads and parses a .fahis.yaml or .fahis.yml file, reading at most MaxBytes+1 bytes. root is the
// folder run_flow files must stay inside (the project's folder when the caller knows it); "" means the test
// file's own folder.
func ParseFile(path, root string) (*Test, error) {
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
	return ParseBytes(data, path, root)
}

// ParseBytes parses data already read from the test file at path, exactly as ParseFile does: the folder of path
// is the test's folder and root (or that folder when "") is where run_flow files must stay.
func ParseBytes(data []byte, path, root string) (*Test, error) {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s: cannot resolve the test file's folder", path), err)
	}
	rootDir := dir
	if root != "" {
		if rootDir, err = filepath.Abs(root); err != nil {
			return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s: cannot resolve the project folder", root), err)
		}
	}
	return parse(data, path, dir, rootDir)
}

// Parse strictly parses and statically validates one test file (SPEC §11.1-11.3). name is used in messages only.
// A validated test that fails Validate is rejected; a draft with findings parses and Validate reports them.
// A test parsed from bytes has no folder, so it cannot use run_flow files.
func Parse(data []byte, name string) (*Test, error) { return parse(data, name, "", "") }

// parse is Parse for a test whose file lives in dir ("" when it has none: add_media files are then checked when
// the test is expanded, which fails without a Dir) and whose flow files must stay inside rootDir.
func parse(data []byte, name, dir, rootDir string) (*Test, error) {
	js, root, err := yamlToJSON(data, name)
	if err != nil {
		return nil, err
	}
	var f fileV1
	if err := strictjson.Decode(js, &f, strictjson.Options{MaxBytes: 4 << 20}); err != nil {
		return nil, decodeError(name, err)
	}
	ld := &loader{rootDir: rootDir, files: map[string]bool{}}
	defer ld.close()
	b := &builder{name: name, root: root, dir: dir, ld: ld}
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
			msg := name + ": " + i18n.T(i18n.EN, "validate.must_pass") + ": " + strings.Join(parts, "; ")
			return nil, &ValidatedError{Issues: issues, err: errcode.New(errcode.InvalidInput, msg)}
		}
	}
	return t, nil
}

// ValidatedError is Parse's refusal of a test whose status is validated and that has static findings. It wraps the
// *errcode.Error that carries the message (errcode.As finds it; the message and the exit code are unchanged) and
// keeps the findings, so that a caller can state them in another language.
type ValidatedError struct {
	Issues []Issue
	err    *errcode.Error
}

func (e *ValidatedError) Error() string { return e.err.Error() }

func (e *ValidatedError) Unwrap() error { return e.err }

func decodeError(name string, err error) error {
	msg := errMessage(err)
	var ee *errcode.Error
	if errors.As(err, &ee) && ee.Cause != nil {
		msg += ": " + ee.Cause.Error()
	}
	return errcode.New(errcode.InvalidInput, name+": "+msg)
}

// loader is the state shared by a test file and the flow files it calls.
type loader struct {
	rootDir string
	fsroot  *safefs.Root
	files   map[string]bool // distinct flow files, by path relative to rootDir
	chain   []string        // the flow files being loaded, outermost first
	count   int             // steps created so far, every list of every call site
}

func (l *loader) close() {
	if l.fsroot != nil {
		l.fsroot.Close()
	}
}

type builder struct {
	name string
	root *yaml.Node
	dir  string // the folder of this file; "" for a test parsed from bytes
	ld   *loader
	t    *Test
	decl map[driver.Platform]bool
}

// seqNode returns the i-th item of the sequence node seq, or nil.
func seqNode(seq *yaml.Node, i int) *yaml.Node {
	if seq != nil && seq.Kind == yaml.SequenceNode && i < len(seq.Content) {
		return seq.Content[i]
	}
	return nil
}

func (b *builder) fail(format string, args ...any) error {
	return yamlError(b.name, nil, format, args...)
}

func (b *builder) build(f *fileV1) (*Test, error) {
	t := &Test{Dir: b.dir}
	if b.dir != "" {
		t.Root = b.ld.rootDir
	}
	b.t = t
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
	b.decl = declared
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
	seenCap := map[string]bool{}
	for _, c := range f.Captures {
		switch {
		case !namePattern.MatchString(c):
			return nil, b.fail("invalid capture name %q", c)
		case seenCap[c]:
			return nil, b.fail("duplicate capture name %q", c)
		case c == "app":
			return nil, b.fail("capture name \"app\" is reserved")
		}
		if _, ok := f.Variables[c]; ok {
			return nil, b.fail("capture %q is also a variable", c)
		}
		if _, ok := f.Secrets[c]; ok {
			return nil, b.fail("capture %q is also a secret", c)
		}
		seenCap[c] = true
	}
	t.Captures = f.Captures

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
		t.Setup.Locale = f.Setup.Locale
	}

	if len(f.Steps) == 0 {
		return nil, b.fail("steps is required and must not be empty")
	}
	ids := map[string]bool{}
	var err error
	if t.Steps, err = b.steps(mapValue(b.root, "steps"), f.Steps, &listCtx{ids: ids}); err != nil {
		return nil, err
	}
	if t.Finally, err = b.steps(mapValue(b.root, "finally"), f.Finally, &listCtx{ids: ids, cleanup: true}); err != nil {
		return nil, err
	}

	topLevel := map[string]Step{}
	for _, s := range t.Steps {
		topLevel[s.ID] = s
	}
	for id, fp := range f.Fingerprints {
		st, ok := topLevel[id]
		if !ok {
			return nil, b.fail("fingerprints key %q is not a step id", id)
		}
		if st.Block != nil {
			return nil, b.fail("fingerprints key %q names a %s block: fingerprints may only name top-level non-block steps", id, st.Block.Kind)
		}
		if err := checkFingerprint(fp); err != nil {
			return nil, b.fail("fingerprint %q: %v", id, err)
		}
	}
	t.Fingerprints = f.Fingerprints
	if err := b.expect(f, t); err != nil {
		return nil, err
	}

	// Every step must expand and normalize with the real values on every platform it runs on, so no expansion
	// error can appear after a successful parse.
	for _, p := range t.Platforms {
		c := t.newCtx(p, b.dir == "")
		for _, sec := range []struct {
			name string
			list []Step
		}{{"steps", t.Steps}, {"finally", t.Finally}} {
			for i, s := range sec.list {
				if _, err := c.list([]Step{s}, nil); err != nil {
					return nil, yamlError(b.name, seqNode(mapValue(b.root, sec.name), i), "%s", errMessage(err))
				}
			}
		}
	}
	return t, nil
}

// expect validates the test-level expect block (PLAN § F.1).
func (b *builder) expect(f *fileV1, t *Test) error {
	x := f.Expect
	if x == nil {
		return nil
	}
	if x.Result != "failed" {
		return b.fail("expect.result is required and must be \"failed\" (got %q)", x.Result)
	}
	if x.ErrorCode != "" && !slices.Contains(ExpectableCodes, x.ErrorCode) {
		return b.fail("expect.errorCode %q must be one of %s", x.ErrorCode, strings.Join(ExpectableCodes, ", "))
	}
	if v := mapValue(mapValue(b.root, "expect"), "messageContains"); v != nil {
		if v.Kind != yaml.ScalarNode || v.Value == "" {
			return b.fail("expect.messageContains must not be empty")
		}
	}
	if len(x.MessageContains) > MaxExpectMessageBytes {
		return b.fail("expect.messageContains exceeds %d bytes", MaxExpectMessageBytes)
	}
	if x.Step != "" && !stepPathExists(t.Steps, x.Step) {
		return b.fail("expect.step %q does not name a step of steps (or a child as id/child, id[n]/child)", x.Step)
	}
	if v := mapValue(mapValue(b.root, "expect"), "step"); v != nil && v.Kind == yaml.ScalarNode && v.Value == "" {
		return b.fail("expect.step must not be empty")
	}
	t.Expect = &Expectation{Result: x.Result, Step: x.Step, ErrorCode: x.ErrorCode, MessageContains: x.MessageContains}
	return nil
}

// stepPathExists reports whether path names a step: top-level ids, children as id/child, and repeat passes as
// id[n]/child with n >= 1.
func stepPathExists(steps []Step, path string) bool {
	head, rest, nested := strings.Cut(path, "/")
	id, pass := head, false
	if i := strings.IndexByte(head, '['); i > 0 && strings.HasSuffix(head, "]") {
		n, err := strconv.Atoi(head[i+1 : len(head)-1])
		if err != nil || n < 1 {
			return false
		}
		id, pass = head[:i], true
	}
	for _, s := range steps {
		if s.ID != id {
			continue
		}
		if pass && (s.Block == nil || s.Block.Kind != BlockRepeat) {
			return false
		}
		if !nested {
			return !pass
		}
		return s.Block != nil && stepPathExists(s.Block.Steps, rest)
	}
	return false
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
	if d.ForegroundGuardMs != nil {
		if v := *d.ForegroundGuardMs; v != 0 && (v < 1000 || v > 60000) {
			return b.fail("defaults.foregroundGuardMs %d must be 0 or within 1000..60000", v)
		}
		v := *d.ForegroundGuardMs
		t.Defaults.ForegroundGuardMs = &v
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

// listCtx is the state of one step list: its sibling ids, whether it is cleanup, and how many blocks enclose it.
type listCtx struct {
	ids     map[string]bool
	cleanup bool
	depth   int
}

// steps converts a list of decoded steps; seq is its YAML sequence node (for positions).
func (b *builder) steps(seq *yaml.Node, list []stepV1, lc *listCtx) ([]Step, error) {
	var out []Step
	for i := range list {
		s, err := b.step(seqNode(seq, i), &list[i], lc)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

var flowSuffixes = []string{".fahis-flow.yaml", ".fahis-flow.yml"}

// step converts one decoded step into a Step, enforcing the §11.1 and §11.3 step rules.
func (b *builder) step(n *yaml.Node, s *stepV1, lc *listCtx) (Step, error) {
	t := b.t
	fail := func(format string, args ...any) error { return yamlError(b.name, n, format, args...) }

	if !stepIDPattern.MatchString(s.ID) {
		return Step{}, fail("step id %q is required and must match %s", s.ID, stepIDPattern)
	}
	if lc.ids[s.ID] {
		return Step{}, fail("duplicate step id %q", s.ID)
	}
	lc.ids[s.ID] = true
	if b.ld.count++; b.ld.count > MaxSteps {
		return Step{}, fail("more than %d steps in total", MaxSteps)
	}
	out := Step{ID: s.ID, Description: s.Description, Optional: s.Optional}

	if s.Platforms != nil {
		if len(s.Platforms) == 0 {
			return Step{}, fail("step %q: platforms must not be empty when present", s.ID)
		}
		out.Platforms = []driver.Platform{}
		seen := map[driver.Platform]bool{}
		for _, ps := range s.Platforms {
			p := driver.Platform(ps)
			if !b.decl[p] {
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
	kind := op
	for _, k := range []struct {
		name string
		set  bool
	}{{"run_flow", s.RunFlow != nil}, {"repeat", s.Repeat != nil}, {"copy_text", s.CopyText != nil}, {"measure_response", s.Response != nil}, {"measure_layers", s.Layers != nil}} {
		if k.set {
			kind = k.name
			count++
		}
	}
	if count != 1 {
		return Step{}, fail("step %q must have exactly one action field (found %d)", s.ID, count)
	}
	if lc.cleanup && kind != action.OpTerminate && kind != action.OpPressDPad {
		return Step{}, fail("finally step %q: only terminate and press_dpad are allowed (got %s)", s.ID, kind)
	}

	if s.SkipIfAbsent {
		ok := false
		switch kind {
		case action.OpTap, action.OpLongPress, action.OpFill, action.OpEraseText, action.OpWait, "copy_text":
			ok = true
		case action.OpSwipe:
			ok = body.Target != nil
		}
		if !ok {
			return Step{}, fail("step %q: skipIfAbsent is not allowed on %s (only tap, long_press, fill, erase_text, copy_text, wait, and swipe with a target)", s.ID, kind)
		}
		out.SkipIfAbsent = true
	}
	if s.AbsentTimeoutMs != nil {
		switch {
		case !s.SkipIfAbsent:
			return Step{}, fail("step %q: absentTimeoutMs needs skipIfAbsent", s.ID)
		case kind == action.OpWait:
			return Step{}, fail("step %q: absentTimeoutMs is not allowed on wait (use its timeoutMs)", s.ID)
		case *s.AbsentTimeoutMs < 0 || *s.AbsentTimeoutMs > action.MaxWaitTimeoutMs:
			return Step{}, fail("step %q: absentTimeoutMs %d is outside 0..%d", s.ID, *s.AbsentTimeoutMs, action.MaxWaitTimeoutMs)
		}
		out.AbsentTimeoutMs = *s.AbsentTimeoutMs
	}

	switch kind {
	case "run_flow":
		blk, err := b.runFlow(n, s, lc)
		if err != nil {
			return Step{}, err
		}
		out.Block = blk
		return out, nil
	case "repeat":
		blk, err := b.repeat(n, s, lc)
		if err != nil {
			return Step{}, err
		}
		out.Block = blk
		return out, nil
	case "copy_text":
		ct, err := b.copyText(n, s)
		if err != nil {
			return Step{}, err
		}
		out.CopyText = ct
		return out, nil
	case "measure_response":
		r, err := b.response(n, s)
		if err != nil {
			return Step{}, err
		}
		out.Response = r
		return out, nil
	case "measure_layers":
		l, err := b.layers(n, s)
		if err != nil {
			return Step{}, err
		}
		out.Layers = l
		return out, nil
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
		Until: body.Until, MaxSwipes: body.MaxSwipes,
	}
	if body.Arguments != nil {
		a.Arguments = make(map[string]action.LaunchArg, len(body.Arguments))
		for k, v := range body.Arguments {
			if vn := mapValue(mapValue(bn, "arguments"), k); vn != nil && vn.Kind == yaml.ScalarNode && vn.ShortTag() == "!!float" {
				return Step{}, fail("step %q: launch argument %q: numbers must be integers (no fraction or exponent)", s.ID, k)
			}
			if v.Secret == "" {
				a.Arguments[k] = v.Value
				continue
			}
			env, ok := t.Secrets[v.Secret]
			if !ok {
				return Step{}, fail("step %q: launch argument %q: secret %q is not declared in secrets", s.ID, k, v.Secret)
			}
			a.Arguments[k] = action.SecretArg(env)
		}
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

// copyText converts a copy_text body.
func (b *builder) copyText(n *yaml.Node, s *stepV1) (*CopyText, error) {
	fail := func(format string, args ...any) error { return yamlError(b.name, n, format, args...) }
	c := s.CopyText
	cn := mapValue(n, "copy_text")
	if tn := mapValue(cn, "target"); tn != nil && mapValue(tn, "ref") != nil {
		return nil, yamlError(b.name, tn, "targets in test files use selectors only (ref is not allowed)")
	}
	if c.Target == nil || c.Target.Selector == nil {
		return nil, fail("step %q: copy_text requires a target with a selector", s.ID)
	}
	if c.From != "text" && c.From != "name" {
		return nil, fail("step %q: copy_text.from must be text or name (got %q)", s.ID, c.From)
	}
	if !slices.Contains(b.t.Captures, c.Into) {
		return nil, fail("step %q: copy_text.into %q is not declared in captures", s.ID, c.Into)
	}
	ct := &CopyText{Target: *c.Target, From: c.From, Into: c.Into}
	if b.t.Defaults.Match != "" {
		a := action.Action{Target: &ct.Target}
		a.InheritMatch(b.t.Defaults.Match)
	}
	return ct, nil
}

// response converts a measure_response body.
func (b *builder) response(n *yaml.Node, s *stepV1) (*Response, error) {
	fail := func(field, format string, args ...any) error {
		return yamlError(b.name, n, "step %q: measure_response.%s %s", s.ID, field, fmt.Sprintf(format, args...))
	}
	c := s.Response
	if len(c.Keys) == 0 || len(c.Keys) > MaxResponseKeys {
		return nil, fail("keys", "is required and must list 1 to %d keys (got %d)", MaxResponseKeys, len(c.Keys))
	}
	seen := map[string]bool{}
	for _, k := range c.Keys {
		if k == "HOME" {
			return nil, yamlError(b.name, n, "step %q: measure_response cannot press HOME on a TV web target", s.ID)
		}
		a := action.Action{Op: action.OpPressDPad, Key: k}
		if err := a.Normalize(); err != nil {
			return nil, fail("keys", "has an invalid key %q: it must be a press_dpad key", k)
		}
		if seen[k] {
			return nil, fail("keys", "lists %s twice", k)
		}
		seen[k] = true
	}
	r := &Response{Keys: slices.Clone(c.Keys), Presses: DefaultPresses, CPUSlowdown: 1}
	if c.Presses != nil {
		if *c.Presses < MinPresses || *c.Presses > MaxPresses {
			return nil, fail("presses", "must be %d to %d (got %d)", MinPresses, MaxPresses, *c.Presses)
		}
		r.Presses = *c.Presses
	}
	if c.CPUSlowdown != nil {
		if *c.CPUSlowdown < 1 || *c.CPUSlowdown > MaxCPUSlowdown {
			return nil, fail("cpuSlowdown", "must be 1 to %d (got %d)", MaxCPUSlowdown, *c.CPUSlowdown)
		}
		r.CPUSlowdown = *c.CPUSlowdown
	}
	if c.LimitMs != nil {
		if *c.LimitMs < MinLimitMs || *c.LimitMs > MaxLimitMs {
			return nil, fail("limitMs", "must be %d to %d (got %d): one frame is about 17 ms, so a lower limit fails at random", MinLimitMs, MaxLimitMs, *c.LimitMs)
		}
		r.LimitMs = *c.LimitMs
	}
	if c.In != nil {
		if in := mapValue(mapValue(n, "measure_response"), "in"); mapValue(in, "ref") != nil {
			return nil, yamlError(b.name, in, "targets in test files use selectors only (ref is not allowed)")
		}
		r.In = c.In
		if b.t.Defaults.Match != "" {
			a := action.Action{Target: &action.Target{Selector: r.In}}
			a.InheritMatch(b.t.Defaults.Match)
		}
	}
	return r, nil
}

// layers converts a measure_layers body.
func (b *builder) layers(n *yaml.Node, s *stepV1) (*Layers, error) {
	l := &Layers{}
	if m := s.Layers.MaxLayers; m != nil {
		if *m < 1 || *m > MaxMaxLayers {
			return nil, yamlError(b.name, n, "step %q: measure_layers.maxLayers must be 1 to %d (got %d)", s.ID, MaxMaxLayers, *m)
		}
		l.MaxLayers = *m
	}
	return l, nil
}

// repeat converts a repeat body.
func (b *builder) repeat(n *yaml.Node, s *stepV1, lc *listCtx) (*Block, error) {
	fail := func(format string, args ...any) error { return yamlError(b.name, n, format, args...) }
	r := s.Repeat
	if lc.depth+1 > MaxBlockDepth {
		return nil, fail("step %q: blocks (run_flow and repeat) nest deeper than %d", s.ID, MaxBlockDepth)
	}
	if r.Times == nil || *r.Times < 1 || *r.Times > MaxRepeatTimes {
		return nil, fail("step %q: repeat.times is required and must be 1..%d", s.ID, MaxRepeatTimes)
	}
	if len(r.Steps) == 0 {
		return nil, fail("step %q: repeat.steps is required and must not be empty", s.ID)
	}
	blk := &Block{Kind: BlockRepeat, Times: *r.Times, While: r.While}
	if r.While != nil && b.t.Defaults.Match != "" {
		a := action.Action{Predicate: r.While}
		a.InheritMatch(b.t.Defaults.Match)
	}
	kids, err := b.steps(mapValue(mapValue(n, "repeat"), "steps"), r.Steps, &listCtx{ids: map[string]bool{}, depth: lc.depth + 1})
	if err != nil {
		return nil, err
	}
	blk.Steps = kids
	return blk, nil
}

// runFlow converts a run_flow body, loading its flow file when it has one.
func (b *builder) runFlow(n *yaml.Node, s *stepV1, lc *listCtx) (*Block, error) {
	fail := func(format string, args ...any) error { return yamlError(b.name, n, format, args...) }
	rf := s.RunFlow
	rn := mapValue(n, "run_flow")
	if lc.depth+1 > MaxBlockDepth {
		return nil, fail("step %q: blocks (run_flow and repeat) nest deeper than %d", s.ID, MaxBlockDepth)
	}
	hasFile, hasSteps := mapValue(rn, "file") != nil, mapValue(rn, "steps") != nil
	if hasFile == hasSteps {
		return nil, fail("step %q: run_flow needs exactly one of file or steps", s.ID)
	}
	if hasSteps && rf.Params != nil {
		return nil, fail("step %q: run_flow.params is only allowed with file", s.ID)
	}
	blk := &Block{Kind: BlockRunFlow}
	if w := rf.When; w != nil {
		members := 0
		cond := &Condition{}
		if w.Visible != nil {
			members++
			cond.Visible = w.Visible
		}
		if w.Absent != nil {
			members++
			cond.Absent = w.Absent
		}
		if w.Platform != nil {
			members++
			if len(w.Platform) == 0 {
				return nil, fail("step %q: when.platform must not be empty", s.ID)
			}
			cond.platforms = []driver.Platform{}
			for _, ps := range w.Platform {
				p := driver.Platform(ps)
				if !b.decl[p] {
					return nil, fail("step %q: when.platform %q is not declared by the test", s.ID, ps)
				}
				if slices.Contains(cond.platforms, p) {
					return nil, fail("step %q: duplicate when.platform %q", s.ID, ps)
				}
				cond.platforms = append(cond.platforms, p)
			}
		}
		if members != 1 {
			return nil, fail("step %q: when needs exactly one of visible, absent, platform (found %d)", s.ID, members)
		}
		if b.t.Defaults.Match != "" {
			for _, sel := range []*selector.Selector{cond.Visible, cond.Absent} {
				if sel != nil {
					a := action.Action{Target: &action.Target{Selector: sel}}
					a.InheritMatch(b.t.Defaults.Match)
				}
			}
		}
		blk.When = cond
	}
	if hasSteps {
		if len(rf.Steps) == 0 {
			return nil, fail("step %q: run_flow.steps must not be empty", s.ID)
		}
		kids, err := b.steps(mapValue(rn, "steps"), rf.Steps, &listCtx{ids: map[string]bool{}, depth: lc.depth + 1})
		if err != nil {
			return nil, err
		}
		blk.Steps = kids
		return blk, nil
	}
	if err := b.loadFlow(n, s, blk, lc); err != nil {
		return nil, err
	}
	return blk, nil
}

// loadFlow reads the flow file of a run_flow step through safefs and converts its steps into blk.
func (b *builder) loadFlow(n *yaml.Node, s *stepV1, blk *Block, lc *listCtx) error {
	fail := func(format string, args ...any) error { return yamlError(b.name, n, format, args...) }
	ld := b.ld
	rf := s.RunFlow
	if rf.File == "" {
		return fail("step %q: run_flow.file must not be empty", s.ID)
	}
	if b.dir == "" || ld.rootDir == "" {
		return fail("step %q: run_flow.file needs a test file path", s.ID)
	}
	if filepath.IsAbs(rf.File) || strings.HasPrefix(rf.File, "/") || strings.HasPrefix(rf.File, "\\") || filepath.VolumeName(rf.File) != "" {
		return fail("step %q: run_flow.file must be relative to the calling file", s.ID)
	}
	if !slices.ContainsFunc(flowSuffixes, func(x string) bool { return strings.HasSuffix(rf.File, x) }) {
		return fail("step %q: run_flow.file must end in .fahis-flow.yaml or .fahis-flow.yml", s.ID)
	}
	full := filepath.Join(b.dir, filepath.FromSlash(rf.File))
	rel, err := filepath.Rel(ld.rootDir, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fail("step %q: flow file %q is outside the project folder %s", s.ID, rf.File, ld.rootDir)
	}
	relSlash := filepath.ToSlash(rel)
	if i := slices.Index(ld.chain, relSlash); i >= 0 {
		return fail("step %q: run_flow cycle: %s", s.ID, strings.Join(append(slices.Clone(ld.chain[i:]), relSlash), " -> "))
	}
	if !ld.files[relSlash] {
		if len(ld.files) >= MaxFlowFiles {
			return fail("step %q: more than %d flow files", s.ID, MaxFlowFiles)
		}
		ld.files[relSlash] = true
	}
	data, err := ld.readFlow(rel)
	if err != nil {
		return fail("step %q: flow file %s: %s", s.ID, relSlash, errMessage(err))
	}
	js, froot, err := yamlToJSON(data, relSlash)
	if err != nil {
		return err
	}
	var ff flowFileV1
	if err := strictjson.Decode(js, &ff, strictjson.Options{MaxBytes: 4 << 20}); err != nil {
		return decodeError(relSlash, err)
	}
	fb := &builder{name: relSlash, root: froot, dir: filepath.Dir(full), ld: ld, t: b.t, decl: b.decl}
	if err := fb.checkPresence(); err != nil {
		return err
	}
	if ff.SchemaVersion == nil || *ff.SchemaVersion != 1 {
		return fb.fail("schemaVersion is required and must be 1")
	}
	if ff.Kind != "flow" {
		return fb.fail("kind is required and must be \"flow\"")
	}
	if ff.Name == nil || strings.TrimSpace(*ff.Name) == "" {
		return fb.fail("name is required and must not be empty")
	}
	if len(ff.Steps) == 0 {
		return fb.fail("steps is required and must not be empty")
	}
	for name := range ff.Params {
		switch {
		case !namePattern.MatchString(name):
			return fb.fail("invalid param name %q", name)
		case name == "app":
			return fb.fail("param name \"app\" is reserved")
		case slices.Contains(b.t.Captures, name):
			return fail("step %q: flow param %q has the name of a capture", s.ID, name)
		}
		if _, ok := b.t.Variables[name]; ok {
			return fail("step %q: flow param %q has the name of a variable", s.ID, name)
		}
	}
	for name := range rf.Params {
		if _, ok := ff.Params[name]; !ok {
			return fail("step %q: flow %s has no param %q", s.ID, relSlash, name)
		}
	}
	blk.params = map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(ff.Params)) {
		if v, ok := rf.Params[name]; ok {
			blk.params[name] = v
		} else if d := ff.Params[name].Default; d != nil {
			blk.params[name] = *d
		} else {
			return fail("step %q: flow %s needs param %q", s.ID, relSlash, name)
		}
	}
	blk.FlowFile, blk.FlowName = relSlash, *ff.Name
	ld.chain = append(ld.chain, relSlash)
	defer func() { ld.chain = ld.chain[:len(ld.chain)-1] }()
	kids, err := fb.steps(mapValue(froot, "steps"), ff.Steps, &listCtx{ids: map[string]bool{}, depth: lc.depth + 1})
	if err != nil {
		return err
	}
	blk.Steps = kids
	return nil
}

// readFlow reads a flow file (rel to the root) through safefs: a symlink or ".." can never leave the root.
func (l *loader) readFlow(rel string) ([]byte, error) {
	if l.fsroot == nil {
		r, err := safefs.OpenExisting(l.rootDir)
		if err != nil {
			return nil, errcode.Wrap(errcode.InvalidInput, "cannot open the project folder", err)
		}
		l.fsroot = r
	}
	f, err := l.fsroot.OpenFile(filepath.ToSlash(rel), os.O_RDONLY|openNonBlock, 0)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "cannot open (it must exist and stay inside the project folder)", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errcode.New(errcode.InvalidInput, "is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "cannot read", err)
	}
	return data, nil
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
