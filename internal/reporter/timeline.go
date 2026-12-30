package reporter

import (
	"fmt"
	"slices"
	"strings"
	"time"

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
	return tlFormatFill(tbl, key, len(values), func(i int, verb byte) []tlPart {
		return []tlPart{{Text: fmt.Sprintf("%"+string(verb), values[i]), LTR: true}}
	})
}

// tlFormatParts fills a catalog format with parts that are already in the right direction.
func tlFormatParts(tbl map[string]string, key string, values ...[]tlPart) []tlPart {
	return tlFormatFill(tbl, key, len(values), func(i int, _ byte) []tlPart {
		return values[i]
	})
}

// tlFormatFill fills a catalog format with the parts of one value per verb.
func tlFormatFill(tbl map[string]string, key string, n int, value func(int, byte) []tlPart) []tlPart {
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
		if i+1 >= len(f) || vi >= n {
			parts = append(parts, tlPart{Text: f[i:]})
			break
		}
		verb := f[i+1]
		parts = append(parts, value(vi, verb)...)
		vi++
		f = f[i+2:]
	}
	return parts
}

func tlLevelParts(tbl map[string]string, level string) []tlPart {
	if level == "" {
		return nil
	}
	if v, ok := tbl["tl.lvl."+level]; ok {
		return []tlPart{{Text: v}}
	}
	return []tlPart{{Text: level, LTR: true}}
}

func tlReasonParts(tbl map[string]string, reason string) []tlPart {
	if reason == "" {
		return nil
	}
	if v, ok := tbl["tl.r."+reason]; ok {
		return []tlPart{{Text: v}}
	}
	return []tlPart{{Text: reason, LTR: true}}
}

func tlSourceParts(tbl map[string]string, r runner.EvidenceRow) []tlPart {
	switch r.Source {
	case "exception":
		return []tlPart{{Text: tbl["tl.src.exception"]}}
	case "rejection":
		return []tlPart{{Text: tbl["tl.src.rejection"]}}
	case "browser":
		return tlFormatParts(tbl, "tl.src.browser", tlLevelParts(tbl, r.Level))
	default:
		return tlFormatParts(tbl, "tl.src.console", tlLevelParts(tbl, r.Level))
	}
}

// timelineRowView is one timeline row in words, shared by HTML and Markdown.
type timelineRowView struct {
	Time, Before, Unit, Step string
	What                     []tlPart
	Places                   []string
}

// timelineView is the pre-failure timeline of one attempt in words, shared by HTML and Markdown.
type timelineView struct {
	Title   string
	Count   []tlPart
	Console [][]tlPart
	Private string
	Rows    []timelineRowView
	Cuts    [][]tlPart
	Last    []tlPart // tl.last, when Markdown shows only the last rows
	Note    string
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
	case "page_start":
		add(tlPart{Text: tbl["tl.page_start"]})
	case "page_loaded":
		add(tlPart{Text: tbl["tl.page_loaded"]})
	case "console":
		add(tlSourceParts(tbl, r)...)
		if r.Text != "" {
			add(tlPart{Text: ": "})
			add(tlPart{Text: r.Text, LTR: true})
		}
		if r.Shortened {
			add(tlPart{Text: " (" + tbl["tl.short"] + ")"})
		}
		if r.Count > 1 && r.LastAt != nil && r.LastBeforeMs != nil {
			add(tlPart{Text: " ("})
			add(tlFormat(tbl, "tl.joined", fmt.Sprintf("×%d", r.Count), r.LastAt.UTC().Format("15:04:05.000"), tlBefore(*r.LastBeforeMs))...)
			add(tlPart{Text: ")"})
		}
	}
	if r.OrderUncertain {
		add(tlPart{Text: " (" + tbl["tl.order"] + ")"})
	}
	return parts
}

// tlCountKey is the text for n: English says one line in other words (the Arabic texts fit every number).
func tlCountKey(key string, n int) string {
	if n == 1 {
		return key + ".one"
	}
	return key
}

