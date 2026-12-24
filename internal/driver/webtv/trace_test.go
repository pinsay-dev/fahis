package webtv

import (
	"encoding/json"
	"math"
	"slices"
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

// from marks events as those of one process of the browser.
func from(pid int, events ...traceEvent) []traceEvent {
	for i := range events {
		events[i].Pid = pid
	}
	return events
}

// The browser's own window and other pages draw too, and their events are in the same trace.
func TestPressTimeCountsOnlyThePagesProcess(t *testing.T) {
	since := 100.5
	page := from(7, anchorAt(500), keydownAt(1000), ev("Commit", 101000, 1000, `{}`), ev("DrawFrame", 102500, 0, `{}`))
	other := from(8, ev("Commit", 1200, 100, `{}`), ev("DrawFrame", 1500, 0, `{}`), ev("Commit", 100050, 1200, `{}`), ev("DrawFrame", 101500, 0, `{}`))
	for name, s := range map[string]*float64{"whole page": nil, "in": &since} {
		if got, ok, err := pressTime(append(slices.Clone(other), page...), 0.5, s); err != nil || !ok || math.Abs(got-101) > 1e-9 {
			t.Errorf("%s: %v %v %v, want 101 ms", name, got, ok, err)
		}
	}
	// Only the other process drew: the page did not answer.
	if got, ok, err := pressTime(append(slices.Clone(other), page[:2]...), 0.5, nil); err != nil || ok {
		t.Errorf("no answer: %v %v %v", got, ok, err)
	}
}

// Another page can get a key of its own while this one is measured.
func TestPressTimeTakesTheKeyOfTheAnchorsProcess(t *testing.T) {
	since := 100.5
	page := from(7, anchorAt(500), keydownAt(1000), ev("Commit", 101000, 1000, `{}`), ev("DrawFrame", 102500, 0, `{}`))
	other := from(8, keydownAt(700), ev("Commit", 800, 100, `{}`), ev("DrawFrame", 950, 0, `{}`), ev("Commit", 100500, 100, `{}`))
	for name, s := range map[string]*float64{"whole page": nil, "in": &since} {
		if got, ok, err := pressTime(append(slices.Clone(other), page...), 0.5, s); err != nil || !ok || math.Abs(got-101) > 1e-9 {
			t.Errorf("%s: %v %v %v, want 101 ms", name, got, ok, err)
		}
	}
	if _, _, err := pressTime(append(slices.Clone(other), page[0]), 0.5, nil); errcode.CodeOf(err) != errcode.DriverError {
		t.Errorf("only another process got a key: %v", err)
	}
}

func TestPressTime(t *testing.T) {
	ms := func(v float64) *float64 { return &v }
	// Every row without its own keyAt has the anchor at 500 and the key arriving with its dispatch at 1000 (keyAt 0.5 ms).
	a500 := anchorAt(500)
	for _, c := range []struct {
		name     string
		events   []traceEvent
		keyAt    *float64
		since    *float64
		want     float64
		answered bool
		code     errcode.Code
	}{
		{name: "commit then draw", events: []traceEvent{a500, keydownAt(1000), ev("Commit", 1300, 200, `{}`), ev("DrawFrame", 1600, 0, `{}`)}, want: 0.5, answered: true},
		{name: "chromium 63 names, two commits", events: []traceEvent{a500, keydownAt(1000), ev("CompositeLayers", 1300, 200, `{}`), ev("CompositeLayers", 1550, 50, `{}`), ev("DrawFrame", 1700, 0, `{}`)}, want: 0.6, answered: true},
		{name: "a commit that draws nothing is not the answer", events: []traceEvent{a500, keydownAt(1000), ev("Commit", 1300, 100, `{}`), ev("Commit", 102000, 500, `{}`), ev("DrawFrame", 102600, 0, `{}`)}, want: 101.5, answered: true},
		{name: "unsorted, and frames before the key", events: []traceEvent{ev("DrawFrame", 1600, 0, `{}`), ev("Commit", 100, 10, `{}`), ev("DrawFrame", 200, 0, `{}`), ev("Commit", 1300, 200, `{}`), keydownAt(1000), a500}, want: 0.5, answered: true},
		{name: "drawn without a commit", events: []traceEvent{a500, keydownAt(1000), ev("DrawFrame", 3000, 0, `{}`)}, want: 2, answered: true},
		{name: "no frame", events: []traceEvent{a500, keydownAt(1000), ev("Commit", 1300, 100, `{}`)}},
		{name: "no key", events: []traceEvent{a500, ev("DrawFrame", 3000, 0, `{}`)}, code: errcode.DriverError},
		{name: "scoped: earlier frames of other elements do not count", events: []traceEvent{a500, keydownAt(1000), ev("Commit", 40000, 100, `{}`), ev("DrawFrame", 40200, 0, `{}`), ev("Commit", 101000, 1000, `{}`)}, since: ms(100.5), want: 101, answered: true},
		{name: "scoped: no anchor", events: []traceEvent{keydownAt(1000), ev("Commit", 1300, 100, `{}`)}, since: ms(1), code: errcode.DriverError},
		{name: "scoped: the frame is missing", events: []traceEvent{a500, keydownAt(1000)}, since: ms(1), code: errcode.DriverError},
		{name: "whole page: no anchor", events: []traceEvent{keydownAt(1000), ev("Commit", 1300, 200, `{}`), ev("DrawFrame", 1600, 0, `{}`)}, code: errcode.DriverError},
		// The key arrived 40 ms before its dispatch (the page was busy): that wait is part of the time.
		{name: "whole page: the key waited 40 ms", events: []traceEvent{a500, keydownAt(100000), ev("Commit", 100300, 200, `{}`), ev("DrawFrame", 100600, 0, `{}`)}, keyAt: ms(59.5), want: 40.5, answered: true},
		{name: "scoped: the key waited 40 ms", events: []traceEvent{a500, keydownAt(100000), ev("Commit", 100800, 200, `{}`)}, keyAt: ms(59.5), since: ms(100.5), want: 41, answered: true},
		{name: "whole page: a frame between arrival and dispatch is not the answer", events: []traceEvent{a500, keydownAt(100000), ev("Commit", 70000, 100, `{}`), ev("DrawFrame", 70200, 0, `{}`), ev("Commit", 100300, 200, `{}`), ev("DrawFrame", 100600, 0, `{}`)}, keyAt: ms(59.5), want: 40.5, answered: true},
		{name: "scoped: a frame between arrival and dispatch is not the answer", events: []traceEvent{a500, keydownAt(100000), ev("Commit", 70000, 100, `{}`), ev("DrawFrame", 70200, 0, `{}`), ev("Commit", 100300, 200, `{}`)}, keyAt: ms(59.5), since: ms(40), want: 40.5, answered: true},
		{name: "whole page: an arrival 3 ms after the dispatch counts from the dispatch", events: []traceEvent{a500, keydownAt(1000), ev("Commit", 1300, 200, `{}`), ev("DrawFrame", 1600, 0, `{}`)}, keyAt: ms(3.5), want: 0.5, answered: true},
		{name: "whole page: negative keyAt", events: []traceEvent{a500, keydownAt(1000), ev("Commit", 1300, 200, `{}`), ev("DrawFrame", 1600, 0, `{}`)}, keyAt: ms(-1), code: errcode.DriverError},
		{name: "scoped: negative keyAt", events: []traceEvent{a500, keydownAt(1000), ev("Commit", 1300, 200, `{}`)}, keyAt: ms(-1), since: ms(1), code: errcode.DriverError},
		{name: "whole page: an arrival 6 ms after the dispatch", events: []traceEvent{a500, keydownAt(100000), ev("Commit", 100300, 200, `{}`), ev("DrawFrame", 100600, 0, `{}`)}, keyAt: ms(105.5), code: errcode.DriverError},
		{name: "scoped: an arrival 6 ms after the dispatch", events: []traceEvent{a500, keydownAt(100000), ev("Commit", 100300, 200, `{}`)}, keyAt: ms(105.5), since: ms(1), code: errcode.DriverError},
	} {
		keyAt := 0.5
		if c.keyAt != nil {
			keyAt = *c.keyAt
		}
		got, answered, err := pressTime(c.events, keyAt, c.since)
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
		if got := Quantile(v, p); math.Abs(got-want) > 1e-9 {
			t.Errorf("p%v = %v, want %v", p, got, want)
		}
	}
	if v[0] != 40 || Quantile(nil, 0.5) != 0 {
		t.Error("the input was changed, or no values did not give 0")
	}
}
