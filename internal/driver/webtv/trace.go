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
	Pid  int             `json:"pid"`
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

// pressTime is the time in ms from the arrival of the one key press in events to the end of the page's work on the
// frame that shows the change. keyAt is the ms from Fahis's time mark (the anchor) to the key event's own timeStamp, as
// the page's clock tells it: the key arrived then, even when the page was busy and the browser dispatched it later, so
// the time the key waited is counted. The dispatch (the first keydown EventDispatch) is the point after which commits
// and frames count, so a frame drawn between the arrival and the dispatch is never the answer. An arrival after the
// dispatch is clamped to it, up to 5 ms; a negative keyAt or a later arrival means the two clocks do not agree.
// sinceAnchor nil = any change on the page: the last commit before the first drawn frame after the dispatch (a commit
// that draws nothing does not count). Only events of the process that got the key count: the browser's own window and
// other pages draw into the same trace. sinceAnchor set = the change scripts/watch.js saw that many ms after its anchor:
// the first commit that ends after it. answered is false when no frame was drawn after the dispatch.
func pressTime(events []traceEvent, keyAt float64, sinceAnchor *float64) (ms float64, answered bool, err error) {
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
		if e.Name == "TimeStamp" {
			if _, msg := e.data(); msg == anchorMessage {
				anchor = i
			}
		}
	}
	if anchor < 0 {
		return 0, false, errcode.New(errcode.DriverError, "the browser's trace does not show Fahis's time mark")
	}
	pid := ev[anchor].Pid // the page's process: another page can get a key of its own
	for i, e := range ev {
		if e.Name == "EventDispatch" && e.Pid == pid {
			if typ, _ := e.data(); typ == "keydown" {
				key = i
				break
			}
		}
	}
	if key < 0 {
		return 0, false, errcode.New(errcode.DriverError, "the browser's trace does not show the key press")
	}
	start := ev[key].Ts
	arrived := ev[anchor].Ts + keyAt*1000
	if keyAt < 0 || arrived > start+5000 {
		return 0, false, errcode.New(errcode.DriverError, "the page's clock and the browser's trace do not agree on when the key arrived")
	}
	arrived = min(arrived, start)
	if sinceAnchor != nil {
		changed := max(start, ev[anchor].Ts+*sinceAnchor*1000)
		for _, e := range ev {
			if e.Pid == pid && e.isCommit() && e.end() >= changed {
				return (e.end() - arrived) / 1000, true, nil
			}
		}
		return 0, false, errcode.New(errcode.DriverError, "the browser's trace does not show the frame of the change")
	}
	draw := -1.0
	for _, e := range ev {
		if e.Pid == pid && e.Name == "DrawFrame" && e.Ts > start {
			draw = e.Ts
			break
		}
	}
	if draw < 0 {
		return 0, false, nil
	}
	last := draw // a frame without a commit after the key: its draw time
	for _, e := range ev {
		if e.Pid == pid && e.isCommit() && e.Ts > start && e.end() <= draw {
			last = e.end()
		}
	}
	return (last - arrived) / 1000, true, nil
}

// Quantile is the p-quantile (0..1) of v with linear interpolation; 0 for no values.
func Quantile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(v))
	i := float64(len(s)-1) * p
	l := int(i)
	h := min(l+1, len(s)-1)
	return s[l] + (s[h]-s[l])*(i-float64(l))
}
