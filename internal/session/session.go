package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// DefaultIdleTimeout is the default local session idle expiration (SPEC §4.1).
const DefaultIdleTimeout = 15 * time.Minute

const busyTimeout = 100 * time.Millisecond

// Session owns one driver, serializes all device work, and acts only on fresh, uniquely resolved subjects.
type Session struct {
	ID     string
	Driver driver.Driver
	Store  *snapshot.Store
	// Redact is the caller's base redaction policy. It is never mutated; RedactPolicy adds the explicit secret
	// values the session has resolved (secretEnv) and is what every output path must use.
	Redact redact.Policy

	sem       chan struct{}
	stateMu   sync.Mutex
	closed    bool
	lease     *Lease
	secrets   []string // resolved explicit secret values, kept for the session's life (guarded by stateMu)
	idle      time.Duration
	idleTimer *time.Timer
	idleGen   uint64

	actedAt time.Time  // when the last action ended (guarded by stateMu)
	sentFn  func(Sent) // OnSent callback (guarded by stateMu)

	overflow    map[string]map[string]webtv.Overflow // snapshot id -> DOM metrics captured with it (guarded by stateMu)
	overflowIDs []string                             // snapshot ids in capture order (guarded by stateMu)

	typed       *TypedStore        // where KeepTyped remembers what is typed; nil without it (guarded by stateMu)
	typedDevice string             // the device its windows belong to (guarded by stateMu)
	typedMasker *redact.LineMasker // finds the typed texts and secrets; for typedKnown of them (used under sem)
	typedKnown  [2]int

	seen *SeenStore // where KeepSeen remembers values; nil without it (guarded by stateMu)
}

// New creates a lease-less Session with an empty snapshot store and starts its idle timer (default 15 minutes).
// It is for tests and in-process fakes only: a session that drives a real device is made with Open, which
// requires the device lease acquired before any device setup.
func New(id string, d driver.Driver, p redact.Policy, idle time.Duration) *Session {
	if idle <= 0 {
		idle = DefaultIdleTimeout
	}
	s := &Session{
		ID:     id,
		Driver: d,
		Store:  snapshot.NewStore(id),
		Redact: p,
		sem:    make(chan struct{}, 1),
		idle:   idle,
	}
	s.stateMu.Lock()
	s.armIdleLocked()
	s.stateMu.Unlock()
	return s
}

// Open creates a Session that owns lease, the device lease the caller acquired (LeaseStore.Acquire with this
// session id) before any device setup: IME recovery and activation, UIA2 install and start. The lease must be held
// and recorded for id; otherwise Open fails with INVALID_INPUT and the caller still owns (and must release) the
// lease. On success the session owns it and Close releases it after the driver's cleanup.
func Open(id string, lease *Lease, d driver.Driver, p redact.Policy, idle time.Duration) (*Session, error) {
	if !lease.Held() {
		return nil, errcode.New(errcode.InvalidInput, "a held device lease is required to open a session")
	}
	if lease.Record.SessionID != id {
		return nil, errcode.New(errcode.InvalidInput,
			fmt.Sprintf("device lease belongs to session %q, not %q", lease.Record.SessionID, id))
	}
	if d == nil {
		return nil, errcode.New(errcode.InvalidInput, "a driver is required to open a session")
	}
	s := New(id, d, p, idle)
	s.stateMu.Lock()
	s.lease = lease
	s.stateMu.Unlock()
	return s, nil
}

// RedactPolicy returns the session's effective redaction policy: the base policy plus every explicit secret value
// the session has resolved. It returns a fresh copy and is safe to call from any goroutine.
func (s *Session) RedactPolicy() redact.Policy {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.redactPolicyLocked()
}

func (s *Session) redactPolicyLocked() redact.Policy {
	p := s.Redact
	p.SensitiveIDs = append([]string(nil), s.Redact.SensitiveIDs...)
	p.SensitiveLabels = append([]string(nil), s.Redact.SensitiveLabels...)
	p.SecretValues = append(append([]string(nil), s.Redact.SecretValues...), s.secrets...)
	return p
}

