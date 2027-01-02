package webtv

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Waits of a round. Package variables so that tests can shorten them.
var (
	quietFor       = 500 * time.Millisecond // a recorded press needs this long without a change before it
	quietWithin    = 5 * time.Second        // and gets this long to find it
	calmFor        = 3 * time.Second        // a warm-up press, or the press after one without a response, needs this long
	calmWithin     = 10 * time.Second       // and gets this long to find it
	responseWithin = 2 * time.Second        // no change this long after the key = no response
	readEvery      = 50 * time.Millisecond  // how often the page is asked
	castSettle     = 400 * time.Millisecond // the screencast's first frames are not counted as a change
	traceWithin    = 5 * time.Second        // the browser must finish a trace this fast
)

const (
	traceTail     = 30 * time.Millisecond // the trace is ended this long after the response
	cleanupWithin = 5 * time.Second
	watchMaxNodes = 500
	maxNoResponse = 3
	// The last category holds DrawFrame: without it no press has a response.
	traceCats   = "devtools.timeline,devtools.timeline.frame,disabled-by-default-devtools.timeline,disabled-by-default-devtools.timeline.frame"
	minSlowdown = 1.25
)

//go:embed scripts/watch.js
var watchScript string

//go:embed scripts/keyclock.js
var keyclockScript string

// cpuScript runs args.n rounds of fixed arithmetic and returns the elapsed ms as text (ES5).
const cpuScript = `function (a) { 'use strict'; var t = performance.now(), s = 0, j; for (j = 1; j <= a.n; j++) { s += Math.sqrt(j) * Math.sin(j); } return String(performance.now() - t + (s === Infinity ? 1 : 0)); }`

// RoundOptions is one round: every key in turn, one unrecorded press each first, then Presses recorded ones.
type RoundOptions struct {
	Keys    []string
	Presses int
	// Element returns the handle of the element that must change; nil = the whole page. Called before every press.
	Element func(ctx context.Context) (string, error)
}

// KeyTimes are the presses of one key: the times in ms of the recorded presses that had a response, and how many presses
// had none, the unrecorded first press included. When any key of a round has NoResponse > 0, no time of that round may be
// shown: a late change can belong to another press.
type KeyTimes struct {
	Key        string
	Ms         []float64
	NoResponse int
}

// missingMethod turns a "method not found" reply into UNSUPPORTED_CAPABILITY naming the method (AC 17).
func missingMethod(method string, err error) error {
	if err != nil && IsMethodNotFound(err) {
		return errcode.New(errcode.UnsupportedCapability, "this browser does not support "+method)
	}
	return err
}

// also names a failed clean-up beside the error of the work itself, which keeps its code and outcome. A browser without
// the command of the clean-up has nothing left on.
func also(err, cerr error) error {
	switch {
	case cerr == nil:
		return err
	case err == nil:
		return cerr
	}
	for e, ok := errcode.As(cerr); ok; e, ok = errcode.As(e.Cause) {
		if e.Code == errcode.UnsupportedCapability {
			return err
		}
	}
	left := cerr.Error()
	if e, ok := errcode.As(cerr); ok {
		if left = e.Message; e.Cause != nil {
			left += ": " + e.Cause.Error()
		}
	}
	if strings.Contains(err.Error(), left) {
		return err
	}
	if e, ok := errcode.As(err); ok {
		both := *e
		both.Message += "; also: " + left
		return &both
	}
	return fmt.Errorf("%w; also: %s", err, left)
}

func (d *Driver) rcall(ctx context.Context, method string, params, result any) error {
	return missingMethod(method, d.client.Call(ctx, method, params, result))
}

func cleanupCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), cleanupWithin)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// ---- SlowCPU ----

func (d *Driver) setRate(ctx context.Context, rate int) error {
	return d.rcall(ctx, "Emulation.setCPUThrottlingRate", map[string]any{"rate": rate}, nil)
}

// cpuMedian is the median ms of five runs of n rounds of the fixed work.
func (d *Driver) cpuMedian(ctx context.Context, n int) (float64, error) {
	v := make([]float64, 0, 5)
	for range 5 {
		ms, err := d.cpuWork(ctx, n)
		if err != nil {
			return 0, err
		}
		v = append(v, ms)
	}
	slices.Sort(v)
	return v[2], nil
}

