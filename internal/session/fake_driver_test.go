package session

import (
	"context"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
)

type fakeDriver struct {
	mu          sync.Mutex
	caps        driver.Capabilities
	obs         driver.RawObservation
	observeHook func(ctx context.Context) (driver.RawObservation, error)
	executeHook func(ctx context.Context, ra driver.ResolvedAction) (driver.ActionResult, error)
	shotHook    func(ctx context.Context) (driver.Image, error)
	executed    []driver.ResolvedAction
	observeOpts []driver.ObserveOptions // the options of each Observe call, in order
	closed      int
}

func newFakeDriver(obs driver.RawObservation) *fakeDriver {
	return &fakeDriver{
		caps: driver.Capabilities{
			driver.CapTree:              driver.Supported(),
			driver.CapTap:               driver.Supported(),
			driver.CapLongPress:         driver.Supported(),
			driver.CapFill:              driver.Supported(),
			driver.CapUnicodeInput:      driver.Supported(),
			driver.CapPhysicalSwipe:     driver.Supported(),
			driver.CapLogicalNavigation: driver.Supported(),
			driver.CapDPad:              driver.Supported(),
			driver.CapScreenshot:        driver.Supported(),
		},
		obs: obs,
	}
}

func (f *fakeDriver) Capabilities(_ context.Context) (driver.Capabilities, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(driver.Capabilities, len(f.caps))
	for k, v := range f.caps {
		out[k] = v
	}
	return out, nil
}

func (f *fakeDriver) Observe(ctx context.Context, opts driver.ObserveOptions) (driver.RawObservation, error) {
	f.mu.Lock()
	f.observeOpts = append(f.observeOpts, opts)
	hook := f.observeHook
	obs := f.obs
	f.mu.Unlock()
	if hook != nil {
		return hook(ctx)
	}
	return obs, nil
}

func (f *fakeDriver) Execute(ctx context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
	f.mu.Lock()
	f.executed = append(f.executed, ra)
	hook := f.executeHook
	f.mu.Unlock()
	if hook != nil {
		return hook(ctx, ra)
	}
	return driver.ActionResult{
		Outcome:      driver.OutcomeConfirmed,
		DispatchedAt: time.Now().UTC(),
		Duration:     time.Millisecond,
	}, nil
}

func (f *fakeDriver) Screenshot(ctx context.Context) (driver.Image, error) {
	f.mu.Lock()
	hook := f.shotHook
	f.mu.Unlock()
	if hook != nil {
		return hook(ctx)
	}
	return driver.Image{}, nil
}

func (f *fakeDriver) Close(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed++
	return nil
}

func (f *fakeDriver) executeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.executed)
}

func (f *fakeDriver) closeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func (f *fakeDriver) setObservation(obs driver.RawObservation) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.obs = obs
}