// addSecret registers an explicit secret value for every later observation and output of this session.
func (s *Session) addSecret(v string) {
	if v == "" {
		return
	}
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	for _, have := range s.secrets {
		if have == v {
			return
		}
	}
	s.secrets = append(s.secrets, v)
}

// scrubErr returns err unchanged unless its text contains a resolved secret value; then it returns an errcode.Error
// with the same code and outcome, the secret values redacted from the message, and no cause but driver.ErrAppCrashed (a
// fixed text, by which the runner tells a crash from a screen it could not read).
func (s *Session) scrubErr(err error) error {
	if err == nil {
		return nil
	}
	s.stateMu.Lock()
	secrets := append(append([]string(nil), s.Redact.SecretValues...), s.secrets...)
	s.stateMu.Unlock()
	msg := err.Error()
	leaks := false
	for _, v := range secrets {
		if v != "" && strings.Contains(msg, v) {
			leaks = true
			break
		}
	}
	if !leaks {
		return err
	}
	only := redact.Policy{SecretValues: secrets}
	if e, ok := errcode.As(err); ok {
		out := &errcode.Error{Code: e.Code, Message: redact.Text(e.Message, only), Outcome: e.Outcome}
		if errors.Is(err, driver.ErrAppCrashed) {
			out.Cause = driver.ErrAppCrashed
		}
		return out
	}
	return &errcode.Error{Code: errcode.DriverError, Message: redact.Text(msg, only)}
}

// Closed reports whether the session has been closed.
func (s *Session) Closed() bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.closed
}

// AppLeaveWindow is how long after an action an iOS app may still be named in front although the action left it (or the
// app is crashing): real iPhones named it in reads that ended up to 1.0 s after the tap returned (TestingBot,
// 2026-12-21). An absence that decides something is not taken from a screen read earlier than that.
const AppLeaveWindow = 2 * time.Second

// MarkActed records an action that ends now: every dispatch, and the launch of a session's start.
func (s *Session) MarkActed() {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.actedAt = time.Now()
}

// ActedAt is when the last action ended (MarkActed); the zero time before the first one.
func (s *Session) ActedAt() time.Time {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.actedAt
}

// Observe captures a fresh observation from the driver, distills and redacts it, and stores it as a snapshot.
func (s *Session) Observe(ctx context.Context) (*snapshot.Snapshot, error) {
	return s.ObserveWith(ctx, driver.ObserveOptions{})
}

// ObserveWith is Observe with options.
func (s *Session) ObserveWith(ctx context.Context, opts driver.ObserveOptions) (*snapshot.Snapshot, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	defer s.release()

	if s.Closed() {
		return nil, errcode.New(errcode.SessionNotFound, "session is closed")
	}
	s.pauseIdle()
	defer s.renewIdle()

	snap, err := s.observeLocked(ctx, opts)
	return snap, s.scrubErr(err)
}

// Screenshot captures a screenshot while holding the session's serialization.
func (s *Session) Screenshot(ctx context.Context) (driver.Image, error) {
	if err := s.acquire(ctx); err != nil {
		return driver.Image{}, err
	}
	defer s.release()

	if s.Closed() {
		return driver.Image{}, errcode.New(errcode.SessionNotFound, "session is closed")
	}
	s.pauseIdle()
	defer s.renewIdle()

	if s.Driver == nil {
		return driver.Image{}, errcode.New(errcode.DriverError, "session has no driver")
	}
	img, err := s.Driver.Screenshot(ctx)
	return img, s.scrubErr(err)
}

// MaskedScreenshot observes, captures a screenshot and observes again under one hold of the serialization, then
// calls mask with the PNG and both snapshots. It returns the masked PNG and the later snapshot.
func (s *Session) MaskedScreenshot(ctx context.Context, mask func(png []byte, before, after *snapshot.Snapshot) ([]byte, error)) ([]byte, *snapshot.Snapshot, error) {
	return s.maskedScreenshot(ctx, false, func(png []byte, before, after *snapshot.Snapshot, _, _ []driver.Bounds) ([]byte, error) {
		return mask(png, before, after)
	})
}

