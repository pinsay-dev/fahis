package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/mcp/schema"
	"github.com/pinsay-dev/fahis/internal/nearname"
)

// inputMessage says where the arguments doc break tool's input schema and, when it is certain, which fields are
// missing or unknown and which ones are accepted. It prints no value from the caller, and a field name only when
// our own schemas know that name: any other name may hold a secret or a very long text, so it is only counted. An
// unknown name close to exactly one accepted field also gives that field of ours as a suggestion (see suggest).
//
// Inside a oneOf or anyOf it names fields only when they are wrong for the branch the caller meant (see
// callerBranch) or for every branch still possible.
func inputMessage(tool string, doc any, ve *jsonschema.ValidationError) string {
	node, certain := ve, true
	for {
		switch node.ErrorKind.(type) {
		case *kind.OneOf, *kind.AnyOf:
			branch, open := callerBranch(node.Causes, len(node.InstanceLocation))
			if branch != nil {
				node = branch
				continue
			}
			if len(open) == 0 {
				var hint string
				if len(node.Causes) > 0 {
					depth, branches := len(node.InstanceLocation), node.Causes
					node = constError(branches[0], depth) // the kind or op itself is wrong
					hint = wrongConstHint(doc, node, branches, depth)
				}
				return "invalid input at " + location(doc, node.InstanceLocation) + hint
			}
			if msg := unknownToAll(tool, open, len(node.InstanceLocation), objectAt(doc, node.InstanceLocation)); certain && msg != "" {
				return "invalid input at " + location(doc, node.InstanceLocation) + ": " + msg
			}
			if msg := anyRequiredOf(node, open, len(node.InstanceLocation)); certain && msg != "" {
				return "invalid input at " + location(doc, node.InstanceLocation) + ": " + msg
			}
			certain = false
			node = open[0]
			continue
		}
		if missing, unknown := fieldErrors(node, len(node.InstanceLocation)); certain && (missing != nil || unknown != nil) {
			var parts []string
			if missing != nil {
				names := missing.ErrorKind.(*kind.Required).Missing
				parts = append(parts, "missing required "+plural(len(names), "field")+" "+quoteAll(names))
			}
			if unknown != nil {
				parts = append(parts, unknownFields(unknown.ErrorKind.(*kind.AdditionalProperties).Properties, accepted(tool, unknown), objectAt(doc, node.InstanceLocation)))
			}
			return "invalid input at " + location(doc, node.InstanceLocation) + ": " + strings.Join(parts, "; ")
		}
		if len(node.Causes) == 0 {
			return "invalid input at " + location(doc, node.InstanceLocation)
		}
		node = node.Causes[0]
	}
}

// fieldErrors returns node's missing-field and unknown-field errors about the object at depth (nil when none). A node
// may be the error of something deeper: a branch with one error is that error itself.
func fieldErrors(node *jsonschema.ValidationError, depth int) (missing, unknown *jsonschema.ValidationError) {
	for _, c := range append([]*jsonschema.ValidationError{node}, node.Causes...) {
		if len(c.InstanceLocation) != depth {
			continue
		}
		switch c.ErrorKind.(type) {
		case *kind.Required:
			missing = c
		case *kind.AdditionalProperties:
			unknown = c
		}
	}
	return missing, unknown
}

// callerBranch returns the one branch of a oneOf or anyOf the caller meant: the only one whose constant (a
// predicate's kind, an action's op) matches or, when several match, the only one of them with the right set of
// fields. Otherwise branch is nil and open holds the branches still possible: those whose constant matches.
func callerBranch(branches []*jsonschema.ValidationError, depth int) (branch *jsonschema.ValidationError, open []*jsonschema.ValidationError) {
	for _, b := range branches {
		if constError(b, depth) == nil {
			open = append(open, b)
		}
	}
	if len(open) == 1 {
		return open[0], open
	}
	for _, b := range open {
		if missing, unknown := fieldErrors(b, depth); missing != nil || unknown != nil {
			continue
		}
		if branch != nil {
			return nil, open
		}
		branch = b
	}
	return branch, open
}

