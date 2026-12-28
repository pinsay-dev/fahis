package runner

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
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

// consoleWorkWithin is how long reading and masking the console may take together; a variable so that a test can
// shorten it.
var consoleWorkWithin = 1800 * time.Millisecond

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
	began := time.Now()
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
	masker.HideSecrets(e.r.secrets)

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
	type group struct {
		row         EvidenceRow
		first, last int // the places of its first and last line in candidates
		count       int
	}
	type groupKey struct {
		level, source, text, places string
		shortened                   bool
	}
	type rawKey struct{ level, source, text, url, places string }
	// The report replaces the run's secrets once more, with redact.Text: lines that only then look alike are one row.
	shown := redact.SecretReplacer(e.r.secrets).Replace
	masked := map[rawKey]EvidenceRow{}
	byKey := map[groupKey]*group{}
	var groups []*group
	// add masks one line and puts it in its row; false when the time is over.
	add := func(i int) bool {
		if time.Since(began) >= consoleWorkWithin {
			ev.Incomplete = true
			return false
		}
		entry := candidates[i]
		var row EvidenceRow
		if entry.Render == nil {
			var places strings.Builder
			for _, p := range entry.Places {
				places.WriteString(strconv.Quote(p.Func) + " " + strconv.Quote(p.URL) + " " + strconv.Itoa(p.Line) + ":" + strconv.Itoa(p.Col) + "\n")
			}
			rk := rawKey{entry.Level, entry.Source, entry.Text, entry.URL, places.String()}
			cached, ok := masked[rk]
			if ok {
				row = cached
			} else {
				row = maskEntry(masker, entry)
				masked[rk] = row
			}
		} else {
			row = maskEntry(masker, entry)
		}
		places := make([]string, len(row.Places))
		for j, p := range row.Places {
			places[j] = shown(p)
		}
		gk := groupKey{row.Level, row.Source, shown(row.Text), strings.Join(places, "\n"), row.Shortened}
		if g, ok := byKey[gk]; ok {
			g.count++
			g.first = min(g.first, i)
			return true
		}
		g := &group{row: row, first: i, last: i, count: 1}
		byKey[gk] = g
		groups = append(groups, g)
		return true
	}
	// The time can end before every line is masked, so the lines go in the order of their worth: the newest ones, then the
	// older errors until they have their rows, then the others from the newest to the oldest. Lines of one row have one
	// level, so each row still meets its lines from the last to the first.
	newest := max(0, len(candidates)-consoleMaxLines)
	inTime := true
	for i := len(candidates) - 1; i >= newest && inTime; i-- {
		inTime = add(i)
	}
	recent, olderFrom := len(groups), newest
	for i := newest - 1; i >= 0 && inTime && len(groups)-recent < consoleMaxOldErrors; i-- {
		olderFrom = i // the older errors from here on are done
		if candidates[i].Level == "error" {
			inTime = add(i)
		}
	}
	older := groups[recent:] // the newest first
	// With all rows taken by newer lines, one that is no error can only add to a row: it waits for the errors.
	var rest []int
	for i := newest - 1; i >= 0 && inTime; i-- {
		isError := candidates[i].Level == "error"
		if isError && i >= olderFrom {
			continue
		}
		for len(older) > 0 && older[0].last > i {
			older = older[1:]
		}
		if !isError && len(groups)-len(older) >= consoleMaxLines {
			rest = append(rest, i)
			continue
		}
		inTime = add(i)
	}
	for k := 0; k < len(rest) && inTime; k++ {
		inTime = add(rest[k])
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].last > groups[j].last })
	var kept []*group
	olderErrors := 0
	for i, g := range groups {
		switch {
		case i < consoleMaxLines:
			kept = append(kept, g)
		case g.row.Level == "error" && olderErrors < consoleMaxOldErrors:
			kept = append(kept, g)
			olderErrors++
		}
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].first < kept[j].first })
	shownLines := 0
	for _, g := range kept {
		shownLines += g.count
		row := g.row
		row.At = candidates[g.first].At
		if g.count > 1 {
			row.Count = g.count
			at := candidates[g.last].At
			row.LastAt = &at
		}
		res.rows = append(res.rows, row)
	}
	res.cutConsole = len(candidates) - shownLines
	res.ev = ev
	return res
}

// maskEntry is one console line as a row, with every private value masked.
func maskEntry(m *redact.LineMasker, entry webtv.ConsoleEntry) EvidenceRow {
	row := EvidenceRow{Kind: "console", At: entry.At, Level: entry.Level, Source: entry.Source}
	text, places, cut := entry.Text, entry.Places, false
	if entry.Render != nil {
		text, places, cut = entry.Render(m.Known)
	}
	if entry.Source == "browser" && entry.URL != "" {
		text += " " + entry.URL
	}
	if cut {
		row.Text, row.Shortened = m.CutLine(text, consoleTextLimit)
	} else {
		row.Text, row.Shortened = m.Line(text, consoleTextLimit)
	}
	for _, p := range places {
		fn, _ := m.Line(p.Func, consoleFuncLimit)
		url, _ := m.Line(p.URL, consoleURLLimit)
		loc := url + ":" + strconv.Itoa(p.Line) + ":" + strconv.Itoa(p.Col)
		if p.Func != "" {
			loc = fn + " (" + loc + ")"
		}
		row.Places = append(row.Places, m.Secrets(loc)) // a line number can be a secret too
	}
	return row
}
