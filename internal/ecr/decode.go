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
	"time"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// MaxTraceBytes bounds the size of a trace file.
const MaxTraceBytes = 8 << 20

const maxSafeInteger = 9007199254740991

var (
	appIDRE   = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	paramRE   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	percentRE = regexp.MustCompile(`^(100|\d{1,2})%,(100|\d{1,2})%$`)
)

var pressKeys = map[string]bool{
	"Enter": true, "Backspace": true, "Home": true, "Back": true, "Tab": true, "Escape": true,
	"Power": true, "Lock": true, "Volume Up": true, "Volume Down": true,
}

var directions = map[string]bool{"UP": true, "DOWN": true, "LEFT": true, "RIGHT": true}

// actionFields lists, per action kind, the fields the mobile vocabulary allows (kind included).
var actionFields = map[string][]string{
	"launchApp":          {"kind", "appId", "clearState"},
	"tapOn":              {"kind", "target", "at"},
	"longPressOn":        {"kind", "target", "at"},
	"inputText":          {"kind", "text"},
	"eraseText":          {"kind", "characters"},
	"pressKey":           {"kind", "key"},
	"swipe":              {"kind", "direction", "from", "to"},
	"scrollUntilVisible": {"kind", "target", "direction"},
	"hideKeyboard":       {"kind"},
}

var checkFields = map[string][]string{
	"visible":    {"kind", "target"},
	"notVisible": {"kind", "target"},
}

type object = map[string]json.RawMessage

type decoder struct {
	file      string
	params    map[string]bool
	oracleIDs map[string]bool
}

// Decode reads and validates an ecr.trace/0 trace. Every refusal is INVALID_INPUT and names file, and the
// step or oracle it concerns.
func Decode(data []byte, file string) (*Trace, error) {
	d := &decoder{file: file, params: map[string]bool{}, oracleIDs: map[string]bool{}}
	if len(data) > MaxTraceBytes {
		return nil, d.fail("", "trace exceeds %d bytes", MaxTraceBytes)
	}
	if !utf8.Valid(data) {
		return nil, d.fail("", "trace is not valid UTF-8")
	}
	var top object
	// Duplicate members, nesting depth and malformed JSON are refused here; unknown members are ignored.
	if err := strictjson.Decode(data, &top, strictjson.Options{MaxBytes: MaxTraceBytes, AllowUnknownFields: true}); err != nil {
		if e, ok := errcode.As(err); ok {
			msg := e.Message
			if e.Cause != nil {
				msg += ": " + e.Cause.Error()
			}
			return nil, d.fail("", "%s", msg)
		}
		return nil, d.fail("", "%v", err)
	}
	if top == nil {
		return nil, d.fail("", "trace must be a JSON object")
	}
	return d.trace(top)
}

func (d *decoder) fail(loc, format string, args ...any) error {
	msg := d.file
	if loc != "" {
		if msg != "" {
			msg += ": "
		}
		msg += loc
	}
	if msg != "" {
		msg += ": "
	}
	return errcode.New(errcode.InvalidInput, msg+fmt.Sprintf(format, args...))
}

func (d *decoder) trace(top object) (*Trace, error) {
	t := &Trace{File: d.file}
	var err error
	if t.Schema, err = d.reqString(top, "", "", "schema", false); err != nil {
		return nil, err
	}
	if t.Schema != SchemaV0 {
		return nil, d.fail("", "schema must be %q (got %q)", SchemaV0, t.Schema)
	}
	if t.ID, err = d.reqString(top, "", "", "id", true); err != nil {
		return nil, err
	}
	if t.Adapter, err = d.adapter(top["adapter"]); err != nil {
		return nil, err
	}
	if t.Persona, err = d.persona(top["persona"]); err != nil {
		return nil, err
	}
	if t.Params, err = d.paramList(top["params"]); err != nil {
		return nil, err
	}
	invariants, err := d.list(top["invariants"], "", "invariants")
	if err != nil {
		return nil, err
	}
	for i, raw := range invariants {
		o, err := d.oracle(raw, true, i)
		if err != nil {
			return nil, err
		}
		t.Invariants = append(t.Invariants, o)
	}
	steps, err := d.list(top["steps"], "", "steps")
	if err != nil {
		return nil, err
	}
	if len(steps) == 0 {
		return nil, d.fail("", "steps must not be empty")
	}
	seen := map[string]bool{}
	for i, raw := range steps {
		s, err := d.step(raw, i, seen)
		if err != nil {
			return nil, err
		}
		t.Steps = append(t.Steps, s)
	}
	if first := t.Steps[0]; first.Action.Kind != "launchApp" {
		return nil, d.fail("step "+first.ID, "the first step must be launchApp (got %s)", first.Action.Kind)
	}
	if t.Evidence, err = d.optObject(top["evidence"], "", "evidence"); err != nil {
		return nil, err
	}
	if t.Provenance, err = d.provenance(top["provenance"]); err != nil {
		return nil, err
	}
	return t, nil
}

