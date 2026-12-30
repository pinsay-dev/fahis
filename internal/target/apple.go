package target

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

// Apple is the production Opener for ios simulator targets (macOS only).
type Apple struct {
	Run      apple.Runner                                                                                           // simctl, plutil, xcodebuild helpers; nil -> apple.ExecRunner{}
	StartWDA func(ctx context.Context, b apple.WDABuild, udid string, port int, logPath string) (WDAProcess, error) // nil -> apple.StartWDAHook(ctx, b, driver.IOS, udid, port, logPath, 0, <record the group>)
	// NoReuse starts WDA for every session and stops it when the session closes (tests and debugging). By default
	// a WDA stays running between the sessions of one process (ShutdownApple stops it).
	NoReuse bool
}

var _ Opener = Apple{}

// WDAProcess is a running WebDriverAgent (*apple.WDAProcess satisfies it).
type WDAProcess interface {
	BaseURL() string
	Stop() error
}

var appleGOOS = runtime.GOOS // tests set "darwin"

const wdaNotBuilt = "WebDriverAgent is not built for iOS; run `fahis doctor --fix --platform ios` once"

// appleSessionDriver closes the WDA session and then releases the WDA process: kept for the next session when the
// WDA session was deleted cleanly, stopped otherwise.
type appleSessionDriver struct {
	*apple.Driver
	release func(keep bool) error
}

func (d appleSessionDriver) Close(ctx context.Context) error {
	err := d.Driver.Close(ctx) // SESSION_NOT_FOUND already counts as deleted
	return errors.Join(err, d.release(err == nil))
}

// wdaHealthBudget bounds the /status check of an idle WDA before it is reused.
const wdaHealthBudget = 3 * time.Second

// wdaReady reports whether w answers GET /status with ready:true within wdaHealthBudget.
func wdaReady(ctx context.Context, w WDAProcess) bool {
	c, err := apple.NewClient(w.BaseURL(), &http.Client{Timeout: wdaHealthBudget})
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, wdaHealthBudget)
	defer cancel()
	st, err := c.Status(ctx)
	return err == nil && st.Ready
}

// The WDA ports one open may use, and how many of them it tries when other processes take them while WDA starts.
const (
	wdaPortLo       = 8100
	wdaPortHi       = 8199
	wdaPortAttempts = 5
)

// ownedReady is wdaReady for a WDA proven to be udid's: it must expose its port, and the only listener on that
// port must be a process of the simulator (apple.WDABuild.VerifyOwnership) before /status is asked.
func ownedReady(b apple.WDABuild, udid string) func(ctx context.Context, w WDAProcess) bool {
	return func(ctx context.Context, w WDAProcess) bool {
		g, ok := w.(groupInfo)
		if !ok || g.Port() <= 0 {
			return false
		}
		vctx, cancel := context.WithTimeout(ctx, wdaHealthBudget)
		err := b.VerifyOwnership(vctx, g.Port(), udid)
		cancel()
		if err != nil {
			return false
		}
		return wdaReady(ctx, w)
	}
}

