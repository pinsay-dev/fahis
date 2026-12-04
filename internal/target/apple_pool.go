package target

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

// A WebDriverAgent is used only by the holder of the simulator's device lease. The Apple opener takes the lease
// before it acquires WDA, so under the lease any WDA on that UDID that is not ours-and-idle is stale and may be
// stopped. Within one process the pool keeps a WDA running between sessions; the record file tells the next process
// which WDA a process that died without cleaning up left behind. The record is written as soon as the process
// exists (before WDA is ready) and removed only once the process is known to be stopped: a failed stop keeps it, so
// the next acquire reclaims the group instead of starting a second WDA beside it.

// wdaRecord is <Home>/apple/wda-<udid>.json: which process runs the simulator's WDA (mode 0600, atomic write).
type wdaRecord struct {
	OwnerPID int    `json:"ownerPid"`
	PGID     int    `json:"pgid"`
	Port     int    `json:"port"`
	UDID     string `json:"udid"`
	Started  string `json:"started"` // RFC 3339 UTC
	// LeaderStart is the group leader's start time as ps prints it (apple.ProcessStart); empty when unknown.
	LeaderStart string `json:"leaderStart"`
}

type pooledWDA struct {
	proc WDAProcess // nil while the WDA is being started
	home string
	busy bool
	// retiring: ShutdownApple ran while the entry was busy. The session that holds it stops the WDA when it
	// releases it (whatever keep says), still under its device lease; until then acquire refuses the UDID.
	retiring bool
	gen      uint64 // from wdaPool.gen when the entry was created
}

type wdaPool struct {
	mu  sync.Mutex
	all map[string]*pooledWDA // by UDID
	gen uint64
}

// wdaStartFunc starts a WDA. When it can, it calls started with the new process group (and its port and leader
// start time) as soon as the process exists, before the readiness wait, so the pool records it at once.
type wdaStartFunc func(started func(pgid, port int, leaderStart string)) (WDAProcess, error)

var applePool = &wdaPool{all: map[string]*pooledWDA{}}

// groupInfo is what *apple.WDAProcess offers beyond WDAProcess; test fakes may not implement it.
type groupInfo interface {
	PGID() int
	Port() int
}

func pgidOf(w WDAProcess) int {
	if g, ok := w.(groupInfo); ok {
		return g.PGID()
	}
	return 0
}

func wdaRecordPath(home, udid string) string {
	return filepath.Join(home, "apple", "wda-"+udid+".json")
}

func readWDARecord(home, udid string) (wdaRecord, error) {
	var rec wdaRecord
	b, err := os.ReadFile(wdaRecordPath(home, udid))
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return rec, err
	}
	return rec, nil
}

// writeWDARecord writes rec atomically with mode 0600 in a 0700 directory.
func writeWDARecord(home string, rec wdaRecord) error {
	dir := filepath.Join(home, "apple")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".wda-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, wdaRecordPath(home, rec.UDID)); err != nil {
		return err
	}
	ok = true
	return nil
}

// recordIsOurs reports whether the record for udid names this process and pgid.
func recordIsOurs(home, udid string, pgid int) bool {
	rec, err := readWDARecord(home, udid)
	return err == nil && rec.OwnerPID == os.Getpid() && rec.PGID == pgid
}

func removeRecordIfOurs(home, udid string, pgid int) error {
	if !recordIsOurs(home, udid, pgid) {
		return nil
	}
	if err := os.Remove(wdaRecordPath(home, udid)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errcode.Wrap(errcode.DriverError, "remove the WDA record", err)
	}
	return nil
}

