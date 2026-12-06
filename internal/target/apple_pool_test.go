package target

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

// poolProc is a fake WDAProcess with a Stop counter; pgid > 0 makes it offer PGID and Port like *apple.WDAProcess.
type poolProc struct {
	mu      sync.Mutex
	stops   int
	stopErr error
}

func (p *poolProc) BaseURL() string { return "http://127.0.0.1:8100" }
func (p *poolProc) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stops++
	return p.stopErr
}

func (p *poolProc) failStops(err error) {
	p.mu.Lock()
	p.stopErr = err
	p.mu.Unlock()
}
func (p *poolProc) stopCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stops
}

type groupProc struct {
	poolProc
	pgid, port int
}

func (p *groupProc) PGID() int { return p.pgid }
func (p *groupProc) Port() int { return p.port }

// poolHarness drives one wdaPool with counting start, healthy and reclaim functions.
type poolHarness struct {
	pool       *wdaPool
	home       string
	mu         sync.Mutex
	procs      []*poolProc
	healthy    bool
	reclaimed  []wdaRecord
	reclaimErr error
}

func newPoolHarness(t *testing.T) *poolHarness {
	t.Helper()
	return &poolHarness{pool: &wdaPool{all: map[string]*pooledWDA{}}, home: t.TempDir(), healthy: true}
}

func (h *poolHarness) acquire(udid string) (WDAProcess, func(bool) error, error) {
	return h.pool.acquire(context.Background(), h.home, udid,
		func(func(pgid, port int, leaderStart string)) (WDAProcess, error) {
			p := &poolProc{}
			h.mu.Lock()
			h.procs = append(h.procs, p)
			h.mu.Unlock()
			return p, nil
		},
		func(context.Context, WDAProcess) bool {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.healthy
		},
		func(_ context.Context, rec wdaRecord) error {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.reclaimed = append(h.reclaimed, rec)
			return h.reclaimErr
		})
}

func (h *poolHarness) starts() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.procs)
}

func mustAcquire(t *testing.T, h *poolHarness, udid string) (WDAProcess, func(bool) error) {
	t.Helper()
	w, release, err := h.acquire(udid)
	if err != nil {
		t.Fatal(err)
	}
	return w, release
}

func TestPoolReusesIdleWDA(t *testing.T) {
	h := newPoolHarness(t)
	w1, rel1 := mustAcquire(t, h, appleUDID)
	if err := rel1(true); err != nil {
		t.Fatal(err)
	}
	w2, rel2 := mustAcquire(t, h, appleUDID)
	if err := rel2(true); err != nil {
		t.Fatal(err)
	}
	if w1 != w2 || h.starts() != 1 || h.procs[0].stopCount() != 0 {
		t.Fatalf("same = %v, starts = %d, stops = %d", w1 == w2, h.starts(), h.procs[0].stopCount())
	}
	if len(h.reclaimed) != 0 {
		t.Fatalf("reclaimed = %+v", h.reclaimed)
	}
	info, err := os.Stat(wdaRecordPath(h.home, appleUDID))
	// Windows has no POSIX file modes, so the 0600 check runs everywhere except there.
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("record: %v, %v", info, err)
	}
}

func TestPoolBusyEntryRefused(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	_, _, err := h.acquire(appleUDID)
	wantCode(t, err, errcode.ResourceLimit)
	_ = rel(true)
}

func TestPoolUnhealthyIdleWDAIsRestarted(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	_ = rel(true)
	h.healthy = false
	w, rel2 := mustAcquire(t, h, appleUDID)
	defer rel2(false)
	if h.starts() != 2 || h.procs[0].stopCount() != 1 || w != WDAProcess(h.procs[1]) {
		t.Fatalf("starts = %d, first stops = %d", h.starts(), h.procs[0].stopCount())
	}
	if len(h.reclaimed) != 0 {
		t.Fatalf("own record reclaimed: %+v", h.reclaimed)
	}
	rec, err := readWDARecord(h.home, appleUDID)
	if err != nil || rec.OwnerPID != os.Getpid() {
		t.Fatalf("record = %+v, %v", rec, err)
	}
}

