package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/target"
)

const (
	defaultRemoteTimeout = 30 * time.Second
	remoteDeadline       = 2 * time.Minute
	observePageElements  = 200 // the tool schema maximum
	maxObservePages      = 200
	noAppSetup           = "not available on worker targets in this version"
	noScreenshots        = "screenshots are not transferred from workers in this version"
)

// Opener opens worker targets for the runner (P4-12, P4-13).
type Opener struct {
	Timeout time.Duration // per HTTP request; 0 means 30 seconds
	Clock   Clock         // nil: SystemClock

	heartbeat time.Duration // 0 means HeartbeatInterval; tests shorten it
}

var _ target.Opener = Opener{}

type openData struct {
	SessionID    string              `json:"sessionId"`
	Capabilities driver.Capabilities `json:"capabilities"`
}

// Open starts a session on the worker named by the target and returns the runner's view of it.
func (o Opener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	t, ok := opt.Config.Targets[opt.TargetName]
	if !ok {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown target %q", opt.TargetName))
	}
	w, ok := opt.Config.Workers[t.Worker]
	if t.Worker == "" || !ok {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("target %s names worker %q, which is not configured", opt.TargetName, t.Worker))
	}
	if !slices.Contains(opt.Config.AllowedApps, t.App) {
		return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("app %q is not in allowedApps", t.App))
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = defaultRemoteTimeout
	}
	clock := o.Clock
	if clock == nil {
		clock = SystemClock
	}
	c, err := NewClient(t.Worker, w, timeout)
	if err != nil {
		return nil, err
	}
	launch := opt.Launch
	env, err := c.CreateSession(ctx, CreateRequest{
		RequestID: sanitizeID("open_" + opt.SessionID),
		Target:    TargetRef{Platform: t.Platform, Device: t.Device, App: t.App},
		Headed:    opt.Headed,
		Launch:    &launch,
		Deadline:  deadlineFor(ctx, clock),
	})
	if err != nil {
		return nil, err
	}
	if !env.OK {
		e := envError(env)
		if e.Code == errcode.PreconditionFailed && env.appCrashed {
			e.Cause = driver.ErrAppCrashed // the runner reads it: a crash is a failed test
		}
		return nil, e
	}
	var d openData
	if err := json.Unmarshal(env.Data, &d); err != nil || d.SessionID == "" {
		return nil, c.fail("session data is not valid", err)
	}
	caps := make(driver.Capabilities, len(d.Capabilities))
	for k, v := range d.Capabilities {
		caps[k] = v
	}
	for _, n := range []driver.CapabilityName{driver.CapScreenshot, driver.CapVideo} {
		caps[n] = driver.Unsupported(noScreenshots)
	}
	for _, n := range []driver.CapabilityName{driver.CapAppReset, driver.CapAppInstall} {
		caps[n] = driver.Unsupported(noAppSetup)
	}
	caps[driver.CapMediaPush] = driver.Unsupported("media files are on the controller, not on the worker")
	hb := o.heartbeat
	if hb <= 0 {
		hb = HeartbeatInterval
	}
	rs := &remoteSession{c: c, id: d.SessionID, clock: clock, timeout: timeout, heartbeat: hb,
		done: make(chan struct{})}
	rs.beatCtx, rs.stopBeat = context.WithCancel(context.Background())
	go rs.beat()
	return &target.Opened{
		Stepper:      rs,
		Capabilities: caps,
		Platform:     driver.Platform(t.Platform),
		AppID:        driver.AppID(t.App),
		Serial:       t.Worker + "/" + t.Device,
	}, nil
}

// sanitizeID keeps letters, digits, '_' and '-' and bounds the length to the Id pattern.
func sanitizeID(s string) string {
	b := []byte(s)
	for i, c := range b {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-':
		default:
			b[i] = '_'
		}
	}
	if len(b) > 256 {
		b = b[:256]
	}
	return string(b)
}

