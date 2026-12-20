package session

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

type overflowFake struct {
	*fakeDriver
	metrics map[string]webtv.Overflow
}

// LastOverflow returns a new map per call, as the real driver does (the fake's metrics may change afterwards).
func (f *overflowFake) LastOverflow() map[string]webtv.Overflow {
	m := make(map[string]webtv.Overflow, len(f.metrics))
	for k, v := range f.metrics {
		m[k] = v
	}
	return m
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

func evalNoOverflow(snap *snapshot.Snapshot, s *Session) (assertion.Check, error) {
	tol := 0.0
	p := assertion.Predicate{Kind: assertion.KindNoOverflow, TolerancePx: &tol,
		Selector: selector.Selector{Atom: selector.Atom{ResourceID: "title"}}}
	return assertion.Evaluate(p, snap, assertion.Options{Overflow: s.OverflowFunc()})
}

func TestOverflowMetricsBelongToTheEvaluatedSnapshot(t *testing.T) {
	d := &overflowFake{fakeDriver: newFakeDriver(tizenObs()), metrics: map[string]webtv.Overflow{
		"h-title": {ClientWidth: 200, ClientHeight: 80, ScrollWidth: 340, ScrollHeight: 80}}}
	s := New("sess_overflow_snap", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())
	snap1, err := s.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	d.metrics = map[string]webtv.Overflow{"h-title": {ClientWidth: 200, ClientHeight: 80, ScrollWidth: 100, ScrollHeight: 80}}
	snap2, err := s.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c, err := evalNoOverflow(snap1, s); err != nil || c.Satisfied {
		t.Fatalf("snap1 check = %+v, %v; want not satisfied", c, err)
	}
	if c, err := evalNoOverflow(snap2, s); err != nil || !c.Satisfied {
		t.Fatalf("snap2 check = %+v, %v; want satisfied", c, err)
	}
}

func TestOverflowEvictedOrUnknownSnapshotIsUnsupported(t *testing.T) {
	d := &overflowFake{fakeDriver: newFakeDriver(tizenObs()), metrics: map[string]webtv.Overflow{
		"h-title": {ClientWidth: 200, ClientHeight: 80, ScrollWidth: 100, ScrollHeight: 80}}}
	s := New("sess_overflow_evict", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())
	first, err := s.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for range snapshot.Retained {
		if _, err := s.Observe(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	s.stateMu.Lock()
	n := len(s.overflow)
	s.stateMu.Unlock()
	if n > snapshot.Retained {
		t.Fatalf("%d metric sets kept, want at most %d", n, snapshot.Retained)
	}
	for name, snap := range map[string]*snapshot.Snapshot{"evicted": first, "unknown": unknownSnap(first)} {
		_, err := evalNoOverflow(snap, s)
		if e, ok := errcode.As(err); !ok || e.Code != errcode.UnsupportedCapability {
			t.Fatalf("%s: err = %v, want UNSUPPORTED_CAPABILITY", name, err)
		}
	}
}

func unknownSnap(first *snapshot.Snapshot) *snapshot.Snapshot {
	c := *first
	c.Elements = append([]distiller.Element(nil), first.Elements...)
	for i := range c.Elements {
		c.Elements[i].Ref = "snap_9999:" + strconv.Itoa(i+1)
	}
	return &c
}

func TestOverflowEmptyHandleIsEvaluated(t *testing.T) {
	obs := sampleObs(rawButton("title", "Title", "", driver.Bounds{10, 10, 210, 90}))
	obs.Platform = driver.Tizen
	d := &overflowFake{fakeDriver: newFakeDriver(obs), metrics: map[string]webtv.Overflow{
		"": {ClientWidth: 200, ClientHeight: 80, ScrollWidth: 340, ScrollHeight: 80}}}
	s := New("sess_overflow_empty", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())
	snap, err := s.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c, err := evalNoOverflow(snap, s); err != nil || c.Satisfied {
		t.Fatalf("check = %+v, %v; want evaluated and not satisfied", c, err)
	}
}
