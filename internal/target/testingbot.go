package target

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/testingbot"
)

// TestingBot opens sessions on TestingBot's device cloud (PLAN D7). Pool nil = one cloud session per Open (MCP).
type TestingBot struct {
	Pool   *TestingBotPool
	Getenv func(string) string // nil -> os.Getenv
	HTTP   *http.Client        // nil -> package defaults (tests inject)
	Now    func() time.Time    // nil -> time.Now

	allocOverride time.Duration // tests only: replaces the configured allocation timeout
}

var _ Opener = (*TestingBot)(nil)

// tbSession is one TestingBot device session, shared by the Opens of a pool.
type tbSession struct {
	hub    *android.UIA2 // session create/delete on both platforms; the Android driver's client
	shell  *testingbot.Shell
	ios    *apple.Client // ios targets: the Apple driver's remote client; nil on android
	app    string        // ios targets: the target's bundle id
	appURL string
	// notStarted: the hub could not start the app, so this session was opened without it.
	notStarted bool
	info       CloudInfo
	created    time.Time
	api        *testingbot.API
	build      string
	name       string
	policy     redact.Policy
	tb         config.TestingBot

	warnings []string
	// queued is the "devices are busy" line of the test that created the session; queuedShown is set once an Open has carried it.
	queued      string
	queuedShown bool

	mu       sync.Mutex
	busy     bool
	outcomes map[string]CloudOutcome
}

// openWarnings returns the warnings for one Open: the queued line only the first time, then the session's own.
func (s *tbSession) openWarnings() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var w []string
	if s.queued != "" && !s.queuedShown {
		s.queuedShown = true
		w = append(w, s.queued)
	}
	return append(w, s.warnings...)
}

func (s *tbSession) record(o CloudOutcome) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.outcomes == nil {
		s.outcomes = map[string]CloudOutcome{}
	}
	s.outcomes[o.TestName] = o
}

// recordCrash records test as failed when err says the app crashed while its session was set up: Open then returns no
// Report to do it with. An expect block never matches the setup, so failed is the test's own result.
func (s *tbSession) recordCrash(test string, err error) {
	if test != "" && errors.Is(err, driver.ErrAppCrashed) {
		s.record(CloudOutcome{TestName: test, Message: string(errcode.CodeOf(err))})
	}
}

// TestingBotPool keeps one TestingBot session per target across the tests of one fahis run (PLAN D7).
type TestingBotPool struct {
	mu       sync.Mutex
	sessions map[string]*tbSession // by target name
	apps     *testingbot.Apps      // created lazily with the first API
	user     *testingbot.User      // preflight result, once
	noStart  map[noStartKey]bool   // apps the hub could not start: later sessions do not try again
	Warn     func(msg string)      // nil -> discard; the CLI prints to stderr
}

// noStartKey is an app the hub could not start, on one target: another phone may start the same file, and another app name
// was not checked against it.
type noStartKey struct{ target, app, appURL string }

// couldNotStart reports whether the hub failed to start the app k in this run; noteNoStart notes that it did.
func (p *TestingBotPool) couldNotStart(k noStartKey) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.noStart[k]
}

func (p *TestingBotPool) noteNoStart(k noStartKey) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.noStart == nil {
		p.noStart = map[noStartKey]bool{}
	}
	p.noStart[k] = true
}

// NewTestingBotPool returns an empty pool; warn receives non-fatal problems (nil discards them).
func NewTestingBotPool(warn func(string)) *TestingBotPool {
	return &TestingBotPool{sessions: map[string]*tbSession{}, Warn: warn}
}

func (p *TestingBotPool) warn(msg string) {
	if p.Warn != nil {
		p.Warn(msg)
	}
}