func (d *Driver) cpuWork(ctx context.Context, n int) (float64, error) {
	s, _, err := evalScript(ctx, d.client, cpuScript, map[string]any{"n": n}, true)
	if err != nil {
		return 0, missingMethod("Runtime.evaluate", err)
	}
	ms, perr := strconv.ParseFloat(s, 64)
	if perr != nil || math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
		return 0, errcode.New(errcode.DriverError, "the slowdown check returned no time")
	}
	return ms, nil
}

// SlowCPU slows the page's script rate times and returns the slowdown measured in the page. restore must always be called.
func (d *Driver) SlowCPU(ctx context.Context, rate int) (measured float64, restore func() error, err error) {
	if rate <= 1 {
		return 1, func() error { return nil }, nil
	}
	var mu sync.Mutex
	restored := false
	restore = func() error {
		mu.Lock()
		defer mu.Unlock()
		if restored {
			return nil
		}
		cctx, cancel := cleanupCtx(ctx)
		defer cancel()
		// A browser without the method never slowed the page.
		err := d.client.Call(cctx, "Emulation.setCPUThrottlingRate", map[string]any{"rate": 1}, nil)
		if err != nil && !IsMethodNotFound(err) {
			return err
		}
		restored = true
		return nil
	}
	n := 100000
	for range 12 {
		ms, err := d.cpuWork(ctx, n)
		if err != nil {
			return 0, restore, err
		}
		if ms >= 18 && ms <= 24 {
			break
		}
		f := 5.0
		if ms > 0 {
			f = min(5, 20/ms)
		}
		n = max(1, int(math.Round(float64(n)*f)))
	}
	base, err := d.cpuMedian(ctx, n)
	if err != nil {
		return 0, restore, err
	}
	if err := d.setRate(ctx, rate); err != nil {
		return 0, restore, err
	}
	// Past the first throttling call: every way out restores.
	fail := func(err error) (float64, func() error, error) {
		_ = restore()
		return 0, restore, err
	}
	ratio := func(base, slow float64) float64 {
		if base <= 0 {
			return 0
		}
		return slow / base
	}
	slow, err := d.cpuMedian(ctx, n)
	if err != nil {
		return fail(err)
	}
	measured = ratio(base, slow)
	if measured < minSlowdown {
		if err := d.setRate(ctx, 1); err != nil {
			return fail(err)
		}
		if base, err = d.cpuMedian(ctx, n); err != nil {
			return fail(err)
		}
		if err := d.setRate(ctx, rate); err != nil {
			return fail(err)
		}
		if slow, err = d.cpuMedian(ctx, n); err != nil {
			return fail(err)
		}
		measured = ratio(base, slow)
	}
	if measured < minSlowdown {
		return fail(errcode.New(errcode.UnsupportedCapability,
			fmt.Sprintf("this browser accepts cpuSlowdown %d but does not slow the page (measured %.2fx)", rate, measured)))
	}
	return measured, restore, nil
}

// ---- MeasureRound ----

// scriptState is what scripts/watch.js and scripts/keyclock.js return.
type scriptState struct {
	State       string  `json:"state"`
	Self        bool    `json:"self"`
	Changed     bool    `json:"changed"`
	SinceAnchor float64 `json:"sinceAnchor"`
	Keyed       bool    `json:"keyed"`
	KeyAt       float64 `json:"keyAt"`
	Error       string  `json:"error"`
}

type roundRun struct {
	d     *Driver
	o     RoundOptions
	whole bool

	mu      sync.Mutex // frames, trace buffer
	frames  int
	frameAt time.Time
	events  []traceEvent
	trErr   error
	done    chan struct{} // closed by Tracing.tracingComplete

	tracing bool   // a trace was started and not ended (main goroutine only)
	armed   string // "watch" or "clock": the script to stop
	pressed bool   // the page has, or may have, seen a key
}

func (r *roundRun) frameState() (int, time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.frames, r.frameAt
}

func (r *roundRun) onFrame(params json.RawMessage) {
	var p struct {
		SessionID int `json:"sessionId"`
	}
	if strictjson.Decode(params, &p, protocolJSON) != nil {
		return
	}
	r.mu.Lock()
	r.frames++
	r.frameAt = time.Now()
	r.mu.Unlock()
	go func() { // the reader goroutine must not wait for a reply
		ctx, cancel := cleanupCtx(context.Background())
		defer cancel()
		_ = r.d.client.Call(ctx, "Page.screencastFrameAck", map[string]any{"sessionId": p.SessionID}, nil)
	}()
}

