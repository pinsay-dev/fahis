package compiler

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// Options configures Compile. Platform and AppID default to the journal's session_start entry.
type Options struct {
	Name             string
	Platform         driver.Platform
	AppID            string
	AllowedSecretEnv []string // when non-nil, a secretEnv outside it keeps the export a draft
	TypeScript       bool     // also render the TypeScript export
}

// Output is a compiled test: its YAML, its status and the warnings a reviewer needs to read.
type Output struct {
	YAML       []byte
	TypeScript []byte // set when Options.TypeScript
	Status     testspec.Status
	Warnings   []string
}

// body mirrors a YAML step body in the §11.1 member order.
type body struct {
	Target       *action.Target    `json:"target,omitempty"`
	Text         *string           `json:"text,omitempty"`
	Secret       string            `json:"secret,omitempty"`
	Replace      *bool             `json:"replace,omitempty"`
	InputMode    string            `json:"inputMode,omitempty"`
	DurationMs   *int              `json:"durationMs,omitempty"`
	Distance     *float64          `json:"distance,omitempty"`
	Direction    string            `json:"direction,omitempty"`
	ForwardSwipe string            `json:"forwardSwipe,omitempty"`
	Key          string            `json:"key,omitempty"`
	Repeat       *int              `json:"repeat,omitempty"`
	AppID        string            `json:"appId,omitempty"`
	Predicate    *action.Predicate `json:"predicate,omitempty"`
	TimeoutMs    *int              `json:"timeoutMs,omitempty"`
	PollMs       *int              `json:"pollMs,omitempty"`
	StableForMs  *int              `json:"stableForMs,omitempty"`
	URL          string            `json:"url,omitempty"`
	Chars        *int              `json:"chars,omitempty"`
	Files        []string          `json:"files,omitempty"`
	Permissions  map[string]string `json:"permissions,omitempty"`
	ClearState   *bool             `json:"clearState,omitempty"`
	Arguments    map[string]any    `json:"arguments,omitempty"`
}

type step struct {
	id   string
	op   string
	body body
	fp   *testspec.Fingerprint
	key  string // wait identity for compaction, "" for other steps
	// redactedSeq is the seq of a RedactedSecret entry this step came from, 0 when none.
	redactedSeq int
}

type compiler struct {
	o        Options
	warnings []string
	draft    bool
	steps    []step
	secrets  []string // declaration order: name, env pairs flattened
	envName  map[string]string
	unres    int
}

func (c *compiler) warn(format string, args ...any) {
	c.warnings = append(c.warnings, fmt.Sprintf(format, args...))
}

func (c *compiler) forceDraft(format string, args ...any) {
	c.draft = true
	c.warn(format, args...)
}