// deadlineFor is the context's deadline, else two minutes from now, as the protocol's RFC 3339 timestamp.
func deadlineFor(ctx context.Context, clock Clock) string {
	t, ok := ctx.Deadline()
	if !ok {
		t = clock.Now().Add(remoteDeadline)
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// remoteSession is a worker session the runner steps through (target.Stepper).
type remoteSession struct {
	c         *Client
	id        string
	clock     Clock
	timeout   time.Duration
	heartbeat time.Duration

	beatCtx  context.Context
	stopBeat context.CancelFunc
	done     chan struct{}
	stopOnce sync.Once
	closed   atomic.Bool
	lost     atomic.Bool
	seq      atomic.Int64
}

var _ target.Stepper = (*remoteSession)(nil)

// beat renews the lease every heartbeat interval until Close. SESSION_NOT_FOUND means the lease is gone; any
// other failure is retried on the next tick.
func (rs *remoteSession) beat() {
	defer close(rs.done)
	tick := time.NewTicker(rs.heartbeat)
	defer tick.Stop()
	for {
		select {
		case <-rs.beatCtx.Done():
			return
		case <-tick.C:
		}
		ctx, cancel := context.WithTimeout(rs.beatCtx, rs.timeout)
		_, err := rs.c.Heartbeat(ctx, rs.id)
		cancel()
		if e, ok := errcode.As(err); ok && e.Code == errcode.SessionNotFound {
			rs.lost.Store(true)
			return
		}
	}
}

func (rs *remoteSession) errLost() error {
	return errcode.New(errcode.WorkerError, "worker lease lost")
}

// command sends one command and returns the envelope's data. A failure envelope is the error it carries.
func (rs *remoteSession) command(ctx context.Context, prefix, tool string, args any) (json.RawMessage, error) {
	if rs.lost.Load() {
		return nil, rs.errLost()
	}
	if rs.closed.Load() {
		return nil, errcode.New(errcode.WorkerError, "worker session is closed")
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "command arguments could not be encoded", err)
	}
	env, err := rs.c.Command(ctx, rs.id, CommandRequest{
		RequestID: prefix + strconv.FormatInt(rs.seq.Add(1), 10),
		Deadline:  deadlineFor(ctx, rs.clock),
		Command:   Command{Tool: tool, Args: raw},
	})
	if err != nil {
		return nil, err
	}
	if !env.OK {
		e := envError(env)
		if e.Code == errcode.SessionNotFound {
			rs.lost.Store(true)
			return nil, rs.errLost()
		}
		if e.Code == errcode.PreconditionFailed && env.appCrashed {
			e.Cause = driver.ErrAppCrashed // the end check reads it
		}
		return nil, e
	}
	return env.Data, nil
}

// Observe reads every page of get_screen and returns them as one complete snapshot.
func (rs *remoteSession) Observe(ctx context.Context) (*snapshot.Snapshot, error) {
	data, err := rs.command(ctx, "obs_", "get_screen", map[string]any{"maxElements": observePageElements})
	if err != nil {
		return nil, err
	}
	var snap snapshot.Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, rs.c.fail("screen data is not valid", err)
	}
	elements := snap.Elements
	next := snap.NextCursor
	seen := map[string]bool{}
	for pages := 1; next != nil; pages++ {
		if *next == "" || seen[*next] || pages >= maxObservePages {
			return nil, rs.c.fail("worker returned an inconsistent screen", nil)
		}
		seen[*next] = true
		data, err := rs.command(ctx, "obs_", "get_screen", map[string]any{"cursor": *next})
		if err != nil {
			return nil, err
		}
		var page snapshot.Snapshot
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, rs.c.fail("screen data is not valid", err)
		}
		if page.SnapshotID != snap.SnapshotID {
			return nil, rs.c.fail("worker returned an inconsistent screen", nil)
		}
		elements = append(elements, page.Elements...)
		next = page.NextCursor
	}
	snap.Elements = elements
	if snap.Elements == nil {
		snap.Elements = []distiller.Element{}
	}
	snap.Complete = true
	snap.NextCursor = nil
	return &snap, nil
}

// Do runs one action as a one-action execute_batch. A secretEnv name must be in the controller's list as well as
// the worker's (P4-5); its value is read on the worker only (P4-6).
func (rs *remoteSession) Do(ctx context.Context, a action.Action, p action.Policy) (driver.ActionResult, *snapshot.Snapshot, error) {
	for _, env := range a.SecretEnvs() {
		if !p.AllowsSecretEnv(env) {
			return driver.ActionResult{}, nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("secretEnv %q is not allowed by policy", env))
		}
	}
	if (a.Op == action.OpLaunch || a.Op == action.OpTerminate || a.Op == action.OpOpenLink || a.Op == action.OpClearState) && !p.AllowsApp(a.AppID) {
		return driver.ActionResult{}, nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("appId %q is not allowed by policy", a.AppID))
	}
	start := rs.clock.Now()
	data, err := rs.command(ctx, "do_", "execute_batch", map[string]any{"actions": []action.Action{a}})
	if err != nil {
		return driver.ActionResult{}, nil, err
	}
	var batch struct {
		Snapshot *snapshot.Snapshot `json:"snapshot"`
	}
	if err := json.Unmarshal(data, &batch); err != nil {
		return driver.ActionResult{}, nil, rs.c.fail("batch data is not valid", err).WithOutcome(errcode.Unknown)
	}
	return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: start.UTC(), Duration: rs.clock.Now().Sub(start)}, batch.Snapshot, nil
}

// Close stops the heartbeats and ends the session on the worker. It is idempotent.
func (rs *remoteSession) Close(ctx context.Context) error {
	var err error
	rs.stopOnce.Do(func() {
		defer rs.c.CloseIdleConnections()
		rs.stopBeat()
		select {
		case <-rs.done:
		case <-ctx.Done():
		}
		rs.closed.Store(true)
		env, e := rs.c.CloseSession(ctx, rs.id)
		switch {
		case e != nil:
			err = e
		case !env.OK:
			if ee := envError(env); ee.Code != errcode.SessionNotFound {
				err = ee
			}
		}
	})
	return err
}
