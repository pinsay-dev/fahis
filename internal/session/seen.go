package session

import (
	"slices"
	"sync"
)

// Distinct values remembered by a SeenStore are bounded in number and total bytes.
const (
	maxSeenValues = 5000
	maxSeenBytes  = 1 << 20
)

// SeenStore holds, in memory only, the texts that sessions typed and the texts of sensitive elements they read. The
// sessions of one run share it: the page of a browser target can log in a later attempt or test what an earlier one typed.
type SeenStore struct {
	mu         sync.Mutex
	values     []string // distinct, in order
	set        map[string]struct{}
	bytes      int
	stopped    bool // a value was refused: nothing more is stored
	incomplete bool // some value was left out, or an observation could not be redacted
}

// KeepSeen makes the session remember what it types and the sensitive texts it reads in store.
func (s *Session) KeepSeen(store *SeenStore) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.seen = store
}

// SeenValues returns the values of the session's store with the session's secret values. complete is false when there were
// more than the store keeps: text of the app must then not be shown, because a value that was left out could be in it.
func (s *Session) SeenValues() (values []string, complete bool) {
	s.stateMu.Lock()
	values = append(values, s.redactPolicyLocked().SecretValues...)
	store := s.seen
	s.stateMu.Unlock()
	if store == nil {
		return values, true
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	for _, v := range store.values {
		if !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	return values, !store.incomplete
}

// rememberSeen stores one value while KeepSeen is on.
func (s *Session) rememberSeen(v string) {
	if store := s.seenStore(); store != nil && v != "" {
		store.add(v)
	}
}

// add stores one value. Once a value is refused, nothing more is stored.
func (st *SeenStore) add(v string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, ok := st.set[v]; ok || st.stopped {
		return
	}
	if len(st.values) >= maxSeenValues || st.bytes+len(v) > maxSeenBytes {
		st.stopped, st.incomplete = true, true
		return
	}
	if st.set == nil {
		st.set = make(map[string]struct{})
	}
	st.set[v] = struct{}{}
	st.values = append(st.values, v)
	st.bytes += len(v)
}

func (s *Session) seenStore() *SeenStore {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.seen
}

// keepSeen reports whether observations should collect the texts of sensitive elements.
func (s *Session) keepSeen() bool { return s.seenStore() != nil }

// seenRedactionFailed records that an observation could not be redacted, so which texts were sensitive is unknown.
func (s *Session) seenRedactionFailed() {
	if store := s.seenStore(); store != nil {
		store.mu.Lock()
		defer store.mu.Unlock()
		store.incomplete = true
	}
}
