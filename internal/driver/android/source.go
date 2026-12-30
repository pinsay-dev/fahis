package android

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	defaultMaxSourceBytes int64 = 8 << 20 // 8 MiB
	defaultMaxSourceNodes       = 50000
)

// SourceLimits bounds raw UIA2 XML parsing (SPEC §8.2, §17.1).
// Zero values default to 8 MiB and 50,000 nodes.
type SourceLimits struct {
	MaxBytes int64
	MaxNodes int
}

// SourceMeta holds viewport metadata parsed from the UIA2 source root element.
type SourceMeta struct {
	Width    int
	Height   int
	Rotation int
	WindowID string // of the window the tree belongs to; "" when the server does not say
}

// ParseSource parses UIA2 /source XML into a driver.RawNode tree within lim.
// It returns the root node, root viewport metadata, and total parsed node count.
func ParseSource(r io.Reader, lim SourceLimits) (*driver.RawNode, SourceMeta, int, error) {
	if r == nil {
		return nil, SourceMeta{}, 0, errcode.New(errcode.DriverError, "empty source")
	}

	maxBytes := lim.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxSourceBytes
	}
	maxNodes := lim.MaxNodes
	if maxNodes <= 0 {
		maxNodes = defaultMaxSourceNodes
	}

	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, SourceMeta{}, 0, errcode.Wrap(errcode.DriverError, "read source", err)
	}
	if int64(len(data)) > maxBytes {
		if maxBytes == defaultMaxSourceBytes {
			return nil, SourceMeta{}, 0, errcode.New(errcode.DriverError, "source exceeds 8 MiB")
		}
		return nil, SourceMeta{}, 0, errcode.New(errcode.DriverError, fmt.Sprintf("source exceeds %d bytes", maxBytes))
	}

	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	dec.Entity = nil

	var (
		root      *driver.RawNode
		meta      SourceMeta
		stack     []*driver.RawNode
		nodeCount int
	)

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, SourceMeta{}, 0, errcode.Wrap(errcode.DriverError, "malformed source XML", err)
		}

		switch t := tok.(type) {
		case xml.Directive:
			return nil, SourceMeta{}, 0, errcode.New(errcode.DriverError, "source contains a DTD")

		case xml.StartElement:
			nodeCount++
			if nodeCount > maxNodes {
				return nil, SourceMeta{}, 0, errcode.New(errcode.DriverError, "source exceeds node limit")
			}
			// encoding/xml's Strict mode accepts repeated attributes; conflicting metadata (e.g. two
			// password values) must not be silently reinterpreted.
			if err := checkDuplicateAttrs(t); err != nil {
				return nil, SourceMeta{}, 0, err
			}

			var node *driver.RawNode
			if len(stack) == 0 {
				if root != nil {
					return nil, SourceMeta{}, 0, errcode.New(errcode.DriverError, "source has multiple root elements")
				}
				meta, err = parseSourceMeta(t)
				if err != nil {
					return nil, SourceMeta{}, 0, err
				}
				if t.Name.Local == "hierarchy" {
					node = &driver.RawNode{Class: "hierarchy"}
				} else {
					node, err = buildRawNode(t)
					if err != nil {
						return nil, SourceMeta{}, 0, err
					}
				}
				root = node
			} else {
				node, err = buildRawNode(t)
				if err != nil {
					return nil, SourceMeta{}, 0, err
				}
				if meta.WindowID == "" && len(stack) == 1 {
					meta.WindowID = attrOf(t, "window-id")
				}
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
			}
			stack = append(stack, node)

		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}

		case xml.CharData:
			if len(stack) == 0 && len(bytes.TrimSpace(t)) > 0 {
				return nil, SourceMeta{}, 0, errcode.New(errcode.DriverError, "source has character data outside the root element")
			}
		}
	}

	if root == nil {
		return nil, SourceMeta{}, 0, errcode.New(errcode.DriverError, "source contains no root element")
	}
	if root.Class == "hierarchy" {
		root.Bounds = hierarchyBounds(meta, root.Children)
	}
	return root, meta, nodeCount, nil
}

