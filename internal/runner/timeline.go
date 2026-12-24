package runner

import (
	"sort"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/session"
)

// Evidence is what Fahis did up to a failed step, oldest first.
type Evidence struct {
	StepID   string         `json:"stepId"`
	FailedAt time.Time      `json:"failedAt"`
	Keys     string         `json:"keys"` // on, off or unavailable (a worker target)
	Counts   EvidenceCounts `json:"counts"`
	Cut      *EvidenceCut   `json:"cut,omitempty"`
	Rows     []EvidenceRow  `json:"rows"`
}

// EvidenceCounts are the totals over the whole attempt, including cut rows.
type EvidenceCounts struct {
	Keys         int `json:"keys"`                   // presses of confirmed key commands (repeats added), cut rows included
	NotConfirmed int `json:"notConfirmed,omitempty"` // key commands that failed or got no reply, cut rows included
}

// EvidenceCut says how many rows were dropped from the front of each list.
type EvidenceCut struct {
	KeyRows  int `json:"keyRows,omitempty"`
	StepRows int `json:"stepRows,omitempty"`
}

// EvidenceRow is one step start, key command, text entry or measurement.
type EvidenceRow struct {
	Kind      string    `json:"kind"` // step, key, text or measure
	At        time.Time `json:"at"`
	BeforeMs  int64     `json:"beforeFailureMs"`
	Step      string    `json:"step,omitempty"`
	Op        string    `json:"op,omitempty"`
	Key       string    `json:"key,omitempty"`
	Keys      []string  `json:"keys,omitempty"`
	Repeat    int       `json:"repeat,omitempty"` // over 1 only
	Presses   int       `json:"presses,omitempty"`
	Confirmed *bool     `json:"confirmed,omitempty"` // key and text
	ReplyMs   *int64    `json:"replyMs,omitempty"`   // only when confirmed
}

const maxEvidenceRows = 200 // of key, text and measure rows together, and of step rows

// timeline records the step starts and the sent keys of one attempt, keeping bounded lists.
type timeline struct {
	keys string // Evidence.Keys: "on" or "unavailable"

	steps   []EvidenceRow
	actions []EvidenceRow // key, text and measure rows
	cutStep int
	cutAct  int

	currentStep string
	stepAt      time.Time // start time of the current step (the measure row's time)
	counts      EvidenceCounts

	built     *Evidence // set once evidence is taken; later notes would refresh it
	builtStep string
	builtAt   time.Time // original failedAt with its monotonic reading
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
	tl.refresh()
}

// sent notes one key command or text entry. A nil timeline does nothing.
func (tl *timeline) sent(s session.Sent) {
	if tl == nil {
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
	tl.refresh()
}

// measure notes a measure_response step's measured presses. A nil timeline does nothing.
func (tl *timeline) measure(keys []string, presses int) {
	if tl == nil {
		return
	}
	tl.actions = append(tl.actions, EvidenceRow{
		Kind: "measure", At: tl.stepAt, Step: tl.currentStep,
		Keys: append([]string(nil), keys...), Presses: presses,
	})
	tl.actions = cutEvidenceRows(tl.actions, &tl.cutAct)
	tl.refresh()
}

// evidence builds the attempt's evidence and keeps it current if another note arrives before OnSent(nil).
func (tl *timeline) evidence(stepID string, failedAt time.Time) *Evidence {
	if tl == nil {
		return nil
	}
	ev := tl.buildEvidence(stepID, failedAt)
	tl.built, tl.builtStep, tl.builtAt = ev, stepID, failedAt
	return ev
}

func (tl *timeline) refresh() {
	if tl == nil || tl.built == nil {
		return
	}
	*tl.built = *tl.buildEvidence(tl.builtStep, tl.builtAt)
}

func (tl *timeline) buildEvidence(stepID string, failedAt time.Time) *Evidence {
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
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].At.Equal(rows[j].At) {
			return rows[i].Kind == "step" && rows[j].Kind != "step"
		}
		return rows[i].At.Before(rows[j].At)
	})
	for i := range rows {
		rows[i].BeforeMs = failedAt.Sub(rows[i].At).Milliseconds()
		rows[i].At = rows[i].At.UTC().Truncate(time.Millisecond)
	}
	var cut *EvidenceCut
	if tl.cutAct > 0 || tl.cutStep > 0 {
		cut = &EvidenceCut{KeyRows: tl.cutAct, StepRows: tl.cutStep}
	}
	return &Evidence{
		StepID:   stepID,
		FailedAt: failedAt.UTC().Truncate(time.Millisecond),
		Keys:     tl.keys,
		Counts:   tl.counts,
		Cut:      cut,
		Rows:     rows,
	}
}

// evidence returns the timeline's evidence for stepID, or nil when failureKeys did not start one.
func (e *executor) evidence(stepID string, failedAt time.Time) *Evidence {
	if e.tl == nil {
		return nil
	}
	return e.tl.evidence(stepID, failedAt)
}
