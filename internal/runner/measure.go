package runner

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// measurer is what a measure_response step needs from the session (session.Session on a tizen devtools target).
type measurer interface {
	SlowCPU(ctx context.Context, rate int) (float64, func() error, error)
	MeasureRound(ctx context.Context, keys []string, presses int, in *selector.Selector) ([]webtv.KeyTimes, error)
}

// layerReader is what a measure_layers step needs from the session (session.Session on a tizen devtools target).
type layerReader interface {
	MeasureLayers(ctx context.Context) (webtv.LayerReport, error)
}

// ResponseResult is what a measure_response step measured.
type ResponseResult struct {
	Browser     string         `json:"browser"`
	In          string         `json:"in,omitempty"`
	Presses     int            `json:"presses"`
	LimitMs     int            `json:"limitMs,omitempty"`
	CPUSlowdown SlowdownResult `json:"cpuSlowdown"`
	Rounds      []RoundResult  `json:"rounds"`
}

// SlowdownResult is the slowdown asked for and the one measured in the page.
type SlowdownResult struct {
	Asked    int     `json:"asked"`
	Measured float64 `json:"measured,omitempty"`
}

// RoundResult is one round of presses.
type RoundResult struct {
	Keys []KeyResult `json:"keys"`
}

// KeyResult is one key of a round. The five times are nil (left out, never 0) for every key of a round in which
// any press had no response: a late change can belong to another press.
type KeyResult struct {
	Key        string   `json:"key"`
	MedianMs   *float64 `json:"medianMs,omitempty"`
	FastestMs  *float64 `json:"fastestMs,omitempty"`
	SlowestMs  *float64 `json:"slowestMs,omitempty"`
	P10Ms      *float64 `json:"p10Ms,omitempty"`
	P90Ms      *float64 `json:"p90Ms,omitempty"`
	Responses  int      `json:"responses"`
	NoResponse int      `json:"noResponse"`
}

const noResponseWant = "a change within 2 s"

const stylesheetHint = `a change made only by a stylesheet rule or element.animate() is not seen with "in"; moving the focus is seen, also when only a :focus rule changes the look`

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func ptr(v float64) *float64 { r := round1(v); return &r }

// roundOf turns the times of a round into its result. dead reports that a key had a press without a response.
func roundOf(kts []webtv.KeyTimes, keep func(key string) bool) (rr RoundResult, dead bool) {
	for _, k := range kts {
		if k.NoResponse > 0 {
			dead = true
		}
	}
	rr.Keys = []KeyResult{}
	for _, k := range kts {
		if keep != nil && !keep(k.Key) && k.NoResponse == 0 {
			continue
		}
		kr := KeyResult{Key: k.Key, Responses: len(k.Ms), NoResponse: k.NoResponse}
		if !dead && len(k.Ms) > 0 {
			kr.MedianMs = ptr(webtv.Quantile(k.Ms, 0.5))
			kr.FastestMs = ptr(slices.Min(k.Ms))
			kr.SlowestMs = ptr(slices.Max(k.Ms))
			kr.P10Ms = ptr(webtv.Quantile(k.Ms, 0.1))
			kr.P90Ms = ptr(webtv.Quantile(k.Ms, 0.9))
		}
		rr.Keys = append(rr.Keys, kr)
	}
	return rr, dead
}

// leftMessage is the failure of a round with a key that had no response.
func leftMessage(kts []webtv.KeyTimes, withIn bool) string {
	var parts []string
	for _, k := range kts {
		if k.NoResponse > 0 {
			parts = append(parts, fmt.Sprintf("%s: no response within 2 s in %d of %d presses", k.Key, k.NoResponse, k.NoResponse+len(k.Ms)))
		}
	}
	msg := strings.Join(parts, "; ")
	if withIn {
		msg += "; " + stylesheetHint
	}
	return msg
}

// median is the median of a key's presses as the report shows it, one decimal: the limit is held against the number the
// reader sees (callers only use it for a round without a dead key).
func median(k webtv.KeyTimes) float64 { return round1(webtv.Quantile(k.Ms, 0.5)) }

// skipMeasure skips an optional step, with --allow-optional, when the browser turns out to lack what the step needs.
func (e *executor) skipMeasure(s testspec.Step, sr *StepResult, err error) bool {
	if !s.Optional || !e.r.o.AllowOptional || errcode.CodeOf(err) != errcode.UnsupportedCapability {
		return false
	}
	sr.Status, sr.Message = StepSkipped, errMsg(err)
	sr.Response, sr.Layers = nil, nil
	return true
}

