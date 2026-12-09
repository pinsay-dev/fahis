package benchsite

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

var tvCleanCols = []string{
	"n", "pass", "fail", "infra", "pass_rate", "total_med", "tool_med", "load1_med", "rss_mb_med",
	"host_cpu_s_med", "adb_cpu_s_med", "dev_cpu_s_med", "artifact_kb_med", "client_server_rss_mb_med",
	"client_server_cpu_s_med",
}

var tvCommonCols = []string{"n", "pass", "fail", "total_med", "tool_med"}

// tvLoader reads the files of one Android TV round; every error names the round and the file.
type tvLoader struct {
	r    Round
	data string
}

func (l tvLoader) read(rel string) (string, error) {
	b, err := os.ReadFile(filepath.Join(l.data, filepath.FromSlash(rel)))
	if err != nil {
		return "", fmt.Errorf("benchsite: round %s: %w", l.r.ID, err)
	}
	return string(b), nil
}

func (l tvLoader) tables(rel string) ([]Table, error) {
	md, err := l.read(rel)
	if err != nil {
		return nil, err
	}
	return ParseTables(md), nil
}

func (l tvLoader) find(rel string, ts []Table, headingPrefix, firstCol string) (Table, error) {
	t, err := FindTable(ts, headingPrefix, firstCol)
	if err != nil {
		return Table{}, fmt.Errorf("benchsite: round %s: %s: %w", l.r.ID, rel, err)
	}
	return t, nil
}

func (l tvLoader) cellAt(rel string, t Table, row []string, col string) (string, error) {
	v, err := t.cellAt(row, col)
	if err != nil {
		return "", fmt.Errorf("benchsite: round %s: %s: %w", l.r.ID, rel, err)
	}
	return v, nil
}

// toolRow returns the row of t whose first cell is the tool's id or name, case-insensitive.
func (l tvLoader) toolRow(rel string, t Table, tool RoundTool) ([]string, error) {
	for _, row := range t.Rows {
		if len(row) > 0 && (strings.EqualFold(row[0], tool.ID) || strings.EqualFold(row[0], tool.Name)) {
			return row, nil
		}
	}
	return nil, fmt.Errorf("benchsite: round %s: %s: table %q has no row for tool %s (%s)", l.r.ID, rel, t.Heading, tool.Name, tool.ID)
}

func (l tvLoader) toolCell(rel string, t Table, tool RoundTool, col string) (string, error) {
	row, err := l.toolRow(rel, t, tool)
	if err != nil {
		return "", err
	}
	return l.cellAt(rel, t, row, col)
}

// toolColumn returns the index of the column of t named like the tool.
func (l tvLoader) toolColumn(rel string, t Table, tool RoundTool) (int, error) {
	ci := slices.IndexFunc(t.Cols, func(h string) bool { return strings.EqualFold(h, tool.Name) || strings.EqualFold(h, tool.ID) })
	if ci < 0 {
		return 0, fmt.Errorf("benchsite: round %s: %s: table %q has no column named like tool %q (%s)", l.r.ID, rel, t.Heading, tool.Name, tool.ID)
	}
	return ci, nil
}

func (l tvLoader) tsv(rel string) ([][]string, error) {
	text, err := l.read(rel)
	if err != nil {
		return nil, err
	}
	var rows [][]string
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		cells := strings.Split(line, "\t")
		if len(rows) > 0 && len(cells) != len(rows[0]) {
			return nil, fmt.Errorf("benchsite: round %s: %s:%d: %d cells, the header has %d", l.r.ID, rel, n+1, len(cells), len(rows[0]))
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("benchsite: round %s: %s: no header row", l.r.ID, rel)
	}
	return rows, nil
}

func (l tvLoader) col(rel string, header []string, name string) (int, error) {
	i := slices.Index(header, name)
	if i < 0 {
		return 0, fmt.Errorf("benchsite: round %s: %s: no column %q", l.r.ID, rel, name)
	}
	return i, nil
}