// Compile turns a session journal into a Fahis YAML test (SPEC §12.2). It never adds an assertion, never drops a
// failed or uncertain mutation, and exports draft whenever the trace needs review.
func Compile(entries []Entry, o Options) (Output, error) {
	for _, e := range entries {
		if e.Kind == KindSessionStart {
			if o.Platform == "" {
				o.Platform = e.Platform
			}
			if o.AppID == "" {
				o.AppID = e.AppID
			}
			break
		}
	}
	if strings.TrimSpace(o.Name) == "" {
		return Output{}, errcode.New(errcode.InvalidInput, "a test name is required")
	}
	if o.Platform == "" || o.AppID == "" {
		return Output{}, errcode.New(errcode.InvalidInput, "the journal does not name a platform and app")
	}
	c := &compiler{o: o, envName: map[string]string{}}
	for i := range entries {
		if err := c.entry(&entries[i]); err != nil {
			return Output{}, err
		}
	}
	c.compact()
	for _, st := range c.steps {
		if st.redactedSeq != 0 {
			c.forceDraft("%s (%s at seq %d) has a secret value replaced by %s in its selector or predicate; "+
				"replace it with a non-secret selector or value", st.id, st.op, st.redactedSeq, redact.Replacement)
		}
	}
	if len(c.steps) == 0 {
		return Output{}, errcode.New(errcode.InvalidInput, "the journal has no runnable steps")
	}
	hasAssert := slices.ContainsFunc(c.steps, func(s step) bool { return s.op == action.OpAssert })
	if !hasAssert {
		c.draft = true
		c.warn("no assertion step survived; add one before validating")
	}

	status := testspec.StatusValidated
	if c.draft {
		status = testspec.StatusDraft
	}
	data, err := c.render(status)
	if err != nil {
		return Output{}, err
	}
	if _, perr := testspec.Parse(data, "journal export"); perr != nil {
		if status == testspec.StatusDraft {
			return Output{}, perr
		}
		status = testspec.StatusDraft
		c.warn("static validation failed: %s", errText(perr))
		if data, err = c.render(status); err != nil {
			return Output{}, err
		}
		if _, perr = testspec.Parse(data, "journal export"); perr != nil {
			return Output{}, perr
		}
	}
	res := Output{YAML: data, Status: status}
	if o.TypeScript {
		if res.TypeScript, err = c.renderTypeScript(status); err != nil {
			return Output{}, err
		}
	}
	res.Warnings = append([]string{}, c.warnings...)
	return res, nil
}

func errText(err error) string {
	if e, ok := errcode.As(err); ok {
		return e.Message
	}
	return err.Error()
}

func (c *compiler) entry(e *Entry) error {
	if e.Kind == KindSessionStart && e.RedactedSecret {
		c.forceDraft("session start at seq %d has a secret value replaced by %s", e.Seq, redact.Replacement)
	}
	switch e.Kind {
	case KindAction, KindWait, KindAssert:
	default:
		return nil
	}
	mutation := e.Kind == KindAction
	if e.Outcome != OutcomeConfirmed {
		switch {
		case e.Outcome == OutcomeNotStarted:
			c.warn("omitted not_started %s at seq %d", e.Kind, e.Seq)
			return nil
		case !mutation:
			c.warn("omitted failed %s at seq %d", e.Kind, e.Seq)
			return nil
		default:
			c.forceDraft("mutation at seq %d had outcome %s; review it", e.Seq, e.Outcome)
		}
	}
	if e.Action == nil {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("journal entry %d has no action", e.Seq))
	}
	st, err := c.build(e)
	if err != nil {
		return err
	}
	if e.RedactedSecret {
		st.redactedSeq = e.Seq
	}
	c.steps = append(c.steps, st)
	return nil
}