// Shutdown sends each pooled session's verdict and deletes it. Errors are passed to Warn; it never fails the run.
func (p *TestingBotPool) Shutdown(ctx context.Context) {
	p.mu.Lock()
	all := make([]*tbSession, 0, len(p.sessions))
	names := make([]string, 0, len(p.sessions))
	for n := range p.sessions {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if s := p.sessions[n]; s.hub != nil {
			all = append(all, s)
		}
	}
	p.sessions = map[string]*tbSession{}
	p.noStart = nil
	p.mu.Unlock()
	for _, s := range all {
		if err := s.finish(ctx); err != nil {
			p.warn(fmt.Sprintf("TestingBot session %s: %v", s.info.SessionID, err))
		}
	}
}

func (p *TestingBotPool) preflight(ctx context.Context, api *testingbot.API) (testingbot.User, error) {
	p.mu.Lock()
	if p.user != nil {
		u := *p.user
		p.mu.Unlock()
		return u, nil
	}
	p.mu.Unlock()
	u, err := api.User(ctx)
	if err != nil {
		return u, err
	}
	p.mu.Lock()
	p.user = &u
	p.mu.Unlock()
	return u, nil
}

func (p *TestingBotPool) appsFor(api *testingbot.API) *testingbot.Apps {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.apps == nil {
		p.apps = &testingbot.Apps{API: api}
	}
	return p.apps
}

// acquire returns the target's idle session (marked busy), or creates one. A session too old to fit another test is
// retired first; one the hub no longer knows is dropped.
func (p *TestingBotPool) acquire(ctx context.Context, name string, tb config.TestingBot, create func() (*tbSession, error), testTimeout time.Duration, now func() time.Time) (*tbSession, error) {
	for {
		p.mu.Lock()
		s := p.sessions[name]
		if s == nil {
			placeholder := &tbSession{busy: true}
			p.sessions[name] = placeholder
			p.mu.Unlock()
			ns, err := create()
			p.mu.Lock()
			if err != nil {
				delete(p.sessions, name)
				p.mu.Unlock()
				return nil, err
			}
			ns.busy = true
			p.sessions[name] = ns
			p.mu.Unlock()
			return ns, nil
		}
		if s.busy {
			p.mu.Unlock()
			return nil, errcode.New(errcode.SessionBusy, fmt.Sprintf("TestingBot session for target %s is in use", name))
		}
		s.busy = true
		p.mu.Unlock()

		if now().Sub(s.created)+testTimeout > tb.MaxDuration()-time.Minute {
			p.drop(name, s)
			if err := s.finish(ctx); err != nil {
				p.warn(fmt.Sprintf("TestingBot session %s: %v", s.info.SessionID, err))
			}
			continue
		}
		if err := s.probe(ctx); err != nil {
			p.drop(name, s)
			if errcode.CodeOf(err) == errcode.SessionNotFound {
				if s.api != nil {
					if err := s.api.UpdateTest(ctx, s.info.SessionID, s.verdict()); err != nil {
						p.warn(fmt.Sprintf("TestingBot session %s: %v", s.info.SessionID, err))
					}
				}
				continue
			}
			// The hub still knows the session but the device does not answer: retire it (verdict + delete), start a new one.
			p.warn(fmt.Sprintf("TestingBot session %s no longer answers (%v); starting a new session", s.info.SessionID, err))
			if err := s.finish(ctx); err != nil {
				p.warn(fmt.Sprintf("TestingBot session %s: %v", s.info.SessionID, err))
			}
			continue
		}
		return s, nil
	}
}

// probe asks the device something cheap, to learn whether the hub still knows the session. An iPhone whose app crashed
// in the last test answers that the app is not running, to every read: terminating the app ends that, and the session
// is kept when it then answers.
func (s *tbSession) probe(ctx context.Context) error {
	if s.ios != nil {
		_, err := s.ios.ActiveBundleID(ctx)
		if apple.AppNotRunning(err) {
			if err := (&apple.RemoteApps{C: s.ios}).Terminate(ctx, driver.AppID(s.app)); err != nil {
				return err
			}
			_, err = s.ios.ActiveBundleID(ctx)
		}
		return err
	}
	_, err := s.hub.CurrentPackage(ctx)
	return err
}