// tlConsoleView builds the lines under the console's count and the private-values warning.
func tlConsoleView(tbl map[string]string, ev *runner.Evidence, ce *runner.ConsoleEvidence) ([][]tlPart, string) {
	hasConsole, hasPageOrConsole, anyOrderUncertain := false, false, false
	for _, r := range ev.Rows {
		if r.OrderUncertain {
			anyOrderUncertain = true
		}
		switch r.Kind {
		case "console":
			hasConsole, hasPageOrConsole = true, true
		case "page_start", "page_loaded":
			hasPageOrConsole = true
		}
	}
	var lines [][]tlPart
	switch ce.Status {
	case "read":
		lines = append(lines, tlFormat(tbl, "tl.c.count", ev.Counts.PageErrors, ev.Counts.ConsoleLines))
		if ce.Incomplete {
			lines = append(lines, []tlPart{{Text: tbl["tl.c.incomplete"]}})
		}
		cut := ev.Cut
		nothingCut := cut == nil || (cut.ConsoleLines == 0 && cut.EarlierLines == 0 && cut.TooLong == 0)
		if !hasConsole && nothingCut {
			key := "tl.c.none"
			if ce.Mode == "errors" {
				key = "tl.c.none.errors"
			}
			lines = append(lines, []tlPart{{Text: tbl[key]}})
		}
		if hasPageOrConsole {
			if ce.Approximate {
				lines = append(lines, []tlPart{{Text: tbl["tl.c.approx"]}})
			} else {
				lines = append(lines, tlFormat(tbl, "tl.c.clock", ce.ClockErrorMs))
			}
		}
		if anyOrderUncertain {
			lines = append(lines, []tlPart{{Text: tbl["tl.c.uncertain"]}})
		}
		if ce.BrowserFull {
			lines = append(lines, []tlPart{{Text: tbl["tl.c.full"]}})
		} else {
			lines = append(lines, []tlPart{{Text: tbl["tl.c.keeps"]}})
		}
		if ce.Reloaded {
			lines = append(lines, []tlPart{{Text: tbl["tl.c.reloaded"]}})
		}
		if cut != nil {
			if cut.ConsoleLines > 0 {
				lines = append(lines, tlFormat(tbl, tlCountKey("tl.c.cut", cut.ConsoleLines), cut.ConsoleLines))
			}
			if cut.EarlierLines > 0 {
				lines = append(lines, tlFormat(tbl, tlCountKey("tl.c.earlier", cut.EarlierLines), cut.EarlierLines, cut.EarlierErrors))
			}
			if cut.TooLong > 0 {
				lines = append(lines, tlFormat(tbl, tlCountKey("tl.c.long", cut.TooLong), cut.TooLong))
			}
		}
		private := ""
		if hasConsole {
			private = tbl["tl.c.private"]
		}
		return lines, private
	case "off":
		lines = append(lines, []tlPart{{Text: tbl["tl.c.off"]}})
	case "failed":
		lines = append(lines, tlFormatParts(tbl, "tl.c.failed", tlReasonParts(tbl, ce.Reason)))
	case "unsupported":
		lines = append(lines, []tlPart{{Text: tbl["tl.c.unsupported"]}})
	default:
		lines = append(lines, []tlPart{{Text: ce.Status, LTR: true}})
	}
	return lines, ""
}

func timelineViewOf(tbl map[string]string, lang i18n.Lang, browser bool, ev *runner.Evidence) *timelineView {
	if ev == nil {
		return nil
	}
	v := &timelineView{Title: tbl["tl.title"], Note: tbl["tl.note"]}
	if ev.Console != nil && ev.Keys == "off" {
		v.Note = ""
	} else {
		switch {
		case ev.Keys == "unavailable":
			v.Count = []tlPart{{Text: tbl["tl.unavailable"]}}
		case ev.Counts.Keys == 0 && ev.Counts.NotConfirmed == 0:
			v.Count = []tlPart{{Text: tbl["tl.none"]}}
		default:
			v.Count = tlFormat(tbl, "tl.count", ev.Counts.Keys, ev.Counts.NotConfirmed)
		}
	}
	if ev.Console != nil {
		v.Console, v.Private = tlConsoleView(tbl, ev, ev.Console)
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
			Places: r.Places,
		})
	}
	if len(v.Rows) > tlLastRows {
		v.Last = tlFormat(tbl, "tl.last", tlLastRows, len(v.Rows))
	}
	return v
}

const tlLastRows = 10 // how many rows Markdown shows

