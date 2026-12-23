package webtv

import (
	"encoding/json"
	"slices"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// anchorMessage is the console.timeStamp text scripts/watch.js writes: it ties the page's clock to the trace's.
const anchorMessage = "fahis-anchor"

// traceEvent is one event of the browser's trace; times are microseconds.
type traceEvent struct {
	Name string          `json:"name"`
	Ts   float64         `json:"ts"`
	Dur  float64         `json:"dur"`
	Args json.RawMessage `json:"args"`
}

func (e traceEvent) end() float64 { return e.Ts + e.Dur }

// data returns args.data.type and args.data.message, "" when absent.
func (e traceEvent) data() (typ, message string) {
	var a struct {
		Data struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"data"`
	}
	if json.Unmarshal(e.Args, &a) != nil {
		return "", ""
	}
	return a.Data.Type, a.Data.Message
}

// isCommit reports the end of the page's own work on a frame: "Commit" in current Chrome, "CompositeLayers" in
// Chromium 63.
func (e traceEvent) isCommit() bool { return e.Name == "Commit" || e.Name == "CompositeLayers" }

// pressTime is the time in ms from the one key press in events to the end of the page's work on the frame that shows
// the change. sinceAnchor nil = any change on the page: the last commit before the first drawn frame after the key (a
// commit that draws nothing does not count). sinceAnchor set = the change scripts/watch.js saw that many ms after its
// anchor: the first commit that ends after it. answered is false when no frame was drawn after the key.
func pressTime(events []traceEvent, sinceAnchor *float64) (ms float64, answered bool, err error) {
	ev := slices.Clone(events)
	slices.SortStableFunc(ev, func(a, b traceEvent) int {
		switch {
		case a.Ts < b.Ts:
			return -1
		case a.Ts > b.Ts:
			return 1
		}
		return 0
	})
	key, anchor := -1, -1
	for i, e := range ev {
		switch e.Name {
		case "EventDispatch":
			if typ, _ := e.data(); typ == "keydown" && key < 0 {
				key = i
			}
		case "TimeStamp":
			if _, msg := e.data(); msg == anchorMessage {
				anchor = i
			}
		}
	}
	if key < 0 {
		return 0, false, errcode.New(errcode.DriverError, "the browser's trace does not show the key press")
	}
	start := ev[key].Ts
	if sinceAnchor != nil {
		if anchor < 0 {
			return 0, false, errcode.New(errcode.DriverError, "the browser's trace does not show Fahis's time mark")
		}
		changed := max(start, ev[anchor].Ts+*sinceAnchor*1000)
		for _, e := range ev {
			if e.isCommit() && e.end() >= changed {
				return (e.end() - start) / 1000, true, nil
			}
		}
		return 0, false, errcode.New(errcode.DriverError, "the browser's trace does not show the frame of the change")
	}
	draw := -1.0
	for _, e := range ev {
		if e.Name == "DrawFrame" && e.Ts > start {
			draw = e.Ts
			break
		}
	}
	if draw < 0 {
		return 0, false, nil
	}
	last := draw // a frame without a commit after the key: its draw time
	for _, e := range ev {
		if e.isCommit() && e.Ts > start && e.end() <= draw {
			last = e.end()
		}
	}
	return (last - start) / 1000, true, nil
}

// quantile is the p-quantile (0..1) of v with linear interpolation; 0 for no values.
func quantile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(v))
	i := float64(len(s)-1) * p
	l := int(i)
	h := min(l+1, len(s)-1)
	return s[l] + (s[h]-s[l])*(i-float64(l))
}
