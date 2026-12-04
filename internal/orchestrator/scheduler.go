package orchestrator

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Kind of capacity a unit needs.
type Kind string

const (
	KindExistingDevice     Kind = "existing_device" // session on an already-running device or emulator
	KindNewAndroidEmulator Kind = "new_android_emulator"
	KindNewAppleSimulator  Kind = "new_apple_simulator"
)

// Request is one unit asking for admission.
type Request struct {
	Unit   string // "<test path>@<target>", for decisions
	Device string // device key, held exclusively while active
	Kind   Kind
}

// Workers is the parsed --workers / resources.workers value.
type Workers struct {
	Auto     bool
	N        int  // 1..64 when !Auto
	Explicit bool // a number was given (flag or config)
}

// ParseWorkers parses "auto" (or empty) and 1..64.
func ParseWorkers(s string) (Workers, error) {
	if s == "" || s == "auto" {
		return Workers{Auto: true}, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > 64 {
		return Workers{}, errcode.New(errcode.InvalidInput, "workers must be auto or 1..64")
	}
	return Workers{N: n, Explicit: true}, nil
}

// Clock is the time source (same shape as internal/assertion's).
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time                         { return time.Now() }
func (systemClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// SystemClock is the real clock.
var SystemClock Clock = systemClock{}

// Options configures a Scheduler.
type Options struct {
	Resources config.Resources // zero fields -> SPEC defaults 2048/2560/2048/256
	Workers   Workers
	Source    Source        // nil -> SystemTelemetry{}
	Clock     Clock         // nil -> SystemClock
	Poll      time.Duration // re-sample interval while paused; 0 -> 500 ms
}

// Decision is one recorded scheduling decision (SPEC §15).
type Decision struct {
	Seq        int      `json:"seq"`
	Unit       string   `json:"unit,omitempty"`
	Action     string   `json:"action"` // plan | capped | admitted | paused | refused | released
	Reason     string   `json:"reason"`
	ReserveMiB int64    `json:"reserveMiB,omitempty"`
	BudgetMiB  int64    `json:"budgetMiB"`
	ActiveMiB  int64    `json:"activeMiB"`
	Active     int      `json:"active"`
	Slots      int      `json:"slots"`
	Sources    []string `json:"sources"`
}

// Summary is what the run record keeps.
type Summary struct {
	Workers   string     `json:"workers"` // "auto" or the number, as requested
	Slots     int        `json:"slots"`
	Telemetry Telemetry  `json:"telemetry"` // the planning sample
	Decisions []Decision `json:"decisions"`
}

// Scheduler admits units under a slot count and a memory budget.
type Scheduler struct {
	o       Options
	res     config.Resources
	slots   int
	plan    Telemetry
	workers string

	mu          sync.Mutex
	active      map[string]Request
	activeMiB   int64
	decisions   []Decision
	paused      bool
	lastBudget  int64
	lastSources []string
	release     chan struct{} // closed and replaced on every Release
}

func (o Options) withDefaults() Options {
	d := config.Resources{Workers: "auto", ReserveHostMiB: 2048, AndroidEmulatorMiB: 2560, AppleSimulatorMiB: 2048, ExistingSessionMiB: 256}
	r := &o.Resources
	if r.ReserveHostMiB <= 0 {
		r.ReserveHostMiB = d.ReserveHostMiB
	}
	if r.AndroidEmulatorMiB <= 0 {
		r.AndroidEmulatorMiB = d.AndroidEmulatorMiB
	}
	if r.AppleSimulatorMiB <= 0 {
		r.AppleSimulatorMiB = d.AppleSimulatorMiB
	}
	if r.ExistingSessionMiB <= 0 {
		r.ExistingSessionMiB = d.ExistingSessionMiB
	}
	if o.Source == nil {
		o.Source = SystemTelemetry{}
	}
	if o.Clock == nil {
		o.Clock = SystemClock
	}
	if o.Poll <= 0 {
		o.Poll = 500 * time.Millisecond
	}
	return o
}

func (s *Scheduler) reserve(k Kind) int64 {
	switch k {
	case KindNewAndroidEmulator:
		return int64(s.res.AndroidEmulatorMiB)
	case KindNewAppleSimulator:
		return int64(s.res.AppleSimulatorMiB)
	}
	return int64(s.res.ExistingSessionMiB)
}

func budgetOf(t Telemetry, reserveHost int) int64 {
	return max(0, t.MemAvailableMiB-int64(reserveHost))
}

// New samples once and computes slots for the given units (their devices and kinds).
func New(ctx context.Context, o Options, units []Request) (*Scheduler, error) {
	o = o.withDefaults()
	if o.Workers.N == 0 { // the zero Workers value means auto
		o.Workers.Auto = true
	}
	s := &Scheduler{o: o, res: o.Resources, active: map[string]Request{}, release: make(chan struct{})}
	s.workers = "auto"
	if !o.Workers.Auto {
		s.workers = strconv.Itoa(o.Workers.N)
	}
	t := o.Source.Sample(ctx)
	s.plan = t
	budget := budgetOf(t, s.res.ReserveHostMiB)
	s.lastBudget, s.lastSources = budget, t.Sources

	devices := map[string]bool{}
	for _, u := range units {
		devices[u.Device] = true
	}
	memCap := int(budget / s.reserve(KindExistingDevice))
	cpuCap := t.LogicalCPUs
	if cpuCap <= 0 {
		cpuCap = 1
	}
	type limit struct {
		n    int
		name string
	}
	limits := []limit{{memCap, "memory"}, {cpuCap, "cpu"}, {len(devices), "device capacity"}}
	if !o.Workers.Auto {
		limits = append(limits, limit{o.Workers.N, "requested workers"})
	}
	best := limits[0]
	for _, l := range limits[1:] {
		if l.n < best.n {
			best = l
		}
	}
	slots, why := best.n, best.name
	switch {
	case !t.Known:
		slots, why = 1, "telemetry unavailable"
	case t.MemAvailableMiB < 3072:
		if slots > 1 {
			slots, why = 1, "below 3 GiB available"
		}
	}
	if slots < 1 {
		slots, why = 1, "minimum one worker"
	}
	s.slots = slots
	s.record(Decision{Action: "plan", Reason: fmt.Sprintf("slots=%d (%s)", slots, why)}, budget, t.Sources)
	if !o.Workers.Auto && o.Workers.N > slots {
		s.record(Decision{Action: "capped", Reason: fmt.Sprintf("workers %d capped to %d (%s)", o.Workers.N, slots, why)}, budget, t.Sources)
	}
	return s, nil
}

// record appends a decision; the caller holds mu (or is New).
func (s *Scheduler) record(d Decision, budget int64, sources []string) {
	d.Seq = len(s.decisions) + 1
	d.BudgetMiB = budget
	d.ActiveMiB = s.activeMiB
	d.Active = len(s.active)
	d.Slots = s.slots
	d.Sources = slices.Clone(sources)
	s.decisions = append(s.decisions, d)
}

// Slots is the planned concurrency.
func (s *Scheduler) Slots() int { return s.slots }

func (s *Scheduler) newActive() int {
	n := 0
	for _, r := range s.active {
		if r.Kind != KindExistingDevice {
			n++
		}
	}
	return n
}

// TryAdmit picks the earliest pending request that can start now; -1 when none can. A refused request is returned
// with a non-nil error and must be removed by the caller. An admitted request is reserved before TryAdmit returns.
func (s *Scheduler) TryAdmit(ctx context.Context, pending []Request) (int, error) {
	t := s.o.Source.Sample(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	budget := budgetOf(t, s.res.ReserveHostMiB)
	s.lastBudget, s.lastSources = budget, t.Sources

	memBlocked := false
	for i, r := range pending {
		if _, busy := s.active[r.Device]; busy {
			continue
		}
		need := s.reserve(r.Kind)
		newDevice := r.Kind != KindExistingDevice
		if newDevice && !t.Known {
			if !s.o.Workers.Explicit {
				return i, s.refuse(r, "telemetry unavailable: new virtual devices need an explicit workers count", budget, t)
			}
		}
		if newDevice && len(s.active) == 0 && t.Known && budget < need {
			return i, s.refuse(r, fmt.Sprintf("not enough memory for %s: need %d MiB, budget %d MiB", r.Kind, need, budget), budget, t)
		}
		if len(s.active) >= s.slots {
			continue
		}
		free := budget - s.activeMiB
		fits := free >= need
		if newDevice && !t.Known {
			fits = true // explicit capacity: the user vouched for it; slots (1) still bound it
		}
		if newDevice {
			cpus := max(t.LogicalCPUs, 1)
			if s.newActive() >= max(cpus/2, 1) {
				continue
			}
		}
		switch {
		case fits:
			s.admit(r, need, "reserved", budget, t)
		case len(s.active) == 0 && !newDevice:
			s.admit(r, need, "admitted with nothing active (memory below reservation)", budget, t)
		default:
			memBlocked = true
			if !s.paused {
				s.paused = true
				s.record(Decision{Unit: r.Unit, Action: "paused", ReserveMiB: need,
					Reason: fmt.Sprintf("memory: free %d MiB < need %d MiB", max(0, free), need)}, budget, t.Sources)
			}
			continue
		}
		return i, nil
	}
	if !memBlocked {
		s.paused = false
	}
	return -1, nil
}

func (s *Scheduler) admit(r Request, need int64, why string, budget int64, t Telemetry) {
	s.active[r.Device] = r
	s.activeMiB += need
	s.record(Decision{Unit: r.Unit, Action: "admitted", Reason: why, ReserveMiB: need}, budget, t.Sources)
}

func (s *Scheduler) refuse(r Request, why string, budget int64, t Telemetry) error {
	s.record(Decision{Unit: r.Unit, Action: "refused", Reason: why}, budget, t.Sources)
	return errcode.New(errcode.PrerequisiteMissing, why)
}

// Next blocks until TryAdmit returns an index or an error, re-trying on every Release and every Poll.
func (s *Scheduler) Next(ctx context.Context, pending []Request) (int, error) {
	for {
		if err := ctx.Err(); err != nil {
			return -1, err
		}
		if len(pending) == 0 {
			return -1, nil
		}
		s.mu.Lock()
		wake := s.release
		s.mu.Unlock()
		idx, err := s.TryAdmit(ctx, pending)
		if idx >= 0 || err != nil {
			return idx, err
		}
		select {
		case <-ctx.Done():
			return -1, ctx.Err()
		case <-wake:
		case <-s.o.Clock.After(s.o.Poll):
		}
	}
}

// Release frees a unit's device and reservation. A request that is not active is ignored.
func (s *Scheduler) Release(r Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.active[r.Device]
	if !ok || cur.Unit != r.Unit {
		return
	}
	delete(s.active, r.Device)
	s.activeMiB -= s.reserve(cur.Kind)
	s.paused = false
	s.record(Decision{Unit: cur.Unit, Action: "released", Reason: "unit ended", ReserveMiB: s.reserve(cur.Kind)}, s.lastBudget, s.lastSources)
	close(s.release)
	s.release = make(chan struct{})
}

// Summary returns a copy of the plan and the decisions so far.
func (s *Scheduler) Summary() Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Summary{Workers: s.workers, Slots: s.slots, Telemetry: s.plan, Decisions: slices.Clone(s.decisions)}
}
