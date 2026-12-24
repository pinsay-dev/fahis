package reporter

import (
	"fmt"
	"math"
	"strings"

	"github.com/pinsay-dev/fahis/internal/runner"
)

// measureFact is one line above a result's table: a label and its value, or a whole sentence (empty Value).
type measureFact struct{ Label, Value string }

// measureGroup is the rows of one table and the note under them.
type measureGroup struct {
	Rows [][]string
	Note string
}

// measureView is one result of a step (a measure_response or a measure_layers) in words, for HTML and Markdown
// alike. Kind is "rt" or "ly".
type measureView struct {
	Kind    string
	Title   string
	Facts   []measureFact
	Caption string // the table's title; empty for none
	Head    []string
	Groups  []measureGroup
	Notes   []string
}

const dash = "–"

// measureViews returns the views of a step's results; nil for a step without any (nothing is rendered then).
func measureViews(tbl map[string]string, s Step) []measureView {
	var out []measureView
	if s.Response != nil {
		out = append(out, responseView(tbl, s.Response))
	}
	if s.Layers != nil {
		out = append(out, layersView(tbl, s.Layers))
	}
	return out
}

func msText(v float64) string { return fmt.Sprintf("%.1f", v) }

func msUnit(tbl map[string]string, text string) string { return text + " " + tbl["ms"] }

func spanText(tbl map[string]string, lo, hi *float64) string {
	if lo == nil || hi == nil {
		return dash
	}
	return msUnit(tbl, msText(*lo)+dash+msText(*hi))
}

func responseView(tbl map[string]string, r *runner.ResponseResult) measureView {
	v := measureView{Kind: "rt", Title: tbl["rt.title"]}
	v.Facts = append(v.Facts, measureFact{tbl["rt.browser"], r.Browser})
	if r.In != "" {
		v.Facts = append(v.Facts, measureFact{tbl["rt.in"], r.In})
	}
	limit := tbl["rt.nolimit"]
	if r.LimitMs > 0 {
		limit = msUnit(tbl, fmt.Sprint(r.LimitMs))
	}
	v.Facts = append(v.Facts, measureFact{tbl["rt.limit"], limit})
	if c := r.CPUSlowdown; c.Asked > 1 {
		if c.Measured == 0 {
			v.Facts = append(v.Facts, measureFact{Label: fmt.Sprintf(tbl["rt.slowasked"], c.Asked)})
		} else {
			v.Facts = append(v.Facts, measureFact{Label: fmt.Sprintf(tbl["rt.slow"], c.Asked, c.Measured)})
		}
	}
	if len(r.Rounds) > 0 {
		v.Head = []string{tbl["rt.round"], tbl["rt.key"], tbl["rt.median"], tbl["rt.range"], tbl["rt.middle"], tbl["rt.none"]}
	}
	for i, rd := range r.Rounds {
		g := measureGroup{}
		dead := false
		for _, k := range rd.Keys {
			med := dash
			if k.MedianMs != nil {
				med = msUnit(tbl, msText(*k.MedianMs))
			}
			if k.NoResponse > 0 {
				dead = true
			}
			g.Rows = append(g.Rows, []string{fmt.Sprint(i + 1), k.Key, med, spanText(tbl, k.FastestMs, k.SlowestMs), spanText(tbl, k.P10Ms, k.P90Ms),
				fmt.Sprintf(tbl["rt.of"], k.NoResponse, k.Responses+k.NoResponse)})
		}
		if dead {
			g.Note = tbl["rt.notimes"]
		}
		v.Groups = append(v.Groups, g)
	}
	v.Notes = []string{tbl["rt.note"]}
	return v
}

