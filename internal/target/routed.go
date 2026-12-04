package target

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Routed opens worker targets with Remote and every other target with Local. With no Remote opener, a worker
// target is UNAVAILABLE_FEATURE with RemoteRefusal as its message (a default text when empty).
type Routed struct {
	Local, Remote Opener
	RemoteRefusal string
}

var _ Opener = Routed{}

// Open looks up o.TargetName in the configuration and hands the options to the opener that serves the target.
// An empty name routes as the only android or android-tv target does (the rule selectTarget applies), else to
// Local. An unknown name is INVALID_INPUT; a worker
// target with no Remote opener is UNAVAILABLE_FEATURE.
func (r Routed) Open(ctx context.Context, o Options) (*Opened, error) {
	name := o.TargetName
	if name == "" {
		var compatible []string
		for _, k := range slices.Sorted(maps.Keys(o.Config.Targets)) {
			p := o.Config.Targets[k].Platform
			if p == string(driver.Android) || p == string(driver.AndroidTV) {
				compatible = append(compatible, k)
			}
		}
		if len(compatible) != 1 {
			return r.local(ctx, o)
		}
		name = compatible[0]
		o.TargetName = name
	}
	t, ok := o.Config.Targets[name]
	if !ok {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown target %q", name))
	}
	if t.Worker == "" {
		return r.local(ctx, o)
	}
	if r.Remote == nil {
		if r.RemoteRefusal != "" {
			return nil, errcode.New(errcode.UnavailableFeature, r.RemoteRefusal)
		}
		return nil, errcode.New(errcode.UnavailableFeature, fmt.Sprintf("target %s runs on worker %s: no remote opener is configured", name, t.Worker))
	}
	return r.Remote.Open(ctx, o)
}

func (r Routed) local(ctx context.Context, o Options) (*Opened, error) {
	if r.Local == nil {
		return nil, errcode.New(errcode.UnavailableFeature, "no local opener is configured")
	}
	return r.Local.Open(ctx, o)
}