// MaskedFailureScreenshot is MaskedScreenshot for the picture of a failed step: mask also gets the places, before and after
// the picture, that show what this run typed (KeepTyped). It fails with POLICY_DENIED when they cannot be known.
func (s *Session) MaskedFailureScreenshot(ctx context.Context, mask func(png []byte, before, after *snapshot.Snapshot, typedBefore, typedAfter []driver.Bounds) ([]byte, error)) ([]byte, *snapshot.Snapshot, error) {
	return s.maskedScreenshot(ctx, true, mask)
}

func (s *Session) maskedScreenshot(ctx context.Context, typed bool, mask func(png []byte, before, after *snapshot.Snapshot, typedBefore, typedAfter []driver.Bounds) ([]byte, error)) ([]byte, *snapshot.Snapshot, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, nil, err
	}
	defer s.release()

	if s.Closed() {
		return nil, nil, errcode.New(errcode.SessionNotFound, "session is closed")
	}
	s.pauseIdle()
	defer s.renewIdle()

	look := func() (*snapshot.Snapshot, []driver.Bounds, error) {
		snap, raw, err := s.observeRawLocked(ctx, driver.ObserveOptions{})
		if err != nil || !typed {
			return snap, nil, err
		}
		places, err := s.typedPlaces(raw)
		return snap, places, err
	}
	before, typedBefore, err := look()
	if err != nil {
		return nil, nil, s.scrubErr(err)
	}
	img, err := s.Driver.Screenshot(ctx)
	if err != nil {
		return nil, nil, s.scrubErr(err)
	}
	after, typedAfter, err := look()
	if err != nil {
		return nil, nil, s.scrubErr(err)
	}
	out, err := mask(img.PNG, before, after, typedBefore, typedAfter)
	if err != nil {
		return nil, nil, s.scrubErr(err)
	}
	return out, after, nil
}

// Subject is the element an action resolved to, with the fresh snapshot it was resolved in.
type Subject struct {
	Snapshot *snapshot.Snapshot
	Index    int // index into Snapshot.Elements
}

// Element returns the resolved element.
func (s *Subject) Element() distiller.Element { return s.Snapshot.Elements[s.Index] }

// Do serializes device work, observes a fresh snapshot, resolves a against it, checks driver capabilities,
// dispatches Execute, invalidates existing refs whenever dispatch was attempted (even on error), and
// captures a fresh observation for the result. The snapshot is nil, without an error, when the app crashed and no
// screen can be read any more (driver.ErrAppCrashed): the next observation returns that error.
func (s *Session) Do(ctx context.Context, a action.Action, policy action.Policy) (driver.ActionResult, *snapshot.Snapshot, error) {
	res, after, _, err := s.DoSubject(ctx, a, policy)
	return res, after, err
}

// DoOptions adjust one action. The zero value is Do.
type DoOptions struct {
	// Fresh, when it is still this session's newest valid capture (same SnapshotID, no action since), is the
	// snapshot the action resolves against instead of a new observation.
	Fresh *snapshot.Snapshot
	// After is how the post-action observation is taken (NoIdleWait for callers that settle themselves).
	After driver.ObserveOptions
	// SkipAfter returns the action's result with no post-action observation (a nil snapshot). The store stays
	// invalidated by the action, so the next caller observes anew. For callers that never read the screen the
	// action leaves (the runner's terminate).
	SkipAfter bool
}

// Latest returns a copy of this session's newest capture and whether it is still valid (no action since).
func (s *Session) Latest() (*snapshot.Snapshot, bool) { return s.Store.CurrentValid() }

// DoWith is Do with options.
func (s *Session) DoWith(ctx context.Context, a action.Action, policy action.Policy, o DoOptions) (driver.ActionResult, *snapshot.Snapshot, error) {
	res, after, _, err := s.doSubject(ctx, a, policy, o)
	return res, after, err
}

// DoSubject is Do that also returns the element the action resolved to (nil when the action has no subject or
// failed before resolving), even when dispatch failed afterwards. The journal records it as selector evidence.
func (s *Session) DoSubject(ctx context.Context, a action.Action, policy action.Policy) (driver.ActionResult, *snapshot.Snapshot, *Subject, error) {
	return s.doSubject(ctx, a, policy, DoOptions{})
}

