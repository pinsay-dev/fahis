package target

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// A WebDriverAgent is used only by the holder of the simulator's device lease. The Apple opener takes the lease
// before it acquires WDA, so under the lease any WDA on that UDID that is not ours-and-idle is stale and may be
// stopped. Within one process the pool keeps a WDA running between sessions; the record file tells the next process
// which WDA a process that died without cleaning up left behind.

// wdaRecord is <Home>/apple/wda-<udid>.json: which process runs the simulator's WDA (mode 0600, atomic write).
type wdaRecord struct {
	OwnerPID int    `json:"ownerPid"`
	PGID     int    `json:"pgid"`
	Port     int    `json:"port"`
	UDID     string `json:"udid"`
	Started  string `json:"started"` // RFC 3339 UTC
}

type pooledWDA struct {
	proc WDAProcess // nil while the WDA is being started
	home string
	busy bool
}

type wdaPool struct {
	mu  sync.Mutex
	all map[string]*pooledWDA // by UDID
}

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
// release(true) keeps the WDA running and idle; release(false) stops it. A second release call does nothing.
func (p *wdaPool) acquire(ctx context.Context, home, udid string, start func() (WDAProcess, error),
	healthy func(ctx context.Context, w WDAProcess) bool, reclaim func(ctx context.Context, rec wdaRecord) error,
) (WDAProcess, func(keep bool) error, error) {
	if udid == "" || strings.ContainsAny(udid, `/\`) || udid == "." || udid == ".." {
		return nil, nil, errcode.New(errcode.InvalidInput, "simulator UDID is not valid")
	}
	p.mu.Lock()
	e := p.all[udid]
	if e != nil && e.busy {
		p.mu.Unlock()
		return nil, nil, errcode.New(errcode.ResourceLimit, fmt.Sprintf("WDA for simulator %s is in use", udid))
	}
	if e == nil {
		e = &pooledWDA{home: home}
		p.all[udid] = e
	}
	e.busy = true // also guards the start below against a second acquire on udid
	p.mu.Unlock()

	if e.proc != nil {
		w, pgid := e.proc, pgidOf(e.proc)
		switch {
		case !recordIsOurs(e.home, udid, pgid):
			// Someone else stopped or replaced it: forget it without Stop.
		case healthy(ctx, w):
			return w, p.releaser(udid, e, w), nil
		default:
			_ = w.Stop()
			_ = removeRecordIfOurs(e.home, udid, pgid)
		}
		p.mu.Lock()
		e.proc, e.home = nil, home
		p.mu.Unlock()
	}

	fail := func(err error) (WDAProcess, func(bool) error, error) {
		p.mu.Lock()
		if p.all[udid] == e {
			delete(p.all, udid)
		}
		p.mu.Unlock()
		return nil, nil, err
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

	w, err := start()
	if err != nil {
		return fail(err)
	}
	nrec := wdaRecord{OwnerPID: os.Getpid(), UDID: udid, Started: time.Now().UTC().Format(time.RFC3339)}
	if g, ok := w.(groupInfo); ok {
		nrec.PGID, nrec.Port = g.PGID(), g.Port()
	}
	if err := writeWDARecord(home, nrec); err != nil {
		_ = w.Stop()
		return fail(errcode.Wrap(errcode.DriverError, "write the WDA record", err))
	}
	p.mu.Lock()
	if p.all[udid] != e {
		// ShutdownApple ran while WDA was starting.
		p.mu.Unlock()
		_ = w.Stop()
		_ = removeRecordIfOurs(home, udid, nrec.PGID)
		return nil, nil, errcode.New(errcode.DriverError, "WebDriverAgent was shut down while it started")
	}
	e.proc, e.home = w, home
	p.mu.Unlock()
	return w, p.releaser(udid, e, w), nil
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
		return errors.Join(w.Stop(), removeRecordIfOurs(home, udid, pgidOf(w)))
	}
}

func (p *wdaPool) shutdown() error {
	type running struct {
		udid, home string
		proc       WDAProcess
	}
	var stop []running
	p.mu.Lock()
	for udid, e := range p.all {
		if e.proc != nil {
			stop = append(stop, running{udid, e.home, e.proc})
		}
	}
	p.all = map[string]*pooledWDA{}
	p.mu.Unlock()
	var errs []error
	for _, r := range stop {
		if err := r.proc.Stop(); err != nil {
			errs = append(errs, fmt.Errorf("WDA for simulator %s: %w", r.udid, err))
		}
		if err := removeRecordIfOurs(r.home, r.udid, pgidOf(r.proc)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ShutdownApple stops every WebDriverAgent this process keeps (busy or idle) and removes their records. It is safe
// to call when none runs and more than once; commands call it when they end.
func ShutdownApple() error { return applePool.shutdown() }