func (d *decoder) adapter(raw json.RawMessage) (Adapter, error) {
	var a Adapter
	m, err := d.reqObject(raw, "", "adapter")
	if err != nil {
		return a, err
	}
	if a.ID, err = d.reqString(m, "", "adapter.", "id", true); err != nil {
		return a, err
	}
	a.Version, err = d.optString(m, "", "adapter.", "version")
	return a, err
}

func (d *decoder) persona(raw json.RawMessage) (Persona, error) {
	var p Persona
	m, err := d.reqObject(raw, "", "persona")
	if err != nil {
		return p, err
	}
	if p.ID, err = d.reqString(m, "", "persona.", "id", true); err != nil {
		return p, err
	}
	if p.Profile, err = d.reqString(m, "", "persona.", "profile", false); err != nil {
		return p, err
	}
	if p.Goal, err = d.reqString(m, "", "persona.", "goal", false); err != nil {
		return p, err
	}
	if p.Locale, err = d.optString(m, "", "persona.", "locale"); err != nil {
		return p, err
	}
	p.Context, err = d.optObject(m["context"], "", "persona.context")
	return p, err
}

func (d *decoder) paramList(raw json.RawMessage) ([]Param, error) {
	items, err := d.list(raw, "", "params")
	if err != nil {
		return nil, err
	}
	var out []Param
	for i, item := range items {
		m, err := d.reqObject(item, "", fmt.Sprintf("params[%d]", i))
		if err != nil {
			return nil, err
		}
		var p Param
		if p.Name, err = d.reqString(m, "", fmt.Sprintf("params[%d].", i), "name", true); err != nil {
			return nil, err
		}
		if d.params[p.Name] {
			return nil, d.fail("", "duplicate param name %q", p.Name)
		}
		d.params[p.Name] = true
		if v, ok := m["secret"]; ok {
			if err := json.Unmarshal(v, &p.Secret); err != nil || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
				return nil, d.fail("", "param %q: secret must be a boolean", p.Name)
			}
		}
		if p.Description, err = d.optString(m, "", fmt.Sprintf("param %q ", p.Name), "description"); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (d *decoder) provenance(raw json.RawMessage) (Provenance, error) {
	var p Provenance
	m, err := d.reqObject(raw, "", "provenance")
	if err != nil {
		return p, err
	}
	if p.ExploredAt, err = d.reqString(m, "", "provenance.", "exploredAt", false); err != nil {
		return p, err
	}
	if _, err := time.Parse(time.RFC3339, p.ExploredAt); err != nil {
		return p, d.fail("", "provenance.exploredAt must be an RFC 3339 timestamp (got %q)", p.ExploredAt)
	}
	if p.Agent, err = d.optString(m, "", "provenance.", "agent"); err != nil {
		return p, err
	}
	p.Model, err = d.optString(m, "", "provenance.", "model")
	return p, err
}

func (d *decoder) step(raw json.RawMessage, i int, seen map[string]bool) (Step, error) {
	var s Step
	m, err := d.reqObject(raw, "", fmt.Sprintf("steps[%d]", i))
	if err != nil {
		return s, err
	}
	if s.ID, err = d.reqString(m, "", fmt.Sprintf("steps[%d].", i), "id", true); err != nil {
		return s, err
	}
	loc := "step " + s.ID
	if seen[s.ID] {
		return s, d.fail(loc, "duplicate step id")
	}
	seen[s.ID] = true
	if s.Intent, err = d.optString(m, loc, "", "intent"); err != nil {
		return s, err
	}
	actionRaw, ok := m["action"]
	if !ok {
		return s, d.fail(loc, "action is required")
	}
	if s.Action, err = d.action(actionRaw, loc); err != nil {
		return s, err
	}
	checkpoints, err := d.list(m["checkpoints"], loc, "checkpoints")
	if err != nil {
		return s, err
	}
	for k, c := range checkpoints {
		o, err := d.oracle(c, false, k)
		if err != nil {
			return s, err
		}
		s.Checkpoints = append(s.Checkpoints, o)
	}
	s.Evidence, err = d.optObject(m["evidence"], loc, "evidence")
	return s, err
}

func (d *decoder) oracle(raw json.RawMessage, invariant bool, i int) (Oracle, error) {
	var o Oracle
	kind := "checkpoint"
	if invariant {
		kind = "invariant"
	}
	m, err := d.reqObject(raw, "", fmt.Sprintf("%s #%d", kind, i+1))
	if err != nil {
		return o, err
	}
	if o.ID, err = d.reqString(m, "", fmt.Sprintf("%s #%d ", kind, i+1), "id", true); err != nil {
		return o, err
	}
	loc := "oracle " + o.ID
	if d.oracleIDs[o.ID] {
		return o, d.fail(loc, "duplicate oracle id")
	}
	d.oracleIDs[o.ID] = true
	if o.Observed, err = d.optString(m, loc, "", "observed"); err != nil {
		return o, err
	}
	if o.Observed != nil {
		switch *o.Observed {
		case "held":
		case "failed":
			if invariant {
				return o, d.fail(loc, "an invariant cannot be recorded as a bug (observed: \"failed\"): put the oracle on the step where it failed")
			}
		default:
			return o, d.fail(loc, "observed must be \"held\" or \"failed\" (got %q)", *o.Observed)
		}
	}
	checkRaw, ok := m["check"]
	if !ok {
		return o, d.fail(loc, "check is required")
	}
	o.Check, err = d.check(checkRaw, loc)
	return o, err
}

// vocabObject decodes a vocabulary entry and refuses unknown kinds and fields.
func (d *decoder) vocabObject(raw json.RawMessage, loc, what string, fields map[string][]string) (object, string, error) {
	m, err := d.reqObject(raw, loc, what)
	if err != nil {
		return nil, "", err
	}
	kind, err := d.reqString(m, loc, what+" ", "kind", true)
	if err != nil {
		return nil, "", err
	}
	allowed, ok := fields[kind]
	if !ok {
		return nil, "", d.fail(loc, "unknown %s kind %q", what, kind)
	}
	var extra []string
	for k := range m {
		if !contains(allowed, k) {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		return nil, "", d.fail(loc, "%s %s: unknown field %q", what, kind, extra[0])
	}
	return m, kind, nil
}

func (d *decoder) action(raw json.RawMessage, loc string) (Action, error) {
	a := Action{Raw: bytes.Clone(raw)}
	m, kind, err := d.vocabObject(raw, loc, "action", actionFields)
	if err != nil {
		return a, err
	}
	a.Kind = kind
	need := func(key string) (json.RawMessage, error) {
		v, ok := m[key]
		if !ok {
			return nil, d.fail(loc, "action %s: %s is required", kind, key)
		}
		return v, nil
	}
	switch kind {
	case "launchApp":
		if a.AppID, err = d.reqString(m, loc, "action launchApp ", "appId", false); err != nil {
			return a, err
		}
		if !appIDRE.MatchString(a.AppID) {
			return a, d.fail(loc, "action launchApp: appId %q does not match %s", a.AppID, appIDRE)
		}
		if v, ok := m["clearState"]; ok {
			var b bool
			if err := json.Unmarshal(v, &b); err != nil || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
				return a, d.fail(loc, "action launchApp: clearState must be a boolean")
			}
			a.ClearState = &b
		}
	case "tapOn", "longPressOn":
		tr, err := need("target")
		if err != nil {
			return a, err
		}
		if a.Target, err = d.target(tr, loc, kind, true); err != nil {
			return a, err
		}
		if a.At, err = d.optPercent(m, loc, kind, "at"); err != nil {
			return a, err
		}
		if a.At != nil && a.Target.Point != "" {
			return a, d.fail(loc, "action %s: at says where in an element: the target cannot be a point", kind)
		}
	case "inputText":
		tr, err := need("text")
		if err != nil {
			return a, err
		}
		txt, err := d.text(tr, loc, "action inputText text")
		if err != nil {
			return a, err
		}
		a.Text = &txt
	case "eraseText":
		if v, ok := m["characters"]; ok {
			n, ok := asInteger(v)
			if !ok || n < 1 || n > maxSafeInteger {
				return a, d.fail(loc, "action eraseText: characters must be a positive integer")
			}
			c := int(n)
			a.Characters = &c
		}
	case "pressKey":
		if a.Key, err = d.reqString(m, loc, "action pressKey ", "key", false); err != nil {
			return a, err
		}
		if !pressKeys[a.Key] {
			return a, d.fail(loc, "action pressKey: key %q is not in the vocabulary", a.Key)
		}
	case "swipe":
		if a.Direction, err = d.direction(m, loc, kind, true); err != nil {
			return a, err
		}
		if a.From, err = d.optPercent(m, loc, kind, "from"); err != nil {
			return a, err
		}
		if a.To, err = d.optPercent(m, loc, kind, "to"); err != nil {
			return a, err
		}
		if (a.From == nil) != (a.To == nil) || (a.From != nil && !movesIn(a.Direction, *a.From, *a.To)) {
			return a, d.fail(loc, "action swipe: from and to go together, and the finger must move in the direction of the swipe")
		}
	case "scrollUntilVisible":
		tr, err := need("target")
		if err != nil {
			return a, err
		}
		if a.Target, err = d.target(tr, loc, kind, false); err != nil {
			return a, err
		}
		if a.Direction, err = d.direction(m, loc, kind, false); err != nil {
			return a, err
		}
	case "hideKeyboard":
	}
	return a, nil
}

func (d *decoder) check(raw json.RawMessage, loc string) (Check, error) {
	c := Check{Raw: bytes.Clone(raw)}
	m, kind, err := d.vocabObject(raw, loc, "check", checkFields)
	if err != nil {
		return c, err
	}
	c.Kind = kind
	tr, ok := m["target"]
	if !ok {
		return c, d.fail(loc, "check %s: target is required", kind)
	}
	c.Target, err = d.target(tr, loc, "check "+kind, false)
	return c, err
}

func (d *decoder) direction(m object, loc, kind string, required bool) (string, error) {
	v, ok := m["direction"]
	if !ok {
		if required {
			return "", d.fail(loc, "action %s: direction is required", kind)
		}
		return "", nil
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil || !directions[s] {
		return "", d.fail(loc, "action %s: direction must be UP, DOWN, LEFT or RIGHT", kind)
	}
	return s, nil
}

func (d *decoder) optPercent(m object, loc, kind, key string) (*string, error) {
	v, ok := m[key]
	if !ok {
		return nil, nil
	}
	var s string
	if err := json.Unmarshal(v, &s); err != nil || !percentRE.MatchString(s) {
		return nil, d.fail(loc, "action %s: %s must be a point in percent such as \"50%%,20%%\"", kind, key)
	}
	return &s, nil
}

// movesIn reports whether a finger going from one percent point to another moves in direction.
func movesIn(direction, from, to string) bool {
	x1, y1 := splitPercent(from)
	x2, y2 := splitPercent(to)
	switch direction {
	case "UP":
		return y2 < y1
	case "DOWN":
		return y2 > y1
	case "LEFT":
		return x2 < x1
	case "RIGHT":
		return x2 > x1
	}
	return false
}

func splitPercent(p string) (int, int) {
	xs, ys, _ := strings.Cut(p, ",")
	x, _ := strconv.Atoi(strings.TrimSuffix(xs, "%"))
	y, _ := strconv.Atoi(strings.TrimSuffix(ys, "%"))
	return x, y
}

// target decodes a selector: exactly one of {id[,index]}, {text[,index]}, {point} (point only when allowPoint).
func (d *decoder) target(raw json.RawMessage, loc, what string, allowPoint bool) (*Target, error) {
	label := what + " target"
	m, err := d.reqObject(raw, loc, label)
	if err != nil {
		return nil, err
	}
	var shapes []string
	for _, k := range []string{"id", "text", "point"} {
		if _, ok := m[k]; ok {
			shapes = append(shapes, k)
		}
	}
	if len(shapes) != 1 {
		return nil, d.fail(loc, "%s must have exactly one of id, text or point (found %d)", label, len(shapes))
	}
	shape := shapes[0]
	allowed := map[string][]string{"id": {"id", "index"}, "text": {"text", "index"}, "point": {"point"}}[shape]
	var extra []string
	for k := range m {
		if !contains(allowed, k) {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		return nil, d.fail(loc, "%s: unknown field %q next to %s", label, extra[0], shape)
	}
	t := &Target{}
	switch shape {
	case "id":
		if t.ID, err = d.reqString(m, loc, label+" ", "id", true); err != nil {
			return nil, err
		}
	case "text":
		txt, err := d.text(m["text"], loc, label+" text")
		if err != nil {
			return nil, err
		}
		t.Text = &txt
	case "point":
		if !allowPoint {
			return nil, d.fail(loc, "%s: a point is not allowed here, use id or text", label)
		}
		if t.Point, err = d.reqString(m, loc, label+" ", "point", false); err != nil {
			return nil, err
		}
		if !percentRE.MatchString(t.Point) {
			return nil, d.fail(loc, "%s: point must be a point in percent such as \"50%%,20%%\"", label)
		}
	}
	if v, ok := m["index"]; ok {
		n, ok := asInteger(v)
		if !ok || n < 0 || n > maxSafeInteger {
			return nil, d.fail(loc, "%s: index must be a non-negative integer", label)
		}
		i := int(n)
		t.Index = &i
	}
	return t, nil
}

// text decodes a literal (a non-empty string) or {"param": NAME} with NAME declared.
func (d *decoder) text(raw json.RawMessage, loc, label string) (Text, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil || s == "" {
			return Text{}, d.fail(loc, "%s must not be empty", label)
		}
		return Text{Value: s}, nil
	}
	m, err := d.reqObject(raw, loc, label)
	if err != nil {
		return Text{}, d.fail(loc, "%s must be a non-empty string or {\"param\": NAME}", label)
	}
	pr, ok := m["param"]
	if !ok || len(m) != 1 {
		return Text{}, d.fail(loc, "%s must be a non-empty string or {\"param\": NAME}", label)
	}
	var name string
	if err := json.Unmarshal(pr, &name); err != nil {
		return Text{}, d.fail(loc, "%s: param name must be a string", label)
	}
	if !paramRE.MatchString(name) {
		return Text{}, d.fail(loc, "%s: param name %q does not match %s", label, name, paramRE)
	}
	if !d.params[name] {
		return Text{}, d.fail(loc, "%s: param %q is not declared in params", label, name)
	}
	return Text{Param: name}, nil
}

// asInteger reads a JSON number that is a whole number (1 and 1.0 both are, as in JavaScript).
func asInteger(raw json.RawMessage) (float64, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] == '"' {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(trimmed), 64)
	if err != nil || math.IsInf(f, 0) || f != math.Trunc(f) {
		return 0, false
	}
	return f, true
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// reqObject: raw must be a JSON object.
func (d *decoder) reqObject(raw json.RawMessage, loc, name string) (object, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, d.fail(loc, "%s is required", name)
	}
	if trimmed[0] != '{' {
		return nil, d.fail(loc, "%s must be an object", name)
	}
	var m object
	if err := json.Unmarshal(trimmed, &m); err != nil {
		return nil, d.fail(loc, "%s must be an object", name)
	}
	return m, nil
}

// optObject: absent gives nil; present must be an object, kept as written.
func (d *decoder) optObject(raw json.RawMessage, loc, name string) (json.RawMessage, error) {
	if raw == nil {
		return nil, nil
	}
	if _, err := d.reqObject(raw, loc, name); err != nil {
		return nil, err
	}
	return bytes.Clone(raw), nil
}

// list: absent gives no items; present must be an array.
func (d *decoder) list(raw json.RawMessage, loc, name string) ([]json.RawMessage, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return nil, d.fail(loc, "%s must be an array", name)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return nil, d.fail(loc, "%s must be an array", name)
	}
	return items, nil
}

// reqString reads m[key] as a string (non-empty when nonEmpty).
func (d *decoder) reqString(m object, loc, prefix, key string, nonEmpty bool) (string, error) {
	raw, ok := m[key]
	if !ok {
		return "", d.fail(loc, "%s%s is required", prefix, key)
	}
	var s string
	if t := bytes.TrimSpace(raw); len(t) == 0 || t[0] != '"' || json.Unmarshal(t, &s) != nil {
		return "", d.fail(loc, "%s%s must be a string", prefix, key)
	}
	if nonEmpty && s == "" {
		return "", d.fail(loc, "%s%s must not be empty", prefix, key)
	}
	return s, nil
}

// optString reads m[key] as a string when present.
func (d *decoder) optString(m object, loc, prefix, key string) (*string, error) {
	if _, ok := m[key]; !ok {
		return nil, nil
	}
	s, err := d.reqString(m, loc, prefix, key, false)
	if err != nil {
		return nil, err
	}
	return &s, nil
}