func TestPoolReplacedRecordForgetsWithoutStop(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	_ = rel(true)
	other := wdaRecord{OwnerPID: os.Getpid() + 100000, PGID: 4242, Port: 8105, UDID: appleUDID, Started: "2026-12-04T10:00:00Z"}
	if err := writeWDARecord(h.home, other); err != nil {
		t.Fatal(err)
	}
	_, rel2 := mustAcquire(t, h, appleUDID)
	defer rel2(false)
	if h.starts() != 2 || h.procs[0].stopCount() != 0 {
		t.Fatalf("starts = %d, first stops = %d", h.starts(), h.procs[0].stopCount())
	}
	if len(h.reclaimed) != 1 || h.reclaimed[0] != other {
		t.Fatalf("reclaimed = %+v", h.reclaimed)
	}
	if rec, err := readWDARecord(h.home, appleUDID); err != nil || rec.OwnerPID != os.Getpid() {
		t.Fatalf("record = %+v, %v", rec, err)
	}
}

func TestPoolReclaimsForeignRecord(t *testing.T) {
	h := newPoolHarness(t)
	dead := wdaRecord{OwnerPID: 999999, PGID: 31337, Port: 8101, UDID: appleUDID, Started: "2026-12-04T09:00:00Z"}
	if err := writeWDARecord(h.home, dead); err != nil {
		t.Fatal(err)
	}
	_, rel := mustAcquire(t, h, appleUDID)
	defer rel(false)
	if len(h.reclaimed) != 1 || h.reclaimed[0] != dead {
		t.Fatalf("reclaimed = %+v", h.reclaimed)
	}
	rec, err := readWDARecord(h.home, appleUDID)
	if err != nil || rec.OwnerPID != os.Getpid() || rec.PGID != 0 || rec.UDID != appleUDID || rec.Started == "" {
		t.Fatalf("record = %+v, %v", rec, err)
	}
}

func TestPoolReclaimErrorStopsBeforeStart(t *testing.T) {
	h := newPoolHarness(t)
	h.reclaimErr = errors.New("still alive")
	if err := writeWDARecord(h.home, wdaRecord{OwnerPID: 999999, PGID: 31337, UDID: appleUDID}); err != nil {
		t.Fatal(err)
	}
	_, _, err := h.acquire(appleUDID)
	wantCode(t, err, errcode.DriverError)
	if want := "a WebDriverAgent left by process 999999 could not be stopped"; err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v", err)
	}
	if h.starts() != 0 {
		t.Fatalf("starts = %d", h.starts())
	}
	if len(h.pool.all) != 0 {
		t.Fatalf("pool kept an entry: %v", h.pool.all)
	}
}

func TestPoolReleaseFalseStopsAndRemovesRecord(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	if err := rel(false); err != nil {
		t.Fatal(err)
	}
	if h.procs[0].stopCount() != 1 {
		t.Fatalf("stops = %d", h.procs[0].stopCount())
	}
	if _, err := os.Stat(wdaRecordPath(h.home, appleUDID)); !os.IsNotExist(err) {
		t.Fatalf("record still there: %v", err)
	}
	if len(h.pool.all) != 0 {
		t.Fatalf("entry kept: %v", h.pool.all)
	}
	// double release is a no-op
	if err := rel(false); err != nil || h.procs[0].stopCount() != 1 {
		t.Fatalf("second release: %v, stops = %d", err, h.procs[0].stopCount())
	}
	if err := rel(true); err != nil || len(h.pool.all) != 0 {
		t.Fatalf("third release: %v, pool = %v", err, h.pool.all)
	}
}

func TestPoolDoubleReleaseKeepIsNoOp(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	_ = rel(true)
	_, rel2 := mustAcquire(t, h, appleUDID) // entry is busy again
	if err := rel(false); err != nil {
		t.Fatal(err)
	}
	if h.procs[0].stopCount() != 0 || !h.pool.all[appleUDID].busy {
		t.Fatalf("stale release changed the entry: stops = %d", h.procs[0].stopCount())
	}
	_ = rel2(true)
}