func (c *compiler) build(e *Entry) (step, error) {
	a := *e.Action
	if e.Op != "" {
		a.Op = e.Op
	}
	st := step{id: fmt.Sprintf("step-%03d", len(c.steps)+1), op: a.Op}
	b := body{
		Replace: a.Replace, InputMode: a.InputMode, DurationMs: a.DurationMs, Distance: a.Distance,
		Direction: a.Direction, ForwardSwipe: a.ForwardSwipe, Key: a.Key, Repeat: a.Repeat, AppID: a.AppID,
		TimeoutMs: a.TimeoutMs, PollMs: a.PollMs, StableForMs: a.StableForMs,
		URL: escapeVars(a.URL), Chars: a.Chars, Permissions: a.Permissions, ClearState: a.ClearState,
	}
	if len(a.Arguments) > 0 {
		b.Arguments = make(map[string]any, len(a.Arguments))
		for _, k := range action.ArgKeys(a.Arguments) {
			v := a.Arguments[k]
			switch {
			case v.SecretEnv != "":
				if c.o.AllowedSecretEnv != nil && !slices.Contains(c.o.AllowedSecretEnv, v.SecretEnv) {
					c.forceDraft("secretEnv %s at seq %d is not in allowedSecretEnv", v.SecretEnv, e.Seq)
				}
				b.Arguments[k] = map[string]string{"secret": c.secretName(v.SecretEnv)}
			case v.String != nil:
				b.Arguments[k] = escapeVars(*v.String)
			case v.Int != nil:
				b.Arguments[k] = *v.Int
			case v.Bool != nil:
				b.Arguments[k] = *v.Bool
			}
		}
	}
	if a.Op == action.OpAddMedia {
		// The files are host paths of the MCP session: keep only base names and ask for a copy next to the test.
		names := make([]string, 0, len(a.Files))
		for _, f := range a.Files {
			names = append(names, escapeVars(filepath.Base(filepath.ToSlash(f))))
		}
		b.Files = names
		c.forceDraft("add_media at seq %d: copy %s next to the test file", e.Seq, strings.Join(names, ", "))
	}
	if a.Predicate != nil {
		p := escapePredicate(*a.Predicate)
		b.Predicate = &p
	}
	if a.Target != nil {
		t, err := c.target(e, a)
		if err != nil {
			return step{}, err
		}
		b.Target = t
		if e.Subject != nil {
			fp := e.Subject.Fingerprint
			st.fp = &fp
		}
	}
	if a.Op == action.OpFill {
		switch {
		case e.UnresolvedSecret:
			c.unres++
			name := fmt.Sprintf("unresolved_%d", c.unres)
			c.declare(name, fmt.Sprintf("FAHIS_UNRESOLVED_%d", c.unres))
			b.Secret = name
			c.forceDraft("fill at seq %d needs a secret reference", e.Seq)
		case a.SecretEnv != "":
			if c.o.AllowedSecretEnv != nil && !slices.Contains(c.o.AllowedSecretEnv, a.SecretEnv) {
				c.forceDraft("secretEnv %s at seq %d is not in allowedSecretEnv", a.SecretEnv, e.Seq)
			}
			b.Secret = c.secretName(a.SecretEnv)
		case a.Text != nil:
			t := escapeVars(*a.Text)
			b.Text = &t
		default:
			return step{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("journal entry %d: fill has neither text nor a secret", e.Seq))
		}
	}
	if a.Op == action.OpWait {
		raw, _ := json.Marshal(b)
		st.key = string(raw)
	}
	st.body = b
	return st, nil
}

func (c *compiler) declare(name, env string) {
	c.secrets = append(c.secrets, name, env)
}

// secretName declares the secret for env once: the lower-cased name, numbered when another variable took it.
func (c *compiler) secretName(env string) string {
	if n, ok := c.envName[env]; ok {
		return n
	}
	base := strings.ToLower(env)
	name, i := base, 1
	for slices.Contains(c.declared(), name) {
		i++
		name = fmt.Sprintf("%s_%d", base, i)
	}
	c.envName[env] = name
	c.declare(name, env)
	return name
}

func (c *compiler) declared() []string {
	var out []string
	for i := 0; i < len(c.secrets); i += 2 {
		out = append(out, c.secrets[i])
	}
	return out
}