func (p *TestingBotPool) drop(name string, s *tbSession) {
	p.mu.Lock()
	if p.sessions[name] == s {
		delete(p.sessions, name)
	}
	p.mu.Unlock()
}

func (p *TestingBotPool) idle(s *tbSession) {
	p.mu.Lock()
	s.busy = false
	p.mu.Unlock()
}

// finish sends the verdict, then deletes the session. Best effort: the errors of both steps are joined.
func (s *tbSession) finish(ctx context.Context) error {
	var errs []error
	if s.api != nil {
		if err := s.api.UpdateTest(ctx, s.info.SessionID, s.verdict()); err != nil {
			errs = append(errs, err)
		}
	}
	if s.hub != nil && s.hub.SessionID != "" {
		if err := s.hub.DeleteSession(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *tbSession) verdict() testingbot.TestUpdate {
	u := testingbot.TestUpdate{Name: s.name, Build: s.build, Groups: []string{"fahis"}}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.outcomes) == 0 {
		return u
	}
	var passed, failed int
	var failedNames []string
	for n, o := range s.outcomes {
		if o.Passed {
			passed++
		} else {
			failed++
			failedNames = append(failedNames, n)
		}
	}
	ok := failed == 0
	u.Success = &ok
	msg := fmt.Sprintf("%d passed, %d failed", passed, failed)
	if failed > 0 {
		sort.Strings(failedNames)
		msg += "; first failure: " + failedNames[0]
	}
	u.StatusMessage = redact.Text(msg, s.policy)
	return u
}

// Open opens a Fahis session on a TestingBot real device.
func (x *TestingBot) Open(ctx context.Context, o Options) (*Opened, error) {
	getenv := x.Getenv
	if getenv == nil {
		getenv = os.Getenv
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
	if t.TestingBot == nil {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("target %s has no testingbot object", name))
	}
	tb := t.TestingBot
	if !slices.Contains(o.Config.AllowedApps, t.App) {
		return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("app %q is not in allowedApps", t.App))
	}
	if o.ReadOnly {
		return nil, errcode.New(errcode.UnsupportedCapability, "read-only sessions are not available on TestingBot targets: TestingBot installs the app at session start")
	}
	if strings.TrimSpace(o.Home) == "" {
		return nil, errcode.New(errcode.InvalidInput, "FAHIS_HOME is required")
	}

	creds, err := testingbot.LoadCredentials(getenv)
	if err != nil {
		return nil, err
	}
	policy := sessionPolicy(o.Config)
	policy.SecretValues = append(policy.SecretValues, creds.Values()...)

	hubURL := tb.HubURL
	if hubURL == "" {
		hubURL = testingbot.DefaultHubURL
	}
	if err := testingbot.CheckEndpoint(hubURL, "testingbot.hubUrl"); err != nil {
		return nil, err
	}
	if tb.APIURL != "" {
		if err := testingbot.CheckEndpoint(tb.APIURL, "testingbot.apiUrl"); err != nil {
			return nil, err
		}
	}
	api := &testingbot.API{BaseURL: tb.APIURL, Creds: creds, HTTP: x.HTTP}

	testTimeout := time.Duration(o.Config.Timeouts.TestMs) * time.Millisecond
	pooled := x.Pool != nil && !tb.SessionPerTest
	now := x.Now
	if now == nil {
		now = time.Now
	}
	create := func() (*tbSession, error) { return x.create(ctx, o, name, t, creds, api, hubURL, policy, getenv) }
	var tbs *tbSession
	if pooled {
		tbs, err = x.Pool.acquire(ctx, name, *tb, create, testTimeout, now)
	} else {
		tbs, err = create()
	}
	if err != nil {
		return nil, scrubErr(err, policy)
	}

	opened, err := x.wrap(ctx, o, t, tbs, pooled, policy)
	if err != nil {
		return nil, scrubErr(err, policy)
	}
	return opened, nil
}

