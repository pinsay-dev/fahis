package ecr

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// Options chooses what Compile writes. The zero value is the default of each field.
type Options struct {
	Platforms  []string // "android", "ios"; nil = the trace's persona.context.platform, else both
	AppAndroid string   // "" = the trace's launchApp appId
	AppIOS     string
	Match      string // "" = ar for an Arabic persona locale, else exact
	Locale     string // "" = no setup.locale
}

// MapSchema is the schema name of the map file.
const MapSchema = "fahis.ecr.map/1"

// SourceRange is the lines of the compiled file that one ECR step produced.
type SourceRange struct {
	StepID    string `json:"stepId"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
}

// StepRef ties one compiled Fahis step to the ECR step (and oracle) it came from.
type StepRef struct {
	FahisStepID string `json:"fahisStepId"`
	ECRStepID   string `json:"ecrStepId"`
	OracleID    string `json:"oracleId,omitempty"`
	Kind        string `json:"kind"`               // action | checkpoint | invariant
	Observed    string `json:"observed,omitempty"` // held | failed, oracles only
}

// Diagnostic says what the compiler changed or dropped without refusing.
type Diagnostic struct {
	StepID  string `json:"stepId"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Map is the map file written beside the compiled test.
type Map struct {
	Schema      string        `json:"schema"`
	Trace       string        `json:"trace"`
	TraceHash   string        `json:"traceHash"`
	Target      string        `json:"target"`
	Path        string        `json:"path"`
	SourceMap   []SourceRange `json:"sourceMap"`
	Steps       []StepRef     `json:"steps"`
	Diagnostics []Diagnostic  `json:"diagnostics"`
}

// Artifact is what Compile writes: the test, its map and their names.
type Artifact struct {
	Name      string // trace id with every char outside [A-Za-z0-9._-] replaced by "-"
	YAML      []byte
	Map       Map
	MapJSON   []byte
	Oracles   int  // checkpoints and invariants in the trace, each counted once
	HasOracle bool // false: the test is a draft and Fahis does not replay it
}

const (
	kindAction     = "action"
	kindCheckpoint = "checkpoint"
	kindInvariant  = "invariant"

	noOracleLine = "# No oracle: Fahis replays only a test that checks something. Add checkpoints to the trace."
	knownBugLine = "# Known bug: this check was false when the trace was recorded. It fails until the bug is fixed."
)

var (
	nameRE     = regexp.MustCompile(`[^A-Za-z0-9._-]`)
	matchModes = map[string]bool{"ar": true, "exact": true, "nfc": true, "ar-search": true, "ar-legacy": true}
	keyMap     = map[string]string{"Enter": "enter", "Backspace": "backspace", "Home": "home", "Back": "back", "Tab": "tab"}
	opposite   = map[string]string{"UP": "down", "DOWN": "up", "LEFT": "right", "RIGHT": "left"}
)

// variant is one way of writing a selector: "" for both platforms, or the one platform it is written for.
type variant struct {
	platform string
	lines    []string // selector fields, no indent
}

type compiler struct {
	t         *Trace
	match     string
	platforms []string
	split     bool
	secret    map[string]bool
	width     int
	lines     []string
	m         Map
}

// Compile turns a trace into a Fahis test and its map. The bytes are a pure function of the trace and the
// options. A trace Fahis cannot replay faithfully is refused (INVALID_INPUT) and nothing is written.
func Compile(t *Trace, o Options) (*Artifact, error) {
	c := &compiler{t: t, secret: map[string]bool{}}
	if err := c.resolve(o); err != nil {
		return nil, err
	}
	hash := Hash(t)
	name := nameRE.ReplaceAllString(t.ID, "-")
	hasOracle := len(t.Invariants) > 0
	oracles := len(t.Invariants)
	for _, s := range t.Steps {
		if len(s.Checkpoints) > 0 {
			hasOracle = true
		}
		oracles += len(s.Checkpoints)
	}
	c.m = Map{
		Schema: MapSchema, Trace: t.ID, TraceHash: "sha256:" + hash, Target: "fahis",
		Path: name + ".fahis.yaml", SourceMap: []SourceRange{}, Steps: []StepRef{}, Diagnostics: []Diagnostic{},
	}
	c.width = max(2, len(strconv.Itoa(len(t.Steps))))

	appAndroid, appIOS := o.AppAndroid, o.AppIOS
	first := t.Steps[0].Action.AppID
	if appAndroid == "" {
		appAndroid = first
	}
	if appIOS == "" {
		appIOS = first
	}

	c.header(hash, hasOracle)
	c.line("schemaVersion: 1")
	c.line("name: " + q(oneLine(t.Persona.ID+": "+t.Persona.Goal)))
	if hasOracle {
		c.line("status: validated")
	} else {
		c.line("status: draft")
	}
	c.line(`tags: ["ecr"]`)
	c.line("platforms: " + c.platformList(c.platforms))
	c.line("app:")
	for _, p := range c.platforms {
		if p == "android" {
			c.line("  android: " + q(appAndroid))
		} else {
			c.line("  ios: " + q(appIOS))
		}
	}
	c.paramBlocks()
	c.line("defaults:")
	c.line("  match: " + q(c.match))
	c.line("setup:")
	c.line(`  reset: "none"`)
	c.line("  launch: false")
	if o.Locale != "" {
		c.line("  locale: " + q(o.Locale))
	}
	c.line("steps:")

	for i := range t.Steps {
		if err := c.step(i); err != nil {
			return nil, err
		}
	}

	art := &Artifact{Name: name, Oracles: oracles, HasOracle: hasOracle}
	art.YAML = []byte(strings.Join(c.lines, "\n") + "\n")
	art.Map = c.m
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c.m); err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "cannot write the map file", err)
	}
	art.MapJSON = buf.Bytes()

	parsed, err := testspec.Parse(art.YAML, art.Map.Path)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, c.prefix()+"compiled test does not validate: "+messageOf(err), err)
	}
	if hasOracle {
		if issues := parsed.Validate(true); len(issues) > 0 {
			return nil, errcode.New(errcode.InvalidInput, c.prefix()+"compiled test does not validate: "+issues[0].String())
		}
	}
	return art, nil
}