func (s *Session) doSubject(ctx context.Context, a action.Action, policy action.Policy, o DoOptions) (driver.ActionResult, *snapshot.Snapshot, *Subject, error) {
	if err := s.acquire(ctx); err != nil {
		return driver.ActionResult{}, nil, nil, err
	}
	defer s.release()

	if s.Closed() {
		return driver.ActionResult{}, nil, nil, errcode.New(errcode.SessionNotFound, "session is closed")
	}
	s.pauseIdle()
	defer s.renewIdle()

	if err := a.Normalize(); err != nil {
		return driver.ActionResult{}, nil, nil, err
	}

	var fresh *snapshot.Snapshot
	if o.Fresh != nil {
		if cur, ok := s.Store.CurrentValid(); ok && cur.SnapshotID == o.Fresh.SnapshotID {
			fresh = cur
		}
	}
	if fresh == nil {
		var err error
		fresh, err = s.observeLocked(ctx, driver.ObserveOptions{})
		if errors.Is(err, driver.ErrAppCrashed) && needsNoScreen(a.Op) {
			fresh, err = &snapshot.Snapshot{}, nil // resolves only its own appId; it is what ends or restarts the crashed app
		}
		if err != nil {
			return driver.ActionResult{}, nil, nil, s.scrubErr(err)
		}
	}

	resolved, err := action.Resolve(a, fresh, s.Store, fresh, policy)
	if err != nil {
		return driver.ActionResult{}, nil, nil, s.scrubErr(err)
	}
	if resolved.Secret {
		// Before dispatch: the value may show up in the field, an app echo, or an error from here on.
		s.addSecret(resolved.Text)
	}
	subject := s.subjectOf(a, fresh)

	if err := s.checkCapabilityLocked(ctx, a, resolved, fresh.Platform); err != nil {
		return driver.ActionResult{}, nil, subject, s.scrubErr(err)
	}

	// From here on the action may have reached the device: no error may say not_started (SPEC §10.4, §12.3).
	start := time.Now()
	if a.Op == action.OpFill {
		s.rememberSeen(resolved.Text)
		s.rememberTyped(resolved.Text, subject)
	}
	res, execErr := s.Driver.Execute(ctx, resolved)
	if isSentOp(a.Op) {
		at, took := sentTiming(start, time.Now(), res)
		repeat := resolved.Repeat
		if repeat == 0 {
			repeat = 1
		}
		s.noteSent(Sent{
			Op:        a.Op,
			Key:       resolved.Key,
			Repeat:    repeat,
			At:        at,
			Took:      took,
			Confirmed: execErr == nil && res.Outcome != driver.OutcomeUnknown && res.Outcome != driver.OutcomeFailed,
		})
	}
	if execErr == nil {
		s.appMayRestart(a.Op, a.AppID)
		if a.Op == action.OpLaunch && (resolved.ClearState || len(resolved.Arguments) > 0) {
			s.AppCleared(a.AppID) // such a launch ends the app first
		}
	}
	s.MarkActed()
	s.Store.Invalidate("action " + a.Op)
	if execErr != nil {
		return res, nil, subject, s.scrubErr(executeErr(res, execErr))
	}
	if o.SkipAfter {
		return res, nil, subject, nil
	}

	after, err := s.observeLocked(ctx, o.After)
	if errors.Is(err, driver.ErrAppCrashed) {
		return res, nil, subject, nil // the action's result is known; the next observation reports the crash
	}
	if err != nil {
		return res, nil, subject, s.scrubErr(uncertain(err, "post-action observation failed"))
	}
	return res, after, subject, nil
}

// needsNoScreen reports the ops that act on an app by its id, whatever is on the screen.
func needsNoScreen(op string) bool {
	switch op {
	case action.OpLaunch, action.OpTerminate, action.OpOpenLink, action.OpClearState:
		return true
	}
	return false
}