// target builds the persistent selector of an action step from the entry's evidence.
func (c *compiler) target(e *Entry, a action.Action) (*action.Target, error) {
	ev := e.Subject
	if ev == nil {
		if a.Target.Selector != nil {
			c.forceDraft("no unique persistent selector at seq %d", e.Seq)
			s := escapeSelector(*a.Target.Selector)
			return &action.Target{Selector: &s}, nil
		}
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("journal entry %d targets a ref but records no evidence", e.Seq))
	}
	profile := arabic.Profile("")
	if ev.Match != "" && ev.Match != string(arabic.Default) {
		profile = arabic.Profile(ev.Match)
	}
	var s selector.Selector
	switch ev.UniqueBy {
	case "accessibilityId":
		s.AccessibilityID = ev.AccessibilityID
	case "resourceId":
		s.ResourceID = ev.ResourceID
	case "role+name":
		s.Role, s.Name = ev.Role, &selector.TextMatch{Value: escapeVars(ev.Name), Match: profile}
	case "role":
		s.Role = ev.Role
	case "role+within":
		if ev.Within == nil {
			c.fieldDraft(&s, e, ev, profile)
			break
		}
		w := copyAtom(*ev.Within)
		w.AccessibilityID, w.ResourceID = escapeVars(w.AccessibilityID), escapeVars(w.ResourceID)
		s.Role, s.Within = ev.Role, &w
	case "role+text":
		if ev.Role != string(distiller.RoleInput) {
			s.Role, s.Text = ev.Role, &selector.TextMatch{Value: escapeVars(ev.Text), Match: profile}
			break
		}
		c.fieldDraft(&s, e, ev, profile)
	default:
		if ev.Role == string(distiller.RoleInput) {
			c.fieldDraft(&s, e, ev, profile)
			break
		}
		c.forceDraft("no unique persistent selector at seq %d", e.Seq)
		s.Role = ev.Role
		switch {
		case ev.Text != "":
			s.Text = &selector.TextMatch{Value: escapeVars(ev.Text), Match: profile}
		case ev.Name != "":
			s.Name = &selector.TextMatch{Value: escapeVars(ev.Name), Match: profile}
		case ev.AccessibilityID != "":
			s.AccessibilityID = ev.AccessibilityID
		case ev.ResourceID != "":
			s.ResourceID = ev.ResourceID
		}
	}
	if s.Role == "" && s.AccessibilityID == "" && s.ResourceID == "" && s.Text == nil && s.Name == nil {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("journal entry %d records no usable evidence", e.Seq))
	}
	return &action.Target{Selector: &s}, nil
}

// fieldDraft sets the draft selector of an input field: its role, with its name when that is a label of its own, else
// an id. The field's text is never used: it changes with what is typed.
func (c *compiler) fieldDraft(s *selector.Selector, e *Entry, ev *Evidence, profile arabic.Profile) {
	c.forceDraft("no stable selector for the field at seq %d: it has no unique id, name or place, and its text is not used because it changes; give the field an id, or write the selector by hand", e.Seq)
	s.Role = ev.Role
	switch {
	case ev.Name != "" && nameIsNotText(*ev):
		s.Name = &selector.TextMatch{Value: escapeVars(ev.Name), Match: profile}
	case ev.AccessibilityID != "":
		s.AccessibilityID = ev.AccessibilityID
	case ev.ResourceID != "":
		s.ResourceID = ev.ResourceID
	}
}

// compact collapses consecutive waits with the same body but the timeout, keeping the longest one.
func (c *compiler) compact() {
	var out []step
	for _, st := range c.steps {
		if n := len(out); n > 0 && st.key != "" && out[n-1].key != "" {
			prev := &out[n-1]
			if sameWait(prev.body, st.body) {
				if timeoutOf(st.body) > timeoutOf(prev.body) {
					prev.body.TimeoutMs = st.body.TimeoutMs
				}
				if prev.redactedSeq == 0 {
					prev.redactedSeq = st.redactedSeq
				}
				continue
			}
		}
		out = append(out, st)
	}
	for i := range out {
		out[i].id = fmt.Sprintf("step-%03d", i+1)
	}
	c.steps = out
}

func timeoutOf(b body) int {
	if b.TimeoutMs == nil {
		return testspec.DefaultWaitTimeoutMs
	}
	return *b.TimeoutMs
}

func sameWait(a, b body) bool {
	a.TimeoutMs, b.TimeoutMs = nil, nil
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func (c *compiler) render(status testspec.Status) ([]byte, error) {
	root, err := c.root(status)
	if err != nil {
		return nil, err
	}
	out, err := encodeYAML(root)
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "test could not be encoded", err)
	}
	return out, nil
}