func messageOf(err error) string {
	if e, ok := errcode.As(err); ok {
		return e.Message
	}
	return err.Error()
}

func (c *compiler) resolve(o Options) error {
	t := c.t
	plats := o.Platforms
	if plats == nil {
		var ctx struct {
			Platform string `json:"platform"`
		}
		if len(t.Persona.Context) > 0 {
			_ = json.Unmarshal(t.Persona.Context, &ctx)
		}
		if ctx.Platform == "android" || ctx.Platform == "ios" {
			plats = []string{ctx.Platform}
		} else {
			plats = []string{"android", "ios"}
		}
	}
	want := map[string]bool{}
	for _, p := range plats {
		if p != "android" && p != "ios" {
			return c.invalid("options: platform %q is not android or ios; use --platform android or --platform ios", p)
		}
		want[p] = true
	}
	if len(want) == 0 {
		return c.invalid("options: no platform given; use --platform android or --platform ios")
	}
	for _, p := range []string{"android", "ios"} {
		if want[p] {
			c.platforms = append(c.platforms, p)
		}
	}
	c.split = len(c.platforms) == 2

	c.match = o.Match
	if c.match == "" {
		c.match = "exact"
		if l := t.Persona.Locale; l != nil && (*l == "ar" || strings.HasPrefix(*l, "ar-")) {
			c.match = "ar"
		}
	}
	if !matchModes[c.match] {
		return c.invalid("options: match %q is not ar, exact, nfc, ar-search or ar-legacy; pick one of them", c.match)
	}
	for _, p := range t.Params {
		c.secret[p.Name] = p.Secret
	}
	return nil
}

func (c *compiler) prefix() string {
	if c.t.File == "" {
		return ""
	}
	return c.t.File + ": "
}

func (c *compiler) invalid(format string, args ...any) error {
	return errcode.New(errcode.InvalidInput, c.prefix()+fmt.Sprintf(format, args...))
}

// refuse builds the message "<file>: <loc>: <field> <value>: <why>; <what to do>".
func (c *compiler) refuse(loc, field, why, todo string) error {
	return errcode.New(errcode.InvalidInput, c.prefix()+loc+": "+field+": "+why+"; "+todo)
}

func (c *compiler) line(s string) { c.lines = append(c.lines, s) }

func (c *compiler) header(hash string, hasOracle bool) {
	c.line("# Compiled by Fahis from an Explore-Compile-Replay trace: https://github.com/pierridotite/explore-compile-replay")
	c.line("# Trace: " + oneLine(c.t.ID))
	c.line("# Trace hash: sha256:" + hash)
	c.line("# Do not edit by hand. Change the trace and compile again.")
	c.line("# Replay: fahis ecr replay <trace file> --target <target>")
	if !hasOracle {
		c.line(noOracleLine)
	}
}