// Open turns an ios simulator target into a ready session. It never boots or creates a simulator.
func (a Apple) Open(ctx context.Context, o Options) (_ *Opened, err error) {
	if appleGOOS != "darwin" {
		return nil, errcode.New(errcode.UnsupportedCapability, "iOS simulators need a macOS host")
	}
	name := o.TargetName
	if name == "" {
		n, err := DefaultTarget(o.Config, "name one")
		if err != nil {
			return nil, err
		}
		name = n
	}
	t, ok := o.Config.Targets[name]
	if !ok {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown target %q", name))
	}
	switch p := driver.Platform(t.Platform); p {
	case driver.IOS:
	case driver.TVOS, driver.Tizen, driver.WebOS:
		return nil, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("platform %s is not supported yet", p))
	default:
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("target %s is not an ios target", name))
	}
	if !slices.Contains(o.Config.AllowedApps, t.App) {
		return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("app %q is not in allowedApps", t.App))
	}
	if t.Worker != "" {
		return nil, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("target %s runs on worker %s: use the routed opener", name, t.Worker))
	}
	if o.ReadOnly && o.Launch {
		return nil, errcode.New(errcode.InvalidInput, "read-only sessions require launch:false")
	}
	if strings.TrimSpace(o.Home) == "" {
		return nil, errcode.New(errcode.InvalidInput, "FAHIS_HOME is required")
	}
	if strings.TrimSpace(t.Device) == "" {
		return nil, errcode.New(errcode.InvalidInput, "target has no device")
	}

	var run apple.Runner = apple.ExecRunner{}
	if a.Run != nil {
		run = a.Run
	}
	sim := apple.Simctl{Run: run}
	dev, err := ResolveSimulator(ctx, sim, t.Device, true)
	if err != nil {
		return nil, err
	}
	udid := dev.UDID

	// The device lease comes before anything touches the simulator (SPEC §4.1); every error path releases it
	// until session.Open takes it over.
	lease, err := session.LeaseStore{Dir: session.LeaseDir(o.Home)}.Acquire(udid, o.SessionID)
	if err != nil {
		return nil, err
	}
	owned := false
	defer func() {
		if !owned {
			_ = lease.Release()
		}
	}()

	cacheDir := filepath.Join(o.Home, "cache")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "create cache directory", err)
	}
	if resolved, err := filepath.EvalSymlinks(cacheDir); err == nil {
		cacheDir = resolved
	}
	proj, err := apple.VerifiedWDASource(cacheDir, apple.WDASource)
	if err != nil {
		return nil, err
	}
	b := apple.WDABuild{Run: run, Sim: sim, ProjectDir: proj, DerivedData: apple.WDADerivedData(cacheDir, apple.WDASource, driver.IOS)}
	if !b.Built(driver.IOS) {
		return nil, errcode.New(errcode.PrerequisiteMissing, wdaNotBuilt)
	}
	logDir := filepath.Join(o.Home, "logs")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "create logs directory", err)
	}
	// start tries up to wdaPortAttempts ports: a port another process holds or takes while WDA starts
	// (apple.ErrWDAPortTaken) moves on to the next free one; any other error ends the open. Each try records its
	// group (pool callback) right after xcodebuild started, before the readiness wait, so a process killed while
	// WDA starts leaves a record the next open reclaims.
	start := func(started func(pgid, port int, leaderStart string)) (WDAProcess, error) {
		logPath := filepath.Join(logDir, "wda-"+udid+".log")
		var tried []string
		var lastErr error
		next := wdaPortLo
		for attempt := 0; attempt < wdaPortAttempts; attempt++ {
			port, err := apple.FreePort(next, wdaPortHi)
			if err != nil {
				if lastErr == nil {
					return nil, err
				}
				break
			}
			next = port + 1
			tried = append(tried, strconv.Itoa(port))
			var w WDAProcess
			if a.StartWDA != nil {
				w, err = a.StartWDA(ctx, b, udid, port, logPath)
			} else {
				var p *apple.WDAProcess
				p, err = apple.StartWDAHook(ctx, b, driver.IOS, udid, port, logPath, 0, func(pgid int) {
					leaderStart, _ := apple.ProcessStart(ctx, run, pgid) // empty: matched without the start time
					started(pgid, port, leaderStart)
				})
				if err == nil {
					w = p
				}
			}
			if err == nil {
				return w, nil
			}
			if !errors.Is(err, apple.ErrWDAPortTaken) {
				return nil, err
			}
			lastErr = err
		}
		return nil, errcode.Wrap(errcode.ResourceLimit, fmt.Sprintf(
			"could not start WebDriverAgent for simulator %s: port %s was taken by another process while it started; stop the other WebDriverAgent or free ports %d-%d",
			udid, strings.Join(tried, ", "), wdaPortLo, wdaPortHi), lastErr)
	}
	// Under the lease a WDA another process left on udid is stale: stop its group, but only when the group is
	// provably that WDA (apple.WDAGroupMatches: leader, WDA project, scheme, destination, start time).
	reclaim := func(ctx context.Context, rec wdaRecord) error {
		if rec.PGID <= 0 {
			return nil
		}
		ok, err := apple.WDAGroupMatches(ctx, run, rec.PGID, udid, rec.LeaderStart)
		if err != nil || !ok {
			return err
		}
		return apple.StopProcessGroup(rec.PGID)
	}
	w, release, err := applePool.acquire(ctx, o.Home, udid, start, ownedReady(b, udid), reclaim)
	if err != nil {
		return nil, err
	}
	if a.NoReuse {
		pooled := release
		release = func(bool) error { return pooled(false) }
	}
	c, err := apple.NewClient(w.BaseURL(), nil)
	if err != nil {
		return nil, errors.Join(err, release(false))
	}
	// From here every error path deletes the WDA session (when there is one) and releases WDA: kept when it
	// answered (the session was deleted cleanly, or there was none and /status is ready), stopped otherwise.
	defer func() {
		if owned {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var keep bool
		if c.SessionID() != "" {
			err := c.DeleteSession(ctx)
			keep = err == nil || errcode.CodeOf(err) == errcode.SessionNotFound
		} else {
			keep = ownedReady(b, udid)(ctx, w)
		}
		if rerr := release(keep); rerr != nil {
			err = errors.Join(err, rerr) // a WDA that could not be stopped must not go unreported
		}
	}()
	if o.Launch {
		err = createLaunched(ctx, sim, run, c, udid, t.App)
	} else {
		_, err = c.CreateAttachedSession(ctx)
	}
	if err != nil {
		if o.Launch && appleStartEnded(ctx, sim, c, udid, t.App, err) {
			err = startCrashed("it ended right after the setup launch")
		}
		return nil, err
	}
	apps := &apple.Apps{Sim: sim, Run: run, UDID: udid}
	drv, err := apple.New(ctx, c, apple.Options{Platform: driver.IOS, BundleID: t.App, Apps: apps, Launched: o.Launch})
	if err != nil {
		return nil, err
	}
	caps, err := drv.Capabilities(ctx)
	if err != nil {
		return nil, err
	}
	sess, err := session.Open(o.SessionID, lease, appleSessionDriver{Driver: drv, release: release}, sessionPolicy(o.Config), session.DefaultIdleTimeout)
	if err != nil {
		return nil, err
	}
	owned = true // the session releases the lease, the WDA session and WDA when it closes

	var warnings []string
	if rts, err := sim.Runtimes(ctx); err != nil {
		warnings = append(warnings, "iOS runtimes not listed: "+err.Error())
	} else {
		for _, r := range rts {
			if r.Identifier == dev.RuntimeID && !apple.IsQualifiedRuntime(r) {
				warnings = append(warnings, fmt.Sprintf("iOS runtime %s (%s) is not qualified; results are unqualified", r.Version, r.BuildVersion))
			}
		}
	}
	return &Opened{
		Session:      sess,
		Stepper:      sess,
		Capabilities: caps,
		Platform:     driver.IOS,
		AppID:        driver.AppID(t.App),
		Serial:       udid,
		Warnings:     warnings,
		SetLocale: func(_ context.Context, locale string) error {
			apps.Locale = locale
			return nil
		},
		ClearData: func(ctx context.Context) error { return apps.Reset(ctx, driver.AppID(t.App)) },
		Launch:    func(ctx context.Context) error { return apps.Launch(ctx, driver.AppID(t.App)) },
		Video:     apple.NewSimVideoRecorder(sim, udid),
	}, nil
}

