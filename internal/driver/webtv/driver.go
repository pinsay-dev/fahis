package webtv

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/png" // PNG decoding for screenshot dimensions
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Options configures a Driver.
type Options struct {
	Platform driver.Platform // driver.Tizen or driver.WebOS
	AppID    string
	Back     BackKey
	Page     PageMatcher      // the document of the app; zero = every document is the app (webOS)
	Now      func() time.Time // nil = time.Now
	// FocusClass is the CSS class the app marks its focused element with; "" = the browser's real focus. With it set,
	// the class is the only source of focus.
	FocusClass string
	// PageWS is the page's own WebSocket address, for ReadConsole's second connection; "" = the console cannot be read.
	PageWS string
}

// Driver automates one TV web page through CDP.
type Driver struct {
	client *Client
	opts   Options
	caps   driver.Capabilities
	mu     sync.Mutex
	last   map[string]Overflow
}

var _ driver.Driver = (*Driver)(nil)

// New probes the page once and caches its capabilities.
func New(ctx context.Context, c *Client, opts Options) (*Driver, error) {
	if opts.Platform != driver.Tizen && opts.Platform != driver.WebOS {
		return nil, errcode.New(errcode.InvalidInput, "web TV platform must be tizen or webos")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	caps, err := Probe(ctx, c, opts.Back)
	if err != nil {
		return nil, err
	}
	return &Driver{client: c, opts: opts, caps: caps}, nil
}

// Capabilities returns the probed capabilities.
func (d *Driver) Capabilities(context.Context) (driver.Capabilities, error) {
	out := make(driver.Capabilities, len(d.caps))
	for k, v := range d.caps {
		out[k] = v
	}
	return out, nil
}

func (d *Driver) need(name driver.CapabilityName, allowLimited bool) error {
	c := d.caps.Get(name)
	if c.Status == driver.StatusSupported || (allowLimited && c.Status == driver.StatusLimited) {
		return nil
	}
	return errcode.New(errcode.UnsupportedCapability, string(name)+" unsupported: "+c.Reason)
}

// Observe reads the DOM with the fixed observe script.
func (d *Driver) Observe(ctx context.Context, _ driver.ObserveOptions) (driver.RawObservation, error) {
	if err := d.need(driver.CapTree, false); err != nil {
		return driver.RawObservation{}, err
	}
	s, _, err := evalScript(ctx, d.client, observeScript, map[string]any{"maxNodes": maxObserveNodes, "focusClass": d.opts.FocusClass}, true)
	if err != nil {
		return driver.RawObservation{}, err
	}
	obs, overflow, err := parseObservation(s, d.opts, d.opts.Now())
	if err != nil {
		return driver.RawObservation{}, err
	}
	d.mu.Lock()
	d.last = overflow
	d.mu.Unlock()
	return obs, nil
}

// Overflow returns the metrics of handle from the last Observe.
func (d *Driver) Overflow(handle string) (Overflow, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	o, ok := d.last[handle]
	return o, ok
}

// LastOverflow returns the DOM metrics of the last Observe, by element handle. The map is never changed after
// Observe stored it (each Observe stores a new map), so callers may keep it.
func (d *Driver) LastOverflow() map[string]Overflow {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.last
}

// Execute performs press_key, fill and erase_text; every other kind is unsupported.
func (d *Driver) Execute(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	start := d.opts.Now()
	switch a.Kind {
	case driver.KindPressKey:
		capName := driver.CapDPad
		if keyboardKey(a.Key) {
			capName = driver.CapKeyPress
		}
		if err := d.need(capName, true); err != nil {
			return driver.ActionResult{}, err
		}
		if err := d.pressKey(ctx, a); err != nil {
			return driver.ActionResult{}, err
		}
		return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: start, Duration: d.opts.Now().Sub(start)}, nil
	case driver.KindHideKeyboard:
		return driver.ActionResult{}, errcode.New(errcode.UnsupportedCapability, "hide_keyboard is unsupported on TV web")
	case driver.KindFill:
		if err := d.need(driver.CapFill, false); err != nil {
			return driver.ActionResult{}, err
		}
		if a.InputMode == "ime" {
			return driver.ActionResult{}, errcode.New(errcode.UnsupportedCapability, "ime input is unsupported on TV web")
		}
		if a.Handle == "" {
			return driver.ActionResult{}, errcode.New(errcode.InvalidInput, "fill needs an element handle")
		}
		s, out, err := evalScript(ctx, d.client, fillScript, map[string]any{"handle": a.Handle, "text": a.Text, "replace": a.Replace}, false)
		if err != nil {
			return driver.ActionResult{}, mutationErr(out, false, err, "fill")
		}
		r, err := decodeFillResult(s)
		if err != nil {
			// The script ran: the field may have changed.
			return driver.ActionResult{}, err
		}
		if !r.found {
			return driver.ActionResult{}, errcode.New(errcode.StaleReference, "element handle no longer resolves")
		}
		if !r.editable {
			return driver.ActionResult{}, errcode.New(errcode.PreconditionFailed, "element is not editable")
		}
		ver := driver.VerificationMismatch
		if r.match {
			ver = driver.VerificationVerified
		}
		return driver.ActionResult{Outcome: driver.OutcomeConfirmed, Verification: ver, InputMode: "set_text",
			DispatchedAt: start, Duration: d.opts.Now().Sub(start)}, nil
	case driver.KindEraseText:
		if err := d.need(driver.CapFill, false); err != nil {
			return driver.ActionResult{}, err
		}
		if a.Handle == "" {
			return driver.ActionResult{}, errcode.New(errcode.InvalidInput, "erase_text needs an element handle")
		}
		if a.Chars < 0 {
			return driver.ActionResult{}, errcode.New(errcode.InvalidInput, "erase_text chars must be 0 or more")
		}
		s, out, err := evalScript(ctx, d.client, eraseScript, map[string]any{"handle": a.Handle, "chars": a.Chars}, false)
		if err != nil {
			return driver.ActionResult{}, mutationErr(out, false, err, "erase_text")
		}
		r, err := decodeFillResult(s)
		if err != nil {
			return driver.ActionResult{}, err
		}
		if !r.found {
			return driver.ActionResult{}, errcode.New(errcode.StaleReference, "element handle no longer resolves")
		}
		if !r.editable {
			return driver.ActionResult{}, errcode.New(errcode.PreconditionFailed, "element is not editable")
		}
		ver := driver.VerificationMismatch
		if r.match {
			ver = driver.VerificationVerified
		}
		return driver.ActionResult{Outcome: driver.OutcomeConfirmed, Verification: ver,
			DispatchedAt: start, Duration: d.opts.Now().Sub(start)}, nil
	}
	return driver.ActionResult{}, errcode.New(errcode.UnsupportedCapability, "action "+string(a.Kind)+" is unsupported on TV web")
}