// hierarchyBounds gives the synthetic <hierarchy> root the screen rectangle, so the distiller does not prune
// the whole tree as zero-sized: [0,0,width,height] from the source, extended to the top-level nodes' bounds,
// because an edge-to-edge window draws under the system bars that the declared size leaves out.
func hierarchyBounds(meta SourceMeta, children []*driver.RawNode) driver.Bounds {
	var u driver.Bounds
	first := true
	for _, c := range children {
		if c == nil || c.Bounds.Width() == 0 || c.Bounds.Height() == 0 {
			continue
		}
		if first {
			u, first = c.Bounds, false
			continue
		}
		u = driver.Bounds{min(u[0], c.Bounds[0]), min(u[1], c.Bounds[1]), max(u[2], c.Bounds[2]), max(u[3], c.Bounds[3])}
	}
	if meta.Width > 0 && meta.Height > 0 {
		screen := driver.Bounds{0, 0, meta.Width, meta.Height}
		if first {
			return screen
		}
		return driver.Bounds{min(screen[0], u[0]), min(screen[1], u[1]), max(screen[2], u[2]), max(screen[3], u[3])}
	}
	return u
}

func parseSourceMeta(se xml.StartElement) (SourceMeta, error) {
	var meta SourceMeta
	for _, a := range se.Attr {
		if a.Name.Space != "" || a.Value == "" {
			continue
		}
		switch a.Name.Local {
		case "width":
			v, err := strconv.Atoi(a.Value)
			if err != nil {
				return SourceMeta{}, errcode.Wrap(errcode.DriverError, "invalid width attribute", err)
			}
			meta.Width = v
		case "height":
			v, err := strconv.Atoi(a.Value)
			if err != nil {
				return SourceMeta{}, errcode.Wrap(errcode.DriverError, "invalid height attribute", err)
			}
			meta.Height = v
		case "rotation":
			v, err := strconv.Atoi(a.Value)
			if err != nil {
				return SourceMeta{}, errcode.Wrap(errcode.DriverError, "invalid rotation attribute", err)
			}
			meta.Rotation = v
		}
	}
	return meta, nil
}