// executeErr gives an error from Driver.Execute its outcome (SPEC §10.4, §12.2):
//   - no code, or a confirmed/unknown driver result: unknown (a transport failure may come after the dispatch);
//   - a failed driver result: the driver ran the action and it failed, so a known failure (failed), or unknown
//     when the error itself says so; never not_started, which would drop the mutation from an export;
//   - no driver result: the coded error as it is (a refusal before dispatch stays not_started).
func executeErr(res driver.ActionResult, err error) error {
	ec, ok := errcode.As(err)
	switch {
	case !ok || res.Outcome == driver.OutcomeUnknown || res.Outcome == driver.OutcomeConfirmed:
		return uncertain(err, "driver action failed")
	case res.Outcome == driver.OutcomeFailed && ec.Outcome != errcode.Unknown && ec.Outcome != errcode.Failed:
		return ec.WithOutcome(errcode.Failed)
	}
	return err
}

// uncertain returns err with outcome unknown, wrapping it in DRIVER_ERROR (message msg) when it has no code.
func uncertain(err error, msg string) *errcode.Error {
	if ec, ok := errcode.As(err); ok {
		return ec.WithOutcome(errcode.Unknown)
	}
	return errcode.Wrap(errcode.DriverError, msg, err).WithOutcome(errcode.Unknown)
}

// subjectOf finds the element a's target resolved to in fresh. action.Resolve already succeeded, so the
// lookup is the same one: a selector matches exactly one element, a ref names one element of the fresh capture.
func (s *Session) subjectOf(a action.Action, fresh *snapshot.Snapshot) *Subject {
	if a.Target == nil {
		return nil
	}
	if a.Target.Selector != nil {
		if idx, err := selector.Resolve(*a.Target.Selector, fresh.Elements); err == nil {
			return &Subject{Snapshot: fresh, Index: idx}
		}
		return nil
	}
	if _, el, err := s.Store.ResolveFresh(a.Target.Ref, fresh); err == nil {
		for i := range fresh.Elements {
			if fresh.Elements[i].Ref == el.Ref {
				return &Subject{Snapshot: fresh, Index: i}
			}
		}
	}
	return nil
}

