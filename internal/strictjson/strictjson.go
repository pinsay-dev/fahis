// Package strictjson decodes untrusted JSON strictly (SPEC §17.1): bounded size and depth, no duplicate
// members, no unknown members, and no member whose name differs from a known field only by letter case.
// encoding/json alone accepts duplicates (last wins) and matches names case-insensitively.
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/nearname"
)

// Options bounds decoding. Zero values select the defaults.
type Options struct {
	MaxBytes int64 // default 1 MiB
	MaxDepth int   // default 64

	// AllowUnknownFields accepts members that match no known field (for protocols that add fields, such as
	// WDA). Duplicate members at every depth and members that differ from a known field only by letter case
	// are still rejected.
	AllowUnknownFields bool
}

const unknownMember = "unknown member "

// IsUnknownMember reports a refusal by Decode, at any depth, whose message names a member that no known field matches:
// that name is the sender's own text.
func IsUnknownMember(err error) bool {
	e, ok := errcode.As(err)
	return ok && e.Code == errcode.InvalidInput && strings.HasPrefix(e.Message, unknownMember)
}

const (
	defaultMaxBytes = 1 << 20
	defaultMaxDepth = 64
)

// Decode validates data and decodes it into v (a non-nil pointer).
// Every failure is an *errcode.Error with code INVALID_INPUT.
func Decode(data []byte, v any, opts Options) error {
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = defaultMaxBytes
	}
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = defaultMaxDepth
	}
	if int64(len(data)) > opts.MaxBytes {
		return invalid(fmt.Sprintf("JSON exceeds %d bytes", opts.MaxBytes), nil)
	}
	if err := checkDuplicates(data, opts.MaxDepth); err != nil {
		return err
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return invalid("decode target must be a non-nil pointer", nil)
	}
	if err := checkMembers(data, rv.Type().Elem(), "$", opts.AllowUnknownFields); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if !opts.AllowUnknownFields {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(v); err != nil {
		// A custom UnmarshalJSON that refused the input with its own INVALID_INPUT error (for example a credential
		// member in a TestingBot target) already says what is wrong: keep its message instead of hiding it
		// behind the generic one.
		if e, ok := errcode.As(err); ok && e.Code == errcode.InvalidInput {
			return e
		}
		return invalid("JSON does not match the schema", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return invalid("trailing data after JSON value", nil)
	}
	return nil
}

func invalid(msg string, cause error) error {
	if cause != nil {
		return errcode.Wrap(errcode.InvalidInput, msg, cause)
	}
	return errcode.New(errcode.InvalidInput, msg)
}

// checkDuplicates walks the token stream and rejects duplicate member names and excessive depth.
func checkDuplicates(data []byte, maxDepth int) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	type frame struct {
		object bool
		keys   map[string]bool
		expect bool // next string token in an object is a key
	}
	var stack []*frame
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return invalid("malformed JSON", err)
		}
		top := func() *frame {
			if len(stack) == 0 {
				return nil
			}
			return stack[len(stack)-1]
		}
		if d, ok := tok.(json.Delim); ok {
			switch d {
			case '{', '[':
				if f := top(); f != nil && f.object {
					f.expect = true
				}
				if len(stack) >= maxDepth {
					return invalid(fmt.Sprintf("JSON nesting exceeds %d", maxDepth), nil)
				}
				stack = append(stack, &frame{object: d == '{', keys: map[string]bool{}, expect: d == '{'})
			case '}', ']':
				stack = stack[:len(stack)-1]
				if f := top(); f != nil && f.object {
					f.expect = true
				}
			}
			continue
		}
		f := top()
		if f != nil && f.object {
			if f.expect {
				k := tok.(string)
				if f.keys[k] {
					return invalid(fmt.Sprintf("duplicate member %q", k), nil)
				}
				f.keys[k] = true
				f.expect = false
			} else {
				f.expect = true
			}
		}
	}
	return nil
}

var unmarshalerType = reflect.TypeFor[json.Unmarshaler]()

