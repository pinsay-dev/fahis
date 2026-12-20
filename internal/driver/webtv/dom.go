package webtv

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"time"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// ScriptVersion is the version of the embedded DOM scripts.
const ScriptVersion = 1

const maxObserveNodes = 50000

//go:embed scripts/observe.js
var observeScript string

//go:embed scripts/fill.js
var fillScript string

//go:embed scripts/erase.js
var eraseScript string

// Overflow holds client and scroll size of one element in screenshot pixels.
type Overflow struct{ ClientWidth, ClientHeight, ScrollWidth, ScrollHeight float64 }

type domNode struct {
	Parent      int    `json:"parent"`
	Handle      string `json:"handle"`
	Role        string `json:"role"`
	Tag         string `json:"tag"`
	ID          string `json:"id"`
	Label       string `json:"label"`
	Text        string `json:"text"`
	Placeholder string `json:"placeholder"`
	X           int    `json:"x"`
	Y           int    `json:"y"`
	W           int    `json:"w"`
	H           int    `json:"h"`
	Displayed   bool   `json:"displayed"`
	Enabled     bool   `json:"enabled"`
	Focusable   bool   `json:"focusable"`
	Focused     bool   `json:"focused"`
	Editable    bool   `json:"editable"`
	Password    bool   `json:"password"`
	Checkable   bool   `json:"checkable"`
	Checked     bool   `json:"checked"`
	Selected    bool   `json:"selected"`
	Heading     bool   `json:"heading"`
	Clickable   bool   `json:"clickable"`
	Scrollable  bool   `json:"scrollable"`
	Dir         string `json:"dir"`
	CW          int    `json:"cw"`
	CH          int    `json:"ch"`
	SW          int    `json:"sw"`
	SH          int    `json:"sh"`
}

type domObservation struct {
	V         int       `json:"v"`
	URL       string    `json:"url"`
	Lang      string    `json:"lang"`
	Dir       string    `json:"dir"`
	DPR       float64   `json:"dpr"`
	VW        float64   `json:"vw"`
	VH        float64   `json:"vh"`
	Truncated bool      `json:"truncated"`
	Nodes     []domNode `json:"nodes"`
}