// Close closes the driver, stops the idle timer, and releases any attached device lease.
func (s *Session) Close(ctx context.Context) error {
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.sem }()

	s.stateMu.Lock()
	if s.closed {
		s.stateMu.Unlock()
		return nil
	}
	s.closed = true
	s.stopIdleLocked()
	lease := s.lease
	s.lease = nil
	s.stateMu.Unlock()

	var errs []error
	if s.Driver != nil {
		if err := s.Driver.Close(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if lease != nil {
		if err := lease.Release(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Session) observeLocked(ctx context.Context, opts driver.ObserveOptions) (*snapshot.Snapshot, error) {
	snap, _, err := s.observeRawLocked(ctx, opts)
	return snap, err
}

// observeRawLocked is observeLocked that also returns the observation as the driver gave it, with its private values: it
// must not leave the session.
func (s *Session) observeRawLocked(ctx context.Context, opts driver.ObserveOptions) (*snapshot.Snapshot, *driver.RawObservation, error) {
	if s.Driver == nil {
		return nil, nil, errcode.New(errcode.DriverError, "session has no driver")
	}
	raw, err := s.Driver.Observe(ctx, opts)
	if err != nil {
		return nil, nil, err
	}
	policy := s.RedactPolicy()
	distilled, err := distiller.Distill(&raw, distiller.Options{
		SensitiveIDs: policy.SensitiveIDs,
	})
	if err != nil {
		s.seenRedactionFailed()
		return nil, nil, err
	}
	if s.keepSeen() {
		if _, err := redact.ElementsSeen(distilled.Elements, policy, s.rememberSeen); err != nil {
			s.seenRedactionFailed()
			return nil, nil, err
		}
	} else if _, err := redact.Elements(distilled.Elements, policy); err != nil {
		return nil, nil, err
	}
	obs := raw
	if len(distilled.Warnings) > 0 {
		obs.Warnings = append(append([]string(nil), raw.Warnings...), distilled.Warnings...)
	}
	snap, err := s.Store.Capture(&obs, distilled.Elements)
	if err != nil {
		return nil, nil, err
	}
	s.recordOverflow(snap.SnapshotID)
	s.noteFront(&raw)
	return snap, &raw, nil
}

func (s *Session) checkCapabilityLocked(ctx context.Context, a action.Action, resolved driver.ResolvedAction, p driver.Platform) error {
	if a.Op == action.OpPressDPad {
		if err := driver.CheckKeyPlatform(a.Key, p); err != nil {
			return err
		}
	}
	caps, err := s.Driver.Capabilities(ctx)
	if err != nil {
		return err
	}
	require := func(name driver.CapabilityName) error {
		c := caps.Get(name)
		if c.Status == driver.StatusUnsupported {
			return errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("capability %s is unsupported: %s", name, c.Reason))
		}
		return nil
	}

	switch a.Op {
	case action.OpTap:
		return require(driver.CapTap)
	case action.OpLongPress:
		return require(driver.CapLongPress)
	case action.OpFill:
		if err := require(driver.CapFill); err != nil {
			return err
		}
		if resolved.InputMode == action.InputModeIME {
			c := caps.Get(driver.CapUnicodeInput)
			if c.Status != driver.StatusSupported {
				return errcode.New(errcode.UnsupportedCapability,
					fmt.Sprintf("inputMode ime requires supported %s capability: %s", driver.CapUnicodeInput, c.Reason))
			}
		}
		return nil
	case action.OpSwipe:
		return require(driver.CapPhysicalSwipe)
	case action.OpNavigate:
		return require(driver.CapLogicalNavigation)
	case action.OpPressDPad:
		return require(driver.CapDPad)
	case action.OpOpenLink:
		return require(driver.CapDeepLink)
	case action.OpPressKey, action.OpHideKeyboard:
		return require(driver.CapKeyPress)
	case action.OpEraseText:
		return require(driver.CapFill)
	case action.OpClearState:
		return require(driver.CapAppReset)
	case action.OpAddMedia:
		return require(driver.CapMediaPush)
	case action.OpLaunch:
		if a.ClearState != nil && *a.ClearState {
			if err := require(driver.CapAppReset); err != nil {
				return err
			}
		}
		if len(a.Permissions) > 0 {
			return require(driver.CapPermissions)
		}
		return nil
	case action.OpTerminate:
		return nil
	default:
		return nil
	}
}

func (s *Session) acquire(ctx context.Context) error {
	select {
	case s.sem <- struct{}{}:
		return nil
	default:
	}
	timer := time.NewTimer(busyTimeout)
	defer timer.Stop()
	select {
	case s.sem <- struct{}{}:
		return nil
	case <-timer.C:
		return errcode.New(errcode.SessionBusy, "session is busy")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Session) release() {
	<-s.sem
}

func (s *Session) pauseIdle() {
	s.stateMu.Lock()
	s.stopIdleLocked()
	s.stateMu.Unlock()
}

func (s *Session) renewIdle() {
	s.stateMu.Lock()
	s.armIdleLocked()
	s.stateMu.Unlock()
}

// Touch renews the idle timer from outside (a worker heartbeat). It does nothing once the session is closed, and
// while a call is running (the timer is paused then and the call re-arms it when it ends).
func (s *Session) Touch() {
	s.stateMu.Lock()
	if s.idleTimer != nil {
		s.armIdleLocked()
	}
	s.stateMu.Unlock()
}

func (s *Session) armIdleLocked() {
	if s.closed {
		return
	}
	if s.idleTimer != nil {
		s.idleTimer.Stop()
	}
	s.idleGen++
	gen := s.idleGen
	s.idleTimer = time.AfterFunc(s.idle, func() {
		s.expireIdle(gen)
	})
}

func (s *Session) stopIdleLocked() {
	if s.idleTimer != nil {
		s.idleTimer.Stop()
		s.idleTimer = nil
	}
	s.idleGen++
}

func (s *Session) expireIdle(gen uint64) {
	s.stateMu.Lock()
	if s.closed || s.idleGen != gen {
		s.stateMu.Unlock()
		return
	}
	s.stateMu.Unlock()
	_ = s.Close(context.Background())
}