// appleStartEnded reports whether err, a refused session, means that the app ended right after WDA launched it: WDA says
// so, the app is installed (WDA says the same of a missing one), and a session without the app, which the caller deletes,
// says twice that it does not run.
func appleStartEnded(ctx context.Context, sim apple.Simctl, c *apple.Client, udid, app string, err error) bool {
	if !apple.LaunchedNotRunning(err) {
		return false
	}
	if _, perr := sim.AppPath(ctx, udid, app); perr != nil {
		return false
	}
	if _, serr := c.CreateAttachedSession(ctx); serr != nil {
		return false
	}
	return hubStartEnded(ctx, app, c.AppState)
}

// How long WDA may take to start the app before the simulator's log is asked whether the app ended, how often it is asked
// again, and how long the app must not run after an end (variables so tests shorten them).
var (
	startAskAfter = 10 * time.Second
	startAskEvery = 5 * time.Second
	startGone     = 5 * time.Second
)

var errStartEnded = errors.New("the app's process ended before it finished launching")

// createLaunched opens the WDA session that launches app. WDA answers only when the launch completes, so for an app that
// dies before that it does not answer at all: when it takes long, the simulator's log is asked meanwhile (startEnded), and
// the end of the app gives up the wait and is startCrashed.
func createLaunched(ctx context.Context, sim apple.Simctl, run apple.Runner, c *apple.Client, udid, app string) error {
	wctx, cancel := context.WithCancelCause(ctx)
	watched := make(chan struct{})
	began := time.Now()
	var unknown error
	go func() {
		defer close(watched)
		var ended bool
		if ended, unknown = startEnded(wctx, sim, run, udid, app, began); ended {
			cancel(errStartEnded)
		}
	}()
	_, err := c.CreateSession(wctx, app)
	cancel(nil)
	<-watched
	if err != nil && ctx.Err() == nil && errors.Is(context.Cause(wctx), errStartEnded) {
		return startCrashed("its process ended before it finished launching")
	}
	if e, ok := errcode.As(err); ok && unknown != nil && e.Code == errcode.ActionTimeout {
		out := *e
		out.Message += fmt.Sprintf("; whether the app %s ended is not known: %v", app, unknown)
		return &out
	}
	return err
}