// tlLast is the places of the rows that Markdown shows, in the order of ev.Rows: the ones whose last time is the latest,
// so that a line that still repeats is there although its row stands at its first time. They do not push out the rows of
// the failed step (its start, its key) that are among the last rows as they stand. Without a joined row those are the choice.
func tlLast(ev *runner.Evidence) []int {
	places := make([]int, len(ev.Rows))
	joined := false
	for i, r := range ev.Rows {
		places[i] = i
		joined = joined || r.LastAt != nil
	}
	first := len(places) - tlLastRows
	if first <= 0 {
		return places
	}
	if !joined {
		return places[first:]
	}
	last := func(i int) time.Time {
		if at := ev.Rows[i].LastAt; at != nil {
			return *at
		}
		return ev.Rows[i].At
	}
	stays := func(i int) bool {
		r := ev.Rows[i]
		return i >= first && r.Step == ev.StepID && (r.Kind == "step" || r.Kind == "key" || r.Kind == "text" || r.Kind == "measure")
	}
	slices.SortStableFunc(places, func(a, b int) int {
		if sa, sb := stays(a), stays(b); sa != sb {
			if sa {
				return 1
			}
			return -1
		}
		return last(a).Compare(last(b))
	})
	shown := places[first:]
	slices.Sort(shown)
	return shown
}

// tlExtra is the places of at most two rows that tlLast leaves out and a reader needs first: the last key (or text) sent,
// and the first error of the page after it. Errors that repeat until the end can fill the last rows, and the line that
// names the cause is then the one before them.
func tlExtra(ev *runner.Evidence, shown []int) []int {
	key := -1
	for i, r := range ev.Rows {
		if r.Kind == "key" || r.Kind == "text" {
			key = i
		}
	}
	if key < 0 {
		return nil
	}
	var out []int
	add := func(i int) {
		if !slices.Contains(shown, i) {
			out = append(out, i)
		}
	}
	add(key)
	for i := key + 1; i < len(ev.Rows); i++ {
		if ev.Rows[i].Kind == "console" && ev.Rows[i].Level == "error" {
			add(i)
			break
		}
	}
	return out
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
		shown := tlLast(a.Evidence)
		extra := tlExtra(a.Evidence, shown)
		rows := slices.Concat(shown, extra)
		slices.Sort(rows)
		last := v.Last
		if len(extra) > 0 {
			last = tlFormat(tbl, "tl.last.more", tlLastRows, len(v.Rows))
		}
		var lines []string
		for k, n := range rows {
			if k > 0 && n-rows[k-1] > 1 && (slices.Contains(extra, n) || slices.Contains(extra, rows[k-1])) {
				left := n - rows[k-1] - 1
				lines = append(lines, tlPlain(tlFormat(tbl, tlCountKey("tl.gap", left), left)))
			}
			r := v.Rows[n]
			line := fmt.Sprintf("%s  -%s %s  %s  %s", r.Time, r.Before, r.Unit, r.Step, tlPlain(r.What))
			for _, p := range r.Places {
				line += " at " + p
			}
			lines = append(lines, line)
		}
		fence := ""
		if len(lines) > 0 {
			n := longestBackticks(lines) + 1
			if n < 3 {
				n = 3
			}
			fence = strings.Repeat("`", n)
		}
		if len(v.Console) == 0 {
			if line := tlPlain(v.Count); line != "" {
				fmt.Fprintf(b, "%s\n", line)
			}
			for _, c := range v.Cuts {
				fmt.Fprintf(b, "%s\n", tlPlain(c))
			}
			if fence != "" {
				fmt.Fprintf(b, "\n%s%s\n", fence, "text")
				for _, line := range lines {
					b.WriteString(line + "\n")
				}
				b.WriteString(fence + "\n")
			}
			if len(last) > 0 {
				fmt.Fprintf(b, "\n%s\n", tlPlain(last))
			}
			if v.Note != "" {
				fmt.Fprintf(b, "\n%s\n", v.Note)
			}
			continue
		}
		if line := tlPlain(v.Count); line != "" {
			fmt.Fprintf(b, "%s\n\n", line)
		}
		for _, c := range v.Console {
			fmt.Fprintf(b, "- %s\n", tlPlain(c))
		}
		if v.Private != "" {
			fmt.Fprintf(b, "\n%s\n", v.Private)
		}
		if fence != "" {
			fmt.Fprintf(b, "\n%s%s\n", fence, "text")
			for _, line := range lines {
				b.WriteString(line + "\n")
			}
			b.WriteString(fence + "\n")
		}
		if len(v.Cuts) > 0 {
			b.WriteString("\n")
			for _, c := range v.Cuts {
				fmt.Fprintf(b, "- %s\n", tlPlain(c))
			}
		}
		if len(last) > 0 {
			fmt.Fprintf(b, "\n%s\n", tlPlain(last))
		}
		if v.Note != "" {
			fmt.Fprintf(b, "\n%s\n", v.Note)
		}
	}
}