// checkMembers rejects unknown and case-confusable member names against the Go type t.
func checkMembers(data []byte, t reflect.Type, path string, allowUnknown bool) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if reflect.PointerTo(t).Implements(unmarshalerType) || t.Implements(unmarshalerType) {
		return nil
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	switch t.Kind() {
	case reflect.Struct:
		if trimmed[0] != '{' {
			return nil // type errors are reported by the final decode
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &m); err != nil {
			return invalid("malformed JSON object at "+path, err)
		}
		fields := structFields(t)
		for k, raw := range m {
			ft, ok := fields[k]
			if !ok {
				for name := range fields {
					if strings.EqualFold(name, k) {
						return invalid(fmt.Sprintf("member %q at %s differs from %q only by case", k, path, name), nil)
					}
				}
				if allowUnknown {
					continue
				}
				msg := fmt.Sprintf(unknownMember+"%q at %s", k, path)
				if s := nearname.Nearest(k, sortedKeys(fields)); s != "" {
					if _, sent := m[s]; !sent {
						msg += fmt.Sprintf(" (did you mean %q?)", s)
					}
				}
				return invalid(msg, nil)
			}
			if err := checkMembers(raw, ft, path+"."+k, allowUnknown); err != nil {
				return err
			}
		}
	case reflect.Map:
		if trimmed[0] != '{' {
			return nil
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &m); err != nil {
			return invalid("malformed JSON object at "+path, err)
		}
		for k, raw := range m {
			if err := checkMembers(raw, t.Elem(), path+"."+k, allowUnknown); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		if trimmed[0] != '[' {
			return nil
		}
		var items []json.RawMessage
		if err := json.Unmarshal(trimmed, &items); err != nil {
			return invalid("malformed JSON array at "+path, err)
		}
		for i, raw := range items {
			if err := checkMembers(raw, t.Elem(), fmt.Sprintf("%s[%d]", path, i), allowUnknown); err != nil {
				return err
			}
		}
	}
	return nil
}

// sortedKeys returns the member names of fields, sorted.
func sortedKeys(fields map[string]reflect.Type) []string {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// structFields returns JSON member name -> field type for the fields encoding/json actually decodes:
// promoted fields of embedded structs follow its dominance rules (shallowest depth wins; at equal depth a
// tagged field wins; otherwise the name is ambiguous and ignored). Recursive embedding terminates.
func structFields(t reflect.Type) map[string]reflect.Type {
	type candidate struct {
		typ    reflect.Type
		depth  int
		tagged bool
	}
	type level struct {
		typ   reflect.Type
		depth int
	}
	byName := map[string][]candidate{}
	// Breadth-first by depth like encoding/json: a type is scanned once (the shallowest level wins), and a
	// type reached by several paths at one level contributes its fields twice so they become ambiguous.
	visited := map[reflect.Type]bool{}
	next := []level{{t, 0}}
	nextCount := map[reflect.Type]int{}
	for len(next) > 0 {
		current := next
		count := nextCount
		next = nil
		nextCount = map[reflect.Type]int{}
		for _, cur := range current {
			if visited[cur.typ] {
				continue
			}
			visited[cur.typ] = true
			for i := range cur.typ.NumField() {
				f := cur.typ.Field(i)
				tag := f.Tag.Get("json")
				if tag == "-" {
					continue
				}
				name, _, _ := strings.Cut(tag, ",")
				if f.Anonymous && name == "" {
					et := f.Type
					for et.Kind() == reflect.Pointer {
						et = et.Elem()
					}
					if et.Kind() == reflect.Struct {
						nextCount[et]++
						if nextCount[et] == 1 {
							next = append(next, level{et, cur.depth + 1})
						}
						continue
					}
				}
				if !f.IsExported() {
					continue
				}
				tagged := name != ""
				if !tagged {
					name = f.Name
				}
				c := candidate{f.Type, cur.depth, tagged}
				byName[name] = append(byName[name], c)
				if count[cur.typ] > 1 {
					byName[name] = append(byName[name], c)
				}
			}
		}
	}
	out := map[string]reflect.Type{}
	for name, cs := range byName {
		minDepth := cs[0].depth
		for _, c := range cs {
			minDepth = min(minDepth, c.depth)
		}
		var shallow, tagged []candidate
		for _, c := range cs {
			if c.depth == minDepth {
				shallow = append(shallow, c)
				if c.tagged {
					tagged = append(tagged, c)
				}
			}
		}
		switch {
		case len(shallow) == 1:
			out[name] = shallow[0].typ
		case len(tagged) == 1:
			out[name] = tagged[0].typ
		}
	}
	return out
}