// wrap builds this Open's lease, driver and session on tbs.
func (x *TestingBot) wrap(ctx context.Context, o Options, t config.Target, tbs *tbSession, pooled bool, policy redact.Policy) (*Opened, error) {
	hub, shell, info := tbs.hub, tbs.shell, tbs.info
	ios := tbs.ios != nil

	release := func(ctx context.Context) error {
		if pooled {
			x.Pool.idle(tbs)
			return nil
		}
		return tbs.finish(ctx)
	}
	// Until session.Open owns the session, a failure frees it: back to the pool, or deleted when unpooled.
	freeOnFail := func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = release(closeCtx)
	}

	lease, err := session.LeaseStore{Dir: session.LeaseDir(o.Home)}.Acquire("testingbot-"+info.SessionID, o.SessionID)
	if err != nil {
		freeOnFail()
		return nil, err
	}
	var drv driver.Driver
	var launch func(context.Context) error
	var remoteApps *apple.RemoteApps
	platform := driver.Android
	if ios {
		platform = driver.IOS
		apps := &apple.RemoteApps{C: tbs.ios, AppURL: tbs.appURL, Locale: tbs.tb.Locale}
		remoteApps = apps
		ad, err := apple.New(ctx, tbs.ios, apple.Options{Platform: driver.IOS, BundleID: t.App, Apps: apps, Remote: true})
		if err != nil {
			tbs.recordCrash(o.TestName, err)
			_ = lease.Release()
			freeOnFail()
			return nil, err
		}
		drv = tbAppleDriver{Driver: ad, release: release}
		launch = func(ctx context.Context) error {
			err := apps.Launch(ctx, driver.AppID(t.App))
			// WebDriverAgent refuses to read an app that ended only in a session it started the app for, so in any other
			// one the app's state is asked here. Only a launch that iOS accepted counts: an app it refuses to start does not run either.
			if tbs.notStarted && err == nil && hubStartEnded(ctx, t.App, tbs.ios.AppState) {
				return startCrashed("it ended while starting: it crashed, ended itself, or took so long that iOS ended it")
			}
			if tbs.notStarted && err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return errcode.New(errcode.ActionTimeout, fmt.Sprintf("the app %s did not start in the test's time, so Fahis could not see why; "+
					"raise --timeout, and check that this build opens and stays open on a real phone", t.App))
			}
			return err
		}
	} else {
		deviceLog := testingbot.DeviceLog(hub)
		ad := android.New(android.Config{
			ADB:          android.NewADB("testingbot", shell),
			Serial:       info.Serial,
			Platform:     driver.Android,
			UIA2:         hub,
			StopUIA2:     release,
			Focus:        testingbot.Focus(hub),
			AppState:     testingbot.AppState(hub),
			DeviceLog:    deviceLog,
			CapOverrides: testingbot.CapOverrides(),
			AppID:        driver.AppID(t.App),
		})
		drv = ad
		launch = func(ctx context.Context) error {
			began := time.Now()
			err := launchTB(ctx, hub, t.App, deviceLog, tbs.notStarted)
			if err == nil {
				ad.NoteLaunched(began, "")
			} else if errors.Is(err, driver.ErrAppCrashed) {
				// Android's message about the crash keeps the dead process, and a launch while it shows starts nothing: the
				// next test would find the old message in front.
				stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				defer cancel()
				_ = hub.Execute(stopCtx, "mobile: terminateApp", map[string]any{"appId": t.App}, nil, true)
			}
			return err
		}
	}
	sess, err := session.Open(o.SessionID, lease, drv, policy, session.DefaultIdleTimeout)
	if err != nil {
		_ = lease.Release()
		freeOnFail()
		return nil, err
	}
	fail := func(err error) (*Opened, error) {
		closeCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = sess.Close(closeCtx)
		return nil, err
	}
	if o.Launch {
		if err := launch(ctx); err != nil {
			tbs.recordCrash(o.TestName, err)
			return fail(err)
		}
	}
	caps, err := drv.Capabilities(ctx)
	if err != nil {
		return fail(err)
	}
	cloud := info
	opened := &Opened{
		Session:      sess,
		Stepper:      sess,
		Capabilities: caps,
		Platform:     platform,
		AppID:        driver.AppID(t.App),
		Serial:       info.Serial,
		Warnings:     tbs.openWarnings(),
		Launch:       func(ctx context.Context) error { return scrubErr(launch(ctx), policy) },
		Cloud:        &cloud,
		Report:       func(ctx context.Context, oc CloudOutcome) { tbs.record(oc) },
	}
	if ios {
		opened.ClearData = func(ctx context.Context) error {
			return scrubErr(remoteApps.Reset(ctx, driver.AppID(t.App)), policy)
		}
	} else {
		opened.ClearData = func(ctx context.Context) error {
			_, _, err := shell.Run(ctx, "testingbot", []string{"-s", info.Serial, "shell", "pm clear " + t.App}, nil)
			return scrubErr(err, policy)
		}
	}
	return opened, nil
}