func (r *roundRun) onData(params json.RawMessage) {
	var p struct {
		Value []traceEvent `json:"value"`
	}
	err := strictjson.Decode(params, &p, protocolJSON)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.trErr = errcode.Wrap(errcode.DriverError, "the browser's trace is not readable", err)
		return
	}
	r.events = append(r.events, p.Value...)
}

func (r *roundRun) onComplete(json.RawMessage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done != nil {
		close(r.done)
		r.done = nil
	}
}

// script runs one of the two page scripts and decodes its answer.
func (r *roundRun) script(ctx context.Context, src string, args map[string]any) (scriptState, error) {
	s, _, err := evalScript(ctx, r.d.client, src, args, true)
	if err != nil {
		return scriptState{}, missingMethod("Runtime.evaluate", err)
	}
	var st scriptState
	if err := strictjson.Decode([]byte(s), &st, protocolJSON); err != nil {
		return scriptState{}, errcode.Wrap(errcode.DriverError, "the page script's answer is not readable", err)
	}
	return st, nil
}

func (r *roundRun) watch(ctx context.Context, args map[string]any) (scriptState, error) {
	st, err := r.script(ctx, watchScript, args)
	if err != nil {
		return st, err
	}
	switch {
	case st.Error == "missing":
		return st, errcode.New(errcode.StaleReference, `the element in "in" is no longer on the page`)
	case strings.HasPrefix(st.Error, "blocked:"):
		return st, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf(`a change inside <%s> cannot be tied to one element; leave out "in" or name an element without it`, strings.TrimPrefix(st.Error, "blocked:")))
	case st.Error == "big":
		return st, errcode.New(errcode.PreconditionFailed, fmt.Sprintf(`the element in "in" holds more than %d elements; name a smaller one`, watchMaxNodes))
	case st.Error != "":
		return st, errcode.New(errcode.DriverError, "the element watcher reported an error")
	}
	return st, nil
}

func (r *roundRun) arm(ctx context.Context, handle string) error {
	r.armed = "watch"
	_, err := r.watch(ctx, map[string]any{"op": "arm", "handle": handle, "maxNodes": watchMaxNodes})
	return err
}

func errGone() error {
	return errcode.New(errcode.PreconditionFailed, "the key opened another page; its time cannot be measured")
}

func errReplaced() error {
	return errcode.New(errcode.PreconditionFailed, "the page was replaced while Fahis waited for it to rest; its time cannot be measured")
}

// still waits until nothing has changed for need, from the moment the wait begins, and fails at deadline. It returns the
// number of frames seen (whole page).
func (r *roundRun) still(ctx context.Context, need time.Duration, deadline time.Time, handle string) (int, error) {
	seen, _ := r.frameState() // before the clock starts: a frame between the two is a change
	quietSince := time.Now()
	for {
		now := time.Now()
		if r.whole {
			if n, at := r.frameState(); n != seen {
				seen, quietSince = n, at
			}
		} else {
			st, err := r.watch(ctx, map[string]any{"op": "read"})
			if err != nil {
				return 0, err
			}
			if st.State != "ok" {
				return 0, errReplaced()
			}
			if st.Self {
				if err := r.arm(ctx, handle); err != nil {
					return 0, err
				}
				quietSince = time.Now() // not before: a change while it was being armed is in its new starting point
			}
		}
		if now.Sub(quietSince) >= need {
			return seen, nil
		}
		if !now.Before(deadline) {
			if r.whole {
				return 0, errcode.New(errcode.PreconditionFailed, `the page changes by itself, so a change cannot be tied to the key; name the element that should change with "in"`)
			}
			return 0, errcode.New(errcode.PreconditionFailed, `the element in "in" changes by itself; name one that changes only after the key`)
		}
		if err := sleepCtx(ctx, min(readEvery, time.Until(deadline))); err != nil {
			return 0, err
		}
	}
}

