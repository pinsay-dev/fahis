package action

import (
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// Resolve normalizes a and resolves its subject against fresh (using store.ResolveFresh for refs and
// selector.Resolve for selectors), enforcing policy and direction rules. It never matches fuzzily.
func Resolve(a Action, snap *snapshot.Snapshot, store *snapshot.Store, fresh *snapshot.Snapshot, policy Policy) (driver.ResolvedAction, error) {
	if err := a.Normalize(); err != nil {
		return driver.ResolvedAction{}, err
	}
	if fresh == nil {
		return driver.ResolvedAction{}, errcode.New(errcode.DriverError, "fresh snapshot is required")
	}

	ra := driver.ResolvedAction{
		SnapshotID: fresh.SnapshotID,
		CapturedAt: fresh.CapturedAt,
		AppID:      fresh.AppID,
		Context:    fresh.Context,
		Window:     fresh.Window(),
	}

	// Subject and input actions act on whatever app is in the foreground now (BACK/HOME, an app switch or a
	// notification can change it), so that app must be allowed; an unknown foreground app never authorizes input.
	// launch and terminate check their own target app below instead.
	switch a.Op {
	case OpTap, OpLongPress, OpFill, OpSwipe, OpNavigate, OpPressDPad, OpPressKey, OpHideKeyboard, OpEraseText:
		if !policy.AllowsApp(fresh.AppID) {
			return driver.ResolvedAction{}, errcode.New(errcode.PolicyDenied,
				fmt.Sprintf("foreground app %q is not allowed by policy", fresh.AppID))
		}
	}

	switch a.Op {
	case OpTap:
		el, err := resolveTarget(a.Target, store, fresh)
		if err != nil {
			return driver.ResolvedAction{}, err
		}
		if err := requireEnabled(el, "tap"); err != nil {
			return driver.ResolvedAction{}, err
		}
		if err := requireUncovered(el, fresh, "tap"); err != nil {
			return driver.ResolvedAction{}, err
		}
		ra.Kind = driver.KindTap
		setSubject(&ra, el, false)
		return ra, nil

	case OpLongPress:
		el, err := resolveTarget(a.Target, store, fresh)
		if err != nil {
			return driver.ResolvedAction{}, err
		}
		if err := requireEnabled(el, "long-press"); err != nil {
			return driver.ResolvedAction{}, err
		}
		if err := requireUncovered(el, fresh, "long-press"); err != nil {
			return driver.ResolvedAction{}, err
		}
		ra.Kind = driver.KindLongPress
		ra.DurationMs = *a.DurationMs
		setSubject(&ra, el, false)
		return ra, nil

	case OpFill:
		if a.InputMode == InputModeIME && fresh.Platform != driver.Android && fresh.Platform != driver.AndroidTV {
			return driver.ResolvedAction{}, errcode.New(errcode.UnsupportedCapability,
				fmt.Sprintf("inputMode ime is not supported on platform %s", fresh.Platform))
		}
		el, err := resolveTarget(a.Target, store, fresh)
		if err != nil {
			return driver.ResolvedAction{}, err
		}
		if err := requireFillable(el); err != nil {
			return driver.ResolvedAction{}, err
		}
		ra.Kind = driver.KindFill
		ra.Replace = *a.Replace
		ra.InputMode = a.InputMode
		if a.SecretEnv != "" {
			if !policy.AllowsSecretEnv(a.SecretEnv) {
				return driver.ResolvedAction{}, errcode.New(errcode.PolicyDenied,
					fmt.Sprintf("secretEnv %q is not allowed by policy", a.SecretEnv))
			}
			val, ok := os.LookupEnv(a.SecretEnv)
			if !ok {
				return driver.ResolvedAction{}, errcode.New(errcode.InvalidInput,
					fmt.Sprintf("secretEnv %q is not set", a.SecretEnv))
			}
			if len(val) > MaxFillBytes {
				return driver.ResolvedAction{}, errcode.New(errcode.InvalidInput,
					fmt.Sprintf("secretEnv %q exceeds %d bytes", a.SecretEnv, MaxFillBytes))
			}
			ra.Text = val
			ra.Secret = true
		} else {
			ra.Text = *a.Text
			ra.Secret = false
		}
		setSubject(&ra, el, ra.Secret)
		return ra, nil

	case OpSwipe:
		ra.Kind = driver.KindSwipe
		ra.DurationMs = *a.DurationMs
		bounds := driver.Bounds{0, 0, fresh.Viewport.Width, fresh.Viewport.Height}
		if a.Target != nil {
			el, err := resolveTarget(a.Target, store, fresh)
			if err != nil {
				return driver.ResolvedAction{}, err
			}
			setSubject(&ra, el, false)
			bounds = el.Bounds
		}
		if bounds.Width() <= 0 || bounds.Height() <= 0 {
			return driver.ResolvedAction{}, errcode.New(errcode.DriverError, "swipe bounds are empty")
		}
		ra.From, ra.To = swipePoints(bounds, a.Direction, *a.Distance)
		return ra, nil

	case OpNavigate:
		el, err := resolveTarget(a.Target, store, fresh)
		if err != nil {
			return driver.ResolvedAction{}, err
		}
		forward, err := forwardDirection(el, a.ForwardSwipe)
		if err != nil {
			return driver.ResolvedAction{}, err
		}
		physDir := forward
		if a.Direction == "back" {
			physDir = oppositeHorizontal(forward)
		}
		if el.Bounds.Width() <= 0 || el.Bounds.Height() <= 0 {
			return driver.ResolvedAction{}, errcode.New(errcode.DriverError, "navigate container bounds are empty")
		}
		ra.Kind = driver.KindSwipe
		ra.DurationMs = DefaultSwipeDurationMs
		setSubject(&ra, el, false)
		ra.From, ra.To = swipePoints(el.Bounds, physDir, DefaultSwipeDistance)
		return ra, nil

	case OpPressDPad:
		ra.Kind = driver.KindPressKey
		ra.Key = a.Key
		ra.Repeat = *a.Repeat
		return ra, nil

	case OpLaunch:
		if !policy.AllowsApp(a.AppID) {
			return driver.ResolvedAction{}, errcode.New(errcode.PolicyDenied,
				fmt.Sprintf("appId %q is not allowed by policy", a.AppID))
		}
		ra.Kind = driver.KindLaunch
		ra.TargetApp = driver.AppID(a.AppID)
		ra.ClearState = a.ClearState != nil && *a.ClearState
		if len(a.Permissions) > 0 {
			ra.Permissions = maps.Clone(a.Permissions)
		}
		if len(a.Arguments) > 0 {
			args, err := resolveArguments(a.Arguments, policy)
			if err != nil {
				return driver.ResolvedAction{}, err
			}
			ra.Arguments = args
		}
		return ra, nil

	case OpOpenLink, OpClearState:
		if !policy.AllowsApp(a.AppID) {
			return driver.ResolvedAction{}, errcode.New(errcode.PolicyDenied,
				fmt.Sprintf("appId %q is not allowed by policy", a.AppID))
		}
		ra.TargetApp = driver.AppID(a.AppID)
		if a.Op == OpOpenLink {
			ra.Kind = driver.KindOpenLink
			ra.URL = a.URL
		} else {
			ra.Kind = driver.KindClearState
		}
		return ra, nil

	case OpPressKey:
		ra.Kind = driver.KindPressKey
		ra.Key = pressKeyNames[a.Key]
		ra.Repeat = *a.Repeat
		return ra, nil

	case OpHideKeyboard:
		ra.Kind = driver.KindHideKeyboard
		return ra, nil

	case OpEraseText:
		el, err := resolveTarget(a.Target, store, fresh)
		if err != nil {
			return driver.ResolvedAction{}, err
		}
		if err := requireFillable(el); err != nil {
			return driver.ResolvedAction{}, err
		}
		ra.Kind = driver.KindEraseText
		if a.Chars != nil {
			ra.Chars = *a.Chars
		}
		setSubject(&ra, el, false)
		return ra, nil

	case OpAddMedia:
		if !filepath.IsAbs(a.MediaRoot) {
			return driver.ResolvedAction{}, errcode.New(errcode.InvalidInput, "add_media files must be confined to a folder before dispatch")
		}
		for _, f := range a.Files {
			if filepath.IsAbs(f) {
				return driver.ResolvedAction{}, errcode.New(errcode.InvalidInput, "add_media files must be relative names inside the folder")
			}
		}
		ra.Kind = driver.KindAddMedia
		ra.MediaRoot = a.MediaRoot
		ra.Files = slices.Clone(a.Files)
		return ra, nil

	case OpTerminate:
		if !policy.AllowsApp(a.AppID) {
			return driver.ResolvedAction{}, errcode.New(errcode.PolicyDenied,
				fmt.Sprintf("appId %q is not allowed by policy", a.AppID))
		}
		ra.Kind = driver.KindTerminate
		ra.TargetApp = driver.AppID(a.AppID)
		return ra, nil

	case OpWait, OpAssert:
		return driver.ResolvedAction{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("action %q is evaluated by the caller and never dispatched to a driver", a.Op))

	default:
		return driver.ResolvedAction{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown action op %q", a.Op))
	}
}

// pressKeyNames maps a press_key key to the driver key name.
var pressKeyNames = map[string]string{
	"enter": "ENTER", "back": "BACK", "home": "HOME", "backspace": "DEL", "tab": "TAB", "search": "SEARCH",
}

func resolveTarget(t *Target, store *snapshot.Store, fresh *snapshot.Snapshot) (distiller.Element, error) {
	if t.Ref != "" {
		if store == nil {
			return distiller.Element{}, errcode.New(errcode.DriverError, "snapshot store is required to resolve ref")
		}
		_, el, err := store.ResolveFresh(t.Ref, fresh)
		if err != nil {
			return distiller.Element{}, err
		}
		return el, nil
	}
	idx, err := selector.Resolve(*t.Selector, fresh.Elements)
	if err != nil {
		return distiller.Element{}, err
	}
	return fresh.Elements[idx], nil
}

// requireFillable refuses a fill whose subject is not an enabled editable field (role input: the distiller's
// editable evidence or an EditText/AutoCompleteTextView class). Nothing is dispatched (T23b D1).
func requireFillable(el distiller.Element) error {
	if el.Role != distiller.RoleInput {
		return errcode.New(errcode.PreconditionFailed,
			fmt.Sprintf("fill target is not an editable field (role %s)", el.Role)).WithOutcome(errcode.NotStarted)
	}
	if !el.Enabled {
		return errcode.New(errcode.PreconditionFailed, "fill target is not an editable field (disabled)").WithOutcome(errcode.NotStarted)
	}
	return nil
}

// requireEnabled refuses a tap or long-press on an element the driver reports disabled. Nothing is dispatched
// (P6 finding fp08).
func requireEnabled(el distiller.Element, op string) error {
	if !el.Enabled {
		return errcode.New(errcode.PreconditionFailed,
			fmt.Sprintf("%s target is disabled; nothing was dispatched", op)).WithOutcome(errcode.NotStarted)
	}
	return nil
}

// requireUncovered refuses a tap or long-press whose tap point lies under another clickable element (T328).
func requireUncovered(el distiller.Element, fresh *snapshot.Snapshot, op string) error {
	idx := elementIndex(fresh, el)
	if idx < 0 {
		return nil
	}
	if c := CoveredBy(fresh, idx, tapPoint(el)); c >= 0 {
		return CoveredError(op, fresh, c)
	}
	return nil
}

func setSubject(ra *driver.ResolvedAction, el distiller.Element, secretFill bool) {
	ra.Handle = el.Handle
	ra.Bounds = el.Bounds
	ra.Point = tapPoint(el)
	loc := driver.Locator{
		Class:           el.Identity.Class,
		ResourceID:      el.Identity.ResourceID,
		AccessibilityID: el.Identity.AccessibilityID,
	}
	if !el.Sensitive && !secretFill {
		loc.Text = el.Identity.Text
	}
	ra.Locator = loc
}

func forwardDirection(container distiller.Element, explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	switch container.LayoutDirection {
	case "ltr":
		return "left", nil
	case "rtl":
		return "right", nil
	default:
		return "", errcode.New(errcode.UnsupportedCapability, "unknown direction without explicit policy")
	}
}

func oppositeHorizontal(dir string) string {
	if dir == "left" {
		return "right"
	}
	return "left"
}

// swipePoints computes physical start and end points inside b for dir and distance (never inverted by locale).
func swipePoints(b driver.Bounds, dir string, distance float64) (from, to [2]int) {
	cx, cy := b.Center()
	dx := int(math.Round(float64(b.Width()) * distance / 2.0))
	dy := int(math.Round(float64(b.Height()) * distance / 2.0))

	switch dir {
	case "left":
		from = [2]int{cx + dx, cy}
		to = [2]int{cx - dx, cy}
	case "right":
		from = [2]int{cx - dx, cy}
		to = [2]int{cx + dx, cy}
	case "up":
		from = [2]int{cx, cy + dy}
		to = [2]int{cx, cy - dy}
	case "down":
		from = [2]int{cx, cy - dy}
		to = [2]int{cx, cy + dy}
	}

	from[0] = clamp(from[0], b[0], b[2]-1)
	from[1] = clamp(from[1], b[1], b[3]-1)
	to[0] = clamp(to[0], b[0], b[2]-1)
	to[1] = clamp(to[1], b[1], b[3]-1)
	return from, to
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// resolveArguments turns launch arguments into driver values, reading each secretEnv from the environment
// (allowed by policy, set, and a valid string value). Messages name the key and the variable, never a value.
func resolveArguments(in map[string]LaunchArg, policy Policy) (map[string]driver.LaunchArg, error) {
	out := make(map[string]driver.LaunchArg, len(in))
	for _, k := range ArgKeys(in) {
		v := in[k]
		switch {
		case v.SecretEnv != "":
			if !policy.AllowsSecretEnv(v.SecretEnv) {
				return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("launch argument %q: secretEnv %q is not allowed by policy", k, v.SecretEnv))
			}
			val, ok := os.LookupEnv(v.SecretEnv)
			if !ok {
				return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("launch argument %q: secretEnv %q is not set", k, v.SecretEnv))
			}
			if !CheckLaunchArgString(val) {
				return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("launch argument %q: the value of secretEnv %q must be valid UTF-8 of at most %d bytes without control characters", k, v.SecretEnv, MaxLaunchArgValueBytes))
			}
			out[k] = driver.LaunchArg{Kind: driver.LaunchArgString, Str: val, Secret: true}
		case v.String != nil:
			out[k] = driver.LaunchArg{Kind: driver.LaunchArgString, Str: *v.String}
		case v.Int != nil:
			out[k] = driver.LaunchArg{Kind: driver.LaunchArgInt, Int: *v.Int}
		case v.Bool != nil:
			out[k] = driver.LaunchArg{Kind: driver.LaunchArgBool, Bool: *v.Bool}
		default:
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("launch argument %q must have exactly one value", k))
		}
	}
	return out, nil
}
