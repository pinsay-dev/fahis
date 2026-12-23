package webtv

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func ev(name string, ts, dur float64, args string) traceEvent {
	return traceEvent{Name: name, Ts: ts, Dur: dur, Args: json.RawMessage(args)}
}

func keydownAt(ts float64) traceEvent {
	return ev("EventDispatch", ts, 100, `{"data":{"type":"keydown"}}`)
}

func anchorAt(ts float64) traceEvent {
	return ev("TimeStamp", ts, 0, `{"data":{"message":"fahis-anchor"}}`)
}

func TestPressTime(t *testing.T) {
	ms := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		name     string
		events   []traceEvent
		since    *float64
		want     float64
		answered bool
		code     errcode.Code
	}{
		{name: "commit then draw", events: []traceEvent{keydownAt(1000), ev("Commit", 1300, 200, `{}`), ev("DrawFrame", 1600, 0, `{}`)}, want: 0.5, answered: true},
		{name: "chromium 63 names, two commits", events: []traceEvent{keydownAt(1000), ev("CompositeLayers", 1300, 200, `{}`), ev("CompositeLayers", 1550, 50, `{}`), ev("DrawFrame", 1700, 0, `{}`)}, want: 0.6, answered: true},
		{name: "a commit that draws nothing is not the answer", events: []traceEvent{keydownAt(1000), ev("Commit", 1300, 100, `{}`), ev("Commit", 102000, 500, `{}`), ev("DrawFrame", 102600, 0, `{}`)}, want: 101.5, answered: true},
		{name: "unsorted, and frames before the key", events: []traceEvent{ev("DrawFrame", 1600, 0, `{}`), ev("Commit", 100, 10, `{}`), ev("DrawFrame", 200, 0, `{}`), ev("Commit", 1300, 200, `{}`), keydownAt(1000)}, want: 0.5, answered: true},
		{name: "drawn without a commit", events: []traceEvent{keydownAt(1000), ev("DrawFrame", 3000, 0, `{}`)}, want: 2, answered: true},
		{name: "no frame", events: []traceEvent{keydownAt(1000), ev("Commit", 1300, 100, `{}`)}},
		{name: "no key", events: []traceEvent{ev("DrawFrame", 3000, 0, `{}`)}, code: errcode.DriverError},
		{name: "scoped: earlier frames of other elements do not count", events: []traceEvent{anchorAt(500), keydownAt(1000), ev("Commit", 40000, 100, `{}`), ev("DrawFrame", 40200, 0, `{}`), ev("Commit", 101000, 1000, `{}`)}, since: ms(100.5), want: 101, answered: true},
		{name: "scoped: no anchor", events: []traceEvent{keydownAt(1000), ev("Commit", 1300, 100, `{}`)}, since: ms(1), code: errcode.DriverError},
		{name: "scoped: the frame is missing", events: []traceEvent{anchorAt(500), keydownAt(1000)}, since: ms(1), code: errcode.DriverError},
	} {
		got, answered, err := pressTime(c.events, c.since)
		if c.code != "" {
			if errcode.CodeOf(err) != c.code {
				t.Errorf("%s: error %v, want %s", c.name, err, c.code)
			}
			continue
		}
		if err != nil || answered != c.answered || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: %v %v %v, want %v %v", c.name, got, answered, err, c.want, c.answered)
		}
	}
}

func TestQuantile(t *testing.T) {
	v := []float64{40, 10, 30, 20}
	for p, want := range map[float64]float64{0: 10, 0.5: 25, 1: 40, 0.1: 13, 0.9: 37} {
		if got := quantile(v, p); math.Abs(got-want) > 1e-9 {
			t.Errorf("p%v = %v, want %v", p, got, want)
		}
	}
	if v[0] != 40 || quantile(nil, 0.5) != 0 {
		t.Error("the input was changed, or no values did not give 0")
	}
}
