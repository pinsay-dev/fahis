package android

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// execHideKeyboard hides a visible on-screen keyboard with one Back, and does nothing when none is shown: a Back
// without a keyboard would leave the screen (D2).
func (d *Driver) execHideKeyboard(ctx context.Context) (driver.ActionResult, error) {
	shown, err := d.keyboardShown(ctx)
	if err != nil {
		return driver.ActionResult{}, err
	}
	if !shown {
		return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil // no keyboard: nothing dispatched
	}
	if err := d.cfg.UIA2.PressKeyCode(ctx, 4); err != nil { // KEYCODE_BACK
		return driver.ActionResult{}, err
	}
	if shown, err = d.keyboardShown(ctx); err != nil {
		return driver.ActionResult{}, err
	}
	if shown {
		return driver.ActionResult{}, errcode.New(errcode.DriverError, "on-screen keyboard still shown after Back")
	}
	return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
}

func (d *Driver) keyboardShown(ctx context.Context) (bool, error) {
	if d.cfg.ADB == nil {
		return false, errcode.New(errcode.DriverError, "hide_keyboard needs adb")
	}
	out, err := d.cfg.ADB.FastShell(ctx, d.cfg.Serial, "dumpsys window InputMethod")
	if err != nil {
		return false, err
	}
	return len(parseKeyboardRects(string(out))) > 0, nil
}

// skRegionRect matches one "(left,top,right,bottom)" rectangle of an SkRegion as dumpsys prints it.
var skRegionRect = regexp.MustCompile(`\((-?\d+),(-?\d+),(-?\d+),(-?\d+)\)`)

// requireKeyboardClear refuses a tap or long-press at pt when the visible on-screen keyboard takes touches there:
// the touch would reach the keyboard, not the target (T13). A keyboard whose area cannot be read is no evidence.
func (d *Driver) requireKeyboardClear(ctx context.Context, op string, pt [2]int) error {
	if d.cfg.ADB == nil {
		return nil
	}
	out, err := d.cfg.ADB.FastShell(ctx, d.cfg.Serial, "dumpsys window InputMethod")
	if err != nil {
		return nil
	}
	for _, r := range parseKeyboardRects(string(out)) {
		if pt[0] >= r[0] && pt[0] < r[2] && pt[1] >= r[1] && pt[1] < r[3] {
			return errcode.New(errcode.PreconditionFailed, fmt.Sprintf(
				"%s target is covered by the on-screen keyboard at its tap point; nothing was dispatched (hide the keyboard first, e.g. press_key back)", op)).
				WithOutcome(errcode.NotStarted)
		}
	}
	return nil
}

// parseKeyboardRects returns the screen rectangles where a visible InputMethod window takes touches, from
// `dumpsys window InputMethod` or `dumpsys window windows` output. nil: no visible keyboard, or its area is unreadable.
func parseKeyboardRects(out string) []driver.Bounds {
	var (
		rects []driver.Bounds
		block []string
		inIME bool
	)
	flush := func() {
		if inIME {
			rects = append(rects, imeBlockRects(block)...)
		}
		block = nil
	}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "Window #") {
			flush()
			inIME = strings.HasSuffix(line, " InputMethod}:")
			continue
		}
		if inIME {
			block = append(block, line)
		}
	}
	flush()
	return rects
}

// imeBlockRects reads one InputMethod window block. Visible: "isVisible=true", or (older dumps without that line)
// "mViewVisibility=0x0" and "mHasSurface=true". The touchable area follows mTouchableInsets: 0 frame, 1 frame minus
// the content insets, 2 frame minus the visible insets, 3 the "touchable region" SkRegion.
func imeBlockRects(lines []string) []driver.Bounds {
	var (
		visible, sawVisible, viewVisible, surface bool
		insets                                    = -1
		region                                    string
		frame, content, visibleIns                [4]int
		haveFrame, haveContent, haveVisibleIns    bool
	)
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "isVisible="):
			sawVisible, visible = true, l == "isVisible=true" || strings.HasPrefix(l, "isVisible=true ")
		case strings.HasPrefix(l, "mViewVisibility="):
			viewVisible = l == "mViewVisibility=0x0" || strings.HasPrefix(l, "mViewVisibility=0x0 ")
		case strings.HasPrefix(l, "mHasSurface="):
			surface = strings.HasPrefix(l, "mHasSurface=true")
		case strings.HasPrefix(l, "mTouchableInsets="):
			if f := strings.Fields(strings.TrimPrefix(l, "mTouchableInsets=")); len(f) > 0 {
				if n, err := strconv.Atoi(f[0]); err == nil {
					insets = n
				}
			}
		case strings.HasPrefix(l, "touchable region="):
			region = l
		case strings.HasPrefix(l, "Frames:") && !haveFrame:
			frame, haveFrame = bracketRect(l, "frame=")
		case strings.HasPrefix(l, "mFrame=") && !haveFrame:
			frame, haveFrame = bracketRect(l, "mFrame=")
		case strings.HasPrefix(l, "mGivenContentInsets="):
			content, haveContent = bracketRect(l, "mGivenContentInsets=")
			visibleIns, haveVisibleIns = bracketRect(l, "mGivenVisibleInsets=")
		}
	}
	if sawVisible && !visible || !sawVisible && !(viewVisible && surface) {
		return nil
	}
	var out []driver.Bounds
	add := func(l, t, r, b int) {
		if r > l && b > t {
			out = append(out, driver.Bounds{l, t, r, b})
		}
	}
	switch insets {
	case 3:
		for _, m := range skRegionRect.FindAllStringSubmatch(region, -1) {
			l, _ := strconv.Atoi(m[1])
			t, _ := strconv.Atoi(m[2])
			r, _ := strconv.Atoi(m[3])
			b, _ := strconv.Atoi(m[4])
			add(l, t, r, b)
		}
	case 0:
		if haveFrame {
			add(frame[0], frame[1], frame[2], frame[3])
		}
	case 1, 2:
		in, ok := content, haveContent
		if insets == 2 {
			in, ok = visibleIns, haveVisibleIns
		}
		if haveFrame && ok {
			add(frame[0]+in[0], frame[1]+in[1], frame[2]-in[2], frame[3]-in[3])
		}
	}
	return out
}

// bracketRect reads "<key>[a,b][c,d]" where key starts line or follows a space.
func bracketRect(line, key string) ([4]int, bool) {
	i := -1
	if strings.HasPrefix(line, key) {
		i = 0
	} else if j := strings.Index(line, " "+key); j >= 0 {
		i = j + 1
	}
	if i < 0 {
		return [4]int{}, false
	}
	var r [4]int
	if _, err := fmt.Sscanf(line[i+len(key):], "[%d,%d][%d,%d]", &r[0], &r[1], &r[2], &r[3]); err != nil {
		return [4]int{}, false
	}
	return r, true
}
