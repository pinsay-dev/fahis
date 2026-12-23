package session

import (
	"context"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
)

// responseDriver is a driver that can time how long the page takes to answer a key (webtv.Driver).
type responseDriver interface {
	SlowCPU(ctx context.Context, rate int) (measured float64, restore func() error, err error)
	MeasureRound(ctx context.Context, o webtv.RoundOptions) ([]webtv.KeyTimes, error)
}

// CanMeasureResponse reports whether the session's driver can run a measure_response step.
func (s *Session) CanMeasureResponse() bool {
	if s == nil {
		return false
	}
	_, ok := s.Driver.(responseDriver)
	return ok
}

func (s *Session) responseDriver() (responseDriver, error) {
	rd, ok := s.Driver.(responseDriver)
	if !ok {
		return nil, errcode.New(errcode.UnsupportedCapability, "this target cannot measure the response time of a key")
	}
	return rd, nil
}

// SlowCPU slows the page's script rate times (see webtv.Driver.SlowCPU). The session is held for the call only;
// restore never needs it.
func (s *Session) SlowCPU(ctx context.Context, rate int) (float64, func() error, error) {
	if err := s.acquire(ctx); err != nil {
		return 0, func() error { return nil }, err
	}
	defer s.release()

	if s.Closed() {
		return 0, func() error { return nil }, errcode.New(errcode.SessionNotFound, "session is closed")
	}
	s.pauseIdle()
	defer s.renewIdle()

	rd, err := s.responseDriver()
	if err != nil {
		return 0, func() error { return nil }, err
	}
	measured, restore, err := rd.SlowCPU(ctx, rate)
	if restore == nil {
		restore = func() error { return nil }
	}
	return measured, restore, s.scrubErr(err)
}

// MeasureRound presses keys presses times each and returns the times of each key. With in, the page change that
// counts is the one of the element in matches; the element is looked up again before every press. The screen may
// have changed afterwards, also when the round failed: the snapshots are no longer valid.
func (s *Session) MeasureRound(ctx context.Context, keys []string, presses int, in *selector.Selector) ([]webtv.KeyTimes, error) {
	if err := s.acquire(ctx); err != nil {
		return nil, err
	}
	defer s.release()

	if s.Closed() {
		return nil, errcode.New(errcode.SessionNotFound, "session is closed")
	}
	s.pauseIdle()
	defer s.renewIdle()

	rd, err := s.responseDriver()
	if err != nil {
		return nil, err
	}
	o := webtv.RoundOptions{Keys: keys, Presses: presses}
	if in != nil {
		o.Element = func(ctx context.Context) (string, error) {
			snap, err := s.observeLocked(ctx, driver.ObserveOptions{})
			if err != nil {
				return "", err
			}
			idx, err := selector.Resolve(*in, snap.Elements)
			if err != nil {
				return "", err
			}
			return snap.Elements[idx].Handle, nil
		}
	}
	res, err := rd.MeasureRound(ctx, o)
	s.MarkActed()
	s.Store.Invalidate("measure_response")
	return res, s.scrubErr(err)
}

// layerDriver is a driver that can read the browser's layer list (webtv.Driver).
type layerDriver interface {
	MeasureLayers(ctx context.Context) (webtv.LayerReport, error)
}

// CanMeasureLayers reports whether the session's driver can run a measure_layers step.
func (s *Session) CanMeasureLayers() bool {
	if s == nil {
		return false
	}
	_, ok := s.Driver.(layerDriver)
	return ok
}

// MeasureLayers reads the browser's layer list. Reading is not an action: the snapshots stay valid.
func (s *Session) MeasureLayers(ctx context.Context) (webtv.LayerReport, error) {
	if err := s.acquire(ctx); err != nil {
		return webtv.LayerReport{}, err
	}
	defer s.release()

	if s.Closed() {
		return webtv.LayerReport{}, errcode.New(errcode.SessionNotFound, "session is closed")
	}
	s.pauseIdle()
	defer s.renewIdle()

	ld, ok := s.Driver.(layerDriver)
	if !ok {
		return webtv.LayerReport{}, errcode.New(errcode.UnsupportedCapability, "this target cannot read the layers of the page")
	}
	rep, err := ld.MeasureLayers(ctx)
	return rep, s.scrubErr(err)
}
