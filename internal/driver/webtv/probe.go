package webtv

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// probeMethod calls method with invalid params: method-not-found means missing, any other reply means present.
func probeMethod(ctx context.Context, c *Client, method string, params any) (bool, error) {
	err := c.Call(ctx, method, params, nil)
	if err == nil {
		return true, nil
	}
	var pe *Error
	if errors.As(err, &pe) {
		return !IsMethodNotFound(err), nil
	}
	return false, err
}

// Probe tests the actual CDP features (SPEC §5.6: a version string is not enough).
func Probe(ctx context.Context, c *Client, back BackKey) (driver.Capabilities, error) {
	runtime := false
	var ev struct {
		Result struct {
			Type  string          `json:"type"`
			Value json.RawMessage `json:"value"`
		} `json:"result"`
	}
	err := c.Call(ctx, "Runtime.evaluate", map[string]any{"expression": "1+1", "returnByValue": true}, &ev)
	switch {
	case err == nil:
		runtime = ev.Result.Type == "number" && string(ev.Result.Value) == "2"
	default:
		var pe *Error
		if !errors.As(err, &pe) {
			return nil, err
		}
	}
	input, err := probeMethod(ctx, c, "Input.dispatchKeyEvent", map[string]any{"type": "fahisProbe"})
	if err != nil {
		return nil, err
	}
	shot, err := probeMethod(ctx, c, "Page.captureScreenshot", map[string]any{"format": "fahisProbe"})
	if err != nil {
		return nil, err
	}

	rt := func() driver.Capability {
		if runtime {
			return driver.Supported()
		}
		return driver.Unsupported("Runtime.evaluate unavailable")
	}
	caps := driver.Capabilities{
		driver.CapTree: rt(), driver.CapDOM: rt(), driver.CapFocus: rt(),
		driver.CapLayoutDirection: rt(), driver.CapFill: rt(),
		driver.CapTap:               driver.Unsupported("touch is unsupported on TV web; move focus with press_dpad and press SELECT"),
		driver.CapLongPress:         driver.Unsupported("touch is unsupported on TV web; move focus with press_dpad and press SELECT"),
		driver.CapPhysicalSwipe:     driver.Unsupported("touch swipe and navigation are unsupported on TV web"),
		driver.CapLogicalNavigation: driver.Unsupported("touch swipe and navigation are unsupported on TV web"),
		driver.CapVideo:             driver.Unsupported("not available on TV web"),
		driver.CapAppInstall:        driver.Unsupported("app lifecycle belongs to the vendor CLI"),
		driver.CapAppReset:          driver.Unsupported("app lifecycle belongs to the vendor CLI"),
		driver.CapDeepLink:          driver.Unsupported("not available on TV web"),
		driver.CapMediaPush:         driver.Unsupported("not available on TV web"),
		driver.CapPermissions:       driver.Unsupported("not available on TV web"),
	}
	if runtime {
		caps[driver.CapUnicodeInput] = driver.Limited("DOM value editing; no native keyboard-event fidelity")
	} else {
		caps[driver.CapUnicodeInput] = driver.Unsupported("Runtime.evaluate unavailable")
	}
	switch {
	case !input:
		caps[driver.CapDPad] = driver.Unsupported("Input.dispatchKeyEvent unavailable")
	case back.Code == 0:
		caps[driver.CapDPad] = driver.Limited("BACK key not configured for this vendor")
	default:
		caps[driver.CapDPad] = driver.Supported()
	}
	if input {
		caps[driver.CapKeyPress] = driver.Limited("enter, back, backspace and tab only")
	} else {
		caps[driver.CapKeyPress] = driver.Unsupported("Input.dispatchKeyEvent unavailable")
	}
	if shot {
		caps[driver.CapScreenshot] = driver.Supported()
	} else {
		caps[driver.CapScreenshot] = driver.Unsupported("Page.captureScreenshot unavailable")
	}
	if err := caps.Validate(); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "invalid probed capabilities", err)
	}
	return caps, nil
}
