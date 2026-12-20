package session

import (
	"context"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
)

type overflowFake struct {
	*fakeDriver
	metrics map[string]webtv.Overflow
}

func (f *overflowFake) Overflow(handle string) (webtv.Overflow, bool) {
	o, ok := f.metrics[handle]
	return o, ok
}

func tizenObs() driver.RawObservation {
	obs := sampleObs(rawButton("title", "Title", "h-title", driver.Bounds{10, 10, 210, 90}))
	obs.Platform = driver.Tizen
	return obs
}

func noOverflowOn(t *testing.T, s *Session) (assertion.Check, error) {
	t.Helper()
	snap, err := s.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tol := 0.0
	p := assertion.Predicate{Kind: assertion.KindNoOverflow, TolerancePx: &tol,
		Selector: selector.Selector{Atom: selector.Atom{ResourceID: "title"}}}
	return assertion.Evaluate(p, snap, assertion.Options{Overflow: s.OverflowFunc()})
}

func TestSessionOverflowFuncEvaluatesNoOverflow(t *testing.T) {
	for _, tt := range []struct {
		name string
		o    webtv.Overflow
		want bool
	}{
		{"fits", webtv.Overflow{ClientWidth: 200, ClientHeight: 80, ScrollWidth: 200, ScrollHeight: 80}, true},
		{"overflows", webtv.Overflow{ClientWidth: 200, ClientHeight: 80, ScrollWidth: 340, ScrollHeight: 80}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := &overflowFake{fakeDriver: newFakeDriver(tizenObs()), metrics: map[string]webtv.Overflow{"h-title": tt.o}}
			s := New("sess_overflow", d, redact.Policy{}, time.Minute)
			defer s.Close(context.Background())
			c, err := noOverflowOn(t, s)
			if err != nil || c.Satisfied != tt.want {
				t.Fatalf("check = %+v, %v; want satisfied=%v", c, err, tt.want)
			}
		})
	}
}

func TestSessionOverflowFuncWithoutDriverMetrics(t *testing.T) {
	s := New("sess_nooverflow", newFakeDriver(tizenObs()), redact.Policy{}, time.Minute)
	defer s.Close(context.Background())
	if s.OverflowFunc() != nil || OverflowOf(s) != nil || OverflowOf(struct{}{}) != nil {
		t.Fatal("a driver without Overflow must give a nil func")
	}
	_, err := noOverflowOn(t, s)
	if e, ok := errcode.As(err); !ok || e.Code != errcode.UnsupportedCapability {
		t.Fatalf("err = %v, want UNSUPPORTED_CAPABILITY", err)
	}
}