func (c *compiler) platformList(list []string) string {
	parts := make([]string, len(list))
	for i, p := range list {
		parts[i] = q(p)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func (c *compiler) paramBlocks() {
	var vars, secrets []string
	for _, p := range c.t.Params {
		if p.Secret {
			secrets = append(secrets, p.Name)
		} else {
			vars = append(vars, p.Name)
		}
	}
	sort.Strings(vars)
	sort.Strings(secrets)
	if len(vars) > 0 {
		c.line("variables:")
		for _, n := range vars {
			c.line("  " + q(n) + `: ""`)
		}
	}
	if len(secrets) > 0 {
		c.line("secrets:")
		for _, n := range secrets {
			c.line("  " + q(n) + ": " + q("ECR_PARAM_"+n))
		}
	}
}

// ---- quoting ----

// q writes s as a JSON string, which YAML reads as a double-quoted scalar: no HTML escaping, so Arabic and
// "<", ">", "&" stay as they are.
func q(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

// lit quotes literal trace text for a field Fahis expands: a "${" in it is written "$${", which reads as "${".
func lit(s string) string { return q(strings.ReplaceAll(s, "${", "$${")) }

func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// ---- steps ----

func (c *compiler) stepNum(i int) string { return "s" + fmt.Sprintf("%0*d", c.width, i+1) }

func (c *compiler) step(i int) error {
	s := c.t.Steps[i]
	base := c.stepNum(i)
	where := "step " + s.ID
	start := len(c.lines) + 1
	comment := "  # ECR step " + oneLine(s.ID)
	if s.Intent != nil {
		comment += ": " + oneLine(*s.Intent)
	}
	c.line(comment)
	if err := c.action(i, base, where); err != nil {
		return err
	}
	for k, o := range s.Checkpoints {
		if err := c.oracle(o, fmt.Sprintf("%s-c%d", base, k+1), s.ID, kindCheckpoint, where+": oracle "+o.ID); err != nil {
			return err
		}
	}
	for k, o := range c.t.Invariants {
		if err := c.oracle(o, fmt.Sprintf("%s-i%d", base, k+1), s.ID, kindInvariant, "invariant "+o.ID); err != nil {
			return err
		}
	}
	c.m.SourceMap = append(c.m.SourceMap, SourceRange{StepID: s.ID, StartLine: start, EndLine: len(c.lines)})
	return nil
}

// emit writes one compiled step. body holds the action key and what is under it, indented from column 4.
func (c *compiler) emit(id, desc, platform string, ref StepRef, body []string) {
	ref.FahisStepID = id
	c.m.Steps = append(c.m.Steps, ref)
	c.line("  - id: " + q(id))
	c.line("    description: " + q(desc))
	if platform != "" {
		c.line("    platforms: " + c.platformList([]string{platform}))
	}
	c.lines = append(c.lines, body...)
}

func indent(n int, lines []string) []string {
	out := make([]string, len(lines))
	pad := strings.Repeat(" ", n)
	for i, l := range lines {
		out[i] = pad + l
	}
	return out
}

// target resolves an ECR target to its selector variants.
func (c *compiler) target(tg *Target, where, field string) ([]variant, error) {
	if tg.Point != "" {
		return nil, c.refuse(where, field+".point "+q(tg.Point), "Fahis does not tap coordinates", "give the element a name or an id")
	}
	if tg.Index != nil {
		return nil, c.refuse(where, field+".index "+strconv.Itoa(*tg.Index), "Fahis never picks the n-th of several matches", "give the element a name or an id that is unique on the screen")
	}
	if tg.Text != nil {
		v, err := c.labelValue(*tg.Text, where, field+".text")
		if err != nil {
			return nil, err
		}
		return []variant{{lines: []string{"label:", "  value: " + v}}}, nil
	}
	id := tg.ID
	android := func() variant {
		if strings.Contains(id, ":id/") {
			return variant{platform: "android", lines: []string{"resourceId: " + lit(id)}}
		}
		return variant{platform: "android", lines: []string{"resourceIdRegex: " + q("(?:[A-Za-z0-9._]+:id/)?"+regexp.QuoteMeta(id))}}
	}
	ios := variant{platform: "ios", lines: []string{"accessibilityId: " + lit(id)}}
	switch {
	case c.split:
		return []variant{android(), ios}, nil
	case c.platforms[0] == "android":
		v := android()
		v.platform = ""
		return []variant{v}, nil
	default:
		ios.platform = ""
		return []variant{ios}, nil
	}
}

func (c *compiler) labelValue(tx Text, where, field string) (string, error) {
	if tx.IsParam() {
		if c.secret[tx.Param] {
			return "", c.refuse(where, field+" {param: "+tx.Param+"}", "a secret cannot be matched on screen", "match the text the app shows, not the secret")
		}
		return q("${" + tx.Param + "}"), nil
	}
	return lit(tx.Value), nil
}

func suffixID(base, platform string) string {
	if platform == "" {
		return base
	}
	return base + "-" + platform
}

// selectorTarget writes the target of a step action: the selector fields sit at column 10.
func selectorTarget(sel []string) []string {
	out := []string{"      target:", "        selector:"}
	return append(out, indent(10, sel)...)
}

func (c *compiler) action(i int, base, where string) error {
	s := c.t.Steps[i]
	a := s.Action
	desc := "ECR step " + s.ID
	ref := StepRef{ECRStepID: s.ID, Kind: kindAction}
	switch a.Kind {
	case "launchApp":
		if first := c.t.Steps[0].Action.AppID; a.AppID != first {
			return c.refuse(where, "action.appId "+q(a.AppID), "Fahis replays one app per test", fmt.Sprintf("the first launchApp names %s; use one app id in the whole trace", q(first)))
		}
		c.emit(base+"-terminate", desc, "", ref, []string{"    terminate:", `      appId: "$app"`})
		body := []string{"    launch:", `      appId: "$app"`}
		if a.ClearState != nil && *a.ClearState {
			body = append(body, "      clearState: true")
		}
		c.emit(base, desc, "", ref, body)
	case "tapOn", "longPressOn":
		vs, err := c.target(a.Target, where, "target")
		if err != nil {
			return err
		}
		if a.At != nil {
			if a.Kind == "tapOn" && i+1 < len(c.t.Steps) && c.t.Steps[i+1].Action.Kind == "eraseText" {
				if x, _ := splitPercent(*a.At); x < 90 {
					return c.refuse(where, "at "+q(*a.At), "erase_text deletes from the end of the field, so a cursor placed inside the text cannot be replayed", "tap the field at its trailing end (x of 90% or more) before eraseText, or tap the element itself")
				}
				c.m.Diagnostics = append(c.m.Diagnostics, Diagnostic{StepID: s.ID, Code: "tap_offset_dropped_before_erase",
					Message: fmt.Sprintf("tapOn at %s (the trailing end of the field) was written as a tap on the element: erase_text deletes from the end of the field", *a.At)})
			} else {
				todo := "tap the element itself; an offset is only accepted on a tapOn right before eraseText"
				if a.Kind == "longPressOn" {
					todo = "long-press the element itself, without an offset"
				}
				return c.refuse(where, "at "+q(*a.At), "Fahis does not tap at an offset inside an element", todo)
			}
		}
		op := "tap"
		if a.Kind == "longPressOn" {
			op = "long_press"
		}
		c.perVariant(base, desc, ref, vs, func(sel []string) []string {
			return append([]string{"    " + op + ":"}, selectorTarget(sel)...)
		})
	case "inputText", "eraseText":
		vs, err := c.bound(i, where)
		if err != nil {
			return err
		}
		var extra []string
		op := "fill"
		if a.Kind == "inputText" {
			switch {
			case a.Text.IsParam() && c.secret[a.Text.Param]:
				extra = []string{"      secret: " + q(a.Text.Param)}
			case a.Text.IsParam():
				extra = []string{"      text: " + q("${"+a.Text.Param+"}")}
			default:
				extra = []string{"      text: " + lit(a.Text.Value)}
			}
			extra = append(extra, "      replace: false")
		} else {
			op = "erase_text"
			if a.Characters != nil {
				extra = []string{"      chars: " + strconv.Itoa(*a.Characters)}
			}
		}
		c.perVariant(base, desc, ref, vs, func(sel []string) []string {
			return append(append([]string{"    " + op + ":"}, selectorTarget(sel)...), extra...)
		})
	case "pressKey":
		key, ok := keyMap[a.Key]
		if !ok {
			return c.refuse(where, "key "+q(a.Key), "ECR key "+a.Key+" has no Fahis key", "remove the step, or use Enter, Backspace, Home, Back or Tab")
		}
		if a.Key == "Back" && contains(c.platforms, "ios") {
			return c.refuse(where, "key "+q(a.Key), "Back has no iOS equivalent", "compile with --platform android")
		}
		c.emit(base, desc, "", ref, []string{"    press_key:", "      key: " + q(key)})
	case "swipe":
		body := []string{"    swipe:", "      direction: " + q(strings.ToLower(a.Direction))}
		if a.From != nil && a.To != nil {
			body = append(body, "      distance: "+swipeDistance(a.Direction, *a.From, *a.To))
			c.m.Diagnostics = append(c.m.Diagnostics, Diagnostic{StepID: s.ID, Code: "swipe_start_not_kept",
				Message: fmt.Sprintf("swipe from %s to %s was written as a %s swipe of that length: Fahis swipes from the middle of the screen", *a.From, *a.To, strings.ToLower(a.Direction))})
		}
		c.emit(base, desc, "", ref, body)
	case "scrollUntilVisible":
		vs, err := c.target(a.Target, where, "target")
		if err != nil {
			return err
		}
		dir := "up"
		if a.Direction != "" {
			dir = opposite[a.Direction]
		}
		c.perVariant(base, desc, ref, vs, func(sel []string) []string {
			body := []string{"    swipe:", "      direction: " + q(dir), "      until:", "        selector:"}
			return append(body, indent(10, sel)...)
		})
	case "hideKeyboard":
		c.emit(base, desc, "", ref, []string{"    hide_keyboard: {}"})
	default:
		return c.refuse(where, "action.kind "+q(a.Kind), "Fahis has no such action", "use the ECR mobile vocabulary")
	}
	return nil
}

func (c *compiler) perVariant(base, desc string, ref StepRef, vs []variant, body func(sel []string) []string) {
	for _, v := range vs {
		c.emit(suffixID(base, v.platform), desc, v.platform, ref, body(v.lines))
	}
}

// bound finds the field a typed or erased text goes to: the nearest earlier tapOn or longPressOn, past other
// inputText, eraseText and hideKeyboard steps. A field found by its text is refused once an edit came before,
// because the edit changed the text the selector looks for.
func (c *compiler) bound(i int, where string) ([]variant, error) {
	kind := c.t.Steps[i].Action.Kind
	edited := false
	for j := i - 1; j >= 0; j-- {
		a := c.t.Steps[j].Action
		switch a.Kind {
		case "hideKeyboard":
			continue
		case "inputText", "eraseText":
			edited = true
			continue
		case "tapOn", "longPressOn":
			if edited && a.Target != nil && a.Target.Text != nil {
				return nil, c.refuse(where, "action.kind "+q(kind), "step "+c.t.Steps[j].ID+" finds the field by its text, which an earlier edit changed", "give the field an id in the trace (resource id or accessibility id)")
			}
			return c.target(a.Target, "step "+c.t.Steps[j].ID, "target")
		}
		break
	}
	return nil, c.refuse(where, "action.kind "+q(kind), kind+" needs a tapOn on the field before it", "add a tapOn on the field right before it")
}

func swipeDistance(direction, from, to string) string {
	x1, y1 := splitPercent(from)
	x2, y2 := splitPercent(to)
	d := float64(y2 - y1)
	if direction == "LEFT" || direction == "RIGHT" {
		d = float64(x2 - x1)
	}
	d = math.Min(0.9, math.Max(0.1, math.Abs(d)/100))
	return strconv.FormatFloat(math.Round(d*100)/100, 'f', -1, 64)
}

func (c *compiler) oracle(o Oracle, base, ecrStep, kind, where string) error {
	if o.Check.Target == nil {
		return c.refuse(where, "check", "has no target", "give the check a target")
	}
	vs, err := c.target(o.Check.Target, where, "check.target")
	if err != nil {
		return err
	}
	predKind := "exists"
	if o.Check.Kind == "notVisible" {
		predKind = "absent"
	}
	c.line("  # ECR oracle " + oneLine(o.ID))
	if o.Observed != nil && *o.Observed == "failed" {
		c.line(knownBugLine)
	}
	desc := "ECR oracle " + o.ID
	observed := ""
	if o.Observed != nil {
		observed = *o.Observed
	}
	// A split oracle is written per platform: wait then assert for android, then for ios.
	for _, v := range vs {
		id := suffixID(base, v.platform)
		for _, op := range []string{"wait", "assert"} {
			sid := id
			if op == "wait" {
				sid += "-wait"
			}
			body := []string{"    " + op + ":", "      predicate:", "        kind: " + q(predKind), "        selector:"}
			body = append(body, indent(10, v.lines)...)
			body = append(body, "          state:", "            visible: true")
			c.emit(sid, desc, v.platform, StepRef{ECRStepID: ecrStep, OracleID: o.ID, Kind: kind, Observed: observed}, body)
		}
	}
	return nil
}
