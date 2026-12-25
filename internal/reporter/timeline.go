package reporter

import (
	"fmt"
	"strings"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

// tlPart is a piece of a timeline line: a record value stays left to right inside Arabic text.
type tlPart struct {
	Text string
	LTR  bool
}

func tlPlain(parts []tlPart) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// tlFormat fills a catalog format, marking every value as left to right.
func tlFormat(tbl map[string]string, key string, values ...any) []tlPart {
	f := tbl[key]
	var parts []tlPart
	vi := 0
	for len(f) > 0 {
		i := strings.IndexByte(f, '%')
		if i < 0 {
			parts = append(parts, tlPart{Text: f})
			break
		}
		if i > 0 {
			parts = append(parts, tlPart{Text: f[:i]})
		}
		if i+1 < len(f) && f[i+1] == '%' {
			parts = append(parts, tlPart{Text: "%"})
			f = f[i+2:]
			continue
		}
		if i+1 >= len(f) || vi >= len(values) {
			parts = append(parts, tlPart{Text: f[i:]})
			break
		}
		verb := f[i+1]
		parts = append(parts, tlPart{Text: fmt.Sprintf("%"+string(verb), values[vi]), LTR: true})
		vi++
		f = f[i+2:]
	}
	return parts
}

// timelineRowView is one timeline row in words, shared by HTML and Markdown.
type timelineRowView struct {
	Time, Before, Unit, Step string
	What                     []tlPart
}

// timelineView is the pre-failure timeline of one attempt in words, shared by HTML and Markdown.
type timelineView struct {
	Title string
	Count []tlPart
	Rows  []timelineRowView
	Cuts  [][]tlPart
	Last  []tlPart // tl.last, when Markdown shows only the last rows
	Note  string
}

func tlBefore(ms int64) string {
	return fmt.Sprintf("%.3f", float64(ms)/1000)
}

func tlUnit(lang i18n.Lang) string {
	if lang == i18n.AR {
		return "ث"
	}
	return "s"
}

func tlWhat(tbl map[string]string, replyKey, sep string, r runner.EvidenceRow) []tlPart {
	var parts []tlPart
	add := func(ps ...tlPart) { parts = append(parts, ps...) }
	addReply := func() {
		if r.ReplyMs == nil {
			return
		}
		if *r.ReplyMs == 0 {
			add(tlPart{Text: sep})
			add(tlFormat(tbl, replyKey+".fast")...)
			return
		}
		add(tlPart{Text: sep})
		add(tlFormat(tbl, replyKey, *r.ReplyMs)...)
	}
	switch r.Kind {
	case "step":
		add(tlFormat(tbl, "tl.kind.step", r.Op)...)
	case "key":
		key := r.Key
		if r.Repeat > 1 {
			key = fmt.Sprintf("%s ×%d", r.Key, r.Repeat)
		}
		if r.Confirmed != nil && *r.Confirmed {
			add(tlFormat(tbl, "tl.kind.key", key)...)
			addReply()
		} else {
			add(tlFormat(tbl, "tl.key.no", key)...)
		}
	case "text":
		if r.Confirmed != nil && *r.Confirmed {
			if r.Op == action.OpEraseText {
				add(tlPart{Text: tbl["tl.kind.erase"]})
			} else {
				add(tlPart{Text: tbl["tl.kind.fill"]})
			}
			addReply()
		} else {
			add(tlPart{Text: tbl["tl.text.no"]})
		}
	case "measure":
		keys := strings.Join(r.Keys, ", ")
		if r.Presses > 0 {
			add(tlFormat(tbl, "tl.kind.measure", keys, r.Presses)...)
		} else {
			add(tlFormat(tbl, "tl.measure.none", keys)...)
		}
	}
	return parts
}

func timelineViewOf(tbl map[string]string, lang i18n.Lang, browser bool, ev *runner.Evidence) *timelineView {
	if ev == nil {
		return nil
	}
	v := &timelineView{Title: tbl["tl.title"], Note: tbl["tl.note"]}
	switch {
	case ev.Keys == "unavailable":
		v.Count = []tlPart{{Text: tbl["tl.unavailable"]}}
	case ev.Counts.Keys == 0 && ev.Counts.NotConfirmed == 0:
		v.Count = []tlPart{{Text: tbl["tl.none"]}}
	default:
		v.Count = tlFormat(tbl, "tl.count", ev.Counts.Keys, ev.Counts.NotConfirmed)
	}
	if ev.Cut != nil {
		if ev.Cut.KeyRows > 0 {
			v.Cuts = append(v.Cuts, tlFormat(tbl, "tl.cut.keys", ev.Cut.KeyRows))
		}
		if ev.Cut.StepRows > 0 {
			v.Cuts = append(v.Cuts, tlFormat(tbl, "tl.cut.steps", ev.Cut.StepRows))
		}
	}
	replyKey := "tl.reply.device"
	if browser {
		replyKey = "tl.reply.browser"
	}
	sep := ", "
	if lang == i18n.AR {
		sep = "، "
	}
	unit := tlUnit(lang)
	for _, r := range ev.Rows {
		v.Rows = append(v.Rows, timelineRowView{
			Time:   r.At.UTC().Format("15:04:05.000"),
			Before: tlBefore(r.BeforeMs),
			Unit:   unit,
			Step:   r.Step,
			What:   tlWhat(tbl, replyKey, sep, r),
		})
	}
	if len(v.Rows) > 10 {
		v.Last = tlFormat(tbl, "tl.last", 10, len(v.Rows))
	}
	return v
}

func longestBackticks(lines []string) int {
	longest := 0
	for _, line := range lines {
		run := 0
		for _, r := range line {
			if r == '`' {
				run++
				if run > longest {
					longest = run
				}
			} else {
				run = 0
			}
		}
	}
	return longest
}

// timelineMarkdown writes the pre-failure timeline of each test's last attempt with evidence, at the end of the file.
func timelineMarkdown(b *strings.Builder, tbl map[string]string, lang i18n.Lang, rec *Record) {
	for _, t := range rec.Tests {
		var a *Attempt
		for i := len(t.Attempts) - 1; i >= 0; i-- {
			if t.Attempts[i].Evidence != nil {
				a = &t.Attempts[i]
				break
			}
		}
		if a == nil {
			continue
		}
		browser := t.Device != nil && t.Device.Mode == "devtools"
		v := timelineViewOf(tbl, lang, browser, a.Evidence)
		fmt.Fprintf(b, "\n## %s: %s (%s %d)\n\n", tbl["tl.title"], mdLine(mdTestName(t)), tbl["attempt"], a.Number)
		fmt.Fprintf(b, "%s\n", tlPlain(v.Count))
		for _, c := range v.Cuts {
			fmt.Fprintf(b, "%s\n", tlPlain(c))
		}
		rows := v.Rows
		if len(rows) > 10 {
			rows = rows[len(rows)-10:]
		}
		lines := make([]string, len(rows))
		for i, r := range rows {
			lines[i] = fmt.Sprintf("%s  -%s %s  %s  %s", r.Time, r.Before, r.Unit, r.Step, tlPlain(r.What))
		}
		if len(lines) > 0 {
			n := longestBackticks(lines) + 1
			if n < 3 {
				n = 3
			}
			fence := strings.Repeat("`", n)
			fmt.Fprintf(b, "\n%s%s\n", fence, "text")
			for _, line := range lines {
				b.WriteString(line + "\n")
			}
			b.WriteString(fence + "\n")
		}
		if len(v.Last) > 0 {
			fmt.Fprintf(b, "\n%s\n", tlPlain(v.Last))
		}
		fmt.Fprintf(b, "\n%s\n", v.Note)
	}
}
