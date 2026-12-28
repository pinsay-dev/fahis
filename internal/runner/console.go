package runner

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/target"
)

const (
	consoleReadTimeout   = 1200 * time.Millisecond
	consoleMaxLines      = 100
	consoleMaxOldErrors  = 20
	consoleTextLimit     = 500
	consoleFuncLimit     = 100
	consoleURLLimit      = 200
	consoleApproxOver    = 50 * time.Millisecond
	consoleTooManyValues = "too_many_values"
)

// consoleResult is what reading the page's console adds to one attempt's evidence.
type consoleResult struct {
	ev            *ConsoleEvidence
	rows          []EvidenceRow
	pageErrors    int
	consoleLines  int
	cutConsole    int
	earlierLines  int
	earlierErrors int
	tooLong       int
	clockErr      time.Duration
	approximate   bool
}

// readConsole reads the page's console for a failed attempt when privacy.failureConsole asks for it. parent is the run's
// context: the attempt's own may have ended.
func (e *executor) readConsole(parent context.Context, op *target.Opened, failedAt time.Time) *consoleResult {
	mode := ""
	switch setting := e.r.o.Config.Privacy.FailureConsole; setting {
	case "errors", "all":
		mode = setting
	}
	browser := canReadConsole(op)
	res := &consoleResult{}
	if !browser {
		if mode != "" {
			res.ev = &ConsoleEvidence{Status: "unsupported", Mode: mode}
		}
		return res
	}
	if mode == "" {
		res.ev = &ConsoleEvidence{Status: "off"}
		return res
	}

	ctx, cancel := context.WithTimeout(parent, consoleReadTimeout)
	defer cancel()
	log, err := op.Session.ReadConsole(ctx)
	if err != nil {
		reason := webtv.ConsoleClosed
		var ce *webtv.ConsoleError
		switch {
		case errors.As(err, &ce):
			reason = ce.Reason
		case ctx.Err() != nil:
			reason = webtv.ConsoleNoAnswer
		}
		res.ev = &ConsoleEvidence{Status: "failed", Mode: mode, Reason: reason}
		return res
	}

	values, complete := op.Session.SeenValues()
	if !complete {
		res.ev = &ConsoleEvidence{Status: "failed", Mode: mode, Reason: consoleTooManyValues}
		return res
	}
	values = append(values, e.r.secrets...)
	masker, err := redact.NewLineMasker(values)
	if err != nil {
		res.ev = &ConsoleEvidence{Status: "failed", Mode: mode, Reason: consoleTooManyValues}
		return res
	}

	clockErr := log.ClockError
	approximate := clockErr <= 0 || clockErr > consoleApproxOver
	ev := &ConsoleEvidence{Status: "read", Mode: mode, Approximate: approximate, BrowserFull: log.Full}
	if clockErr > 0 {
		ev.ClockErrorMs = int((clockErr + time.Millisecond - 1) / time.Millisecond)
	}

	attemptStart := e.tl.attemptStart
	start := attemptStart.Add(-clockErr)
	end := failedAt.Add(clockErr)

	var candidates []webtv.ConsoleEntry
	for _, entry := range log.Entries {
		if entry.At.After(end) {
			continue
		}
		if mode == "errors" && entry.Level != "error" {
			continue
		}
		if entry.At.Before(start) {
			res.earlierLines++
			if entry.Level == "error" {
				res.earlierErrors++
			}
			continue
		}
		candidates = append(candidates, entry)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].At.Before(candidates[j].At)
	})
	for _, entry := range candidates {
		if entry.Level == "error" {
			res.pageErrors++
		}
	}
	res.consoleLines = len(candidates)

	keep := make([]bool, len(candidates))
	from := len(candidates) - consoleMaxLines
	if from < 0 {
		from = 0
	}
	for i := from; i < len(candidates); i++ {
		keep[i] = true
	}
	olderErrors := 0
	for i := from - 1; i >= 0 && olderErrors < consoleMaxOldErrors; i-- {
		if candidates[i].Level == "error" {
			keep[i] = true
			olderErrors++
		}
	}
	kept := 0
	for _, ok := range keep {
		if ok {
			kept++
		}
	}
	res.cutConsole = len(candidates) - kept
	res.tooLong = log.TooLong
	res.clockErr = clockErr
	res.approximate = approximate

	if !log.PageStart.IsZero() && log.PageStart.After(attemptStart.Add(clockErr)) {
		ev.Reloaded = true
	}
	if !log.PageStart.IsZero() && !log.PageStart.After(end) {
		res.rows = append(res.rows, EvidenceRow{Kind: "page_start", At: log.PageStart})
	}
	if !log.PageLoaded.IsZero() && !log.PageLoaded.After(end) {
		res.rows = append(res.rows, EvidenceRow{Kind: "page_loaded", At: log.PageLoaded})
	}
	for i, entry := range candidates {
		if !keep[i] {
			continue
		}
		row := EvidenceRow{Kind: "console", At: entry.At, Level: entry.Level, Source: entry.Source}
		text, places, cut := entry.Text, entry.Places, false
		if entry.Render != nil {
			text, places, cut = entry.Render(masker.Known)
		}
		if entry.Source == "browser" && entry.URL != "" {
			text += " " + entry.URL
		}
		if cut {
			row.Text, row.Shortened = masker.CutLine(text, consoleTextLimit)
		} else {
			row.Text, row.Shortened = masker.Line(text, consoleTextLimit)
		}
		for _, p := range places {
			fn, _ := masker.Line(p.Func, consoleFuncLimit)
			url, _ := masker.Line(p.URL, consoleURLLimit)
			loc := url + ":" + strconv.Itoa(p.Line) + ":" + strconv.Itoa(p.Col)
			if p.Func != "" {
				loc = fn + " (" + loc + ")"
			}
			row.Places = append(row.Places, loc)
		}
		res.rows = append(res.rows, row)
	}
	res.ev = ev
	return res
}
