package apple

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Source limits (same bounds as the Android parser).
const (
	MaxSourceBytes    = 8 << 20
	MaxSourceElements = 50_000
	MaxSourceDepth    = 256

	maxCoord = 1 << 30
	typeNS   = "XCUIElementType"
)

// SourceOptions controls ParseSource.
type SourceOptions struct {
	// Scale is screenshot pixels per WDA point: screenshot PNG width / window width in points. Must be in (0, 4].
	Scale    float64
	Platform driver.Platform
}

// ParseSource turns WDA XML (GET /session/{id}/source?format=xml) into a RawNode tree in screenshot pixels and
// returns the number of elements.
//
// Identity: label -> AccessibilityLabel, value -> Text, placeholderValue -> Hint. WDA 16.16.0 has no identifier
// attribute in its XML; its "name" is the accessibility identifier when one is set and the label otherwise, so
// ResourceID is name when name != label and "" otherwise.
func ParseSource(data []byte, opts SourceOptions) (root *driver.RawNode, nodes int, err error) {
	if !(opts.Scale > 0 && opts.Scale <= 4) {
		return nil, 0, errcode.New(errcode.InvalidInput, "scale must be in (0, 4]")
	}
	if len(data) > MaxSourceBytes {
		return nil, 0, errcode.New(errcode.ResourceLimit, fmt.Sprintf("source exceeds %d bytes", MaxSourceBytes))
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var stack []*driver.RawNode
	// Appium's source wraps the app in <AppiumAUT>: it is neither a node nor a depth level and has one child.
	wrapper, first := false, true
	for {
		tok, terr := dec.Token()
		if terr == io.EOF {
			break
		}
		if terr != nil {
			// The decoder's text can quote raw (possibly secret) UI content; report only the offset.
			return nil, 0, errcode.New(errcode.InvalidInput, fmt.Sprintf("malformed WDA source XML near byte %d", dec.InputOffset()))
		}
		switch t := tok.(type) {
		case xml.Directive:
			return nil, 0, errcode.New(errcode.InvalidInput, "source contains a DTD or entity declaration")
		case xml.ProcInst:
			if t.Target != "xml" || root != nil {
				return nil, 0, errcode.New(errcode.InvalidInput, "source contains a processing instruction")
			}
		case xml.CharData:
			if len(stack) == 0 && len(bytes.TrimSpace(t)) > 0 {
				return nil, 0, errcode.New(errcode.InvalidInput, "source has text outside the root element")
			}
		case xml.StartElement:
			if first && t.Name.Local == "AppiumAUT" {
				first, wrapper = false, true
				continue
			}
			first = false
			if len(stack) == 0 && root != nil {
				return nil, 0, errcode.New(errcode.InvalidInput, "source has more than one root element")
			}
			if nodes++; nodes > MaxSourceElements {
				return nil, 0, errcode.New(errcode.ResourceLimit, fmt.Sprintf("source exceeds %d elements", MaxSourceElements))
			}
			if len(stack)+1 > MaxSourceDepth {
				return nil, 0, errcode.New(errcode.ResourceLimit, fmt.Sprintf("source exceeds depth %d", MaxSourceDepth))
			}
			if !strings.HasPrefix(t.Name.Local, typeNS) {
				return nil, 0, errcode.New(errcode.DriverError, "source is not WDA XML: unexpected element name")
			}
			pos := 0
			if len(stack) > 0 {
				pos = len(stack[len(stack)-1].Children)
			}
			n, perr := buildNode(t, pos, opts.Scale)
			if perr != nil {
				return nil, 0, perr
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.Children = append(p.Children, n)
				if n.ScrollIndicator && !p.Scrollable {
					n.ScrollIndicator = false
				}
			} else {
				n.ScrollIndicator = false
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			if wrapper && len(stack) == 0 {
				continue // the AppiumAUT wrapper closes
			}
			stack = stack[:len(stack)-1]
		}
	}
	// A parent whose only child repeats its identity and bounds carries none of its own (SwiftUI wraps controls in an
	// Other, or on iOS 26.2 a labelled container, with the control's name, label and frame): selectors match the child.
	// A control keeps its identity over a child of another type (a Button over its own StaticText label).
	// Plain layers between the two (anonymousLayer) are looked through. A wrapper never gives its identity to a hidden child.
	var clearWrappers func(n *driver.RawNode)
	clearWrappers = func(n *driver.RawNode) {
		// A wrapper with its own value or placeholder keeps its identity, so a sensitive id still redacts that text.
		if len(n.Children) == 1 && (n.ResourceID != "" || n.AccessibilityLabel != "") && n.Text == "" && n.Hint == "" {
			c := n.Children[0]
			// SwiftUI may put anonymous layers between a labelled wrapper and the control that repeats its identity (an iOS 26.5
			// toolbar button): look through them. Only a plain layer qualifies (see anonymousLayer), so nothing the distiller
			// keeps or prunes on its own leaves the wrapper's privacy scope.
			for anonymousLayer(c, n.Bounds) {
				c = c.Children[0]
			}
			// A hidden child would be pruned with its subtree, leaving the frame without a sensitive element to mask.
			if c.ResourceID == n.ResourceID && c.AccessibilityLabel == n.AccessibilityLabel && c.Bounds == n.Bounds &&
				(c.Displayed == nil || *c.Displayed) && (!controlClass(n.Class) || n.Class == c.Class) {
				n.ResourceID, n.AccessibilityLabel = "", ""
			}
		}
		for _, c := range n.Children {
			clearWrappers(c)
		}
	}
	if root != nil {
		clearWrappers(root)
	}
	if root == nil {
		return nil, 0, errcode.New(errcode.InvalidInput, "source has no root element")
	}
	return root, nodes, nil
}

// anonymousLayer reports whether c is a plain layer clearWrappers may look through: a visible, unselected, unfocused Other
// with one child, the given frame, and no name, label, value or placeholder.
func anonymousLayer(c *driver.RawNode, frame driver.Bounds) bool {
	return c.Class == typeNS+"Other" && c.ResourceID == "" && c.AccessibilityLabel == "" && c.Text == "" && c.Hint == "" &&
		c.Bounds == frame && len(c.Children) == 1 &&
		(c.Displayed == nil || *c.Displayed) && (c.Selected == nil || !*c.Selected) && (c.Focused == nil || !*c.Focused)
}

// controlClass reports whether an XCUIElementType is a control a selector means by itself (it keeps its identity over a
// child of another type that repeats it).
func controlClass(class string) bool {
	switch strings.TrimPrefix(class, typeNS) {
	case "Button", "Key", "Tab", "MenuItem", "Link", "TextField", "SecureTextField", "SearchField", "TextView",
		"Switch", "Toggle", "CheckBox", "RadioButton", "Cell", "Slider", "Stepper", "SegmentedControl", "Picker", "PickerWheel":
		return true
	}
	return false
}

func buildNode(el xml.StartElement, pos int, scale float64) (*driver.RawNode, error) {
	attrs := make(map[string]string, len(el.Attr))
	for _, a := range el.Attr {
		attrs[a.Name.Local] = a.Value
	}
	n := &driver.RawNode{
		Class:              el.Name.Local,
		AccessibilityLabel: attrs["label"],
		Text:               attrs["value"],
		Hint:               attrs["placeholderValue"],
		Enabled:            attrs["enabled"] == "true",
		Index:              pos,
	}
	if name := attrs["name"]; name != attrs["label"] {
		n.ResourceID = name
	}
	flag := func(key string) *bool {
		v, ok := attrs[key]
		if !ok {
			return nil
		}
		b := v == "true"
		return &b
	}
	n.Displayed, n.Focused, n.Selected = flag("visible"), flag("focused"), flag("selected")
	// iOS draws a scroll indicator as an unnamed-by-the-app "Other" with the Adjustable trait, inside the scroll
	// container (its label, e.g. "Vertical scroll bar, 3 pages", and its "0%" value are localized system text):
	// ParseSource keeps the flag only when the parent scrolls.
	n.ScrollIndicator = n.Class == typeNS+"Other" && attrs["accessible"] == "false" && slices.Contains(strings.FieldsFunc(attrs["traits"], func(r rune) bool { return r == ',' || r == ' ' }), "Adjustable")

	if v, ok := attrs["index"]; ok {
		i, err := strconv.Atoi(v)
		if err != nil {
			return nil, errcode.New(errcode.DriverError, `source attribute "index" is not an integer`)
		}
		n.Index = i
	}
	var f [4]float64
	for i, key := range [4]string{"x", "y", "width", "height"} {
		v, ok := attrs[key]
		if !ok {
			continue
		}
		x, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, errcode.New(errcode.DriverError, fmt.Sprintf("source attribute %q is not a number", key))
		}
		f[i] = x
	}
	px := func(v float64) int { return int(math.Min(math.Max(math.Round(v*scale), 0), maxCoord)) }
	left, top := px(f[0]), px(f[1])
	n.Bounds = driver.Bounds{left, top, max(px(f[0]+f[2]), left), max(px(f[1]+f[3]), top)}

	switch strings.TrimPrefix(n.Class, typeNS) {
	case "SecureTextField":
		n.Password, n.Editable = true, true
		// An empty secure field reports its placeholder as its value (WDA: value = placeholderValue; a typed one reads
		// as bullets). The placeholder is app copy, not a value: clear Text so redaction does not collect it as a
		// secret and blank the field's name (its Name is the placeholder), as on Android (T21 probe, iOS 26.5).
		if n.Hint != "" && n.Text == n.Hint {
			n.Text = ""
		}
	case "TextField", "SearchField", "TextView":
		n.Editable = true
	case "Button", "Cell", "Link", "Tab", "Key", "MenuItem":
		n.Clickable = true
	case "Switch", "Toggle", "CheckBox":
		n.Checkable = true
		if n.Class == typeNS+"Switch" {
			n.Clickable = true
		}
		switch attrs["value"] {
		case "1":
			t := true
			n.Checked = &t
		case "0":
			f := false
			n.Checked = &f
		}
	case "ScrollView", "Table", "CollectionView":
		n.Scrollable = true
	}
	return n, nil
}