func TestPoolRecordsGroupOfRealProcess(t *testing.T) {
	h := newPoolHarness(t)
	p := &groupProc{pgid: 4321, port: 8111}
	_, rel, err := h.pool.acquire(t.Context(), h.home, appleUDID,
		func(func(pgid, port int, leaderStart string)) (WDAProcess, error) { return p, nil },
		func(context.Context, WDAProcess) bool { return true },
		func(context.Context, wdaRecord) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	rec, err := readWDARecord(h.home, appleUDID)
	if err != nil || rec.PGID != 4321 || rec.Port != 8111 || rec.OwnerPID != os.Getpid() {
		t.Fatalf("record = %+v, %v", rec, err)
	}
	if err := rel(false); err != nil || p.stopCount() != 1 {
		t.Fatalf("release: %v, stops = %d", err, p.stopCount())
	}
	if _, err := os.Stat(wdaRecordPath(h.home, appleUDID)); !os.IsNotExist(err) {
		t.Fatalf("record still there: %v", err)
	}
}

func TestPoolRecordsTheLatestGroupWhenStartRetries(t *testing.T) {
	h := newPoolHarness(t)
	p := &groupProc{pgid: 222, port: 8102}
	_, rel, err := h.pool.acquire(t.Context(), h.home, appleUDID,
		func(started func(pgid, port int, leaderStart string)) (WDAProcess, error) {
			started(111, 8101, "")
			started(222, 8102, "")
			return p, nil
		},
		func(context.Context, WDAProcess) bool { return true },
		func(context.Context, wdaRecord) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	rec, err := readWDARecord(h.home, appleUDID)
	if err != nil || rec.PGID != 222 || rec.Port != 8102 {
		t.Fatalf("record = %+v, %v", rec, err)
	}
	if err := rel(false); err != nil || p.stopCount() != 1 {
		t.Fatalf("release: %v, stops = %d", err, p.stopCount())
	}
	if _, err := os.Stat(wdaRecordPath(h.home, appleUDID)); !os.IsNotExist(err) {
		t.Fatalf("record still there: %v", err)
	}
}

func TestShutdownAppleStopsAllAndRemovesRecords(t *testing.T) {
	h := newPoolHarness(t)
	h.pool = applePool // ShutdownApple works on the process pool
	t.Cleanup(func() { _ = ShutdownApple() })
	const udid2 = "BBBBBBBB-1111-2222-3333-444444444444"
	_, rel1 := mustAcquire(t, h, appleUDID)
	_ = rel1(true) // idle
	_, rel2 := mustAcquire(t, h, udid2)
	// udid2 stays busy: shutdown leaves it to its session's release
	if err := ShutdownApple(); err != nil {
		t.Fatal(err)
	}
	if h.procs[0].stopCount() != 1 || h.procs[1].stopCount() != 0 {
		t.Fatalf("stops = %d, %d; want 1, 0", h.procs[0].stopCount(), h.procs[1].stopCount())
	}
	if _, err := os.Stat(wdaRecordPath(h.home, appleUDID)); !os.IsNotExist(err) {
		t.Fatalf("idle record still there: %v", err)
	}
	if _, err := readWDARecord(h.home, udid2); err != nil {
		t.Fatalf("busy record touched: %v", err)
	}
	if err := ShutdownApple(); err != nil || h.procs[1].stopCount() != 0 {
		t.Fatalf("second shutdown: %v, stops = %d", err, h.procs[1].stopCount())
	}
	if err := rel2(true); err != nil || len(applePool.all) != 0 {
		t.Fatalf("release after shutdown: %v, pool = %v", err, applePool.all)
	}
	if h.procs[1].stopCount() != 1 {
		t.Fatalf("stops after late release = %d", h.procs[1].stopCount())
	}
	if _, err := os.Stat(wdaRecordPath(h.home, udid2)); !os.IsNotExist(err) {
		t.Fatalf("busy record still there after release: %v", err)
	}
	if err := ShutdownApple(); err != nil || h.procs[1].stopCount() != 1 {
		t.Fatalf("third shutdown: %v, stops = %d", err, h.procs[1].stopCount())
	}
}

func TestPoolConcurrentAcquireTwoUDIDs(t *testing.T) {
	h := newPoolHarness(t)
	udids := []string{appleUDID, "BBBBBBBB-1111-2222-3333-444444444444"}
	var wg sync.WaitGroup
	errs := make(chan error, 2*10)
	for _, u := range udids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 10 {
				_, rel, err := h.acquire(u)
				if err != nil {
					errs <- fmt.Errorf("%s #%d: %w", u, i, err)
					return
				}
				if err := rel(true); err != nil {
					errs <- err
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if h.starts() != 2 {
		t.Fatalf("starts = %d, want 2", h.starts())
	}
	if err := h.pool.shutdown(); err != nil {
		t.Fatal(err)
	}
}

// A start that records its group through the hook leaves the record in place while WDA is still starting; after
// the owner dies there (simulated by a record whose ownerPid is dead), the next acquire reclaims exactly that group.
func TestPoolStartHookRecordsWhileStarting(t *testing.T) {
	h := newPoolHarness(t)
	const leader = "Fri Dec 4 10:00:00 2026"
	inStart, unblock := make(chan struct{}), make(chan error)
	type result struct{ err error }
	done := make(chan result, 1)
	go func() {
		_, _, err := h.pool.acquire(t.Context(), h.home, appleUDID,
			func(started func(pgid, port int, leaderStart string)) (WDAProcess, error) {
				started(4242, 8107, leader)
				close(inStart)
				return nil, <-unblock // blocked like a readiness wait
			},
			func(context.Context, WDAProcess) bool { return true },
			func(context.Context, wdaRecord) error { return nil })
		done <- result{err}
	}()
	<-inStart
	rec, err := readWDARecord(h.home, appleUDID)
	if err != nil || rec.OwnerPID != os.Getpid() || rec.PGID != 4242 || rec.Port != 8107 || rec.LeaderStart != leader || rec.Started == "" {
		t.Fatalf("record while starting = %+v, %v", rec, err)
	}
	// The start then fails and its own cleanup could not stop the group: the record stays.
	unblock <- fmt.Errorf("WDA was not ready; and %w: still alive", apple.ErrWDANotStopped)
	if r := <-done; errcode.CodeOf(r.err) != errcode.DriverError {
		t.Fatalf("acquire err = %v", r.err)
	}
	if got, err := readWDARecord(h.home, appleUDID); err != nil || got != rec {
		t.Fatalf("record after a failed stop = %+v, %v; want %+v", got, err, rec)
	}
	if len(h.pool.all) != 0 {
		t.Fatalf("pool kept an entry: %v", h.pool.all)
	}

	// The owner dies: its record is left behind with a dead ownerPid. A new process's acquire reclaims it.
	dead := rec
	dead.OwnerPID = 999999
	if err := writeWDARecord(h.home, dead); err != nil {
		t.Fatal(err)
	}
	h2 := &poolHarness{pool: &wdaPool{all: map[string]*pooledWDA{}}, home: h.home, healthy: true}
	_, rel := mustAcquire(t, h2, appleUDID)
	defer rel(false)
	if len(h2.reclaimed) != 1 || h2.reclaimed[0] != dead {
		t.Fatalf("reclaimed = %+v, want %+v", h2.reclaimed, dead)
	}
}

// A failed start whose group was stopped removes the hook's record; a successful one keeps the hook's record and
// never writes a second one.
func TestPoolStartHookRecordLifecycle(t *testing.T) {
	h := newPoolHarness(t)
	_, _, err := h.pool.acquire(t.Context(), h.home, appleUDID,
		func(started func(pgid, port int, leaderStart string)) (WDAProcess, error) {
			started(4242, 8107, "")
			return nil, errcode.New(errcode.ActionTimeout, "WDA was not ready")
		},
		func(context.Context, WDAProcess) bool { return true },
		func(context.Context, wdaRecord) error { return nil })
	wantCode(t, err, errcode.ActionTimeout)
	if _, err := os.Stat(wdaRecordPath(h.home, appleUDID)); !os.IsNotExist(err) {
		t.Fatalf("record of a stopped failed start still there: %v", err)
	}

	p := &groupProc{pgid: 5555, port: 8199} // differs from what the hook recorded
	var hooked wdaRecord
	_, rel, err := h.pool.acquire(t.Context(), h.home, appleUDID,
		func(started func(pgid, port int, leaderStart string)) (WDAProcess, error) {
			started(5555, 8108, "Fri Dec 4 10:00:00 2026")
			hooked, _ = readWDARecord(h.home, appleUDID)
			return p, nil // a second write would record port 8199
		},
		func(context.Context, WDAProcess) bool { return true },
		func(context.Context, wdaRecord) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if got, err := readWDARecord(h.home, appleUDID); err != nil || got != hooked || got.Port != 8108 {
		t.Fatalf("record = %+v, %v; want the hook's %+v", got, err, hooked)
	}
	if err := rel(false); err != nil {
		t.Fatal(err)
	}
}

var errStillAlive = errors.New("WDA process group 4242 is still alive after SIGKILL")

func TestPoolUnhealthyStopFailureKeepsRecordAndStartsNothing(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	_ = rel(true)
	before, _ := readWDARecord(h.home, appleUDID)
	h.healthy = false
	h.procs[0].failStops(errStillAlive)
	_, _, err := h.acquire(appleUDID)
	wantCode(t, err, errcode.DriverError)
	if want := "the previous WebDriverAgent for simulator " + appleUDID + " could not be stopped"; err == nil || !strings.Contains(err.Error(), want) || !errors.Is(err, errStillAlive) {
		t.Fatalf("err = %v", err)
	}
	if h.starts() != 1 {
		t.Fatalf("starts = %d, a second WDA was started", h.starts())
	}
	if got, err := readWDARecord(h.home, appleUDID); err != nil || got != before {
		t.Fatalf("record = %+v, %v; want %+v", got, err, before)
	}
	if len(h.pool.all) != 0 {
		t.Fatalf("pool kept an entry: %v", h.pool.all)
	}
	// The next acquire goes through the record: reclaim, then start.
	_, rel2 := mustAcquire(t, h, appleUDID)
	defer rel2(false)
	if len(h.reclaimed) != 1 || h.reclaimed[0] != before || h.starts() != 2 {
		t.Fatalf("reclaimed = %+v, starts = %d", h.reclaimed, h.starts())
	}
}

func TestPoolReleaseStopFailureKeepsRecord(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	before, _ := readWDARecord(h.home, appleUDID)
	h.procs[0].failStops(errStillAlive)
	if err := rel(false); !errors.Is(err, errStillAlive) {
		t.Fatalf("release err = %v", err)
	}
	if got, err := readWDARecord(h.home, appleUDID); err != nil || got != before {
		t.Fatalf("record = %+v, %v; want %+v", got, err, before)
	}
	if len(h.pool.all) != 0 {
		t.Fatalf("pool kept an entry: %v", h.pool.all)
	}
}

func TestPoolShutdownStopFailureKeepsRecords(t *testing.T) {
	h := newPoolHarness(t)
	_, rel1 := mustAcquire(t, h, appleUDID)
	_ = rel1(true) // idle: stopped under the lease
	rec, _ := readWDARecord(h.home, appleUDID)
	h.procs[0].failStops(errStillAlive)
	err := h.pool.shutdown()
	if !errors.Is(err, errStillAlive) || !strings.Contains(err.Error(), appleUDID) {
		t.Fatalf("shutdown err = %v", err)
	}
	if h.procs[0].stopCount() != 1 {
		t.Fatalf("stops = %d", h.procs[0].stopCount())
	}
	if got, err := readWDARecord(h.home, appleUDID); err != nil || got != rec {
		t.Fatalf("record = %+v, %v", got, err)
	}
	if len(h.pool.all) != 0 {
		t.Fatalf("pool kept entries: %v", h.pool.all)
	}
	leaseFreeAt(t, h.home, appleUDID) // shutdown released the lease it took
}

// (a) A busy WDA is left to its session: shutdown neither stops it nor touches its record, and marks it retiring.
// The session's release(true) then stops it once and removes the record; the pool ends empty.
func TestPoolShutdownLeavesBusyWDAToItsSession(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	rec, _ := readWDARecord(h.home, appleUDID)
	if err := h.pool.shutdown(); err != nil {
		t.Fatal(err)
	}
	if h.procs[0].stopCount() != 0 {
		t.Fatalf("stops = %d, want 0", h.procs[0].stopCount())
	}
	if got, err := readWDARecord(h.home, appleUDID); err != nil || got != rec {
		t.Fatalf("record = %+v, %v; want %+v", got, err, rec)
	}
	if e := h.pool.all[appleUDID]; e == nil || !e.retiring || !e.busy {
		t.Fatalf("entry = %+v, want busy and retiring", e)
	}
	if err := rel(true); err != nil {
		t.Fatal(err)
	}
	if h.procs[0].stopCount() != 1 {
		t.Fatalf("stops after release = %d, want 1", h.procs[0].stopCount())
	}
	if _, err := os.Stat(wdaRecordPath(h.home, appleUDID)); !os.IsNotExist(err) {
		t.Fatalf("record still there: %v", err)
	}
	if len(h.pool.all) != 0 {
		t.Fatalf("pool = %v", h.pool.all)
	}
	if err := h.pool.shutdown(); err != nil || h.procs[0].stopCount() != 1 {
		t.Fatalf("second shutdown: %v, stops = %d", err, h.procs[0].stopCount())
	}
	if err := rel(true); err != nil || h.procs[0].stopCount() != 1 {
		t.Fatalf("second release: %v, stops = %d", err, h.procs[0].stopCount())
	}
}

// (b) The retiring WDA's Stop fails on release: the record stays for the next acquire to reclaim and the error is
// returned.
func TestPoolRetiringReleaseStopFailureKeepsRecord(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	rec, _ := readWDARecord(h.home, appleUDID)
	if err := h.pool.shutdown(); err != nil {
		t.Fatal(err)
	}
	h.procs[0].failStops(errStillAlive)
	err := rel(true)
	if !errors.Is(err, errStillAlive) || !strings.Contains(err.Error(), appleUDID) {
		t.Fatalf("release err = %v", err)
	}
	if got, err := readWDARecord(h.home, appleUDID); err != nil || got != rec {
		t.Fatalf("record = %+v, %v; want %+v", got, err, rec)
	}
	if len(h.pool.all) != 0 {
		t.Fatalf("pool = %v", h.pool.all)
	}
	_, rel2 := mustAcquire(t, h, appleUDID)
	defer rel2(false)
	if len(h.reclaimed) != 1 || h.reclaimed[0] != rec {
		t.Fatalf("reclaimed = %+v, want %+v", h.reclaimed, rec)
	}
}

// (d) While a WDA is retiring, acquire refuses its UDID.
func TestPoolAcquireRetiringRefused(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	defer rel(true)
	if err := h.pool.shutdown(); err != nil {
		t.Fatal(err)
	}
	_, _, err := h.acquire(appleUDID)
	wantCode(t, err, errcode.DriverError)
	if want := "WebDriverAgent for simulator " + appleUDID + " is shutting down"; err == nil || err.Error() != errcode.New(errcode.DriverError, want).Error() {
		t.Fatalf("err = %v", err)
	}
	if h.starts() != 1 {
		t.Fatalf("starts = %d", h.starts())
	}
}

// hookProc is a poolProc whose Stop first runs onStop (a barrier).
type hookProc struct {
	poolProc
	onStop func()
}

func (p *hookProc) Stop() error {
	if p.onStop != nil {
		p.onStop()
	}
	return p.poolProc.Stop()
}

// (c) The review's scenario: session A (holding the device lease) closes while shutdown runs; after A releases the
// lease, process B takes it and writes its record. Whatever order shutdown and release(true) take, this process never
// removes B's record.
func TestPoolShutdownRacingReleaseNeverRemovesSuccessorRecord(t *testing.T) {
	successor := wdaRecord{OwnerPID: 999999, PGID: 777, Port: 8110, UDID: appleUDID, Started: "2026-12-04T11:00:00Z"}
	leases := func(home string) session.LeaseStore { return session.LeaseStore{Dir: session.LeaseDir(home)} }
	// takeLease waits for the lease like a second process would (shutdown may hold it for a moment).
	takeLease := func(t *testing.T, home, holder string) *session.Lease {
		t.Helper()
		// Waits for the lease like a second process would; the deadline is only a hang guard.
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			if l, err := leases(home).Acquire(appleUDID, holder); err == nil {
				return l
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("lease for %s never came free", holder)
		return nil
	}

	// Deterministic: shutdown marks the busy entry retiring; A's release stops it (blocked inside Stop while a
	// second shutdown runs), removes A's record, then A releases the lease and B writes its record.
	t.Run("barrier", func(t *testing.T) {
		h := newPoolHarness(t)
		inStop, resume := make(chan struct{}), make(chan struct{})
		p := &hookProc{onStop: func() { close(inStop); <-resume }}
		la := takeLease(t, h.home, "sess_A")
		_, rel, err := h.pool.acquire(t.Context(), h.home, appleUDID,
			func(func(pgid, port int, leaderStart string)) (WDAProcess, error) { return p, nil },
			func(context.Context, WDAProcess) bool { return true },
			func(context.Context, wdaRecord) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		if err := h.pool.shutdown(); err != nil {
			t.Fatal(err)
		}
		released := make(chan error, 1)
		go func() { released <- rel(true) }()
		<-inStop
		// Mid-stop: the entry is still retiring, so a second shutdown and an acquire leave it alone.
		if err := h.pool.shutdown(); err != nil {
			t.Fatal(err)
		}
		if _, _, err := h.acquire(appleUDID); err == nil || !strings.Contains(err.Error(), "is shutting down") {
			t.Fatalf("acquire during retirement: %v", err)
		}
		close(resume)
		if err := <-released; err != nil {
			t.Fatal(err)
		}
		if err := la.Release(); err != nil {
			t.Fatal(err)
		}
		lb := takeLease(t, h.home, "sess_B")
		defer lb.Release()
		if err := writeWDARecord(h.home, successor); err != nil {
			t.Fatal(err)
		}
		if err := h.pool.shutdown(); err != nil {
			t.Fatal(err)
		}
		if got, err := readWDARecord(h.home, appleUDID); err != nil || got != successor {
			t.Fatalf("record = %+v, %v; want the successor's", got, err)
		}
		if p.stopCount() != 1 || len(h.pool.all) != 0 || h.starts() != 0 {
			t.Fatalf("stops = %d, pool = %v, starts = %d", p.stopCount(), h.pool.all, h.starts())
		}
	})

	// Racing: shutdown and A's close start together from a barrier, in many rounds; B writes its record as soon as it
	// gets the lease, while shutdown may still be running.
	t.Run("race", func(t *testing.T) {
		for round := range 50 {
			h := newPoolHarness(t)
			p := &hookProc{}
			la := takeLease(t, h.home, "sess_A")
			_, rel, err := h.pool.acquire(t.Context(), h.home, appleUDID,
				func(func(pgid, port int, leaderStart string)) (WDAProcess, error) { return p, nil },
				func(context.Context, WDAProcess) bool { return true },
				func(context.Context, wdaRecord) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			gate := make(chan struct{})
			shut := make(chan error, 1)
			go func() { <-gate; shut <- h.pool.shutdown() }()
			closed := make(chan error, 1)
			go func() {
				<-gate
				err := rel(true) // session close: release WDA, then the lease
				closed <- errors.Join(err, la.Release())
			}()
			close(gate)
			if err := <-closed; err != nil {
				t.Fatalf("round %d: close: %v", round, err)
			}
			lb := takeLease(t, h.home, "sess_B")
			if err := writeWDARecord(h.home, successor); err != nil {
				t.Fatal(err)
			}
			if err := <-shut; err != nil {
				t.Fatalf("round %d: shutdown: %v", round, err)
			}
			if err := h.pool.shutdown(); err != nil {
				t.Fatalf("round %d: second shutdown: %v", round, err)
			}
			if got, err := readWDARecord(h.home, appleUDID); err != nil || got != successor {
				t.Fatalf("round %d: record = %+v, %v; want the successor's", round, got, err)
			}
			if p.stopCount() > 1 || len(h.pool.all) != 0 {
				t.Fatalf("round %d: stops = %d, pool = %v", round, p.stopCount(), h.pool.all)
			}
			_ = lb.Release()
		}
	})
}

// Shutdown runs while WDA is starting: the starting acquire (which holds the lease) stops it and removes its record.
func TestPoolShutdownDuringStart(t *testing.T) {
	h := newPoolHarness(t)
	p := &poolProc{}
	inStart, resume := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, _, err := h.pool.acquire(t.Context(), h.home, appleUDID,
			func(started func(pgid, port int, leaderStart string)) (WDAProcess, error) {
				started(0, 8100, "")
				close(inStart)
				<-resume
				return p, nil
			},
			func(context.Context, WDAProcess) bool { return true },
			func(context.Context, wdaRecord) error { return nil })
		done <- err
	}()
	<-inStart
	if err := h.pool.shutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := readWDARecord(h.home, appleUDID); err != nil {
		t.Fatalf("shutdown touched the starting record: %v", err)
	}
	close(resume)
	err := <-done
	if err == nil || !strings.Contains(err.Error(), "WebDriverAgent was shut down while it started") {
		t.Fatalf("err = %v", err)
	}
	if p.stopCount() != 1 || len(h.pool.all) != 0 {
		t.Fatalf("stops = %d, pool = %v", p.stopCount(), h.pool.all)
	}
	if _, err := os.Stat(wdaRecordPath(h.home, appleUDID)); !os.IsNotExist(err) {
		t.Fatalf("record still there: %v", err)
	}
}

func leaseFreeAt(t *testing.T, home, udid string) {
	t.Helper()
	l, err := session.LeaseStore{Dir: session.LeaseDir(home)}.Acquire(udid, "check")
	if err != nil {
		t.Fatalf("lease not free: %v", err)
	}
	_ = l.Release()
}

// Another process holds the simulator's lease (it reclaimed or will reclaim the idle WDA): shutdown forgets the
// entry without Stop and leaves the record alone.
func TestPoolShutdownLeavesIdleWDAToLeaseHolder(t *testing.T) {
	h := newPoolHarness(t)
	_, rel := mustAcquire(t, h, appleUDID)
	_ = rel(true)
	successor := wdaRecord{OwnerPID: 999999, PGID: 777, Port: 8110, UDID: appleUDID, Started: "2026-12-04T11:00:00Z"}
	if err := writeWDARecord(h.home, successor); err != nil {
		t.Fatal(err)
	}
	foreign, err := session.LeaseStore{Dir: session.LeaseDir(h.home)}.Acquire(appleUDID, "sess_successor")
	if err != nil {
		t.Fatal(err)
	}
	defer foreign.Release()
	if err := h.pool.shutdown(); err != nil {
		t.Fatal(err)
	}
	if h.procs[0].stopCount() != 0 {
		t.Fatalf("stops = %d, want 0", h.procs[0].stopCount())
	}
	if got, err := readWDARecord(h.home, appleUDID); err != nil || got != successor {
		t.Fatalf("record = %+v, %v; want the successor's", got, err)
	}
	if len(h.pool.all) != 0 || !foreign.Held() {
		t.Fatalf("pool = %v, foreign lease held = %v", h.pool.all, foreign.Held())
	}
}

// Shutdown runs while acquire's health probe of an idle WDA is in flight: the probing acquire (which holds the
// lease) must not hand out the WDA, and stops it itself; shutdown does not.
func TestPoolShutdownDuringHealthProbe(t *testing.T) {
	h := newPoolHarness(t)
	var p *poolProc
	start := func(func(pgid, port int, leaderStart string)) (WDAProcess, error) {
		p = &poolProc{}
		return p, nil
	}
	reclaim := func(context.Context, wdaRecord) error { return nil }
	_, rel, err := h.pool.acquire(t.Context(), h.home, appleUDID, start,
		func(context.Context, WDAProcess) bool { return true }, reclaim)
	if err != nil {
		t.Fatal(err)
	}
	_ = rel(true)

	inProbe, resume := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, _, err := h.pool.acquire(t.Context(), h.home, appleUDID, start,
			func(context.Context, WDAProcess) bool {
				close(inProbe)
				<-resume
				return true
			}, reclaim)
		done <- err
	}()
	<-inProbe
	// The probing acquire marked the entry busy, so shutdown only marks it retiring.
	if err := h.pool.shutdown(); err != nil {
		t.Fatal(err)
	}
	if p.stopCount() != 0 {
		t.Fatalf("shutdown stopped a busy WDA: stops = %d", p.stopCount())
	}
	close(resume)
	err = <-done
	wantCode(t, err, errcode.DriverError)
	if err == nil || !strings.Contains(err.Error(), "WebDriverAgent was shut down while it was checked") {
		t.Fatalf("err = %v", err)
	}
	if p.stopCount() != 1 {
		t.Fatalf("stops = %d, want 1 (the probing acquire only)", p.stopCount())
	}
	if _, err := os.Stat(wdaRecordPath(h.home, appleUDID)); !os.IsNotExist(err) {
		t.Fatalf("record still there: %v", err)
	}
	if len(h.pool.all) != 0 {
		t.Fatalf("pool = %v", h.pool.all)
	}
}