type fillResult struct{ found, editable, match bool }

// decodeFillResult decodes the fill script's string exactly: the member set is {found}, {found, editable} or
// {found, editable, match}, every value a JSON boolean (null is malformed). Failures are UNCERTAIN_OUTCOME with
// fixed text: the script ran, so the field may have changed, and rejected content cannot leak.
func decodeFillResult(s string) (fillResult, error) {
	malformed := func() (fillResult, error) {
		return fillResult{}, errcode.New(errcode.UncertainOutcome, "fill result malformed")
	}
	var raw map[string]json.RawMessage
	if strictjson.Decode([]byte(s), &raw, strictjson.Options{MaxBytes: 4 << 10, MaxDepth: 32}) != nil {
		return malformed()
	}
	var names [3]string
	n := 0
	for _, k := range []string{"found", "editable", "match"} {
		if _, ok := raw[k]; ok {
			names[n] = k
			n++
		}
	}
	// Exact set: a prefix of found, editable, match (found is required), and nothing else.
	if n == 0 || names[0] != "found" || n != len(raw) || (n >= 2 && names[1] != "editable") || (n == 3 && names[2] != "match") {
		return malformed()
	}
	var v [3]bool
	for i := range n {
		if err := json.Unmarshal(raw[names[i]], &v[i]); err != nil || string(raw[names[i]]) == "null" {
			return malformed()
		}
	}
	switch {
	case !v[0]:
		if n != 1 {
			return malformed()
		}
		return fillResult{}, nil
	case n == 1:
		return malformed()
	case !v[1]:
		if n != 2 {
			return malformed()
		}
		return fillResult{found: true}, nil
	case n != 3:
		return malformed()
	}
	return fillResult{found: true, editable: true, match: v[2]}, nil
}

// Screenshot captures a PNG of the page.
func (d *Driver) Screenshot(ctx context.Context) (driver.Image, error) {
	if err := d.need(driver.CapScreenshot, false); err != nil {
		return driver.Image{}, err
	}
	var res struct {
		Data string `json:"data"`
	}
	if err := d.client.Call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"}, &res); err != nil {
		return driver.Image{}, wrapCall(err)
	}
	if base64.StdEncoding.DecodedLen(len(res.Data)) > 64<<20 {
		return driver.Image{}, errcode.New(errcode.ResourceLimit, "screenshot exceeds 64 MiB")
	}
	raw, err := base64.StdEncoding.DecodeString(res.Data)
	if err != nil {
		return driver.Image{}, errcode.Wrap(errcode.DriverError, "screenshot is not base64", err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || format != "png" {
		return driver.Image{}, errcode.New(errcode.DriverError, "screenshot is not a PNG")
	}
	return driver.Image{PNG: raw, Width: cfg.Width, Height: cfg.Height}, nil
}

// Close closes the CDP client. Idempotent.
func (d *Driver) Close(context.Context) error { return d.client.Close() }
