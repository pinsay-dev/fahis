package target

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Selectable reports whether a target of platform p can be chosen as "the only target" when no name is given:
// the platforms a local opener serves (android, android-tv, ios, tizen).
func Selectable(p driver.Platform) bool {
	return p == driver.Android || p == driver.AndroidTV || p == driver.IOS || p == driver.Tizen
}

// DefaultTarget returns the name of the only configured target whose platform is Selectable; none or several is
// INVALID_INPUT ("no android, android-tv, ios or tizen target is configured" / "several targets are configured, " +
// several + ": " + the sorted names joined by ", "). several is the caller's wording, e.g. "name one" or
// "pass --target".
func DefaultTarget(cfg config.Config, several string) (string, error) {
	var names []string
	for _, k := range slices.Sorted(maps.Keys(cfg.Targets)) {
		if Selectable(driver.Platform(cfg.Targets[k].Platform)) {
			names = append(names, k)
		}
	}
	switch len(names) {
	case 0:
		return "", errcode.New(errcode.InvalidInput, "no android, android-tv, ios or tizen target is configured")
	case 1:
		return names[0], nil
	default:
		return "", errcode.New(errcode.InvalidInput, "several targets are configured, "+several+": "+strings.Join(names, ", "))
	}
}

// ByPlatform opens a local target with the opener of its configured platform.
type ByPlatform struct {
	Android Opener // android, android-tv
	Apple   Opener // ios; nil -> UNSUPPORTED_CAPABILITY "platform ios is not supported yet"
	Tizen   Opener // tizen; nil -> UNSUPPORTED_CAPABILITY "platform tizen is not supported yet"
}

var _ Opener = ByPlatform{}

// Local is the local opener fahis run and fahis mcp use: one place, so both always serve the same platforms.
func Local() ByPlatform {
	return ByPlatform{Android: Android{}, Apple: Apple{}, Tizen: Tizen{}}
}

// Open resolves o.TargetName (DefaultTarget(cfg, "name one") when empty, and passes the resolved name on in
// o.TargetName), then: unknown name -> INVALID_INPUT `unknown target "x"`; android/android-tv -> Android
// (nil -> UNAVAILABLE_FEATURE "no android opener is configured"); ios -> Apple; tizen -> Tizen; tvos, webos ->
// UNSUPPORTED_CAPABILITY "platform <p> is not supported yet"; anything else -> INVALID_INPUT
// `unsupported target platform "<p>"`.
func (b ByPlatform) Open(ctx context.Context, o Options) (*Opened, error) {
	name := o.TargetName
	if name == "" {
		n, err := DefaultTarget(o.Config, "name one")
		if err != nil {
			return nil, err
		}
		name = n
		o.TargetName = n
	}
	t, ok := o.Config.Targets[name]
	if !ok {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown target %q", name))
	}
	switch p := driver.Platform(t.Platform); p {
	case driver.Android, driver.AndroidTV:
		if b.Android == nil {
			return nil, errcode.New(errcode.UnavailableFeature, "no android opener is configured")
		}
		return b.Android.Open(ctx, o)
	case driver.IOS:
		if b.Apple == nil {
			return nil, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("platform %s is not supported yet", p))
		}
		return b.Apple.Open(ctx, o)
	case driver.Tizen:
		if b.Tizen == nil {
			return nil, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("platform %s is not supported yet", p))
		}
		return b.Tizen.Open(ctx, o)
	case driver.TVOS, driver.WebOS:
		return nil, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("platform %s is not supported yet", p))
	default:
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported target platform %q", t.Platform))
	}
}
