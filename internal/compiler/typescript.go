package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

const tsHeader = `// Exported by fahis from a recorded session. The YAML test format is canonical; this file is a TypeScript export.
// Run it with @pinsay/fahis-sdk: runTest(client, test, { target: "<name>" }).
import type { TestDefinition } from "@pinsay/fahis-sdk";

export const test = `

const tsFooter = ` satisfies TestDefinition;

export default test;
`

var tsIdentifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// renderTypeScript prints the same node tree as the YAML as a TypeScript object literal.
func (c *compiler) renderTypeScript(status testspec.Status) ([]byte, error) {
	root, err := c.root(status)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString(tsHeader)
	if err := writeTS(&buf, root, 0); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "test could not be encoded", err)
	}
	buf.WriteString(tsFooter)
	return buf.Bytes(), nil
}

func tsString(s string) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return "", err
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

func writeTS(buf *bytes.Buffer, n *yaml.Node, depth int) error {
	pad := strings.Repeat("  ", depth+1)
	switch n.Kind {
	case yaml.MappingNode:
		if len(n.Content) == 0 {
			buf.WriteString("{}")
			return nil
		}
		buf.WriteString("{\n")
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i].Value
			if !tsIdentifier.MatchString(key) {
				q, err := tsString(key)
				if err != nil {
					return err
				}
				key = q
			}
			buf.WriteString(pad + key + ": ")
			if err := writeTS(buf, n.Content[i+1], depth+1); err != nil {
				return err
			}
			buf.WriteString(",\n")
		}
		buf.WriteString(strings.Repeat("  ", depth) + "}")
	case yaml.SequenceNode:
		if len(n.Content) == 0 {
			buf.WriteString("[]")
			return nil
		}
		if n.Style&yaml.FlowStyle != 0 {
			buf.WriteString("[")
			for i, item := range n.Content {
				if i > 0 {
					buf.WriteString(", ")
				}
				if err := writeTS(buf, item, depth); err != nil {
					return err
				}
			}
			buf.WriteString("]")
			return nil
		}
		buf.WriteString("[\n")
		for _, item := range n.Content {
			buf.WriteString(pad)
			if err := writeTS(buf, item, depth+1); err != nil {
				return err
			}
			buf.WriteString(",\n")
		}
		buf.WriteString(strings.Repeat("  ", depth) + "]")
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!str":
			q, err := tsString(n.Value)
			if err != nil {
				return err
			}
			buf.WriteString(q)
		case "!!int", "!!float", "!!bool":
			buf.WriteString(n.Value)
		case "!!null":
			buf.WriteString("null")
		default:
			return fmt.Errorf("unsupported scalar tag %s", n.Tag)
		}
	default:
		return fmt.Errorf("unsupported node kind %d", n.Kind)
	}
	return nil
}
