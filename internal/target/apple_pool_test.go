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

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// poolProc is a fake WDAProcess with a Stop counter; pgid > 0 makes it offer PGID and Port like *apple.WDAProcess.
type poolProc struct {
	mu    sync.Mutex
	stops int
}

func (p *poolProc) BaseURL() string { return "http://127.0.0.1:8100" }
func (p *poolProc) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stops++
	return nil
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
		func() (WDAProcess, error) {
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
		func() (WDAProcess, error) { return p, nil },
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

func TestShutdownAppleStopsAllAndRemovesRecords(t *testing.T) {
	h := newPoolHarness(t)
	h.pool = applePool // ShutdownApple works on the process pool
	t.Cleanup(func() { _ = ShutdownApple() })
	const udid2 = "BBBBBBBB-1111-2222-3333-444444444444"
	_, rel1 := mustAcquire(t, h, appleUDID)
	_ = rel1(true) // idle
	_, rel2 := mustAcquire(t, h, udid2)
	// udid2 stays busy
	if err := ShutdownApple(); err != nil {
		t.Fatal(err)
	}
	for i, p := range h.procs {
		if p.stopCount() != 1 {
			t.Fatalf("proc %d stops = %d", i, p.stopCount())
		}
	}
	for _, u := range []string{appleUDID, udid2} {
		if _, err := os.Stat(wdaRecordPath(h.home, u)); !os.IsNotExist(err) {
			t.Fatalf("record for %s still there: %v", u, err)
		}
	}
	if err := ShutdownApple(); err != nil {
		t.Fatal(err)
	}
	if err := rel2(true); err != nil || len(applePool.all) != 0 {
		t.Fatalf("release after shutdown: %v, pool = %v", err, applePool.all)
	}
	if h.procs[1].stopCount() != 1 {
		t.Fatalf("stops after late release = %d", h.procs[1].stopCount())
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