// line returns the rest of the first line of the file that starts with prefix.
func (l tvLoader) line(rel, prefix string) (string, error) {
	text, err := l.read(rel)
	if err != nil {
		return "", err
	}
	for _, ln := range strings.Split(text, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSuffix(ln, "\r"), prefix); ok {
			return rest, nil
		}
	}
	return "", fmt.Errorf("benchsite: round %s: %s: no line starting %q", l.r.ID, rel, prefix)
}

func loadTVMetrics(r Round) (*Metrics, error) {
	l := tvLoader{r: r, data: filepath.Join(r.Dir, "data")}
	m := &Metrics{values: map[string]string{}}

	for _, loc := range []string{"en", "ar"} {
		rel := "report/03-clean-" + loc + ".md"
		ts, err := l.tables(rel)
		if err != nil {
			return nil, err
		}
		overall, err := l.find(rel, ts, "(b) Overall per tool", "tool")
		if err != nil {
			return nil, err
		}
		common, err := l.find(rel, ts, "(a) ALL (common PASS)", "tool")
		if err != nil {
			return nil, err
		}
		for _, tool := range r.Tools {
			for _, c := range tvCleanCols {
				v, err := l.toolCell(rel, overall, tool, c)
				if err != nil {
					return nil, err
				}
				m.values["clean."+loc+"."+tool.ID+"."+c] = v
			}
			for _, c := range tvCommonCols {
				v, err := l.toolCell(rel, common, tool, c)
				if err != nil {
					return nil, err
				}
				m.values["common."+loc+"."+tool.ID+"."+c] = v
			}
		}
		used, err := l.line(rel, "Scenarios used: ")
		if err != nil {
			return nil, err
		}
		n := 0
		for _, part := range strings.Split(used, ",") {
			if strings.TrimSpace(part) != "" {
				n++
			}
		}
		m.values["common."+loc+".scenarios"] = strconv.Itoa(n)
		left, err := l.line(rel, "Scenarios left out because a tool has no PASS in them: ")
		if err != nil {
			return nil, err
		}
		m.values["common."+loc+".left_out"] = strings.TrimSuffix(strings.TrimSpace(left), ".")
	}

	if err := l.loadFocus(m); err != nil {
		return nil, err
	}
	if err := l.loadBreaks(m); err != nil {
		return nil, err
	}

	rel := "report/authoring.tsv"
	rows, err := l.tsv(rel)
	if err != nil {
		return nil, err
	}
	toolCol, err := l.col(rel, rows[0], "tool")
	if err != nil {
		return nil, err
	}
	for _, tool := range r.Tools {
		var row []string
		for _, cand := range rows[1:] {
			if cand[toolCol] == tool.ID {
				row = cand
				break
			}
		}
		if row == nil {
			return nil, fmt.Errorf("benchsite: round %s: %s: no row for tool %s", r.ID, rel, tool.ID)
		}
		for _, c := range [][2]string{{"runs", "runs"}, {"wall", "wall_min"}, {"lines", "suite_lines"}, {"lines_ar", "suite_lines_ar"}} {
			ci, err := l.col(rel, rows[0], c[1])
			if err != nil {
				return nil, err
			}
			m.values["authoring."+tool.ID+"."+c[0]] = row[ci]
		}
	}

	tests := map[string]bool{}
	maxIter := 0
	for _, loc := range []string{"en", "ar"} {
		rel := "clean-" + loc + "/runs.tsv"
		rows, err := l.tsv(rel)
		if err != nil {
			return nil, err
		}
		idx := map[string]int{}
		for _, name := range []string{"kind", "test", "iter", "tool"} {
			if idx[name], err = l.col(rel, rows[0], name); err != nil {
				return nil, err
			}
		}
		type key struct{ test, tool string }
		count := map[key]int{}
		locTests := map[string]bool{}
		locMax := 0
		for _, row := range rows[1:] {
			if row[idx["kind"]] != "clean-"+loc {
				continue
			}
			count[key{row[idx["test"]], row[idx["tool"]]}]++
			locTests[row[idx["test"]]] = true
			n, err := strconv.Atoi(row[idx["iter"]])
			if err != nil {
				return nil, fmt.Errorf("benchsite: round %s: %s: iter %q: %w", r.ID, rel, row[idx["iter"]], err)
			}
			locMax = max(locMax, n)
		}
		if len(locTests) == 0 {
			return nil, fmt.Errorf("benchsite: round %s: %s: no rows with kind clean-%s", r.ID, rel, loc)
		}
		if loc == "en" {
			tests, maxIter = locTests, locMax
		} else if !maps.Equal(locTests, tests) || locMax != maxIter {
			return nil, fmt.Errorf("benchsite: round %s: %s: clean-%s has tests %v and %d iterations, clean-en has %v and %d",
				r.ID, rel, loc, slices.Sorted(maps.Keys(locTests)), locMax, slices.Sorted(maps.Keys(tests)), maxIter)
		}
		for _, test := range slices.Sorted(maps.Keys(tests)) {
			for _, tool := range r.Tools {
				if n := count[key{test, tool.ID}]; n != maxIter {
					return nil, fmt.Errorf("benchsite: round %s: %s: test %s, tool %s, clean-%s: %d rows, expected %d", r.ID, rel, test, tool.ID, loc, n, maxIter)
				}
			}
		}
	}
	m.values["methods"] = strconv.Itoa(len(tests))
	m.values["iterations"] = strconv.Itoa(maxIter)

	m.values["round.date"] = r.Date
	m.values["round.app.name"] = r.App.Name
	m.values["round.app.version"] = r.App.Version
	m.values["round.app.commit"] = r.App.Commit
	m.values["round.device.api"] = r.Device.API
	m.values["round.device.abi"] = r.Device.ABI
	for _, tool := range r.Tools {
		m.values["round.tool."+tool.ID+".name"] = tool.Name
		m.values["round.tool."+tool.ID+".version"] = tool.Version
	}
	return m, nil
}