func layersView(tbl map[string]string, l *runner.LayersResult) measureView {
	v := measureView{Kind: "ly", Title: tbl["ly.title"]}
	max := tbl["rt.nolimit"]
	if l.MaxLayers > 0 {
		max = fmt.Sprint(l.MaxLayers)
	}
	v.Facts = []measureFact{{tbl["rt.browser"], l.Browser}, {tbl["ly.all"], fmt.Sprint(l.All)}, {tbl["ly.draw"], fmt.Sprint(l.Drawing)},
		{tbl["ly.mem"], memText(tbl, l.EstimatedBytes)}, {tbl["ly.max"], max}}
	if len(l.Largest) > 0 {
		v.Caption = tbl["ly.largest"]
		v.Head = []string{tbl["ly.size"], tbl["ly.mem"], tbl["ly.why"], tbl["ly.el"]}
		g := measureGroup{}
		for _, ly := range l.Largest {
			why := dash
			if len(ly.Reasons) > 0 {
				why = strings.Join(ly.Reasons, ", ")
			}
			g.Rows = append(g.Rows, []string{fmt.Sprintf("%d×%d", ly.Width, ly.Height), memText(tbl, ly.EstimatedBytes), why, elementText(tbl, ly)})
		}
		v.Groups = []measureGroup{g}
	}
	v.Notes = []string{tbl["rt.note"], tbl["ly.note"]}
	return v
}

// memText is a size in MB (one decimal) from 1 MiB up and in whole KB, rounded up, below it: a small layer never reads 0.0 MB.
func memText(tbl map[string]string, b int64) string {
	if b >= 1<<20 {
		return fmt.Sprintf("%.1f %s", float64(b)/(1<<20), tbl["unit.mb"])
	}
	return fmt.Sprintf("%d %s", int64(math.Ceil(float64(b)/1024)), tbl["unit.kb"])
}

// elementText names a layer's owner as div#grid.row, or says it has none.
func elementText(tbl map[string]string, l runner.LayerResult) string {
	if l.Tag == "" && l.ID == "" && len(l.Classes) == 0 {
		return tbl["ly.noel"]
	}
	el := l.Tag
	if l.ID != "" {
		el += "#" + l.ID
	}
	for _, c := range l.Classes {
		el += "." + c
	}
	return el
}

var mdEscaper = strings.NewReplacer(`\`, `\\`, "`", "\\`", `*`, `\*`, `_`, `\_`, `[`, `\[`, `]`, `\]`, `<`, `\<`, `>`, `\>`, `~`, `\~`, `&`, `\&`)

// mdLiteral makes Markdown show a text as it is: ids, classes and selectors come from the page. Fahis's own mark for a
// removed secret stays readable.
func mdLiteral(s string) string {
	return strings.ReplaceAll(mdEscaper.Replace(s), `\[REDACTED\]`, "[REDACTED]")
}

// measureMarkdown writes the Markdown sections of a run's results: the last attempt of each test, at the end of the file.
func measureMarkdown(b *strings.Builder, tbl map[string]string, rec *Record) {
	for _, t := range rec.Tests {
		if len(t.Attempts) == 0 {
			continue
		}
		for _, st := range t.Attempts[len(t.Attempts)-1].Steps {
			for _, v := range measureViews(tbl, st) {
				fmt.Fprintf(b, "\n## %s — %s · %s\n\n", v.Title, mdLine(mdTestName(t)), mdLine(st.ID))
				for _, f := range v.Facts {
					if f.Value == "" {
						fmt.Fprintf(b, "- %s\n", mdLine(f.Label))
					} else {
						fmt.Fprintf(b, "- %s: %s\n", mdLine(f.Label), mdLine(mdLiteral(f.Value)))
					}
				}
				if v.Caption != "" {
					fmt.Fprintf(b, "\n**%s**\n", v.Caption)
				}
				for _, g := range v.Groups {
					b.WriteString("\n|")
					for _, h := range v.Head {
						fmt.Fprintf(b, " %s |", mdCell(h))
					}
					b.WriteString("\n|" + strings.Repeat("---|", len(v.Head)) + "\n")
					for _, row := range g.Rows {
						b.WriteString("|")
						for _, c := range row {
							fmt.Fprintf(b, " %s |", mdCell(mdLiteral(c)))
						}
						b.WriteString("\n")
					}
					if g.Note != "" {
						fmt.Fprintf(b, "\n%s\n", g.Note)
					}
				}
				for _, n := range v.Notes {
					fmt.Fprintf(b, "\n%s\n", n)
				}
				if len(st.Warnings) > 0 {
					b.WriteString("\n")
					for _, w := range st.Warnings {
						fmt.Fprintf(b, "- %s: %s\n", tbl["ev.warning"], mdLine(w))
					}
				}
			}
		}
	}
}
