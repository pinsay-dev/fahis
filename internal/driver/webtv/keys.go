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

// tizenMediaKeys are the Samsung Tizen TV media keys (SPEC §5): standard key names, Tizen key codes.
var tizenMediaKeys = map[string]keySpec{
	"MEDIA_PLAY":         {"MediaPlay", 415, ""},
	"MEDIA_PAUSE":        {"MediaPause", 19, ""},
	"MEDIA_PLAY_PAUSE":   {"MediaPlayPause", 10252, ""},
	"MEDIA_STOP":         {"MediaStop", 413, ""},
	"MEDIA_FAST_FORWARD": {"MediaFastForward", 417, ""},
	"MEDIA_REWIND":       {"MediaRewind", 412, ""},
	"MEDIA_NEXT":         {"MediaTrackNext", 10233, ""},
	"MEDIA_PREVIOUS":     {"MediaTrackPrevious", 10232, ""},
}

// tizenKeyboardKeys are the Done and Cancel keys of the Samsung TV keyboard. Samsung documents their key codes only
// (developer.samsung.com/smarttv/develop/guides/user-interaction/keyboardime.html), so the page reads the standard's "Unidentified" as the key.
var tizenKeyboardKeys = map[string]keySpec{
	"IME_DONE":   {"Unidentified", 65376, ""},
	"IME_CANCEL": {"Unidentified", 65385, ""},
}

// colorKeys are the four color keys of a TV remote: the standard key names, and the key codes Tizen and webOS both use.
var colorKeys = map[string]keySpec{
	"RED":    {"ColorF0Red", 403, ""},
	"GREEN":  {"ColorF1Green", 404, ""},
	"YELLOW": {"ColorF2Yellow", 405, ""},
	"BLUE":   {"ColorF3Blue", 406, ""},
}

// keyboardKey reports whether name is a press_key key (ENTER, DEL, TAB) rather than a remote key.
func keyboardKey(name string) bool { return name == "ENTER" || name == "DEL" || name == "TAB" }

func mapKey(name string, platform driver.Platform, back BackKey) (keySpec, error) {
	switch name {
	case "UP":
		return keySpec{"ArrowUp", 38, ""}, nil
	case "DOWN":
		return keySpec{"ArrowDown", 40, ""}, nil
	case "LEFT":
		return keySpec{"ArrowLeft", 37, ""}, nil
	case "RIGHT":
		return keySpec{"ArrowRight", 39, ""}, nil
	case "SELECT", "ENTER":
		return keySpec{"Enter", 13, "\r"}, nil
	case "DEL":
		return keySpec{"Backspace", 8, ""}, nil
	case "TAB":
		return keySpec{"Tab", 9, ""}, nil
	case "BACK":
		if back.Code == 0 {
			return keySpec{}, errcode.New(errcode.UnsupportedCapability, "BACK key not configured for this vendor")
		}
		return keySpec{back.Key, back.Code, ""}, nil
	}
	if ks, ok := colorKeys[name]; ok {
		return ks, nil
	}
	if ks, ok := tizenMediaKeys[name]; ok {
		if platform == driver.Tizen {
			return ks, nil
		}
		return keySpec{}, errcode.New(errcode.UnsupportedCapability, "key "+name+" is not supported on "+string(platform))
	}
	if ks, ok := tizenKeyboardKeys[name]; ok {
		if err := driver.CheckKeyPlatform(name, platform); err != nil {
			return keySpec{}, err
		}
		return ks, nil
	}
	return keySpec{}, errcode.New(errcode.UnsupportedCapability, "HOME, SEARCH and system keys are unsupported on TV web")
}

func (d *Driver) pressKey(ctx context.Context, a driver.ResolvedAction) error {
	ks, err := mapKey(a.Key, d.opts.Platform, d.opts.Back)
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
			// No nativeVirtualKeyCode: Chrome on macOS takes it for a Mac key and hides the page when the page leaves the key unhandled.
			p := map[string]any{
				"type": typ, "key": ks.key, "code": ks.key,
				"windowsVirtualKeyCode": ks.code,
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
