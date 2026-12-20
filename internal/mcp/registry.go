package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

const (
	// MaxSessions is the number of concurrent sessions one server holds.
	MaxSessions = 4
	// tombstoneTTL is how long an ended session id answers end_session idempotently.
	tombstoneTTL = 10 * time.Minute
	stdioClient  = "stdio"
)

type clientKey struct{}

// withClient returns ctx carrying the authenticated client identity of a request.
func withClient(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, clientKey{}, id)
}

func clientFrom(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(clientKey{}).(string)
	return id, ok && id != ""
}

// entry is one open session and what it owns.
type entry struct {
	id        string
	owner     string
	sess      *session.Session
	appID     string // the session's app (the target's app); "" when unknown
	artifacts map[string]artifactRecord
	rec       *recorder
}

type tombstone struct {
	owner string
	until time.Time
}

// registry holds the sessions of one server by id. Owner is the client identity that started the session.
type registry struct {
	now func() time.Time

	mu      sync.Mutex
	active  map[string]*entry
	tombs   map[string]tombstone
	pending int // slots reserved by start_session calls still opening
	max     int // concurrent sessions allowed, 1 to MaxSessions
}

func newRegistry(now func() time.Time, max int) *registry {
	return &registry{now: now, max: max, active: map[string]*entry{}, tombs: map[string]tombstone{}}
}

func newID(prefix string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b[:]), nil
}

// sweepLocked retires sessions that closed by themselves (idle expiry) and drops expired tombstones.
func (r *registry) sweepLocked() {
	now := r.now()
	for id, e := range r.active {
		if e.sess.Closed() {
			delete(r.active, id)
			r.tombs[id] = tombstone{owner: e.owner, until: now.Add(tombstoneTTL)}
			if e.rec != nil {
				e.rec.end()
			}
		}
	}
	for id, t := range r.tombs {
		if !now.Before(t.until) {
			delete(r.tombs, id)
		}
	}
}

// reserve takes one of the max slots, or fails with RESOURCE_LIMIT.
func (r *registry) reserve() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	if len(r.active)+r.pending >= r.max {
		return failure(errcode.ResourceLimit, fmt.Sprintf("at most %d concurrent sessions", r.max))
	}
	r.pending++
	return nil
}

func (r *registry) release() {
	r.mu.Lock()
	r.pending--
	r.mu.Unlock()
}

// commit turns a reserved slot into the registered session.
func (r *registry) commit(e *entry) {
	r.mu.Lock()
	r.pending--
	r.active[e.id] = e
	r.mu.Unlock()
}

// get returns the active session id owned by owner. Unknown, closed and other clients' sessions are all
// SESSION_NOT_FOUND; the answer never reveals that a session exists for another client.
func (r *registry) get(id, owner string) (*entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	e, ok := r.active[id]
	if !ok || e.owner != owner {
		return nil, failure(errcode.SessionNotFound, "session not found")
	}
	return e, nil
}

// remove retires an active session into a tombstone. It reports whether the id was active for owner and, when
// it was not, whether owner already closed it.
func (r *registry) remove(id, owner string) (e *entry, alreadyClosed bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	if e, ok := r.active[id]; ok {
		if e.owner != owner {
			return nil, false, failure(errcode.SessionNotFound, "session not found")
		}
		delete(r.active, id)
		r.tombs[id] = tombstone{owner: owner, until: r.now().Add(tombstoneTTL)}
		return e, false, nil
	}
	if t, ok := r.tombs[id]; ok && t.owner == owner {
		return nil, true, nil
	}
	return nil, false, failure(errcode.SessionNotFound, "session not found")
}

// all returns every active entry (for shutdown).
func (r *registry) all() []*entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*entry, 0, len(r.active))
	for _, e := range r.active {
		out = append(out, e)
	}
	return out
}

// live reports whether id is an active session.
func (r *registry) live(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	_, ok := r.active[id]
	return ok
}

// lifetime reports whether id is active and, when it is not, when its tombstone (session end plus ten
// minutes) lapses; a session that is neither active nor tombstoned lapsed already.
func (r *registry) lifetime(id string) (active bool, until time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	if _, ok := r.active[id]; ok {
		return true, time.Time{}
	}
	if t, ok := r.tombs[id]; ok {
		return false, t.until
	}
	return false, time.Time{}
}

// ids returns the ids of the owner's active sessions, sorted.
func (r *registry) ids(owner string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for id, e := range r.active {
		if e.owner == owner {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}
