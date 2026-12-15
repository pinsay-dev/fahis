package ecr

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Hash is the trace hash as ECR computes it (hashTrace): the SHA-256, in hex without prefix, of the canonical
// JSON of the normalized trace. Normalized means what ECR's parser leaves: only the known keys at trace, adapter,
// persona, param, step, oracle and provenance level, defaults filled (params, invariants, checkpoints, secret),
// and actions, checks, persona.context and evidence as written.
func Hash(t *Trace) string {
	sum := sha256.Sum256(CanonicalJSON(normalize(t)))
	return hex.EncodeToString(sum[:])
}

func normalize(t *Trace) map[string]any {
	adapter := map[string]any{"id": t.Adapter.ID}
	putString(adapter, "version", t.Adapter.Version)

	persona := map[string]any{"id": t.Persona.ID, "profile": t.Persona.Profile, "goal": t.Persona.Goal}
	putString(persona, "locale", t.Persona.Locale)
	putRaw(persona, "context", t.Persona.Context)

	params := []any{}
	for _, p := range t.Params {
		m := map[string]any{"name": p.Name, "secret": p.Secret}
		putString(m, "description", p.Description)
		params = append(params, m)
	}
	invariants := []any{}
	for _, o := range t.Invariants {
		invariants = append(invariants, normalizeOracle(o))
	}
	steps := []any{}
	for _, s := range t.Steps {
		checkpoints := []any{}
		for _, o := range s.Checkpoints {
			checkpoints = append(checkpoints, normalizeOracle(o))
		}
		m := map[string]any{"id": s.ID, "action": actionJSON(s.Action), "checkpoints": checkpoints}
		putString(m, "intent", s.Intent)
		putRaw(m, "evidence", s.Evidence)
		steps = append(steps, m)
	}
	provenance := map[string]any{"exploredAt": t.Provenance.ExploredAt}
	putString(provenance, "agent", t.Provenance.Agent)
	putString(provenance, "model", t.Provenance.Model)

	out := map[string]any{
		"schema": t.Schema, "id": t.ID, "adapter": adapter, "persona": persona, "params": params,
		"invariants": invariants, "steps": steps, "provenance": provenance,
	}
	putRaw(out, "evidence", t.Evidence)
	return out
}

func normalizeOracle(o Oracle) map[string]any {
	m := map[string]any{"id": o.ID, "check": checkJSON(o.Check)}
	putString(m, "observed", o.Observed)
	return m
}

func putString(m map[string]any, key string, s *string) {
	if s != nil {
		m[key] = *s
	}
}

func putRaw(m map[string]any, key string, raw json.RawMessage) {
	if len(raw) > 0 {
		m[key] = raw
	}
}

// actionJSON is the action as written; a Trace built in code (no Raw) is marshaled from its fields.
func actionJSON(a Action) json.RawMessage {
	if len(a.Raw) > 0 {
		return a.Raw
	}
	b, _ := json.Marshal(a)
	return b
}

func checkJSON(c Check) json.RawMessage {
	if len(c.Raw) > 0 {
		return c.Raw
	}
	b, _ := json.Marshal(c)
	return b
}

// CanonicalJSON writes v as JavaScript's JSON.stringify writes it after ECR's canonicalJson sorted the keys:
// no whitespace, object keys in UTF-16 code-unit order (keys that are array indexes first, in numeric order, as
// a JavaScript object enumerates them; "__proto__" dropped, as assigning it does), numbers as JavaScript prints
// them, strings escaped as JSON.stringify escapes them (<, >, & and U+2028/2029 stay raw). Accepted values:
// map[string]any, []any, string, bool, nil, json.Number, float64, int, int64 and json.RawMessage (parsed first).
func CanonicalJSON(v any) []byte {
	var buf bytes.Buffer
	writeCanonical(&buf, v)
	return buf.Bytes()
}

func writeCanonical(buf *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		buf.WriteString(strconv.FormatBool(x))
	case string:
		writeString(buf, x)
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			f = math.Inf(1) // beyond float64: JavaScript reads Infinity, which stringifies as null
		}
		buf.WriteString(jsNumber(f))
	case float64:
		buf.WriteString(jsNumber(x))
	case int:
		buf.WriteString(strconv.Itoa(x))
	case int64:
		buf.WriteString(strconv.FormatInt(x, 10))
	case []any:
		buf.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeCanonical(buf, e)
		}
		buf.WriteByte(']')
	case map[string]any:
		buf.WriteByte('{')
		for i, k := range sortedKeys(x) {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeString(buf, k)
			buf.WriteByte(':')
			writeCanonical(buf, x[k])
		}
		buf.WriteByte('}')
	case json.RawMessage:
		dec := json.NewDecoder(bytes.NewReader(x))
		dec.UseNumber()
		var parsed any
		if err := dec.Decode(&parsed); err != nil {
			panic("ecr: CanonicalJSON: invalid JSON: " + err.Error())
		}
		writeCanonical(buf, parsed)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			panic("ecr: CanonicalJSON: " + err.Error())
		}
		writeCanonical(buf, json.RawMessage(b))
	}
}

// arrayIndex reports whether k is a canonical JavaScript array index (0 to 2^32-2).
func arrayIndex(k string) (uint64, bool) {
	if k == "" || (len(k) > 1 && k[0] == '0') || len(k) > 10 {
		return 0, false
	}
	n, err := strconv.ParseUint(k, 10, 64)
	if err != nil || n > 4294967294 {
		return 0, false
	}
	return n, true
}

func sortedKeys(m map[string]any) []string {
	var indexes, names []string
	for k := range m {
		if k == "__proto__" {
			continue
		}
		if _, ok := arrayIndex(k); ok {
			indexes = append(indexes, k)
		} else {
			names = append(names, k)
		}
	}
	sort.Slice(indexes, func(i, j int) bool {
		a, _ := arrayIndex(indexes[i])
		b, _ := arrayIndex(indexes[j])
		return a < b
	})
	units := make(map[string][]uint16, len(names))
	for _, k := range names {
		units[k] = utf16.Encode([]rune(k))
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := units[names[i]], units[names[j]]
		for n := 0; n < len(a) && n < len(b); n++ {
			if a[n] != b[n] {
				return a[n] < b[n]
			}
		}
		return len(a) < len(b)
	})
	return append(indexes, names...)
}

func writeString(buf *bytes.Buffer, s string) {
	const hexDigits = "0123456789abcdef"
	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if r < 0x20 {
				buf.WriteString(`\u00`)
				buf.WriteByte(hexDigits[r>>4])
				buf.WriteByte(hexDigits[r&0xf])
			} else {
				buf.WriteRune(r)
			}
		}
	}
	buf.WriteByte('"')
}

// jsNumber formats f as JavaScript's Number.prototype.toString does (NaN and infinities as JSON.stringify: null).
func jsNumber(f float64) string {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return "null"
	}
	if f == 0 {
		return "0"
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	mantissa, expText, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
	exp, _ := strconv.Atoi(expText)
	digits := strings.Replace(mantissa, ".", "", 1)
	k, n := len(digits), exp+1
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	e, es := n-1, "+"
	if e < 0 {
		e, es = -e, "-"
	}
	if k == 1 {
		return sign + digits + "e" + es + strconv.Itoa(e)
	}
	return sign + digits[:1] + "." + digits[1:] + "e" + es + strconv.Itoa(e)
}
