package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

type fixedSource struct {
	mu sync.Mutex
	t  Telemetry
}

func (f *fixedSource) Sample(context.Context) Telemetry { f.mu.Lock(); defer f.mu.Unlock(); return f.t }
func (f *fixedSource) set(t Telemetry)                  { f.mu.Lock(); f.t = t; f.mu.Unlock() }

func tele(availMiB int64, cpus int) Telemetry {
	return Telemetry{Known: true, MemTotalMiB: availMiB * 2, MemAvailableMiB: availMiB, LogicalCPUs: cpus, Sources: []string{"fake"}}
}

func ex(n int) Request {
	return Request{Unit: fmt.Sprintf("t%d@x", n), Device: fmt.Sprintf("d%d", n), Kind: KindExistingDevice}
}

type fakeClock struct{ ch chan time.Time }

func (c *fakeClock) Now() time.Time                       { return time.Time{} }
func (c *fakeClock) After(time.Duration) <-chan time.Time { return c.ch }

func TestParseWorkers(t *testing.T) {
	for _, s := range []string{"", "auto"} {
		if w, err := ParseWorkers(s); err != nil || !w.Auto || w.Explicit {
			t.Errorf("%q: %+v %v", s, w, err)
		}
	}
	if w, err := ParseWorkers("3"); err != nil || w.N != 3 || !w.Explicit || w.Auto {
		t.Errorf("3: %+v %v", w, err)
	}
	for _, s := range []string{"0", "65", "x", "-1", "1.5"} {
		_, err := ParseWorkers(s)
		if e, ok := errcode.As(err); !ok || e.Code != errcode.InvalidInput {
			t.Errorf("%q: %v", s, err)
		}
	}
}

func TestReserveSizes(t *testing.T) {
	s, _ := New(context.Background(), Options{Source: &fixedSource{t: tele(8192, 8)}}, []Request{ex(1)})
	if s.reserve(KindExistingDevice) != 256 || s.reserve(KindNewAndroidEmulator) != 2560 || s.reserve(KindNewAppleSimulator) != 2048 {
		t.Error("default reservations differ from SPEC")
	}
}

func TestPlanSlots(t *testing.T) {
	units := []Request{ex(1), ex(2), ex(3), ex(4), ex(5), ex(6), ex(7), ex(8)}
	cases := []struct {
		name  string
		t     Telemetry
		w     Workers
		slots int
		why   string
	}{
		{"memory binds", tele(3072, 16), Workers{Auto: true}, 4, "memory"},
		{"cpu binds", tele(32768, 3), Workers{Auto: true}, 3, "cpu"},
		{"devices bind", tele(32768, 16), Workers{Auto: true}, 8, "device capacity"},
		{"requested binds", tele(32768, 16), Workers{N: 2, Explicit: true}, 2, "requested workers"},
		{"below 3 GiB", tele(3000, 16), Workers{Auto: true}, 1, "below 3 GiB available"},
		{"unknown", Telemetry{Sources: []string{"unavailable"}}, Workers{Auto: true}, 1, "telemetry unavailable"},
		{"no budget still one", tele(2048, 16), Workers{Auto: true}, 1, "minimum one worker"},
	}
	for _, c := range cases {
		s, err := New(context.Background(), Options{Source: &fixedSource{t: c.t}, Workers: c.w}, units)
		if err != nil {
			t.Fatal(err)
		}
		d := s.Summary().Decisions[0]
		if s.Slots() != c.slots || d.Action != "plan" || d.Reason != fmt.Sprintf("slots=%d (%s)", c.slots, c.why) {
			t.Errorf("%s: slots %d, %+v", c.name, s.Slots(), d)
		}
	}
}

func TestExplicitWorkersCapped(t *testing.T) {
	s, _ := New(context.Background(), Options{Source: &fixedSource{t: tele(32768, 16)}, Workers: Workers{N: 8, Explicit: true}}, []Request{ex(1), ex(2)})
	ds := s.Summary().Decisions
	if len(ds) != 2 || ds[1].Action != "capped" || ds[1].Reason != "workers 8 capped to 2 (device capacity)" {
		t.Errorf("%+v", ds)
	}
}