func (r *roundRun) endTrace(ctx context.Context) error {
	r.mu.Lock()
	done := r.done
	r.mu.Unlock()
	if err := r.d.rcall(ctx, "Tracing.end", nil, nil); err != nil {
		return err // perhaps never sent: cleanupPress sends it again
	}
	r.tracing = false
	if done != nil {
		t := time.NewTimer(traceWithin)
		defer t.Stop()
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			return errcode.New(errcode.DriverError, "the browser did not finish its trace")
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.trErr
}

// startTrace starts the trace and the clock of the key, and reports whether the page changed meanwhile.
func (r *roundRun) startTrace(ctx context.Context, stillFrames int) (changed bool, err error) {
	r.mu.Lock()
	r.events, r.trErr, r.done = nil, nil, make(chan struct{})
	r.mu.Unlock()
	r.tracing = true
	if err := r.d.rcall(ctx, "Tracing.start", map[string]any{"transferMode": "ReportEvents", "categories": traceCats}, nil); err != nil {
		r.tracing = errcode.CodeOf(err) != errcode.UnsupportedCapability // any other failure may have started it
		return false, err
	}
	if r.whole {
		r.armed = "clock"
		st, err := r.script(ctx, keyclockScript, map[string]any{"op": "ready"})
		if err != nil {
			return false, err
		}
		if st.State != "ok" {
			return false, errReplaced()
		}
		n, _ := r.frameState()
		return n != stillFrames, nil
	}
	st, err := r.watch(ctx, map[string]any{"op": "ready"})
	if err != nil {
		return false, err
	}
	if st.State != "ok" {
		return false, errReplaced()
	}
	return st.Self, nil
}

// stopScript removes the armed script from the page. It stays armed when that fails, so that cleanupPress tries again.
func (r *roundRun) stopScript(ctx context.Context) error {
	var src string
	switch r.armed {
	case "watch":
		src = watchScript
	case "clock":
		src = keyclockScript
	default:
		return nil
	}
	if _, _, err := evalScript(ctx, r.d.client, src, map[string]any{"op": "stop"}, true); err != nil {
		return err
	}
	r.armed = ""
	return nil
}

// cleanupPress ends a trace and a watcher that a failed or cancelled press left behind. Both are tried; err is the
// error of the press itself.
func (r *roundRun) cleanupPress(ctx context.Context, err error) error {
	cctx, cancel := cleanupCtx(ctx)
	defer cancel()
	if r.tracing {
		err = also(err, r.endTrace(cctx))
	}
	sctx, scancel := cleanupCtx(ctx) // its own time: a trace that never ends uses up the one above
	defer scancel()
	if serr := r.stopScript(sctx); serr != nil {
		err = also(err, errcode.Wrap(errcode.DriverError, "the page script of the measurement could not be stopped", serr))
	}
	return err
}

// press measures one key press. ok is false when the press had no response.
func (r *roundRun) press(ctx context.Context, key string, calm bool) (ms float64, ok bool, err error) {
	defer func() { // an error of the press itself comes first
		if err = r.cleanupPress(ctx, err); err != nil {
			ms, ok = 0, false
		}
	}()
	handle := ""
	if !r.whole { // (a)
		if handle, err = r.o.Element(ctx); err != nil {
			return 0, false, err
		}
		if err = r.arm(ctx, handle); err != nil {
			return 0, false, err
		}
	}
	need, within := quietFor, quietWithin
	if calm {
		need, within = calmFor, calmWithin
	}
	deadline := time.Now().Add(within)
	for { // (b), (c)
		stillFrames, err := r.still(ctx, need, deadline, handle)
		if err != nil {
			return 0, false, err
		}
		changed, err := r.startTrace(ctx, stillFrames)
		if err != nil {
			return 0, false, err
		}
		if !changed {
			break
		}
		if err := r.endTrace(ctx); err != nil {
			return 0, false, err
		}
	}
	before, _ := r.frameState()
	t0 := time.Now() // (d)
	err = r.d.pressKey(ctx, driver.ResolvedAction{Kind: driver.KindPressKey, Key: key})
	r.pressed = r.pressed || err == nil || errcode.CodeOf(err) == errcode.UncertainOutcome // else the page did not see it
	if err != nil {
		return 0, false, missingMethod("Input.dispatchKeyEvent", err)
	}
	var st scriptState // (e)
	responded := false
	for {
		if r.whole {
			n, _ := r.frameState()
			responded = n > before
		} else {
			if st, err = r.watch(ctx, map[string]any{"op": "read"}); err != nil {
				return 0, false, err
			}
			if st.State != "ok" {
				return 0, false, errGone()
			}
			responded = st.Changed
		}
		if responded || time.Since(t0) >= responseWithin {
			break
		}
		if err := sleepCtx(ctx, min(readEvery, responseWithin-time.Since(t0))); err != nil {
			return 0, false, err
		}
	}
	if r.whole {
		if st, err = r.script(ctx, keyclockScript, map[string]any{"op": "read"}); err != nil {
			return 0, false, err
		}
		if st.State != "ok" {
			return 0, false, errGone()
		}
	}
	if !st.Keyed {
		return 0, false, errcode.New(errcode.PreconditionFailed, "the key did not reach the page's own window (a frame has the focus, or the page stops the key first), so its waiting time is not known")
	}
	if err := sleepCtx(ctx, traceTail); err != nil { // (f)
		return 0, false, err
	}
	if err := r.endTrace(ctx); err != nil {
		return 0, false, err
	}
	_ = r.stopScript(ctx) // when it fails, cleanupPress tries again and reports it
	if !responded {       // (g)
		return 0, false, nil
	}
	var since *float64
	if !r.whole {
		v := st.SinceAnchor
		since = &v
	}
	r.mu.Lock()
	events := r.events
	r.mu.Unlock()
	ms, answered, err := pressTime(events, st.KeyAt, since)
	if err != nil {
		return 0, false, err
	}
	if ms > float64(responseWithin)/float64(time.Millisecond) { // the page was asked just after the cutoff
		return 0, false, nil
	}
	return ms, answered, nil
}

// MeasureRound presses every key of o in turn and measures the time of each press. With an error the times are of no use:
// they are nil when the round failed before its first key, and not nil when the page has seen one.
func (d *Driver) MeasureRound(ctx context.Context, o RoundOptions) (times []KeyTimes, err error) {
	if len(o.Keys) == 0 || o.Presses < 1 {
		return nil, errcode.New(errcode.InvalidInput, "a round needs at least one key and one press")
	}
	r := &roundRun{d: d, o: o, whole: o.Element == nil}
	if err := d.rcall(ctx, "Page.enable", nil, nil); err != nil { // never Page.disable: it would drop an initScript
		return nil, err
	}
	defer r.d.client.listen("Tracing.dataCollected", r.onData)()
	defer r.d.client.listen("Tracing.tracingComplete", r.onComplete)()
	if r.whole {
		defer d.client.listen("Page.screencastFrame", r.onFrame)()
		serr := d.rcall(ctx, "Page.startScreencast", map[string]any{"format": "jpeg", "quality": 1, "maxWidth": 64, "maxHeight": 36}, nil)
		if errcode.CodeOf(serr) != errcode.UnsupportedCapability {
			defer func() {
				cctx, cancel := cleanupCtx(ctx)
				defer cancel()
				if cerr := d.rcall(cctx, "Page.stopScreencast", nil, nil); cerr != nil {
					err = also(err, errcode.Wrap(errcode.DriverError, "Page.stopScreencast failed: the screencast may still run", cerr))
				}
			}()
		}
		if serr != nil {
			return nil, serr
		}
		if err := sleepCtx(ctx, castSettle); err != nil {
			return nil, err
		}
	}
	res := make([]KeyTimes, len(o.Keys))
	for i, k := range o.Keys {
		res[i].Key = k
	}
	failed := func(err error) ([]KeyTimes, error) {
		if r.pressed {
			return res, err
		}
		return nil, err
	}
	lastDead := false
	one := func(ki int, record, calm bool) (stop bool, err error) {
		ms, ok, err := r.press(ctx, o.Keys[ki], calm || lastDead)
		if err != nil {
			return false, err
		}
		lastDead = !ok
		switch {
		case !ok:
			res[ki].NoResponse++
			return res[ki].NoResponse >= maxNoResponse, nil
		case record:
			res[ki].Ms = append(res[ki].Ms, ms)
		}
		return false, nil
	}
	for ki := range o.Keys { // the unrecorded first press of each key
		stop, err := one(ki, false, true)
		if err != nil {
			return failed(err)
		}
		if stop {
			return res, nil
		}
	}
	for range o.Presses {
		for ki := range o.Keys {
			stop, err := one(ki, true, false)
			if err != nil {
				return failed(err)
			}
			if stop {
				return res, nil
			}
		}
	}
	return res, nil
}