func (l tvLoader) loadFocus(m *Metrics) error {
	rel := "report/04-focus.md"
	ts, err := l.tables(rel)
	if err != nil {
		return err
	}
	checks, err := l.find(rel, ts, "Focus checks: how each tool makes the check", "check_id")
	if err != nil {
		return err
	}
	if len(checks.Rows) == 0 {
		return fmt.Errorf("benchsite: round %s: %s: table %q has no rows", l.r.ID, rel, checks.Heading)
	}
	for _, tool := range l.r.Tools {
		ci, err := l.toolColumn(rel, checks, tool)
		if err != nil {
			return err
		}
		for _, row := range checks.Rows {
			v, err := l.cellAt(rel, checks, row, checks.Cols[ci])
			if err != nil {
				return err
			}
			m.values["focus."+row[0]+"."+tool.ID] = v
		}
	}
	for _, row := range checks.Rows {
		m.values["focus."+row[0]+".id"] = row[0]
	}
	m.values["focus.checks"] = strconv.Itoa(len(checks.Rows))
	perTool, err := l.find(rel, ts, "Per tool: focus checks by kind of support", "tool")
	if err != nil {
		return err
	}
	for _, tool := range l.r.Tools {
		for _, c := range [][2]string{{"focus_checks", "focus checks"}, {"native", "native"}, {"workaround", "workaround"}, {"cannot", "cannot"}, {"loc", "sum of loc_lines"}} {
			v, err := l.toolCell(rel, perTool, tool, c[1])
			if err != nil {
				return err
			}
			m.values["focus."+tool.ID+"."+c[0]] = v
		}
		total, err := strconv.Atoi(m.values["focus."+tool.ID+".focus_checks"])
		if err != nil {
			return fmt.Errorf("benchsite: round %s: %s: table %q, tool %s: focus checks %q is not an integer", l.r.ID, rel, perTool.Heading, tool.ID, m.values["focus."+tool.ID+".focus_checks"])
		}
		cannot, err := strconv.Atoi(m.values["focus."+tool.ID+".cannot"])
		if err != nil {
			return fmt.Errorf("benchsite: round %s: %s: table %q, tool %s: cannot %q is not an integer", l.r.ID, rel, perTool.Heading, tool.ID, m.values["focus."+tool.ID+".cannot"])
		}
		m.values["focus."+tool.ID+".can"] = strconv.Itoa(total - cannot)
	}
	return nil
}

