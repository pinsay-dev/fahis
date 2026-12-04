package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
	fahistarget "github.com/pinsay-dev/fahis/internal/target"
)

// prepareApple downloads and builds WebDriverAgent for iOS simulators once, so the Apple opener (which never
// downloads) finds it ready: <Home>/cache/wda/<ver>/package verified and <Home>/cache/wda/<ver>/dd-ios built.
func (a *app) prepareApple(ctx context.Context, out io.Writer, device string, offline bool) error {
	goos := a.deps.goos
	if goos == "" {
		goos = runtime.GOOS
	}
	if goos != "darwin" {
		return errcode.New(errcode.UnsupportedCapability, "iOS preparation needs a macOS host")
	}
	cacheDir := filepath.Join(a.loaded.Home, "cache")
	if offline {
		if _, err := apple.VerifiedWDASource(cacheDir, apple.WDASource); err != nil {
			return errcode.New(errcode.PrerequisiteMissing, "WebDriverAgent source is not cached; run without --offline")
		}
	}

	run := a.appleRun()
	sim := apple.Simctl{Run: run}
	dest, err := a.appleDestination(ctx, sim, device)
	if err != nil {
		return err
	}
	dev, err := fahistarget.ResolveSimulator(ctx, sim, dest, false)
	if err != nil {
		return err
	}

	proj, err := apple.EnsureWDASource(ctx, nil, apple.WDASource, cacheDir)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out, i18n.T(a.lang, "doctor.fix.apple.source", apple.WDASource.Version, proj))
	b := apple.WDABuild{Run: run, Sim: sim, ProjectDir: proj, DerivedData: apple.WDADerivedData(cacheDir, apple.WDASource, driver.IOS)}
	if !b.Built(driver.IOS) {
		_, _ = fmt.Fprintln(out, i18n.T(a.lang, "doctor.fix.apple.build", dev.Name, dev.UDID))
		if err := b.BuildForTesting(ctx, driver.IOS, dev.UDID); err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintln(out, i18n.T(a.lang, "doctor.fix.apple.ready", b.DerivedData))
	return nil
}

// appleRun is the runner of the Apple helpers: apple.ExecRunner (which cleans the build environment for xcodebuild)
// unless a test injected one. Never the doctor's Android runner.
func (a *app) appleRun() apple.Runner {
	if a.deps.appleRunner != nil {
		return a.deps.appleRunner
	}
	return apple.ExecRunner{}
}

// appleDestination picks the simulator to build for: --device, else the only configured ios target's device,
// else the only booted available fahis-* ios simulator.
func (a *app) appleDestination(ctx context.Context, sim apple.Simctl, device string) (string, error) {
	if device != "" {
		return device, nil
	}
	var devices []string
	for _, t := range a.loaded.Config.Targets {
		if driver.Platform(t.Platform) == driver.IOS && strings.TrimSpace(t.Device) != "" {
			devices = append(devices, t.Device)
		}
	}
	if len(devices) == 1 {
		return devices[0], nil
	}
	devs, err := sim.Devices(ctx)
	if err != nil {
		return "", err
	}
	var names []string
	var udids []string
	for _, d := range devs {
		if d.Available && d.State == "Booted" && d.Platform == driver.IOS && strings.HasPrefix(d.Name, apple.OwnedPrefix) {
			names = append(names, d.Name)
			udids = append(udids, d.UDID)
		}
	}
	if len(udids) == 1 {
		return udids[0], nil
	}
	msg := "pass --device with a fahis-* iOS simulator (UDID or name)"
	if len(names) > 1 {
		slices.Sort(names)
		msg += "; booted candidates: " + strings.Join(names, ", ")
	}
	return "", errcode.New(errcode.InvalidInput, msg)
}