// tbAppleDriver closes a TestingBot iPhone session: the hub session is deleted by the lease's release (the Apple
// client cannot delete a remote session itself).
type tbAppleDriver struct {
	*apple.Driver
	release func(context.Context) error
}

func (d tbAppleDriver) Close(ctx context.Context) error { return d.release(ctx) }

// create allocates a new TestingBot device session.
func (x *TestingBot) create(ctx context.Context, o Options, name string, t config.Target, creds testingbot.Credentials, api *testingbot.API, hubURL string, policy redact.Policy, getenv func(string) string) (*tbSession, error) {
	tb := *t.TestingBot
	now := x.Now
	if now == nil {
		now = time.Now
	}

	var user testingbot.User
	var err error
	if x.Pool != nil {
		user, err = x.Pool.preflight(ctx, api)
	} else {
		user, err = api.User(ctx)
	}
	if err != nil {
		return nil, err
	}
	if user.OutOfMinutes {
		return nil, errcode.New(errcode.PrerequisiteMissing, "the TestingBot account has no minutes left")
	}

	platform := t.Platform
	sel, err := testingbot.Resolve(ctx, api, platform, tb)
	if err != nil {
		return nil, err
	}
	var warnings []string
	var queued string
	alloc := tb.Allocation()
	if x.allocOverride > 0 {
		alloc = x.allocOverride
	}
	if sel.AllBusy {
		queued = fmt.Sprintf("all matching TestingBot devices are busy; TestingBot queues the session (up to %d s)", int(alloc.Seconds()))
	}

	var apps *testingbot.Apps
	if x.Pool != nil {
		apps = x.Pool.appsFor(api)
	} else {
		apps = &testingbot.Apps{API: api}
	}
	appURL, err := apps.Resolve(ctx, tb, t.App)
	if err != nil {
		return nil, err
	}

	sname := tb.Name
	if sname == "" {
		switch {
		case x.Pool == nil && o.TestName == "":
			sname = "fahis mcp " + o.SessionID
		case tb.SessionPerTest || x.Pool == nil:
			sname = o.TestName
		default:
			sname = "fahis run " + runID(o.SessionID)
		}
	}
	build := testingbot.BuildName(tb, getenv, now())

	hub := &android.UIA2{BaseURL: hubURL, Remote: &android.RemoteHub{Authorization: creds.Authorization()}, Transport: transportOf(x.HTTP)}
	key := noStartKey{name, t.App, appURL}
	in := testingbot.CapsInput{Platform: platform, TB: tb, Sel: sel, AppURL: appURL, Name: sname, Build: build, NoLaunch: x.Pool.couldNotStart(key)}
	open := func() error {
		start := now()
		allocCtx, cancel := context.WithTimeout(ctx, alloc)
		defer cancel()
		err := hub.CreateSession(allocCtx, testingbot.Caps(in))
		if err != nil && (errors.Is(allocCtx.Err(), context.DeadlineExceeded) || testingbot.IsDeviceBusy(err)) {
			waited := int(now().Sub(start).Round(time.Second) / time.Second)
			limit := int(alloc.Seconds())
			if waited < limit && !testingbot.IsDeviceBusy(err) {
				// The test's own deadline (--timeout) ended before allocationTimeoutSec.
				return errcode.New(errcode.ResourceLimit, fmt.Sprintf("no TestingBot device was allocated within %d s (the test's timeout ended first; raise --timeout above allocationTimeoutSec %d s): the matching devices are busy or the account's concurrency limit (%d) is in use", waited, limit, user.MaxConcurrentMobile))
			}
			return errcode.New(errcode.ResourceLimit, fmt.Sprintf("no TestingBot device was allocated within %d s: the matching devices are busy or the account's concurrency limit (%d) is in use", limit, user.MaxConcurrentMobile))
		}
		return err
	}
	err = open()
	if !in.NoLaunch && testingbot.AppDidNotStart(err, t.App) {
		x.Pool.noteNoStart(key)
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, ctx.Err()
		}
		if ctx.Err() != nil {
			return nil, appDidNotStart(t.App, err, errcode.New(errcode.ActionTimeout, "the test's time had ended; raise --timeout"))
		}
		// The hub gives no session when the app it starts does not come to the front, and says the same of a crash and of
		// an app that is alive behind another one. A session that does not start the app lets Fahis start it and look.
		if again, rerr := testingbot.Resolve(ctx, api, platform, tb); rerr == nil {
			in.Sel, sel = again, again // the first phone may still be cleaned up
		}
		in.NoLaunch = true
		if rerr := open(); rerr != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return nil, ctx.Err()
			}
			return nil, appDidNotStart(t.App, err, rerr)
		}
		err = nil
	}
	if err == nil && in.NoLaunch {
		warnings = append(warnings, "the app did not come to the front when TestingBot started it, so TestingBot opened no session; Fahis opened one without starting the app and starts it itself")
	}
	if err != nil {
		return nil, err
	}
	if platform == "ios" {
		ts, err := x.createIOS(ctx, name, t, hub, api, hubURL, creds, sel, appURL, sname, build, now(), policy, tb, warnings, in.NoLaunch)
		if err == nil {
			ts.queued = queued
		}
		return ts, err
	}

	var sc struct {
		DeviceName      string `json:"deviceName"`
		PlatformVersion string `json:"platformVersion"`
	}
	_ = json.Unmarshal(hub.SessionCapabilities, &sc)
	serial := sc.DeviceName
	if serial == "" {
		serial = "testingbot"
	}
	osVersion := sc.PlatformVersion
	if osVersion == "" {
		osVersion = sel.Device.Version
	}
	shell := &testingbot.Shell{Hub: hub}
	model, _, _, derr := shell.DeviceInfo(ctx)
	if derr != nil {
		warnings = append(warnings, fmt.Sprintf("TestingBot device model unavailable: %v", scrubErr(derr, policy)))
	}
	dash := ""
	if id, err := api.TestID(ctx, hub.SessionID); err == nil {
		dash = testingbot.DashboardBase + strconv.Itoa(id)
	} else {
		warnings = append(warnings, fmt.Sprintf("TestingBot dashboard link unavailable: %v", scrubErr(err, policy)))
	}
	warnings = append(warnings, testingbot.PrivacyWarnings(tb)...)

	return &tbSession{
		hub:   hub,
		shell: shell,
		info: CloudInfo{
			Provider: "testingbot", SessionID: hub.SessionID, DeviceName: sel.Device.Name,
			OSVersion: "Android " + osVersion, Model: model, Serial: serial, DashboardURL: dash,
		},
		created:  now(),
		api:      api,
		build:    build,
		name:     sname,
		policy:   policy,
		tb:       tb,
		warnings: warnings,
		queued:   queued,
		outcomes: map[string]CloudOutcome{},

		notStarted: in.NoLaunch,
	}, nil
}