func (l tvLoader) loadBreaks(m *Metrics) error {
	r := l.r
	rel := "report/05-breaks.md"
	ts, err := l.tables(rel)
	if err != nil {
		return err
	}
	matrix, err := l.find(rel, ts, "", "break")
	if err != nil {
		return err
	}
	if len(matrix.Rows) == 0 {
		return fmt.Errorf("benchsite: round %s: %s: table %q has no rows", r.ID, rel, matrix.Heading)
	}
	reps := -1
	for _, tool := range r.Tools {
		ci, err := l.toolColumn(rel, matrix, tool)
		if err != nil {
			return err
		}
		for _, row := range matrix.Rows {
			v, err := l.cellAt(rel, matrix, row, matrix.Cols[ci])
			if err != nil {
				return err
			}
			m.values["breaks."+row[0]+"."+tool.ID] = v
			n := 0
			for _, part := range strings.Split(v, ",") {
				if strings.TrimSpace(part) != "" {
					n++
				}
			}
			if reps >= 0 && n != reps {
				return fmt.Errorf("benchsite: round %s: %s: break %q, tool %s: %d repetitions, other cells have %d", r.ID, rel, row[0], tool.ID, n, reps)
			}
			reps = n
		}
	}
	m.values["breaks.count"] = strconv.Itoa(len(matrix.Rows))
	m.values["breaks.reps"] = strconv.Itoa(reps)

	perTool, err := l.find(rel, ts, "Per tool (", "tool")
	if err != nil {
		return err
	}
	summary, err := l.find(rel, ts, "Summary per tool", "tool")
	if err != nil {
		return err
	}
	focus, err := l.find(rel, ts, "Focus breaks only", "tool")
	if err != nil {
		return err
	}
	for _, spec := range []struct {
		t    Table
		cols [][2]string
		pre  string
	}{
		{perTool, [][2]string{{"runs", "runs"}, {"caught", "caught"}, {"fail-other", "fail-other"}, {"n/a-resource-bound", "n/a-resource-bound"},
			{"ttr_total_s_med", "median time_to_report_s over caught"}, {"msg_crash", "msg_crash on B7 (of 3)"}, {"recovery passes", "recovery PASS/total"}}, "breaks."},
		{summary, [][2]string{{"false-pass", "missed (false-pass)"}, {"false-alarm", "false alarm"}}, "breaks."},
		{focus, [][2]string{{"runs", "runs"}, {"caught", "caught"}, {"ttr", "median time to report s (caught)"}}, "focusbreaks."},
	} {
		for _, tool := range r.Tools {
			for _, c := range spec.cols {
				v, err := l.toolCell(rel, spec.t, tool, c[1])
				if err != nil {
					return err
				}
				m.values[spec.pre+tool.ID+"."+c[0]] = v
			}
		}
	}
	for _, tool := range r.Tools[1:] {
		if a, b := m.values["breaks."+r.Tools[0].ID+".runs"], m.values["breaks."+tool.ID+".runs"]; a != b {
			return fmt.Errorf("benchsite: round %s: %s: breaks.%s.runs is %q but breaks.%s.runs is %q", r.ID, rel, r.Tools[0].ID, a, tool.ID, b)
		}
	}
	for _, tool := range r.Tools[1:] {
		if a, b := m.values["focusbreaks."+r.Tools[0].ID+".runs"], m.values["focusbreaks."+tool.ID+".runs"]; a != b {
			return fmt.Errorf("benchsite: round %s: %s: %s: focusbreaks.%s.runs is %q but focusbreaks.%s.runs is %q", r.ID, rel, focus.Heading, r.Tools[0].ID, a, tool.ID, b)
		}
	}
	return nil
}