// root builds the test as a YAML node tree; the YAML and the TypeScript export both print it.
func (c *compiler) root(status testspec.Status) (*yaml.Node, error) {
	plat := string(c.o.Platform)
	root := mapping(
		keyNode("schemaVersion"), intNode("1"),
		keyNode("name"), strNode(c.o.Name),
		keyNode("status"), strNode(string(status)),
		keyNode("platforms"), seqFlow(strNode(plat)),
		keyNode("app"), mapping(keyNode(plat), strNode(c.o.AppID)),
	)
	if len(c.secrets) > 0 {
		sec := mapping()
		for i := 0; i < len(c.secrets); i += 2 {
			sec.Content = append(sec.Content, keyNode(c.secrets[i]), strNode(c.secrets[i+1]))
		}
		root.Content = append(root.Content, keyNode("secrets"), sec)
	}
	root.Content = append(root.Content,
		keyNode("setup"), mapping(keyNode("reset"), strNode(testspec.ResetNone), keyNode("launch"), boolNode(true)))

	steps := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	fps := mapping()
	for _, st := range c.steps {
		bn, err := jsonOf(st.body)
		if err != nil {
			return nil, errcode.Wrap(errcode.DriverError, "step could not be encoded", err)
		}
		steps.Content = append(steps.Content, mapping(keyNode("id"), strNode(st.id), keyNode(st.op), bn))
		if st.fp != nil {
			fn, err := jsonOf(st.fp)
			if err != nil {
				return nil, errcode.Wrap(errcode.DriverError, "fingerprint could not be encoded", err)
			}
			fps.Content = append(fps.Content, keyNode(st.id), fn)
		}
	}
	root.Content = append(root.Content, keyNode("steps"), steps)
	if len(fps.Content) > 0 {
		root.Content = append(root.Content, keyNode("fingerprints"), fps)
	}
	return root, nil
}

// escapeVars protects a literal ${ so replay does not expand it as a variable.
func escapeVars(s string) string { return strings.ReplaceAll(s, "${", "$${") }

func escapeMatch(m *selector.TextMatch) *selector.TextMatch {
	if m == nil {
		return nil
	}
	switch {
	case m.Regex != "":
		return selector.RegexText(escapeVars(m.Regex), m.Match)
	case m.Contains != "":
		return selector.ContainsText(escapeVars(m.Contains), m.Match)
	}
	return selector.Equals(escapeVars(m.Value), m.Match)
}

func escapeStrPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := escapeVars(*s)
	return &v
}

func escapeAtom(a selector.Atom) selector.Atom {
	a.ResourceID, a.ResourceIDRegex = escapeVars(a.ResourceID), escapeVars(a.ResourceIDRegex)
	a.AccessibilityID, a.AccessibilityIDRegex = escapeVars(a.AccessibilityID), escapeVars(a.AccessibilityIDRegex)
	a.Text, a.Name = escapeMatch(a.Text), escapeMatch(a.Name)
	return a
}

func escapeSelector(s selector.Selector) selector.Selector {
	s.Atom = escapeAtom(s.Atom)
	if s.Within != nil {
		w := escapeAtom(*s.Within)
		s.Within = &w
	}
	return s
}

func escapePredicate(p assertion.Predicate) assertion.Predicate {
	p.Selector = escapeSelector(p.Selector)
	p.Contains, p.Regex = escapeStrPtr(p.Contains), escapeStrPtr(p.Regex)
	if p.Except != nil {
		ex := make([]selector.TextMatch, len(p.Except))
		for i := range p.Except {
			ex[i] = *escapeMatch(&p.Except[i])
		}
		p.Except = ex
	}
	if p.Other != nil {
		o := escapeSelector(*p.Other)
		p.Other = &o
	}
	if p.Expected != nil && p.Expected.Str != nil {
		s := escapeVars(*p.Expected.Str)
		p.Expected = &assertion.Expected{Str: &s}
	}
	return p
}