func TestResourceDefaultsFromConfig(t *testing.T) {
	o := Options{Resources: config.Resources{ExistingSessionMiB: 512}, Source: &fixedSource{t: tele(8192, 8)}}.withDefaults()
	if o.Resources.ReserveHostMiB != 2048 || o.Resources.ExistingSessionMiB != 512 {
		t.Errorf("%+v", o.Resources)
	}
}

func TestMinimumProgressAndRelease(t *testing.T) {
	src := &fixedSource{t: tele(3500, 8)} // budget 1452
	reqs := []Request{ex(1), ex(2)}
	s, _ := New(context.Background(), Options{Source: src}, reqs)
	src.set(tele(2100, 8)) // budget 52: below one reservation
	idx, err := s.TryAdmit(context.Background(), reqs)
	if idx != 0 || err != nil {
		t.Fatalf("idx %d err %v", idx, err)
	}
	if d := s.Summary().Decisions; d[len(d)-1].Reason != "admitted with nothing active (memory below reservation)" {
		t.Errorf("%+v", d[len(d)-1])
	}
	if idx, _ := s.TryAdmit(context.Background(), reqs[1:]); idx != -1 {
		t.Errorf("second admitted over the slot limit: %d", idx)
	}
	s.Release(Request{Unit: "nope", Device: "d1"}) // unknown: no-op
	s.Release(reqs[0])
	s.Release(reqs[0]) // twice: no-op
	if s.activeMiB != 0 || len(s.active) != 0 {
		t.Errorf("active %d %d", s.activeMiB, len(s.active))
	}
}

func TestPausedOncePerEpisodeAndNeverCancelsActive(t *testing.T) {
	src := &fixedSource{t: tele(32768, 8)}
	reqs := []Request{ex(1), ex(2)}
	s, _ := New(context.Background(), Options{Source: src, Clock: &fakeClock{ch: make(chan time.Time)}}, reqs)
	unitCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if idx, _ := s.TryAdmit(context.Background(), reqs); idx != 0 {
		t.Fatal("first not admitted")
	}
	src.set(tele(2048+256+100, 8)) // free after first = 100 < 256
	for i := 0; i < 5; i++ {
		if idx, err := s.TryAdmit(context.Background(), reqs[1:]); idx != -1 || err != nil {
			t.Fatalf("poll %d: %d %v", i, idx, err)
		}
		if unitCtx.Err() != nil {
			t.Fatal("active unit cancelled")
		}
	}
	paused := 0
	for _, d := range s.Summary().Decisions {
		if d.Action == "paused" {
			paused++
			if d.Reason != "memory: free 100 MiB < need 256 MiB" {
				t.Errorf("reason %q", d.Reason)
			}
		}
	}
	if paused != 1 {
		t.Errorf("paused decisions = %d, want 1", paused)
	}
}

func TestNextWaitsForPollAndRelease(t *testing.T) {
	src := &fixedSource{t: tele(32768, 8)}
	reqs := []Request{ex(1), ex(2)}
	clk := &fakeClock{ch: make(chan time.Time)}
	s, _ := New(context.Background(), Options{Source: src, Clock: clk, Workers: Workers{N: 1, Explicit: true}}, reqs)
	if idx, err := s.Next(context.Background(), reqs); idx != 0 || err != nil {
		t.Fatal(idx, err)
	}
	done := make(chan int)
	go func() { idx, _ := s.Next(context.Background(), reqs[1:]); done <- idx }()
	clk.ch <- time.Time{} // one poll while blocked
	select {
	case <-done:
		t.Fatal("admitted while the slot was taken")
	case <-time.After(20 * time.Millisecond):
	}
	s.Release(reqs[0])
	if idx := <-done; idx != 0 {
		t.Errorf("idx %d", idx)
	}
}

func TestNextCancelled(t *testing.T) {
	reqs := []Request{ex(1)}
	s, _ := New(context.Background(), Options{Source: &fixedSource{t: tele(32768, 8)}}, reqs)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	before := len(s.Summary().Decisions)
	if idx, err := s.Next(ctx, reqs); idx != -1 || !errors.Is(err, context.Canceled) {
		t.Errorf("%d %v", idx, err)
	}
	if len(s.Summary().Decisions) != before {
		t.Error("a decision was recorded")
	}
}