// constError returns the error of the constant of a branch for the object at depth, nil when the constant matches (or there is none).
func constError(b *jsonschema.ValidationError, depth int) *jsonschema.ValidationError {
	for _, c := range append([]*jsonschema.ValidationError{b}, b.Causes...) {
		if _, ok := c.ErrorKind.(*kind.Const); ok && len(c.InstanceLocation) == depth+1 {
			return c
		}
	}
	return nil
}

// anyRequiredOf returns "must set at least one of ..." when node is an anyOf whose open branches each fail only
// by missing a single required field at depth (such as a selector with only state or within), or "" otherwise.
func anyRequiredOf(node *jsonschema.ValidationError, branches []*jsonschema.ValidationError, depth int) string {
	if _, ok := node.ErrorKind.(*kind.AnyOf); !ok || len(branches) == 0 {
		return ""
	}
	fields := make([]string, 0, len(branches))
	for _, b := range branches {
		req, ok := b.ErrorKind.(*kind.Required)
		if !ok || len(b.InstanceLocation) != depth || len(b.Causes) != 0 || len(req.Missing) != 1 {
			return ""
		}
		fields = append(fields, req.Missing[0])
	}
	slices.Sort(fields)
	return "must set at least one of " + quoteAll(fields)
}

// unknownToAll describes the fields that no branch accepts, or returns "" when there is none.
func unknownToAll(tool string, branches []*jsonschema.ValidationError, depth int, sent map[string]any) string {
	var fields, accept []string
	for i, b := range branches {
		_, unknown := fieldErrors(b, depth)
		if unknown == nil {
			return ""
		}
		names := unknown.ErrorKind.(*kind.AdditionalProperties).Properties
		if i == 0 {
			fields = slices.Clone(names)
		}
		fields = slices.DeleteFunc(fields, func(f string) bool { return !slices.Contains(names, f) })
		accept = append(accept, accepted(tool, unknown)...)
	}
	if len(fields) == 0 {
		return ""
	}
	slices.Sort(accept)
	return unknownFields(fields, slices.Compact(accept), sent)
}

// unknownFields names the fields our schemas know, counts the others, suggests our field for a close one the caller
// did not send, and lists the accepted ones. sent is the object the fields were in.
func unknownFields(fields, accept []string, sent map[string]any) string {
	var known []string
	for _, f := range fields {
		if schemaFields()[f] {
			known = append(known, f)
		}
	}
	sort.Strings(known)
	var msg string
	switch other := len(fields) - len(known); {
	case other == 0:
		msg = "unknown " + plural(len(known), "field") + " " + quoteAll(known)
	case len(known) == 0:
		msg = fmt.Sprintf("%d unknown %s", other, plural(other, "field"))
	default:
		msg = fmt.Sprintf("unknown fields %s and %d more", quoteAll(known), other)
	}
	if s := suggest(fields, accept, sent); len(s) > 0 {
		msg += " (did you mean " + quoteAll(s) + "?)"
	}
	if len(accept) > 0 {
		msg += "; accepted: " + quoteAll(accept)
	}
	return msg
}

// wrongConstHint is the suggestion for a constant that no branch accepts: the kind the caller meant (for a
// predicate's kind) or the op (the nearest constant the branches want). It names our constant only, never the
// caller's. c is the constant's error, branches the errors of every branch, depth the constant's parent's depth.
func wrongConstHint(doc any, c *jsonschema.ValidationError, branches []*jsonschema.ValidationError, depth int) string {
	if c == nil || len(c.InstanceLocation) != depth+1 {
		return ""
	}
	value, ok := valueAt(doc, c.InstanceLocation).(string)
	if !ok {
		return ""
	}
	var s string
	switch c.InstanceLocation[depth] {
	case "kind":
		s = assertion.SuggestKind(value)
	case "op":
		var wants []string
		for _, b := range branches {
			if bc := constError(b, depth); bc != nil {
				if w, ok := bc.ErrorKind.(*kind.Const).Want.(string); ok {
					wants = append(wants, w)
				}
			}
		}
		s = nearname.Nearest(value, wants)
	}
	if s == "" {
		return ""
	}
	return " (did you mean " + strconv.Quote(s) + "?)"
}

