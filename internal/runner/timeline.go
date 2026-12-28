package runner

import (
	"context"
	"sort"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// Evidence is what Fahis did up to a failed step, oldest first.
type Evidence struct {
	StepID   string           `json:"stepId"`
	FailedAt time.Time        `json:"failedAt"`
	Keys     string           `json:"keys"` // on, off or unavailable (a worker target)
	Counts   EvidenceCounts   `json:"counts"`
	Cut      *EvidenceCut     `json:"cut,omitempty"`
	Console  *ConsoleEvidence `json:"console,omitempty"`
	Rows     []EvidenceRow    `json:"rows"`
}

// EvidenceCounts are the totals over the whole attempt, including cut rows.
type EvidenceCounts struct {
	Keys         int `json:"keys"`                   // presses of confirmed key commands (repeats added), cut rows included
	NotConfirmed int `json:"notConfirmed,omitempty"` // key commands that failed or got no reply, cut rows included
	PageErrors   int `json:"pageErrors,omitempty"`   // of this attempt, rows that were cut included
	ConsoleLines int `json:"consoleLines,omitempty"` // the same, all levels the setting records
}

// EvidenceCut says how many rows were dropped from the front of each list.
type EvidenceCut struct {
	KeyRows       int `json:"keyRows,omitempty"`
	StepRows      int `json:"stepRows,omitempty"`
	ConsoleLines  int `json:"consoleLines,omitempty"`
	EarlierLines  int `json:"earlierLines,omitempty"`
	EarlierErrors int `json:"earlierErrors,omitempty"`
	TooLong       int `json:"tooLong,omitempty"`
}

// EvidenceRow is one step start, key command, text entry, measurement, page load or console line.
type EvidenceRow struct {
	Kind           string     `json:"kind"` // step, key, text, measure, page_start, page_loaded or console
	At             time.Time  `json:"at"`
	BeforeMs       int64      `json:"beforeFailureMs"`
	Step           string     `json:"step,omitempty"`
	Op             string     `json:"op,omitempty"`
	Key            string     `json:"key,omitempty"`
	Keys           []string   `json:"keys,omitempty"`
	Repeat         int        `json:"repeat,omitempty"` // over 1 only
	Presses        int        `json:"presses,omitempty"`
	Confirmed      *bool      `json:"confirmed,omitempty"` // key and text
	ReplyMs        *int64     `json:"replyMs,omitempty"`   // only when confirmed
	Level          string     `json:"level,omitempty"`
	Source         string     `json:"source,omitempty"`
	Text           string     `json:"text,omitempty"`
	Places         []string   `json:"places,omitempty"`
	Shortened      bool       `json:"shortened,omitempty"`
	OrderUncertain bool       `json:"orderUncertain,omitempty"`
	Count          int        `json:"count,omitempty"`               // console: how many lines this row stands for, over 1 only
	LastAt         *time.Time `json:"lastAt,omitempty"`              // console: when the last of them came
	LastBeforeMs   *int64     `json:"lastBeforeFailureMs,omitempty"` // the same, before the failure
}

// ConsoleEvidence is whether and how the page's console was read (privacy.failureConsole).
type ConsoleEvidence struct {
	Status       string `json:"status"`           // off, read, failed or unsupported
	Mode         string `json:"mode,omitempty"`   // errors or all
	Reason       string `json:"reason,omitempty"` // failed: a webtv.Console… reason, or too_many_values
	ClockErrorMs int    `json:"clockErrorMs,omitempty"`
	Approximate  bool   `json:"approximate,omitempty"`
	Reloaded     bool   `json:"reloaded,omitempty"`
	BrowserFull  bool   `json:"browserFull,omitempty"`
	Incomplete   bool   `json:"incomplete,omitempty"` // not every line could be masked in time
}

const maxEvidenceRows = 200 // of key, text and measure rows together, and of step rows

// timeline records the step starts and the sent keys of one attempt, keeping bounded lists.
type timeline struct {
	keys string // Evidence.Keys: "on" or "unavailable"

	steps   []EvidenceRow
	actions []EvidenceRow // key, text and measure rows
	cutStep int
	cutAct  int

	currentStep  string
	stepAt       time.Time // start time of the current step (the measure row's time)
	attemptStart time.Time
	counts       EvidenceCounts
}

// cutEvidenceRows drops rows from the front beyond maxEvidenceRows and counts them.
func cutEvidenceRows(rows []EvidenceRow, cut *int) []EvidenceRow {
	if len(rows) <= maxEvidenceRows {
		return rows
	}
	drop := len(rows) - maxEvidenceRows
	*cut += drop
	n := copy(rows, rows[drop:])
	for i := n; i < len(rows); i++ {
		rows[i] = EvidenceRow{}
	}
	return rows[:n]
}

// startStep notes the start of a step. A nil timeline does nothing.
func (tl *timeline) startStep(id, op string) {
	if tl == nil {
		return
	}
	at := time.Now()
	tl.currentStep = id
	tl.stepAt = at
	tl.steps = append(tl.steps, EvidenceRow{Kind: "step", At: at, Step: id, Op: op})
	tl.steps = cutEvidenceRows(tl.steps, &tl.cutStep)
}

// sent notes one key command or text entry. A nil timeline does nothing.
func (tl *timeline) sent(s session.Sent) {
	if tl == nil || tl.keys != "on" {
		return
	}
	row := EvidenceRow{At: s.At, Step: tl.currentStep}
	confirmed := s.Confirmed
	row.Confirmed = &confirmed
	if confirmed {
		ms := s.Took.Milliseconds()
		row.ReplyMs = &ms
	}
	switch s.Op {
	case action.OpPressDPad, action.OpPressKey:
		row.Kind = "key"
		row.Key = s.Key
		if s.Repeat > 1 {
			row.Repeat = s.Repeat
		}
		if confirmed {
			n := s.Repeat
			if n < 1 {
				n = 1
			}
			tl.counts.Keys += n
		} else {
			tl.counts.NotConfirmed++
		}
	case action.OpFill, action.OpEraseText:
		row.Kind = "text"
		row.Op = s.Op
	default:
		return
	}
	tl.actions = append(tl.actions, row)
	tl.actions = cutEvidenceRows(tl.actions, &tl.cutAct)
}

// measure notes a measure_response step's measured presses. A nil timeline does nothing.
func (tl *timeline) measure(keys []string, presses int) {
	if tl == nil || tl.keys != "on" {
		return
	}
	tl.actions = append(tl.actions, EvidenceRow{
		Kind: "measure", At: tl.stepAt, Step: tl.currentStep,
		Keys: append([]string(nil), keys...), Presses: presses,
	})
	tl.actions = cutEvidenceRows(tl.actions, &tl.cutAct)
}

// evidence builds the attempt's evidence as a fixed snapshot of what was noted so far.
func (tl *timeline) evidence(stepID string, failedAt time.Time, c *consoleResult) *Evidence {
	if tl == nil {
		return nil
	}
	replaced := map[string]bool{}
	for _, r := range tl.actions {
		if r.Kind == "text" || r.Kind == "measure" {
			replaced[r.Step] = true
		}
	}
	rows := make([]EvidenceRow, 0, len(tl.actions)+len(tl.steps))
	rows = append(rows, tl.actions...)
	for _, r := range tl.steps {
		if r.Kind == "step" && replaced[r.Step] {
			continue
		}
		rows = append(rows, r)
	}
	if c != nil {
		rows = append(rows, c.rows...)
		for i := range rows {
			if rows[i].Kind != "page_start" && rows[i].Kind != "page_loaded" && rows[i].Kind != "console" {
				continue
			}
			if c.approximate {
				rows[i].OrderUncertain = true
				continue
			}
			for _, r := range rows {
				if r.Kind != "key" && r.Kind != "text" {
					continue
				}
				d := rows[i].At.Sub(r.At)
				if d < 0 {
					d = -d
				}
				if d < c.clockErr {
					rows[i].OrderUncertain = true
					break
				}
				if rows[i].LastAt != nil {
					d = rows[i].LastAt.Sub(r.At)
					if d < 0 {
						d = -d
					}
					if d < c.clockErr {
						rows[i].OrderUncertain = true
						break
					}
				}
			}
		}
	}
	rank := func(kind string) int {
		switch kind {
		case "step":
			return 0
		case "key", "text", "measure":
			return 1
		case "page_start", "page_loaded":
			return 2
		case "console":
			return 3
		}
		return 4
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].At.Equal(rows[j].At) {
			return rank(rows[i].Kind) < rank(rows[j].Kind)
		}
		return rows[i].At.Before(rows[j].At)
	})
	for i := range rows {
		ms := failedAt.Sub(rows[i].At).Milliseconds()
		if ms < 0 {
			ms = 0
		}
		rows[i].BeforeMs = ms
		if rows[i].LastAt != nil {
			lastMs := failedAt.Sub(*rows[i].LastAt).Milliseconds()
			if lastMs < 0 {
				lastMs = 0
			}
			rows[i].LastBeforeMs = &lastMs
			lastAt := rows[i].LastAt.UTC().Truncate(time.Millisecond)
			rows[i].LastAt = &lastAt
		}
		rows[i].At = rows[i].At.UTC().Truncate(time.Millisecond)
	}
	counts := tl.counts
	cutConsole, earlierLines, earlierErrors, tooLong := 0, 0, 0, 0
	if c != nil {
		counts.PageErrors = c.pageErrors
		counts.ConsoleLines = c.consoleLines
		cutConsole, earlierLines, earlierErrors, tooLong = c.cutConsole, c.earlierLines, c.earlierErrors, c.tooLong
	}
	var cut *EvidenceCut
	if tl.cutAct > 0 || tl.cutStep > 0 || cutConsole > 0 || earlierLines > 0 || earlierErrors > 0 || tooLong > 0 {
		cut = &EvidenceCut{
			KeyRows: tl.cutAct, StepRows: tl.cutStep, ConsoleLines: cutConsole,
			EarlierLines: earlierLines, EarlierErrors: earlierErrors, TooLong: tooLong,
		}
	}
	var ce *ConsoleEvidence
	if c != nil {
		ce = c.ev
	}
	return &Evidence{
		StepID:   stepID,
		FailedAt: failedAt.UTC().Truncate(time.Millisecond),
		Keys:     tl.keys,
		Counts:   counts,
		Cut:      cut,
		Console:  ce,
		Rows:     rows,
	}
}

// takeEvidence keeps what was sent up to the failed step, and stops noting: the keys of finally are not evidence.
func (e *executor) takeEvidence(parent context.Context, op *target.Opened, out *attemptOut, stepID string) {
	if e.tl == nil {
		return
	}
	failedAt := time.Now()
	if op.Session != nil {
		op.Session.OnSent(nil)
	}
	c := e.readConsole(parent, op, failedAt)
	out.Evidence = e.tl.evidence(stepID, failedAt, c)
}
