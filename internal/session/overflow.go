package session

import (
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
)

// overflowDriver is a driver that keeps the DOM metrics of its last Observe by element handle (webtv.Driver).
type overflowDriver interface {
	Overflow(handle string) (webtv.Overflow, bool)
}

// OverflowFunc returns assertion.Options.Overflow for this session's driver, or nil when the driver has no DOM
// metrics. The metrics belong to the driver's last Observe, which is the observation the caller just evaluated.
func (s *Session) OverflowFunc() func(distiller.Element) (assertion.OverflowMetrics, bool) {
	od, ok := s.Driver.(overflowDriver)
	if !ok {
		return nil
	}
	return func(el distiller.Element) (assertion.OverflowMetrics, bool) {
		if el.Handle == "" {
			return assertion.OverflowMetrics{}, false
		}
		o, ok := od.Overflow(el.Handle)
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
