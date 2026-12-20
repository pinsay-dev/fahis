package session

import (
	"strings"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// overflowDriver is a driver that keeps the DOM metrics of its last Observe by element handle (webtv.Driver).
type overflowDriver interface {
	LastOverflow() map[string]webtv.Overflow
}

// recordOverflow stores the metrics of the Observe that just made snapshotID. It runs while the session's
// device semaphore is held, right after Driver.Observe, so the metrics are those of this capture. Metrics are
// kept for as many snapshots as the store retains.
func (s *Session) recordOverflow(snapshotID string) {
	od, ok := s.Driver.(overflowDriver)
	if !ok {
		return
	}
	m := od.LastOverflow()
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if s.overflow == nil {
		s.overflow = map[string]map[string]webtv.Overflow{}
	}
	s.overflow[snapshotID] = m
	s.overflowIDs = append(s.overflowIDs, snapshotID)
	for len(s.overflowIDs) > snapshot.Retained {
		delete(s.overflow, s.overflowIDs[0])
		s.overflowIDs = s.overflowIDs[1:]
	}
}

// OverflowFunc returns assertion.Options.Overflow for this session's driver, or nil when the driver has no DOM
// metrics. The metrics are those captured with the element's own snapshot (found from its Ref), never those of
// a later Observe; an evicted or unknown snapshot has none.
func (s *Session) OverflowFunc() func(distiller.Element) (assertion.OverflowMetrics, bool) {
	if _, ok := s.Driver.(overflowDriver); !ok {
		return nil
	}
	return func(el distiller.Element) (assertion.OverflowMetrics, bool) {
		snapID, _, ok := strings.Cut(el.Ref, ":")
		if !ok || snapID == "" {
			return assertion.OverflowMetrics{}, false
		}
		s.stateMu.Lock()
		o, ok := s.overflow[snapID][el.Handle]
		s.stateMu.Unlock()
		if !ok {
			return assertion.OverflowMetrics{}, false
		}
		return assertion.OverflowMetrics{ClientWidth: o.ClientWidth, ClientHeight: o.ClientHeight, ScrollWidth: o.ScrollWidth, ScrollHeight: o.ScrollHeight}, true
	}
}

// OverflowOf returns OverflowFunc of x when x is a *Session (a worker stepper has none), else nil.
func OverflowOf(x any) func(distiller.Element) (assertion.OverflowMetrics, bool) {
	if s, ok := x.(*Session); ok && s != nil {
		return s.OverflowFunc()
	}
	return nil
}
