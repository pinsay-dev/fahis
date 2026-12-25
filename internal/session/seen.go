package session

import "slices"

// Distinct values remembered by KeepSeen are bounded in number and total bytes.
const (
	maxSeenValues = 5000
	maxSeenBytes  = 1 << 20
)

// KeepSeen makes the session remember, in memory only, the texts it types and the texts of sensitive elements it reads.
func (s *Session) KeepSeen() {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.seenOn = true
}

// SeenValues returns them with the session's secret values. complete is false when there were more than it keeps: text of
// the app must then not be shown, because a value that was left out could be in it.
func (s *Session) SeenValues() (values []string, complete bool) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	values = append(values, s.redactPolicyLocked().SecretValues...)
	for _, v := range s.seen {
		if !slices.Contains(values, v) {
			values = append(values, v)
		}
	}
	return values, !s.seenIncomplete
}

// rememberSeen stores one value while KeepSeen is on. Once a value is refused, nothing more is stored.
func (s *Session) rememberSeen(v string) {
	if v == "" {
		return
	}
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if !s.seenOn || s.seenStopped {
		return
	}
	if _, ok := s.seenSet[v]; ok {
		return
	}
	if len(s.seen) >= maxSeenValues || s.seenBytes+len(v) > maxSeenBytes {
		s.seenStopped = true
		s.seenIncomplete = true
		return
	}
	if s.seenSet == nil {
		s.seenSet = make(map[string]struct{})
	}
	s.seenSet[v] = struct{}{}
	s.seen = append(s.seen, v)
	s.seenBytes += len(v)
}

// keepSeen reports whether observations should collect the texts of sensitive elements.
func (s *Session) keepSeen() bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.seenOn
}

// seenRedactionFailed records that an observation could not be redacted, so which texts were sensitive is unknown.
func (s *Session) seenRedactionFailed() {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.seenIncomplete = true
}