// createIOS finishes a session on a TestingBot iPhone: the Apple driver's remote client, the device facts from the
// session's capabilities, and the check that the app the hub installed is the target's app.
func (x *TestingBot) createIOS(ctx context.Context, name string, t config.Target, hub *android.UIA2, api *testingbot.API, hubURL string, creds testingbot.Credentials, sel testingbot.Selection, appURL, sname, build string, created time.Time, policy redact.Policy, tb config.TestingBot, warnings []string, notStarted bool) (*tbSession, error) {
	var sc struct {
		DeviceName      string `json:"deviceName"`
		PlatformVersion string `json:"platformVersion"`
		UDID            string `json:"udid"`
	}
	_ = json.Unmarshal(hub.SessionCapabilities, &sc)
	serial := sc.UDID
	if serial == "" {
		serial = "testingbot"
	}
	ts := &tbSession{hub: hub, api: api, build: build, name: sname, policy: policy, tb: tb,
		info: CloudInfo{Provider: "testingbot", SessionID: hub.SessionID}}
	// The caller's ctx may already be cancelled (often why a step failed); cleanup gets its own budget.
	cleanup := func(do func(ctx context.Context)) {
		cctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		do(cctx)
	}
	client, err := apple.NewRemoteClient(hubURL, apple.RemoteHub{Authorization: creds.Authorization()}, hub.SessionID, x.HTTP)
	if err != nil {
		cleanup(func(c context.Context) { _ = ts.finish(c) })
		return nil, err
	}
	ts.ios, ts.app = client, t.App
	front, err := client.ActiveBundleID(ctx)
	if err != nil {
		cleanup(func(c context.Context) { _ = ts.finish(c) })
		return nil, err
	}
	// An app that was not started is not in front; the hub named it as the one it could not start (AppDidNotStart).
	if front != t.App && !notStarted {
		ok := false
		u := testingbot.TestUpdate{Name: sname, Build: build, Groups: []string{"fahis"}, Success: &ok, StatusMessage: "app bundle mismatch"}
		cleanup(func(c context.Context) { _ = api.UpdateTest(c, hub.SessionID, u); _ = hub.DeleteSession(c) })
		return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("targets.%s.testingbot.appFile runs bundle %s, not the target app %s", name, front, t.App))
	}
	dash := ""
	if id, err := api.TestID(ctx, hub.SessionID); err == nil {
		dash = testingbot.DashboardBase + strconv.Itoa(id)
	} else {
		warnings = append(warnings, fmt.Sprintf("TestingBot dashboard link unavailable: %v", scrubErr(err, policy)))
	}
	warnings = append(warnings, testingbot.PrivacyWarnings(tb)...)
	devName, osVersion := sc.DeviceName, sc.PlatformVersion
	if devName == "" {
		devName = sel.Device.Name
	}
	if osVersion == "" {
		osVersion = sel.Device.Version
	}
	ts.info = CloudInfo{
		Provider: "testingbot", SessionID: hub.SessionID, DeviceName: devName,
		OSVersion: "iOS " + osVersion, Model: sel.Device.Name, Serial: serial, DashboardURL: dash,
	}
	ts.appURL = appURL
	ts.notStarted = notStarted
	ts.created = created
	ts.warnings = warnings
	ts.outcomes = map[string]CloudOutcome{}
	return ts, nil
}