// objectAt returns the object at path in doc, nil when there is none.
func objectAt(doc any, path []string) map[string]any {
	obj, _ := valueAt(doc, path).(map[string]any)
	return obj
}

// valueAt returns the value at path in doc, nil when there is none.
func valueAt(doc any, path []string) any {
	for _, p := range path {
		switch v := doc.(type) {
		case []any:
			n, err := strconv.Atoi(p)
			if err != nil || n < 0 || n >= len(v) {
				return nil
			}
			doc = v[n]
		case map[string]any:
			doc = v[p]
		default:
			return nil
		}
	}
	return doc
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func quoteAll(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = strconv.Quote(n)
	}
	return strings.Join(quoted, ", ")
}

// location is the JSON pointer of path in doc. A member name our schemas do not know (the name of a launch argument)
// is the caller's: it shows as *.
func location(doc any, path []string) string {
	out := make([]string, len(path))
	for i, p := range path {
		out[i] = "*"
		switch v := doc.(type) {
		case []any:
			if n, err := strconv.Atoi(p); err == nil && n >= 0 && n < len(v) {
				out[i], doc = p, v[n]
			}
		case map[string]any:
			if schemaFields()[p] {
				out[i] = p
			}
			doc = v[p]
		}
	}
	return "/" + strings.Join(out, "/")
}

// accepted lists the fields of the object schema that refused e's fields, sorted.
func accepted(tool string, e *jsonschema.ValidationError) []string {
	_, pointer, _ := strings.Cut(e.SchemaURL, "#")
	node := inputSchemas()[tool]
	for _, seg := range strings.Split(strings.Trim(pointer, "/"), "/") {
		if seg == "" {
			continue
		}
		switch v := node.(type) {
		case map[string]any:
			node = v[seg]
		case []any:
			n, err := strconv.Atoi(seg)
			if err != nil || n < 0 || n >= len(v) {
				return nil
			}
			node = v[n]
		}
	}
	obj, _ := node.(map[string]any)
	props, _ := obj["properties"].(map[string]any)
	names := make([]string, 0, len(props))
	for n := range props {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// hasCallerName reports whether raw has a member name, at any depth, that is not one of our schemas' fields. A name
// that differs from a field only by letter case is not the caller's own text: the message about it may show it.
func hasCallerName(raw []byte) bool {
	var doc any
	if json.Unmarshal(raw, &doc) != nil {
		return true
	}
	var walk func(v any) bool
	walk = func(v any) bool {
		switch v := v.(type) {
		case map[string]any:
			for name, c := range v {
				if !schemaFields()[name] && !likeSchemaField(name) || walk(c) {
					return true
				}
			}
		case []any:
			return slices.ContainsFunc(v, walk)
		}
		return false
	}
	return walk(doc)
}

func likeSchemaField(name string) bool {
	for f := range schemaFields() {
		if strings.EqualFold(f, name) {
			return true
		}
	}
	return false
}

// inputSchemas holds every tool's input schema as decoded JSON.
var inputSchemas = sync.OnceValue(func() map[string]any {
	out := map[string]any{}
	tools, err := schema.Tools()
	if err != nil {
		return out
	}
	for _, t := range tools {
		var v any
		if json.Unmarshal(t.Input, &v) == nil {
			out[t.Name] = v
		}
	}
	return out
})

// schemaFields is the set of field names our input schemas define.
var schemaFields = sync.OnceValue(func() map[string]bool {
	out := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if props, ok := v["properties"].(map[string]any); ok {
				for name := range props {
					out[name] = true
				}
			}
			for _, c := range v {
				walk(c)
			}
		case []any:
			for _, c := range v {
				walk(c)
			}
		}
	}
	for _, s := range inputSchemas() {
		walk(s)
	}
	return out
})