// measureResponse runs a measure_response step: the slowdown once, round 1, and round 2 when the limit was exceeded.
// acted reports that it came to the keys.
func (e *executor) measureResponse(ctx, parent context.Context, s testspec.Step, sr *StepResult, out *attemptOut) (acted bool) {
	r := s.Response
	res := &ResponseResult{Browser: e.engine, Presses: r.Presses, LimitMs: r.LimitMs, CPUSlowdown: SlowdownResult{Asked: r.CPUSlowdown}, Rounds: []RoundResult{}}
	if r.In != nil {
		res.In = selectorSummary(*r.In)
	}
	sr.Response = res
	expected := noResponseWant
	if r.LimitMs > 0 {
		expected = fmt.Sprintf("median of at most %d ms", r.LimitMs)
	}
	fail := func(msg, want string) {
		sr.Status, sr.ErrorCode, sr.Message, sr.Outcome = StepFailed, string(errcode.AssertionFailed), msg, ""
		sr.Expected, sr.Actual = want, msg
	}
	failWith := func(err error) {
		if e.skipMeasure(s, sr, err) {
			return
		}
		outcome := ""
		if errcode.CodeOf(err) == errcode.UncertainOutcome {
			outcome = string(errcode.Unknown) // the page may have seen the key: never retried
		}
		failErr(ctx, parent, sr, err, outcome)
		sr.Expected, sr.Actual = expected, sr.Message
	}

	measured, restore, err := e.measure.SlowCPU(ctx, r.CPUSlowdown)
	defer func() { // before the error below is looked at: a cancelled call may already have slowed the page
		if restore == nil {
			return
		}
		rerr := restore()
		if rerr == nil {
			return
		}
		// The next steps would run slowed. A failure of the step itself stays the step's; an expected one must not hide this.
		slowed := "the page may still be slowed: " + errMsg(rerr)
		out.restoreErrs = append(out.restoreErrs, sr.ID+": "+slowed)
		if sr.Status == StepPassed || sr.Status == StepSkipped {
			sr.Status = ""
			failWith(rerr)
			return
		}
		sr.Warnings = append(sr.Warnings, slowed) // stays in the report when a later attempt passes
	}()
	if err != nil {
		failWith(err)
		return false
	}
	res.CPUSlowdown.Measured = round1(measured)
	if r.CPUSlowdown > 1 && measured < 0.75*float64(r.CPUSlowdown) {
		sr.Warnings = append(sr.Warnings, fmt.Sprintf("cpuSlowdown: asked %dx, measured %.1fx; compare only runs with the same browser and machine", r.CPUSlowdown, measured))
	}
	if r.CPUSlowdown > 1 && measured > 1.25*float64(r.CPUSlowdown) {
		sr.Warnings = append(sr.Warnings, fmt.Sprintf("cpuSlowdown: asked %dx, measured %.1fx: the times are longer than at %dx; compare only runs with the same browser, the same machine and a similar measured slowdown", r.CPUSlowdown, measured, r.CPUSlowdown))
	}

	presses := 0
	countPresses := func(kts []webtv.KeyTimes) {
		for _, k := range kts {
			presses += len(k.Ms) + k.NoResponse
		}
	}
	defer func() { e.tl.measure(r.Keys, presses) }()

	k1, err := e.measure.MeasureRound(ctx, r.Keys, r.Presses, r.In)
	countPresses(k1)
	if err != nil {
		failWith(err)
		return k1 != nil // nil: it failed before its first key
	}
	rr, dead := roundOf(k1, nil)
	res.Rounds = append(res.Rounds, rr)
	if r.LimitMs > 0 && !s.Optional {
		out.required++
	}
	if dead {
		fail(leftMessage(k1, r.In != nil), noResponseWant)
		return true
	}
	if r.LimitMs == 0 {
		sr.Status = StepPassed
		return true
	}
	limit := float64(r.LimitMs)
	over := map[string]float64{} // the median of round 1, by key
	for _, k := range k1 {
		if m := median(k); m > limit {
			over[k.Key] = m
		}
	}
	if len(over) == 0 {
		sr.Status = StepPassed
		return true
	}

	k2, err := e.measure.MeasureRound(ctx, r.Keys, r.Presses, r.In)
	countPresses(k2)
	if err != nil {
		failWith(err)
		return true
	}
	rr2, dead2 := roundOf(k2, func(key string) bool { _, ok := over[key]; return ok })
	res.Rounds = append(res.Rounds, rr2)
	if dead2 {
		fail(leftMessage(k2, r.In != nil), noResponseWant)
		return true
	}
	var failed []string
	for _, k := range k2 {
		first, ok := over[k.Key]
		if !ok {
			continue
		}
		second := median(k)
		if second > limit {
			failed = append(failed, fmt.Sprintf("%s: median %.1f ms, then %.1f ms; the limit is %d ms", k.Key, first, second, r.LimitMs))
		} else {
			sr.Warnings = append(sr.Warnings, fmt.Sprintf("%s: median %.1f ms, then %.1f ms: close to the limit of %d ms", k.Key, first, second, r.LimitMs))
		}
	}
	if len(failed) > 0 {
		fail(strings.Join(failed, "; "), expected)
		return true
	}
	sr.Status = StepPassed
	return true
}