func TestNewDeviceRules(t *testing.T) {
	n := func(i int, k Kind) Request {
		return Request{Unit: fmt.Sprintf("n%d", i), Device: fmt.Sprintf("v%d", i), Kind: k}
	}
	// unknown telemetry, no explicit capacity: refused
	s, _ := New(context.Background(), Options{Source: &fixedSource{t: Telemetry{Sources: []string{"unavailable"}}}}, []Request{n(1, KindNewAndroidEmulator)})
	if idx, err := s.TryAdmit(context.Background(), []Request{n(1, KindNewAndroidEmulator)}); idx != 0 || err == nil {
		t.Errorf("unknown telemetry: %d %v", idx, err)
	} else if e, _ := errcode.As(err); e.Code != errcode.PrerequisiteMissing {
		t.Errorf("code %v", e.Code)
	}
	// explicit capacity with unknown telemetry: one new device
	s, _ = New(context.Background(), Options{Source: &fixedSource{t: Telemetry{Sources: []string{"unavailable"}}}, Workers: Workers{N: 2, Explicit: true}}, []Request{n(1, KindNewAndroidEmulator)})
	if idx, err := s.TryAdmit(context.Background(), []Request{n(1, KindNewAndroidEmulator)}); idx != 0 || err != nil {
		t.Errorf("explicit capacity: %d %v", idx, err)
	}
	// CPU: 2 CPUs allow one new device at a time
	reqs := []Request{n(1, KindNewAppleSimulator), n(2, KindNewAppleSimulator)}
	s, _ = New(context.Background(), Options{Source: &fixedSource{t: tele(65536, 2)}, Workers: Workers{N: 2, Explicit: true}}, reqs)
	if s.Slots() != 2 {
		t.Fatalf("slots %d", s.Slots())
	}
	if idx, _ := s.TryAdmit(context.Background(), reqs); idx != 0 {
		t.Fatal("first")
	}
	if idx, err := s.TryAdmit(context.Background(), reqs[1:]); idx != -1 || err != nil {
		t.Errorf("cpu cap: %d %v", idx, err)
	}
	if len(s.active) != 1 || s.activeMiB != 2048 {
		t.Errorf("reservation %d", s.activeMiB)
	}
}

func TestConcurrentReservationsNeverOverAdmit(t *testing.T) {
	const budgetFor, total, workers = 3, 50, 16
	src := &fixedSource{t: tele(32768, 64)}
	reqs := make([]Request, total)
	for i := range reqs {
		reqs[i] = ex(i)
	}
	s, err := New(context.Background(), Options{Source: src, Workers: Workers{N: 8, Explicit: true}, Poll: time.Millisecond}, reqs)
	if err != nil {
		t.Fatal(err)
	}
	if s.Slots() != 8 {
		t.Fatalf("slots %d", s.Slots())
	}
	budget := int64(2048 + budgetFor*256)
	src.set(tele(budget, 64)) // after planning, memory fits exactly three sessions
	var active, admitted atomic.Int64
	var wg sync.WaitGroup
	for g := 0; g < workers; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var mine []Request
			for i := g; i < total; i += workers {
				mine = append(mine, reqs[i])
			}
			for len(mine) > 0 {
				idx, err := s.Next(context.Background(), mine)
				if err != nil {
					t.Error(err)
					return
				}
				r := mine[idx]
				mine = append(mine[:idx], mine[idx+1:]...)
				if n := active.Add(1); n > budgetFor {
					t.Errorf("active = %d > %d", n, budgetFor)
				}
				s.mu.Lock()
				if s.activeMiB > 3*256 {
					t.Errorf("activeMiB = %d", s.activeMiB)
				}
				s.mu.Unlock()
				admitted.Add(1)
				time.Sleep(50 * time.Microsecond)
				active.Add(-1)
				s.Release(r)
			}
		}()
	}
	wg.Wait()
	if admitted.Load() != total {
		t.Errorf("admitted %d of %d", admitted.Load(), total)
	}
}

func TestZeroWorkersIsAuto(t *testing.T) {
	s, err := New(context.Background(), Options{Source: &fixedSource{t: tele(8192, 8)}}, []Request{ex(1)})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Summary().Workers; got != "auto" {
		t.Errorf("summary workers = %q, want auto", got)
	}
	if !s.o.Workers.Auto {
		t.Error("s.o.Workers.Auto is false for a zero Workers value")
	}
}
