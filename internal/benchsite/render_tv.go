package benchsite

import (
	"slices"
	"strings"
)

// buildTVRound builds the panels of an Android TV round (Kind "tv"): focus instead of Arabic text matching, no error paths.
func buildTVRound(r Round, m *Metrics, rv roundView) (roundView, error) {
	b := builder{r: r, m: m}
	locs := []string{"en", "ar"}
	cleanTable := func(loc string) func(tool, col string) string {
		return func(tool, col string) string { return "clean." + loc + "." + tool + "." + col }
	}
	commonTable := func(loc string) func(tool, col string) string {
		return func(tool, col string) string { return "common." + loc + "." + tool + "." + col }
	}
	// series id builds the chart's metric ids for one tool: id, and the id it is divided by when the bar is "x of y".
	series := func(prefix, col, ofCol string) func(string) (string, string) {
		return func(tool string) (string, string) {
			id := prefix + tool + "." + col
			if ofCol == "" {
				return id, ""
			}
			return id, prefix + tool + "." + ofCol
		}
	}
	perLoc := func(id string, build func(loc string) (blockView, error)) (panelView, error) {
		p := panelView{ID: id}
		for _, loc := range locs {
			blk, err := build(loc)
			if err != nil {
				return p, err
			}
			blk.Runs = loc
			p.Blocks = append(p.Blocks, blk)
		}
		return p, nil
	}
	var panels []panelView

	// reliability
	p, err := perLoc("reliability", func(loc string) (blockView, error) {
		var blk blockView
		cv, err := b.chart("", "", "higher", "", "", series("clean."+loc+".", "pass", "n"), r.Tools...)
		if err != nil {
			return blk, err
		}
		tbl, err := b.perToolTable("res.reliability.title", []string{"n", "pass", "fail"}, cleanTable(loc))
		if err != nil {
			return blk, err
		}
		blk.Charts, blk.Tables = []chartView{cv}, []tableView{tbl}
		return blk, nil
	})
	if err != nil {
		return rv, err
	}
	panels = append(panels, p)

	// focus
	{
		blk := blockView{}
		for _, cs := range []struct{ series, label, id, of, prefix string }{
			{"can", "tbl.can", "can", "focus_checks", "focus."},
			{"native", "tbl.native", "native", "focus_checks", "focus."},
			{"caught", "tbl.focus_caught", "caught", "runs", "focusbreaks."},
		} {
			cv, err := b.chart(cs.series, cs.label, "higher", "", "", series(cs.prefix, cs.id, cs.of), r.Tools...)
			if err != nil {
				return rv, err
			}
			blk.Charts = append(blk.Charts, cv)
		}
		perTool, err := b.perToolTable("res.focus.per_tool", []string{"focus_checks", "native", "workaround", "cannot", "loc"},
			func(tool, col string) string { return "focus." + tool + "." + col })
		if err != nil {
			return rv, err
		}
		perCheck := tableView{CaptionKey: "res.focus.per_check", Head: []cell{keyCell("tbl.check")}}
		for _, t := range r.Tools {
			perCheck.Head = append(perCheck.Head, textCell(t.Name))
		}
		for _, check := range focusCheckIDs(m, r.Tools) {
			row := rowView{Cells: []cell{metricCell("focus." + check + ".id")}}
			for _, t := range r.Tools {
				id := "focus." + check + "." + t.ID
				if err := b.need(id); err != nil {
					return rv, err
				}
				row.Cells = append(row.Cells, metricCell(id))
			}
			perCheck.Rows = append(perCheck.Rows, row)
		}
		focusBreaks, err := b.perToolTable("res.focus.breaks", []string{"runs", "caught", "ttr_total_s_med"}, func(tool, col string) string {
			if col == "ttr_total_s_med" {
				col = "ttr"
			}
			return "focusbreaks." + tool + "." + col
		})
		if err != nil {
			return rv, err
		}
		blk.Tables = []tableView{perTool, perCheck, focusBreaks}
		panels = append(panels, panelView{ID: "focus", Blocks: []blockView{blk}})
	}

	// breaks
	{
		blk := blockView{}
		for _, cs := range []struct{ series, better string }{{"caught", "higher"}, {"false-alarm", "lower"}, {"false-pass", "lower"}} {
			cv, err := b.chart(cs.series, "tbl."+cs.series, cs.better, "", "", func(tool string) (string, string) {
				return "breaks." + tool + "." + cs.series, "breaks." + tool + ".runs"
			}, r.Tools...)
			if err != nil {
				return rv, err
			}
			blk.Charts = append(blk.Charts, cv)
		}
		cols := []string{"runs", "caught", "false-pass", "false-alarm", "fail-other", "n/a-resource-bound", "ttr_total_s_med", "msg_crash", "recovery passes"}
		tbl, err := b.perToolTable("res.breaks.title", cols, func(tool, col string) string { return "breaks." + tool + "." + col })
		if err != nil {
			return rv, err
		}
		matrix := tableView{CaptionKey: "res.breaks.matrix", Head: []cell{keyCell("tbl.break")}}
		for _, t := range r.Tools {
			matrix.Head = append(matrix.Head, textCell(t.Name))
		}
		for _, br := range breakIDs(m, r.Tools) {
			row := rowView{Cells: []cell{textCell(br)}}
			for _, t := range r.Tools {
				id := "breaks." + br + "." + t.ID
				v, err := m.Lookup(id)
				if err != nil {
					return rv, err
				}
				row.Cells = append(row.Cells, cell{Kind: "verdicts", ID: id, Words: strings.Split(v, ", ")})
			}
			matrix.Rows = append(matrix.Rows, row)
		}
		blk.Tables = []tableView{tbl, matrix}
		panels = append(panels, panelView{ID: "breaks", Blocks: []blockView{blk}})
	}

	// time
	p, err = perLoc("time", func(loc string) (blockView, error) {
		var blk blockView
		for _, cs := range []struct{ col, note string }{{"total_med", ""}, {"tool_med", "chart.note.tool_time"}} {
			cv, err := b.chart(cs.col, "tbl."+cs.col, "lower", "unit.s", cs.note, series("common."+loc+".", cs.col, ""), r.Tools...)
			if err != nil {
				return blk, err
			}
			blk.Charts = append(blk.Charts, cv)
		}
		common, err := b.perToolTable("res.time.common", []string{"n", "pass", "total_med", "tool_med"}, commonTable(loc))
		if err != nil {
			return blk, err
		}
		all, err := b.perToolTable("res.time.all", []string{"total_med", "tool_med"}, cleanTable(loc))
		if err != nil {
			return blk, err
		}
		blk.Tables = []tableView{common, all}
		return blk, nil
	})
	if err != nil {
		return rv, err
	}
	panels = append(panels, p)

	// resources
	p, err = perLoc("resources", func(loc string) (blockView, error) {
		var blk blockView
		for _, cs := range []struct{ col, unit, note, na string }{
			{"dev_cpu_s_med", "unit.s", "", ""},
			{"rss_mb_med", "unit.mb", "chart.note.adb", "espresso"},
			{"host_cpu_s_med", "unit.s", "chart.note.adb", "espresso"},
		} {
			cv, err := b.chart(cs.col, "tbl."+cs.col, "lower", cs.unit, cs.note, series("clean."+loc+".", cs.col, ""), r.Tools...)
			if err != nil {
				return blk, err
			}
			if cs.na != "" {
				markNA(&cv, cs.na)
			}
			blk.Charts = append(blk.Charts, cv)
		}
		tbl, err := b.perToolTable("res.resources.title", []string{"rss_mb_med", "host_cpu_s_med", "adb_cpu_s_med", "dev_cpu_s_med",
			"client_server_rss_mb_med", "client_server_cpu_s_med"}, cleanTable(loc))
		if err != nil {
			return blk, err
		}
		blk.Tables = []tableView{tbl}
		return blk, nil
	})
	if err != nil {
		return rv, err
	}
	panels = append(panels, p)

	// authoring
	{
		blk := blockView{}
		cv, err := b.chart("", "", "lower", "unit.min", "", series("authoring.", "wall", ""), r.Tools...)
		if err != nil {
			return rv, err
		}
		blk.Charts = []chartView{cv}
		tbl := tableView{CaptionKey: "res.authoring.title", Head: []cell{keyCell("tbl.tool"), keyCell("tbl.runs"), keyCell("tbl.minutes"), keyCell("tbl.lines"), keyCell("tbl.lines_ar")}}
		for _, t := range r.Tools {
			row := rowView{Tool: t.ID, Cells: []cell{textCell(t.Name)}}
			for _, col := range []string{"runs", "wall", "lines", "lines_ar"} {
				id := "authoring." + t.ID + "." + col
				if err := b.need(id); err != nil {
					return rv, err
				}
				row.Cells = append(row.Cells, metricCell(id))
			}
			tbl.Rows = append(tbl.Rows, row)
		}
		blk.Tables = []tableView{tbl}
		panels = append(panels, panelView{ID: "authoring", Blocks: []blockView{blk}})
	}

	rv.Panels = orderPanels(panels)
	return rv, nil
}

// focusCheckIDs lists the check ids that have focus.<check>.<tool> metrics (a check id such as S01.3 has a dot), in natural order.
func focusCheckIDs(m *Metrics, tools []RoundTool) []string {
	var ids []string
	for _, id := range m.IDs() {
		rest, ok := strings.CutPrefix(id, "focus.")
		if !ok {
			continue
		}
		i := strings.LastIndex(rest, ".")
		if i < 0 {
			continue
		}
		check, tool := rest[:i], rest[i+1:]
		if !slices.ContainsFunc(tools, func(t RoundTool) bool { return t.ID == tool }) || slices.ContainsFunc(tools, func(t RoundTool) bool { return t.ID == check }) {
			continue
		}
		if !slices.Contains(ids, check) {
			ids = append(ids, check)
		}
	}
	slices.SortFunc(ids, naturalCompare)
	return ids
}
