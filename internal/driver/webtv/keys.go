package webtv

import (
	"context"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// BackKey is the vendor BACK key, passed in by vendor packages.
type BackKey struct {
	Key  string
	Code int
}

// Vendor BACK keys.
var (
	TizenBack = BackKey{Key: "XF86Back", Code: 10009}
	WebOSBack = BackKey{Key: "GoBack", Code: 461}
)

type keySpec struct {
	key  string
	code int
	text string
}

func mapKey(name string, back BackKey) (keySpec, error) {
	switch name {
	case "UP":
		return keySpec{"ArrowUp", 38, ""}, nil
	case "DOWN":
		return keySpec{"ArrowDown", 40, ""}, nil
	case "LEFT":
		return keySpec{"ArrowLeft", 37, ""}, nil
	case "RIGHT":
		return keySpec{"ArrowRight", 39, ""}, nil
	case "SELECT":
		return keySpec{"Enter", 13, "\r"}, nil
	case "BACK":
		if back.Code == 0 {
			return keySpec{}, errcode.New(errcode.UnsupportedCapability, "BACK key not configured for this vendor")
		}
		return keySpec{back.Key, back.Code, ""}, nil
	}
	return keySpec{}, errcode.New(errcode.UnsupportedCapability, "HOME and system keys are unsupported on TV web")
}

func (d *Driver) pressKey(ctx context.Context, a driver.ResolvedAction) error {
	ks, err := mapKey(a.Key, d.opts.Back)
	if err != nil {
		return err
	}
	repeat := a.Repeat
	if repeat == 0 {
		repeat = 1
	}
	if repeat < 1 || repeat > 20 {
		return errcode.New(errcode.InvalidInput, "key repeat must be 1-20")
	}
	acked := false
	for range repeat {
		for _, typ := range []string{"keyDown", "keyUp"} {
			p := map[string]any{
				"type": typ, "key": ks.key, "code": ks.key,
				"windowsVirtualKeyCode": ks.code, "nativeVirtualKeyCode": ks.code,
			}
			if typ == "keyDown" && ks.text != "" {
				p["text"] = ks.text
				p["unmodifiedText"] = ks.text
			}
			out, err := d.client.do(ctx, "Input.dispatchKeyEvent", p, nil, false)
			if err != nil {
				return mutationErr(out, acked, err, "key press")
			}
			acked = true
		}
	}
	return nil
}