// LayersResult is what a measure_layers step read.
type LayersResult struct {
	Browser        string        `json:"browser"`
	All            int           `json:"all"`
	Drawing        int           `json:"drawing"`
	EstimatedBytes int64         `json:"estimatedBytes"`
	MaxLayers      int           `json:"maxLayers,omitempty"`
	Largest        []LayerResult `json:"largest"`
}

// LayerResult is one of the largest drawing layers.
type LayerResult struct {
	Width          int      `json:"width"`
	Height         int      `json:"height"`
	EstimatedBytes int64    `json:"estimatedBytes"`
	Reasons        []string `json:"reasons"`
	Tag            string   `json:"tag,omitempty"`
	ID             string   `json:"id,omitempty"`
	Classes        []string `json:"classes,omitempty"`
}

const (
	largestInMessage = 3
	maxNameBytes     = 100
	maxClasses       = 10
)

// cutName cuts a tag, id or class to at most maxNameBytes bytes on a rune boundary.
func cutName(s string) string {
	if len(s) <= maxNameBytes {
		return s
	}
	n := maxNameBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// describe is a layer as the failure message names it: 1920x1080 div#grid.row (RootScroller).
func (l LayerResult) describe() string {
	el := "(no element)"
	if l.Tag != "" || l.ID != "" || len(l.Classes) > 0 {
		el = l.Tag
		if l.ID != "" {
			el += "#" + l.ID
		}
		for _, c := range l.Classes {
			el += "." + c
		}
	}
	out := fmt.Sprintf("%dx%d %s", l.Width, l.Height, el)
	if len(l.Reasons) > 0 {
		out += " (" + strings.Join(l.Reasons, " + ") + ")"
	}
	return out
}

// measureLayers runs a measure_layers step: it reads the layer list once and, with a maximum, compares the layers that draw.
func (e *executor) measureLayers(ctx, parent context.Context, s testspec.Step, sr *StepResult, out *attemptOut) {
	maxLayers := s.Layers.MaxLayers
	rep, err := e.layers.MeasureLayers(ctx)
	if err != nil {
		if e.skipMeasure(s, sr, err) {
			return
		}
		failErr(ctx, parent, sr, err, "")
		if maxLayers > 0 {
			sr.Expected = fmt.Sprintf("at most %d drawing layers", maxLayers)
			sr.Actual = sr.Message
		}
		return
	}
	res := &LayersResult{Browser: e.engine, All: rep.All, Drawing: rep.Drawing, EstimatedBytes: rep.EstimatedBytes, MaxLayers: maxLayers, Largest: []LayerResult{}}
	clean := func(s string) string { // before a name is split or cut: a part of a secret value would stay
		return redact.Text(s, redact.Policy{SecretValues: e.r.secrets})
	}
	for _, l := range rep.Largest {
		lr := LayerResult{Width: l.Width, Height: l.Height, EstimatedBytes: l.EstimatedBytes, Reasons: l.Reasons, Tag: cutName(clean(l.Tag)), ID: cutName(clean(l.ID))}
		for _, c := range strings.Fields(clean(l.Class)) {
			if len(lr.Classes) == maxClasses {
				break
			}
			lr.Classes = append(lr.Classes, cutName(c))
		}
		if lr.Reasons == nil {
			lr.Reasons = []string{}
		}
		res.Largest = append(res.Largest, lr)
	}
	sr.Layers = res
	if maxLayers > 0 && !s.Optional {
		out.required++
	}
	if maxLayers == 0 || rep.Drawing <= maxLayers {
		sr.Status = StepPassed
		return
	}
	var top []string
	for _, l := range res.Largest[:min(largestInMessage, len(res.Largest))] {
		top = append(top, l.describe())
	}
	msg := fmt.Sprintf("%d layers draw; the maximum is %d (%s). Largest: %s", rep.Drawing, maxLayers, e.engine, strings.Join(top, ", "))
	sr.Status, sr.ErrorCode, sr.Message, sr.Outcome = StepFailed, string(errcode.AssertionFailed), msg, ""
	sr.Expected, sr.Actual = fmt.Sprintf("at most %d drawing layers", maxLayers), msg
}