// acquire returns a ready WDA for udid and its release. An idle WDA of this process is reused when its record still
// names this process and it answers /status; otherwise a WDA another process left is reclaimed and start runs.
// release(true) keeps the WDA running and idle; release(false) stops it. A second release call does nothing. A WDA
// that cannot be stopped keeps its record and no entry, and acquire never starts a second WDA beside it.
func (p *wdaPool) acquire(ctx context.Context, home, udid string, start wdaStartFunc,
	healthy func(ctx context.Context, w WDAProcess) bool, reclaim func(ctx context.Context, rec wdaRecord) error,
) (WDAProcess, func(keep bool) error, error) {
	if udid == "" || strings.ContainsAny(udid, `/\`) || udid == "." || udid == ".." {
		return nil, nil, errcode.New(errcode.InvalidInput, "simulator UDID is not valid")
	}
	p.mu.Lock()
	e := p.all[udid]
	if e != nil && e.retiring {
		p.mu.Unlock()
		return nil, nil, errcode.New(errcode.DriverError, fmt.Sprintf("WebDriverAgent for simulator %s is shutting down", udid))
	}
	if e != nil && e.busy {
		p.mu.Unlock()
		return nil, nil, errcode.New(errcode.ResourceLimit, fmt.Sprintf("WDA for simulator %s is in use", udid))
	}
	if e == nil {
		p.gen++
		e = &pooledWDA{home: home, gen: p.gen}
		p.all[udid] = e
	}
	e.busy = true // also guards the start below against a second acquire on udid
	gen := e.gen
	p.mu.Unlock()

	fail := func(err error) (WDAProcess, func(bool) error, error) {
		p.mu.Lock()
		if p.all[udid] == e {
			delete(p.all, udid)
		}
		p.mu.Unlock()
		return nil, nil, err
	}

	if e.proc != nil {
		w, pgid := e.proc, pgidOf(e.proc)
		switch {
		case !recordIsOurs(e.home, udid, pgid):
			// Someone else stopped or replaced it: forget it without Stop.
		case healthy(ctx, w):
			p.mu.Lock()
			retiring := p.all[udid] == e && e.retiring
			retired := p.all[udid] != e || e.gen != gen || e.proc != w
			home := e.home
			p.mu.Unlock()
			if retiring {
				// ShutdownApple ran during the probe and left the WDA to us: we hold the device lease, so stop it.
				serr := p.retire(udid, e, home, w)
				return nil, nil, errors.Join(errcode.New(errcode.DriverError, "WebDriverAgent was shut down while it was checked"), serr)
			}
			if retired {
				return nil, nil, errcode.New(errcode.DriverError, "WebDriverAgent was shut down while it was checked")
			}
			return w, p.releaser(udid, e, w), nil
		default:
			if err := w.Stop(); err != nil {
				// The record stays so the next acquire can reclaim the group.
				return fail(errcode.Wrap(errcode.DriverError, fmt.Sprintf("the previous WebDriverAgent for simulator %s could not be stopped", udid), err))
			}
			if err := removeRecordIfOurs(e.home, udid, pgid); err != nil {
				return fail(err)
			}
		}
		p.mu.Lock()
		e.proc, e.home = nil, home
		retiring := e.retiring
		p.mu.Unlock()
		if retiring {
			// Nothing of ours runs any more; ShutdownApple ran meanwhile, so start nothing.
			return fail(errcode.New(errcode.DriverError, fmt.Sprintf("WebDriverAgent for simulator %s is shutting down", udid)))
		}
	}

	path := wdaRecordPath(home, udid)
	rec, err := readWDARecord(home, udid)
	switch {
	case err == nil:
		// No WDA of ours runs for udid, so whatever the record names is stale under the lease.
		if err := reclaim(ctx, rec); err != nil {
			return fail(errcode.Wrap(errcode.DriverError, fmt.Sprintf("a WebDriverAgent left by process %d could not be stopped", rec.OwnerPID), err))
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fail(errcode.Wrap(errcode.DriverError, "remove the WDA record", err))
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		// An unreadable or corrupt record names nothing we could check: drop it.
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fail(errcode.Wrap(errcode.DriverError, "remove the WDA record", err))
		}
	}

	var (
		recorded bool
		nrec     wdaRecord
		recErr   error
	)
	// started writes the record as soon as each process exists. When the opener retries on another port it runs
	// again for the new group (the previous one was stopped), so the record always names the latest group.
	started := func(pgid, port int, leaderStart string) {
		if recErr != nil || (recorded && nrec.PGID == pgid) {
			return
		}
		nrec = wdaRecord{OwnerPID: os.Getpid(), PGID: pgid, Port: port, UDID: udid,
			Started: time.Now().UTC().Format(time.RFC3339), LeaderStart: leaderStart}
		if recErr = writeWDARecord(home, nrec); recErr == nil {
			recorded = true
		}
	}
	w, err := start(started)
	if err != nil {
		// StartWDA stopped the group on its way out; when that stop failed the group may live on: keep its record.
		if recorded && !errors.Is(err, apple.ErrWDANotStopped) {
			if rerr := removeRecordIfOurs(home, udid, nrec.PGID); rerr != nil {
				err = errors.Join(err, rerr)
			}
		}
		return fail(err)
	}
	if recErr != nil {
		return fail(errors.Join(errcode.Wrap(errcode.DriverError, "write the WDA record", recErr), w.Stop()))
	}
	if !recorded {
		nrec = wdaRecord{OwnerPID: os.Getpid(), UDID: udid, Started: time.Now().UTC().Format(time.RFC3339)}
		if g, ok := w.(groupInfo); ok {
			nrec.PGID, nrec.Port = g.PGID(), g.Port()
		}
		if err := writeWDARecord(home, nrec); err != nil {
			return fail(errors.Join(errcode.Wrap(errcode.DriverError, "write the WDA record", err), w.Stop()))
		}
	}
	p.mu.Lock()
	if p.all[udid] != e || e.retiring {
		// ShutdownApple ran while WDA was starting; we still hold the device lease, so stop it here.
		p.mu.Unlock()
		serr := p.retire(udid, e, home, w)
		return nil, nil, errors.Join(errcode.New(errcode.DriverError, "WebDriverAgent was shut down while it started"), serr)
	}
	e.proc, e.home = w, home
	p.mu.Unlock()
	return w, p.releaser(udid, e, w), nil
}

// stopAndForget stops w and then removes its record if it is still ours. When Stop fails the record stays (the
// group may still run) and the stop error is returned.
func stopAndForget(home, udid string, w WDAProcess) error {
	if err := w.Stop(); err != nil {
		return err
	}
	return removeRecordIfOurs(home, udid, pgidOf(w))
}

func (p *wdaPool) releaser(udid string, e *pooledWDA, w WDAProcess) func(keep bool) error {
	var mu sync.Mutex
	done := false
	return func(keep bool) error {
		mu.Lock()
		defer mu.Unlock()
		if done {
			return nil
		}
		done = true
		p.mu.Lock()
		mine := p.all[udid] == e && e.proc == w
		if mine && e.retiring {
			// ShutdownApple left this WDA to its session: stop it whatever keep says. The session calls release
			// before it releases the device lease, so the record check and removal run under the lease.
			home := e.home
			p.mu.Unlock()
			return p.retire(udid, e, home, w)
		}
		if keep {
			if mine {
				e.busy = false
			}
			p.mu.Unlock()
			return nil
		}
		home := e.home
		if mine {
			delete(p.all, udid)
		}
		p.mu.Unlock()
		return stopAndForget(home, udid, w)
	}
}

// retire stops w of the retiring (or retired) entry e and removes its record (kept when Stop fails), then deletes
// e. Its caller holds the simulator's device lease.
func (p *wdaPool) retire(udid string, e *pooledWDA, home string, w WDAProcess) error {
	err := stopAndForget(home, udid, w)
	p.mu.Lock()
	if p.all[udid] == e {
		delete(p.all, udid)
	}
	p.mu.Unlock()
	if err != nil {
		return fmt.Errorf("WDA for simulator %s: %w", udid, err)
	}
	return nil
}

// shutdown stops what this process keeps. A busy entry belongs to a session of ours that holds the device lease:
// shutdown neither stops it nor touches its record, it only marks it retiring, and that session's release stops
// it before the lease goes. An idle one is removed and stopped only under the device lease: when another process
// holds the lease it has reclaimed (or will reclaim) the WDA, so the entry is forgotten without Stop and its record
// is left alone.
func (p *wdaPool) shutdown() error {
	type idle struct {
		udid, home string
		proc       WDAProcess
	}
	var stop []idle
	p.mu.Lock()
	for udid, e := range p.all {
		if e.busy {
			e.retiring = true
			continue
		}
		delete(p.all, udid)
		if e.proc != nil {
			stop = append(stop, idle{udid, e.home, e.proc})
		}
	}
	p.mu.Unlock()
	var errs []error
	for _, r := range stop {
		lease, err := session.LeaseStore{Dir: session.LeaseDir(r.home)}.Acquire(r.udid, "shutdown-"+strconv.Itoa(os.Getpid()))
		if err != nil {
			continue // another process holds the simulator
		}
		if recordIsOurs(r.home, r.udid, pgidOf(r.proc)) {
			if err := stopAndForget(r.home, r.udid, r.proc); err != nil {
				errs = append(errs, fmt.Errorf("WDA for simulator %s: %w", r.udid, err))
			}
		}
		if err := lease.Release(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ShutdownApple stops the idle WebDriverAgents this process keeps and removes their records, under each simulator's
// device lease (an idle WDA whose lease another process holds is left to it). A busy WDA (a session of this process
// still holds its device lease) is not stopped here and its record is not touched: it is marked retiring, and the
// session stops it and removes its record when it closes, before it releases the lease; acquire refuses the UDID
// meanwhile. If the process exits before that session closes, the record lets the next process reclaim the WDA.
// It is safe to call when none runs and more than once; commands call it when they end.
func ShutdownApple() error { return applePool.shutdown() }