// startEnded asks until ctx ends whether app, launched after began, ended by itself, and reports true when it did: the
// simulator's log says so (a crash or an exit of its own, not a stop by the system or by WDA), and no process of the app runs
// then nor startGone later. A slow app has not ended, and one that was started again runs. The error says why the last answer
// is not known.
func startEnded(ctx context.Context, sim apple.Simctl, run apple.Runner, udid, app string, began time.Time) (bool, error) {
	pause := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	var unknown error
	if !pause(startAskAfter) {
		return false, nil
	}
	path, err := sim.AppPath(ctx, udid, app)
	if err == nil && path == "" { // without it no process is known as the app's: a living app would look ended
		err = errors.New("simctl get_app_container gave no path")
	}
	if ctx.Err() != nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	idle := func() (bool, error) {
		all, err := apple.Processes(ctx, run)
		return err == nil && !slices.ContainsFunc(all, func(cmd string) bool { return apple.RunsApp(cmd, path) }), err
	}
	ask := func() (bool, error) {
		if ended, err := sim.AppEnded(ctx, udid, app, began); err != nil || !ended {
			return false, err
		}
		if gone, err := idle(); err != nil || !gone || !pause(startGone) {
			return false, err
		}
		return idle()
	}
	for {
		ended, err := ask()
		if ctx.Err() != nil {
			return false, unknown
		}
		if ended {
			return true, nil
		}
		unknown = err
		if !pause(startAskEvery) {
			return false, unknown
		}
	}
}

// ResolveSimulator finds an ios simulator by UDID or exact name and applies the opener's rules (available,
// named fahis-*, platform ios); booted is required only when requireBooted. Errors as PLAN D3.2.
func ResolveSimulator(ctx context.Context, sim apple.Simctl, device string, requireBooted bool) (apple.SimDevice, error) {
	devs, err := sim.Devices(ctx)
	if err != nil {
		return apple.SimDevice{}, err
	}
	var dev apple.SimDevice
	found := false
	for _, d := range devs {
		if d.UDID == device {
			dev, found = d, true
			break
		}
	}
	if !found {
		for _, d := range devs {
			if d.Name == device {
				dev, found = d, true
				break
			}
		}
	}
	switch {
	case !found:
		return dev, errcode.New(errcode.InvalidInput, fmt.Sprintf("simulator %q was not found", device))
	case !dev.Available:
		return dev, errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf("simulator %q is not available", dev.Name))
	case !strings.HasPrefix(dev.Name, apple.OwnedPrefix):
		return dev, errcode.New(errcode.PolicyDenied, "Fahis drives only simulators named fahis-*; create one with `fahis device start --platform ios`")
	case dev.Platform != driver.IOS:
		return dev, errcode.New(errcode.InvalidInput, fmt.Sprintf("simulator %q is %s, not ios", dev.Name, dev.Platform))
	case requireBooted && dev.State != "Booted":
		return dev, errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf("simulator %s is not booted; start it with `fahis device start --platform ios` or `xcrun simctl boot %s`", dev.Name, dev.UDID))
	}
	return dev, nil
}