func attrOf(se xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func checkDuplicateAttrs(se xml.StartElement) error {
	if len(se.Attr) < 2 {
		return nil
	}
	seen := make(map[xml.Name]bool, len(se.Attr))
	for _, a := range se.Attr {
		if seen[a.Name] {
			return errcode.New(errcode.DriverError, fmt.Sprintf("source element %q repeats attribute %q", se.Name.Local, a.Name.Local))
		}
		seen[a.Name] = true
	}
	return nil
}

func buildRawNode(se xml.StartElement) (*driver.RawNode, error) {
	node := &driver.RawNode{}
	var editableAttr bool
	var showingHint *bool

	for _, a := range se.Attr {
		switch a.Name.Local {
		case "class":
			node.Class = a.Value
		case "package":
			node.Package = a.Value
		case "drawing-order":
			if n, err := strconv.Atoi(a.Value); err == nil && n > 0 {
				node.DrawingOrder = n
			}
		case "resource-id":
			node.ResourceID = a.Value
		case "content-desc":
			node.AccessibilityLabel = a.Value
		case "text":
			node.Text = a.Value
		case "hint":
			node.Hint = a.Value
		case "index":
			if a.Value != "" {
				idx, err := strconv.Atoi(a.Value)
				if err != nil {
					return nil, errcode.Wrap(errcode.DriverError, "invalid index attribute", err)
				}
				node.Index = idx
			}
		case "bounds":
			b, err := parseBounds(a.Value)
			if err != nil {
				return nil, err
			}
			node.Bounds = b
		case "enabled":
			if b, ok := parseBoolAttr(a.Value); ok {
				node.Enabled = b
			}
		case "focusable":
			if b, ok := parseBoolAttr(a.Value); ok {
				node.Focusable = b
			}
		case "clickable":
			if b, ok := parseBoolAttr(a.Value); ok {
				node.Clickable = b
			}
		case "long-clickable":
			if b, ok := parseBoolAttr(a.Value); ok {
				node.LongClickable = b
			}
		case "checkable":
			if b, ok := parseBoolAttr(a.Value); ok {
				node.Checkable = b
			}
		case "scrollable":
			if b, ok := parseBoolAttr(a.Value); ok {
				node.Scrollable = b
			}
		case "password":
			if b, ok := parseBoolAttr(a.Value); ok {
				node.Password = b
			}
		case "heading":
			if b, ok := parseBoolAttr(a.Value); ok {
				node.Heading = b
			}
		case "displayed":
			if b, ok := parseBoolAttr(a.Value); ok {
				v := b
				node.Displayed = &v
			}
		case "focused":
			if b, ok := parseBoolAttr(a.Value); ok {
				v := b
				node.Focused = &v
			}
		case "checked":
			if b, ok := parseBoolAttr(a.Value); ok {
				v := b
				node.Checked = &v
			}
		case "selected":
			if b, ok := parseBoolAttr(a.Value); ok {
				v := b
				node.Selected = &v
			}
		case "editable":
			if a.Value == "true" {
				editableAttr = true
			}
		case "showing-hint":
			if b, ok := parseBoolAttr(a.Value); ok {
				v := b
				showingHint = &v
			}
		}
	}

	// An empty secure field reports its hint as its text (UIA2 text = hint, showing-hint="true"). The hint is app
	// copy, not a value: clear Text so redaction does not collect it as a secret and blank the field's label (its
	// Name is the hint). Without showing-hint, the text equal to a non-empty hint is taken as the hint shown.
	if node.Password && secureShowsHint(node, showingHint) {
		node.Text = ""
	}

	if node.Class == "" {
		node.Class = se.Name.Local
	}
	node.Editable = editableAttr ||
		strings.HasSuffix(node.Class, "EditText") ||
		strings.HasSuffix(node.Class, "AutoCompleteTextView")

	return node, nil
}

// secureShowsHint reports whether a secure field shows its hint instead of a value: showing-hint when UIA2 gives it,
// else a non-empty hint equal to the text.
func secureShowsHint(node *driver.RawNode, showingHint *bool) bool {
	if showingHint != nil {
		return *showingHint
	}
	return node.Hint != "" && node.Text == node.Hint
}

func parseBoolAttr(v string) (bool, bool) {
	switch v {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

func parseBounds(s string) (driver.Bounds, error) {
	if len(s) < 9 || s[0] != '[' || s[len(s)-1] != ']' {
		return driver.Bounds{}, errcode.New(errcode.DriverError, fmt.Sprintf("malformed bounds %q", s))
	}
	inner := s[1 : len(s)-1]
	mid := strings.Index(inner, "][")
	if mid < 0 || strings.Contains(inner[mid+2:], "][") {
		return driver.Bounds{}, errcode.New(errcode.DriverError, fmt.Sprintf("malformed bounds %q", s))
	}

	l, t, ok := parseIntPair(inner[:mid])
	if !ok {
		return driver.Bounds{}, errcode.New(errcode.DriverError, fmt.Sprintf("malformed bounds %q", s))
	}
	r, b, ok := parseIntPair(inner[mid+2:])
	if !ok {
		return driver.Bounds{}, errcode.New(errcode.DriverError, fmt.Sprintf("malformed bounds %q", s))
	}
	return driver.Bounds{l, t, r, b}, nil
}

func parseIntPair(s string) (int, int, bool) {
	comma := strings.IndexByte(s, ',')
	if comma <= 0 || comma == len(s)-1 || strings.IndexByte(s[comma+1:], ',') >= 0 {
		return 0, 0, false
	}
	a, err := strconv.Atoi(s[:comma])
	if err != nil {
		return 0, 0, false
	}
	b, err := strconv.Atoi(s[comma+1:])
	if err != nil {
		return 0, 0, false
	}
	return a, b, true
}