// runID is <run> of a runner session id sess_<run>_<n>; any other id is returned as is.
func runID(sessionID string) string {
	rest, ok := strings.CutPrefix(sessionID, "sess_")
	if !ok {
		return sessionID
	}
	i := strings.LastIndex(rest, "_")
	if i <= 0 {
		return sessionID
	}
	return rest[:i]
}

func transportOf(c *http.Client) http.RoundTripper {
	if c == nil {
		return nil
	}
	return c.Transport
}

// scrubErr removes the policy's secret values from err's message, keeping its code.
func scrubErr(err error, p redact.Policy) error {
	if err == nil {
		return nil
	}
	only := redact.Policy{SecretValues: p.SecretValues}
	msg := err.Error()
	clean := redact.Text(msg, only)
	if clean == msg {
		return err
	}
	if e, ok := errcode.As(err); ok {
		out := errcode.New(e.Code, redact.Text(e.Message, only))
		if errors.Is(err, driver.ErrAppCrashed) {
			out.Cause = driver.ErrAppCrashed // the runner reads it: a crash is a failed test
		}
		return out
	}
	return errors.New(clean)
}

// appDidNotStart is the error of an app the hub could not start (cause), when the session without the start (retry) failed
// too: what the hub said does not tell a crash from an app that is alive.
func appDidNotStart(app string, cause, retry error) error {
	msg := fmt.Sprintf("TestingBot could not start the app %s, and does not say why. Check that this build opens and stays open on a real phone "+
		"with this system version. Fahis tried to look closer in a second session, but could not open it", app)
	if e, ok := errcode.As(retry); ok {
		msg += ": " + e.Message
	}
	out := errcode.New(errcode.CodeOf(cause), msg)
	if e, ok := errcode.As(cause); ok {
		out.Outcome = e.Outcome
	}
	return out
}

