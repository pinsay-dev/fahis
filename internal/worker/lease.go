package worker

import (
	"context"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Clock is the worker's wall clock; tests inject a fake one.
type Clock interface{ Now() time.Time }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// SystemClock is the real clock.
var SystemClock Clock = systemClock{}

// lease is the right of one client to one session; it lapses LeaseTTL after the last renewal.
type lease struct {
	id, owner string
	renewed   time.Time
	expired   bool
	cancels   map[uint64]context.CancelFunc
	next      uint64
}

type leases struct {
	clock Clock
	mu    sync.Mutex
	m     map[string]*lease
}

func newLeases(c Clock) *leases { return &leases{clock: c, m: map[string]*lease{}} }

func errLeaseGone() error { return errcode.New(errcode.SessionNotFound, "session not found") }

// add registers the lease of a new session (a repeat of the same id keeps the existing lease).
func (l *leases) add(id, owner string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.m[id]; ok {
		return
	}
	l.m[id] = &lease{id: id, owner: owner, renewed: l.clock.Now(), cancels: map[uint64]context.CancelFunc{}}
}

// count is the number of leases held, including expired ones whose cleanup has not finished.
func (l *leases) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.m)
}

func (l *leases) live(id, owner string) (*lease, error) {
	e, ok := l.m[id]
	if !ok || e.expired || e.owner != owner {
		return nil, errLeaseGone()
	}
	return e, nil
}

// renew restarts the lease clock and returns the time the lease now lives.
func (l *leases) renew(id, owner string) (time.Duration, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, err := l.live(id, owner)
	if err != nil {
		return 0, err
	}
	e.renewed = l.clock.Now()
	return LeaseTTL, nil
}

// begin registers an in-flight command so expiry can cancel it.
func (l *leases) begin(id, owner string, cancel context.CancelFunc) (uint64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, err := l.live(id, owner)
	if err != nil {
		return 0, err
	}
	e.next++
	e.cancels[e.next] = cancel
	return e.next, nil
}

func (l *leases) end(id string, token uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.m[id]; ok {
		delete(e.cancels, token)
	}
}

// expire marks every lease unrenewed for LeaseTTL as expired, cancels its in-flight commands and returns them.
func (l *leases) expire() []*lease {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	var out []*lease
	for _, e := range l.m {
		if e.expired || now.Sub(e.renewed) < LeaseTTL {
			continue
		}
		e.expired = true
		cancelAll(e)
		out = append(out, e)
	}
	return out
}

// drain expires every lease at once (shutdown) and returns them.
func (l *leases) drain() []*lease {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []*lease
	for _, e := range l.m {
		e.expired = true
		cancelAll(e)
		out = append(out, e)
	}
	return out
}

func cancelAll(e *lease) {
	for tok, cancel := range e.cancels {
		cancel()
		delete(e.cancels, tok)
	}
}

// cancel expires the lease of id when owner holds it and cancels its in-flight commands (DELETE). Other owners
// and unknown ids are left alone.
func (l *leases) cancel(id, owner string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.m[id]; ok && e.owner == owner {
		e.expired = true
		cancelAll(e)
	}
}

func (l *leases) remove(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.m, id)
}
