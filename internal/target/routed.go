package target

import (
	"context"
	"fmt"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Routed opens worker targets with Remote and every other target with Local. With no Remote opener, a worker
// target is UNAVAILABLE_FEATURE with RemoteRefusal as its message (a default text when empty).
type Routed struct {
	Local, Remote Opener
	Cloud         Opener // targets with a testingbot object; nil -> UNAVAILABLE_FEATURE
	RemoteRefusal string
}

var _ Opener = Routed{}

// Open looks up o.TargetName in the configuration and hands the options to the opener that serves the target.
// An empty name routes as the only android, android-tv, ios or tizen target does (the rule selectTarget applies), else to
// Local. An unknown name is INVALID_INPUT; a worker
// target with no Remote opener is UNAVAILABLE_FEATURE.
func (r Routed) Open(ctx context.Context, o Options) (*Opened, error) {
	name := o.TargetName
	if name == "" {
		n, err := DefaultTarget(o.Config, "name one")
		if err != nil {
			return r.local(ctx, o)
		}
		name = n
		o.TargetName = name
	}
	t, ok := o.Config.Targets[name]
	if !ok {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown target %q", name))
	}
	if t.TestingBot != nil {
		if r.Cloud == nil {
			return nil, errcode.New(errcode.UnavailableFeature, fmt.Sprintf("target %s runs on TestingBot: no cloud opener is configured", name))
		}
		return r.Cloud.Open(ctx, o)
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