// evalScript runs one fixed script as (<script>)(<args>) and returns the string it returns.
// With detail set, a script exception's text and description (each cut to 200 bytes) join the error; never set it
// for a script whose arguments may hold a secret.
// Without detail the call is sensitive (CallSensitive): no endpoint text reaches any error.
func evalScript(ctx context.Context, c *Client, script string, args any, detail bool) (string, callOutcome, error) {
	enc, err := json.Marshal(args)
	if err != nil {
		return "", callOutcome{}, errcode.New(errcode.InvalidInput, "cannot encode script arguments")
	}
	expr := "(" + script + ")(" + string(enc) + ")"
	var res struct {
		Result struct {
			Type  string          `json:"type"`
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	out, err := c.do(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "silent": true}, &res, !detail)
	if err != nil {
		return "", out, wrapCall(err)
	}
	if res.ExceptionDetails != nil {
		msg := "DOM script raised an exception"
		if detail {
			msg += ": " + truncateBytes(res.ExceptionDetails.Text, 200)
			if ex := res.ExceptionDetails.Exception; ex != nil && ex.Description != "" {
				msg += ": " + truncateBytes(ex.Description, 200)
			}
		}
		return "", out, errcode.New(errcode.DriverError, msg)
	}
	var s string
	if res.Result.Type != "string" || json.Unmarshal(res.Result.Value, &s) != nil {
		return "", out, errcode.New(errcode.DriverError, "DOM script returned no string")
	}
	return s, out, nil
}

// truncateBytes cuts s to at most n bytes on a rune boundary.
func truncateBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// wrapCall keeps typed errors and wraps CDP protocol errors as DRIVER_ERROR.
func wrapCall(err error) error {
	if _, ok := errcode.As(err); ok {
		return err
	}
	if _, ok := err.(*Error); ok { //nolint:errorlint // direct type check; wrapping is handled above
		return errcode.Wrap(errcode.DriverError, "CDP call failed", err)
	}
	return err
}

// mutationErr classifies a failed mutating call (SPEC §10.4). Once the request may have reached the endpoint,
// only a protocol error reply to the first event of an action proves that nothing ran (DRIVER_ERROR, not
// started); every other failure after dispatch, or after an acknowledged event, is UNCERTAIN_OUTCOME with
// outcome unknown. A failure before the request left keeps its code (not started). err must be free of secrets.
func mutationErr(out callOutcome, acked bool, err error, what string) error {
	switch {
	case acked, out.dispatched && !out.rejected:
		return errcode.Wrap(errcode.UncertainOutcome, what+" outcome unknown", err)
	case out.rejected:
		return wrapCall(err)
	}
	if _, ok := errcode.As(err); ok {
		return err
	}
	return errcode.Wrap(errcode.DriverError, what+" was not dispatched", err)
}

func parseObservation(payload string, opts Options, now time.Time) (driver.RawObservation, map[string]Overflow, error) {
	var d domObservation
	if err := strictjson.Decode([]byte(payload), &d, strictjson.Options{MaxBytes: 64 << 20, MaxDepth: 8}); err != nil {
		return driver.RawObservation{}, nil, errcode.Wrap(errcode.DriverError, "DOM observation is invalid", err)
	}
	if d.V != ScriptVersion {
		return driver.RawObservation{}, nil, errcode.New(errcode.DriverError, "DOM script version mismatch")
	}
	if d.Truncated {
		return driver.RawObservation{}, nil, errcode.New(errcode.ResourceLimit, "DOM observation truncated at the node limit")
	}
	if len(d.Nodes) == 0 {
		return driver.RawObservation{}, nil, errcode.New(errcode.DriverError, "page has no document element yet")
	}
	if len(d.Nodes) > maxObserveNodes {
		return driver.RawObservation{}, nil, errcode.New(errcode.ResourceLimit, "DOM observation exceeds the node limit")
	}
	for i, n := range d.Nodes {
		if (i == 0 && n.Parent != -1) || (i > 0 && (n.Parent < 0 || n.Parent >= i)) {
			return driver.RawObservation{}, nil, errcode.New(errcode.DriverError, fmt.Sprintf("DOM node %d has an invalid parent", i))
		}
		if n.W < 0 || n.H < 0 {
			return driver.RawObservation{}, nil, errcode.New(errcode.DriverError, fmt.Sprintf("DOM node %d has a negative size", i))
		}
	}
	app, warnings := opts.AppID, []string{}
	if !opts.Page.Matches(d.URL) {
		app = "web:" + redactedURL(d.URL)
		warnings = append(warnings, "the page left the target's document ("+opts.Page.String()+"): "+redactedURL(d.URL))
	}
	raws := make([]*driver.RawNode, len(d.Nodes))
	overflow := make(map[string]Overflow, len(d.Nodes))
	childCount := make([]int, len(d.Nodes))
	for i := range d.Nodes {
		n := &d.Nodes[i]
		class := "web:" + n.Role
		if n.Role == "" {
			class = "web:" + n.Tag
		}
		displayed, focused, selected := n.Displayed, n.Focused, n.Selected
		rn := &driver.RawNode{
			Class:              class,
			Package:            app,
			ResourceID:         n.ID,
			AccessibilityLabel: n.Label,
			Text:               n.Text,
			Hint:               n.Placeholder,
			Bounds:             driver.Bounds{max(0, n.X), max(0, n.Y), max(0, n.X+n.W), max(0, n.Y+n.H)},
			Enabled:            n.Enabled,
			Displayed:          &displayed,
			Focusable:          n.Focusable,
			Focused:            &focused,
			Clickable:          n.Clickable,
			Checkable:          n.Checkable,
			Selected:           &selected,
			Scrollable:         n.Scrollable,
			Editable:           n.Editable,
			Password:           n.Password,
			Heading:            n.Heading,
			LayoutDirection:    n.Dir,
			Handle:             n.Handle,
		}
		if n.Checkable {
			checked := n.Checked
			rn.Checked = &checked
		}
		if i > 0 {
			p := raws[n.Parent]
			rn.Index = childCount[n.Parent]
			childCount[n.Parent]++
			p.Children = append(p.Children, rn)
		}
		raws[i] = rn
		overflow[n.Handle] = Overflow{ClientWidth: float64(n.CW), ClientHeight: float64(n.CH),
			ScrollWidth: float64(n.SW), ScrollHeight: float64(n.SH)}
	}
	dir := ""
	if d.Dir == "ltr" || d.Dir == "rtl" {
		dir = d.Dir
	}
	obs := driver.RawObservation{
		Platform: opts.Platform,
		AppID:    app,
		Context:  driver.ContextWeb,
		Window:   d.URL,
		Viewport: driver.Viewport{Width: int(math.Round(d.VW * d.DPR)), Height: int(math.Round(d.VH * d.DPR)), Unit: "px"},
		Locale:   d.Lang, LayoutDirection: dir,
		Root: raws[0], NodeCount: len(raws), CapturedAt: now.UTC(), Warnings: warnings,
	}
	return obs, overflow, nil
}
