package testspec

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Parser limits (SPEC §11.1).
const (
	MaxBytes = 1 << 20
	MaxSteps = 2000
	MaxDepth = 64
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// allowedTags are the only YAML tags a test file may use, resolved or written.
var allowedTags = map[string]bool{
	"!!str": true, "!!int": true, "!!float": true, "!!bool": true, "!!null": true, "!!map": true, "!!seq": true,
}

// yamlError builds an INVALID_INPUT error naming the file and, when n is known, the YAML line and column.
func yamlError(name string, n *yaml.Node, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	if n != nil && n.Line > 0 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s:%d:%d: %s", name, n.Line, n.Column, msg))
	}
	return errcode.New(errcode.InvalidInput, name+": "+msg)
}

// yamlToJSON applies every parser rejection of SPEC §11.1 and returns the document as JSON plus its root node.
func yamlToJSON(data []byte, name string) ([]byte, *yaml.Node, error) {
	if len(data) > MaxBytes {
		return nil, nil, yamlError(name, nil, "file exceeds %d bytes", MaxBytes)
	}
	if !utf8.Valid(data) {
		return nil, nil, yamlError(name, nil, "file is not valid UTF-8")
	}
	data = bytes.TrimPrefix(data, utf8BOM)

	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil, yamlError(name, nil, "file is empty")
		}
		return nil, nil, errcode.Wrap(errcode.InvalidInput, name+": malformed YAML", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, nil, yamlError(name, &extra, "more than one YAML document")
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, nil, yamlError(name, &doc, "not a YAML document")
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil, yamlError(name, root, "top level must be a mapping")
	}
	v, err := convert(name, root, 0)
	if err != nil {
		return nil, nil, err
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, nil, errcode.Wrap(errcode.InvalidInput, name+": cannot convert YAML", err)
	}
	return out, root, nil
}

// convert turns a YAML node into a JSON-marshalable value, rejecting aliases, anchors, custom tags, merge keys,
// duplicate keys, non-scalar keys and nesting deeper than MaxDepth.
func convert(name string, n *yaml.Node, depth int) (any, error) {
	if n.Kind == yaml.AliasNode {
		return nil, yamlError(name, n, "aliases are not allowed")
	}
	if n.Anchor != "" {
		return nil, yamlError(name, n, "anchors are not allowed")
	}
	tag := n.ShortTag()
	if !allowedTags[tag] {
		return nil, yamlError(name, n, "tag %s is not allowed (quote the value to make it a string)", tag)
	}
	switch n.Kind {
	case yaml.MappingNode:
		if depth+1 > MaxDepth {
			return nil, yamlError(name, n, "nesting exceeds %d", MaxDepth)
		}
		out := make(map[string]any, len(n.Content)/2)
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, val := n.Content[i], n.Content[i+1]
			if k.Kind != yaml.ScalarNode {
				return nil, yamlError(name, k, "mapping keys must be scalars")
			}
			if k.Value == "<<" {
				return nil, yamlError(name, k, "merge keys are not allowed")
			}
			if k.Anchor != "" {
				return nil, yamlError(name, k, "anchors are not allowed")
			}
			if k.ShortTag() != "!!str" {
				return nil, yamlError(name, k, "mapping keys must be strings")
			}
			if _, dup := out[k.Value]; dup {
				return nil, yamlError(name, k, "duplicate key %q", k.Value)
			}
			cv, err := convert(name, val, depth+1)
			if err != nil {
				return nil, err
			}
			out[k.Value] = cv
		}
		return out, nil
	case yaml.SequenceNode:
		if depth+1 > MaxDepth {
			return nil, yamlError(name, n, "nesting exceeds %d", MaxDepth)
		}
		out := make([]any, 0, len(n.Content))
		for _, c := range n.Content {
			cv, err := convert(name, c, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, cv)
		}
		return out, nil
	case yaml.ScalarNode:
		return scalar(name, n, tag)
	}
	return nil, yamlError(name, n, "unsupported YAML node")
}

func scalar(name string, n *yaml.Node, tag string) (any, error) {
	switch tag {
	case "!!str":
		return n.Value, nil
	case "!!null":
		return nil, yamlError(name, n, "null is not allowed (omit the field instead)")
	case "!!bool":
		var b bool
		if err := n.Decode(&b); err != nil {
			return nil, yamlError(name, n, "invalid boolean %q", n.Value)
		}
		return b, nil
	case "!!int":
		var i int64
		if err := n.Decode(&i); err != nil {
			return nil, yamlError(name, n, "integer is outside the 64-bit range")
		}
		return json.Number(strconv.FormatInt(i, 10)), nil
	case "!!float":
		var f float64
		if err := n.Decode(&f); err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, yamlError(name, n, "invalid number %q", n.Value)
		}
		return json.Number(strconv.FormatFloat(f, 'g', -1, 64)), nil
	}
	return nil, yamlError(name, n, "tag %s is not allowed", tag)
}