const launchPoll = 250 * time.Millisecond

// launchTimeout is how long launchTB waits for the app (a variable so tests shorten it).
var launchTimeout = 15 * time.Second

// crashBehindMessage is startCrashed when the device's log records a crash of app since began, the launch that has just
// seen it in front: for the hub, Android's own message "<app> keeps stopping" is a window of the app. It is asked only for
// an app the hub could not start before.
func crashBehindMessage(ctx context.Context, app string, began time.Time, deviceLog func(context.Context) (string, bool)) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(startEndedRecheck): // the app comes to the front before it has run its first lines
	}
	if log, ok := deviceLog(ctx); ok {
		if detail := android.CrashWithin(log, app, time.Since(began)); detail != "" {
			return startCrashed(detail)
		}
	}
	return nil
}

// launchTB starts app on the cloud device and waits until it is the foreground package. An app that never got there and
// does not run any more, or whose crash the device's log still holds, crashed (startCrashed).
func launchTB(ctx context.Context, hub *android.UIA2, app string, deviceLog func(context.Context) (string, bool), notStarted bool) error {
	began := time.Now()
	if err := hub.Execute(ctx, "mobile: activateApp", map[string]any{"appId": app}, nil, true); err != nil {
		return err
	}
	deadline := time.Now().Add(launchTimeout)
	last := ""
	for {
		pkg, err := hub.CurrentPackage(ctx)
		if err != nil {
			return err
		}
		if pkg == app {
			if notStarted {
				return crashBehindMessage(ctx, app, began, deviceLog)
			}
			return nil
		}
		last = pkg
		if time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(launchPoll):
		}
	}
	if hubStartEnded(ctx, app, testingbot.AppState(hub)) {
		return startCrashed(android.HubEndedDetail)
	}
	// A phone that shows its own message about the crash keeps the process for as long: the device's log then proves the
	// crash, when it still goes back that far.
	if log, ok := deviceLog(ctx); ok {
		if detail := android.CrashWithin(log, app, time.Since(began)); detail != "" {
			return startCrashed(detail)
		}
	}
	if last == "" {
		last = "none"
	}
	return errcode.New(errcode.DriverError, fmt.Sprintf("app %s did not reach the foreground within %s (focus: %s)", app, launchTimeout, last))
}
