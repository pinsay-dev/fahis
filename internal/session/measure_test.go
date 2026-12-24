package session

import (
	"context"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
)

type measureDrv struct {
	*fakeDriver
	handle string
	err    error
}

func (m *measureDrv) SlowCPU(context.Context, int) (float64, func() error, error) {
	return 2, func() error { return nil }, nil
}

func (m *measureDrv) MeasureRound(ctx context.Context, o webtv.RoundOptions) ([]webtv.KeyTimes, error) {
	if o.Element != nil {
		h, err := o.Element(ctx)
		if err != nil {
			return nil, err
		}
		m.handle = h
	}
	return []webtv.KeyTimes{{Key: o.Keys[0], Ms: []float64{1}}}, m.err
}

func TestCanMeasureResponse(t *testing.T) {
	if New("s_m1", newFakeDriver(sampleObs()), redact.Policy{}, time.Minute).CanMeasureResponse() {
		t.Error("a plain driver cannot measure")
	}
	s := New("s_m2", &measureDrv{fakeDriver: newFakeDriver(sampleObs())}, redact.Policy{}, time.Minute)
	if !s.CanMeasureResponse() {
		t.Error("a measuring driver can")
	}
	var nilSession *Session
	if nilSession.CanMeasureResponse() {
		t.Error("nil session cannot")
	}
	_, _, err := New("s_m3", newFakeDriver(sampleObs()), redact.Policy{}, time.Minute).SlowCPU(context.Background(), 4)
	if errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Errorf("SlowCPU on a plain driver: %v", err)
	}
}

func TestMeasureRoundResolvesInAndInvalidates(t *testing.T) {
	d := &measureDrv{fakeDriver: newFakeDriver(sampleObs(rawButton("grid", "Grid", "h-grid", driver.Bounds{0, 0, 100, 100})))}
	s := New("s_m4", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())
	if _, err := s.Observe(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Latest(); !ok {
		t.Fatal("no valid snapshot before")
	}
	in := selector.Selector{Atom: selector.Atom{ResourceID: "grid"}}
	res, err := s.MeasureRound(context.Background(), []string{"RIGHT"}, 5, &in)
	if err != nil || len(res) != 1 || d.handle != "h-grid" {
		t.Fatalf("%v %v handle=%q", res, err, d.handle)
	}
	if _, ok := s.Latest(); ok {
		t.Error("the snapshot is still valid after a measure round")
	}
	if s.ActedAt().IsZero() {
		t.Error("MarkActed not called")
	}
}

func TestMeasureRoundErrorStillMarksActed(t *testing.T) {
	d := &measureDrv{fakeDriver: newFakeDriver(sampleObs()), err: errcode.New(errcode.PreconditionFailed, "never rests")}
	s := New("s_m5", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())
	if _, err := s.Observe(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MeasureRound(context.Background(), []string{"RIGHT"}, 5, nil); errcode.CodeOf(err) != errcode.PreconditionFailed {
		t.Fatalf("%v", err)
	}
	if _, ok := s.Latest(); ok || s.ActedAt().IsZero() {
		t.Error("an error must also invalidate and mark acted")
	}
	in := selector.Selector{Atom: selector.Atom{ResourceID: "nope"}}
	if _, err := s.MeasureRound(context.Background(), []string{"RIGHT"}, 5, &in); errcode.CodeOf(err) != errcode.ElementNotFound {
		t.Fatalf("%v", err)
	}
}

type layersDrv struct {
	*fakeDriver
	rep webtv.LayerReport
	err error
}

func (l *layersDrv) MeasureLayers(context.Context) (webtv.LayerReport, error) { return l.rep, l.err }

func TestMeasureLayersReadsWithoutActing(t *testing.T) {
	plain := New("s_l1", newFakeDriver(sampleObs()), redact.Policy{}, time.Minute)
	if plain.CanMeasureLayers() {
		t.Error("a plain driver cannot read layers")
	}
	var nilSession *Session
	if nilSession.CanMeasureLayers() {
		t.Error("nil session cannot")
	}
	if _, err := plain.MeasureLayers(context.Background()); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("%v", err)
	}

	d := &layersDrv{fakeDriver: newFakeDriver(sampleObs()), rep: webtv.LayerReport{All: 3, Drawing: 2}}
	s := New("s_l2", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())
	if !s.CanMeasureLayers() {
		t.Fatal("a layer driver can")
	}
	if _, err := s.Observe(context.Background()); err != nil {
		t.Fatal(err)
	}
	rep, err := s.MeasureLayers(context.Background())
	if err != nil || rep.Drawing != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
	if _, ok := s.Latest(); !ok {
		t.Error("reading the layers invalidated the snapshot")
	}
	if !s.ActedAt().IsZero() {
		t.Error("reading the layers counted as an action")
	}
	d.err = errcode.New(errcode.UnsupportedCapability, "this browser sent no layer list")
	if _, err := s.MeasureLayers(context.Background()); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("%v", err)
	}
}
