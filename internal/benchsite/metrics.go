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

type Metrics struct{ values map[string]string }

var cleanCols = []string{
	"n", "pass", "fail", "total_med", "total_p95", "tool_med", "tool_p95", "load1_med", "rss_mb_med",
	"host_cpu_s_med", "adb_cpu_s_med", "dev_cpu_s_med",
}

var breakCols = []string{
	"runs", "caught", "false-pass", "false-alarm", "ok-pass", "n/a-resource-bound", "ttr_total_s_med",
	"recovery passes",
}

var scoreCols = []string{"correct accepts", "correct rejects", "total"}

func LoadMetrics(r Round) (*Metrics, error) {
	if r.Status != "measured" {
		return nil, fmt.Errorf("benchsite: round %s is %s, not measured", r.ID, r.Status)
	}
	switch r.Kind {
	case "":
	case "tv":
		return loadTVMetrics(r)
	case "authoring":
		return loadAuthoringMetrics(r)
	default:
		return nil, fmt.Errorf("benchsite: round %s: kind %q is not \"\", \"tv\" or \"authoring\"", r.ID, r.Kind)
	}
	m := &Metrics{values: map[string]string{}}
	data := filepath.Join(r.Dir, "data")
	read := func(rel string) (string, error) {
		b, err := os.ReadFile(filepath.Join(data, filepath.FromSlash(rel)))
		if err != nil {
			return "", fmt.Errorf("benchsite: round %s: %w", r.ID, err)
		}
		return string(b), nil
	}
	tables := func(rel string) ([]Table, error) {
		md, err := read(rel)
		if err != nil {
			return nil, err
		}
		return ParseTables(md), nil
	}
	find := func(rel string, ts []Table, headingPrefix, firstCol string) (Table, error) {
		t, err := FindTable(ts, headingPrefix, firstCol)
		if err != nil {
			return Table{}, fmt.Errorf("benchsite: round %s: %s: %w", r.ID, rel, err)
		}
		return t, nil
	}
	cellAt := func(rel string, t Table, row []string, col string) (string, error) {
		v, err := t.cellAt(row, col)
		if err != nil {
			return "", fmt.Errorf("benchsite: round %s: %s: %w", r.ID, rel, err)
		}
		return v, nil
	}
	cell := func(rel string, t Table, rowKey, col string) (string, error) {
		v, err := t.Cell(rowKey, col)
		if err != nil {
			return "", fmt.Errorf("benchsite: round %s: %s: %w", r.ID, rel, err)
		}
		return v, nil
	}
	tsv := func(rel string) ([][]string, error) {
		text, err := read(rel)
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
				return nil, fmt.Errorf("benchsite: round %s: %s:%d: %d cells, the header has %d", r.ID, rel, n+1, len(cells), len(rows[0]))
			}
			rows = append(rows, cells)
		}
		if len(rows) == 0 {
			return nil, fmt.Errorf("benchsite: round %s: %s: no header row", r.ID, rel)
		}
		return rows, nil
	}
	col := func(rel string, header []string, name string) (int, error) {
		i := slices.Index(header, name)
		if i < 0 {
			return 0, fmt.Errorf("benchsite: round %s: %s: no column %q", r.ID, rel, name)
		}
		return i, nil
	}

	for _, loc := range []string{"en", "ar"} {
		rel := "report/03-clean-" + loc + ".md"
		ts, err := tables(rel)
		if err != nil {
			return nil, err
		}
		overall, err := find(rel, ts, "Overall per tool, raw", "tool")
		if err != nil {
			return nil, err
		}
		for _, tool := range r.Tools {
			for _, c := range cleanCols {
				v, err := cell(rel, overall, tool.ID, c)
				if err != nil {
					return nil, err
				}
				m.values["clean."+loc+"."+tool.ID+"."+c] = v
			}
		}
		ratios, err := find(rel, ts, "Ratios", "set")
		if err != nil {
			return nil, err
		}
		for _, k := range ratios.Cols[1:] {
			v, err := cell(rel, ratios, "raw", k)
			if err != nil {
				return nil, err
			}
			m.values["ratio."+loc+"."+strings.ReplaceAll(strings.ToLower(k), " / ", "_per_")] = v
		}
	}

	rel := "report/04-breaks.md"
	ts, err := tables(rel)
	if err != nil {
		return nil, err
	}
	matrix, err := find(rel, ts, "", "break")
	if err != nil {
		return nil, err
	}
	perTool, err := find(rel, ts, "Per tool", "tool")
	if err != nil {
		return nil, err
	}
	if len(matrix.Rows) == 0 {
		return nil, fmt.Errorf("benchsite: round %s: %s: table %q has no rows", r.ID, rel, matrix.Heading)
	}
	for _, tool := range r.Tools {
		for _, c := range breakCols {
			v, err := cell(rel, perTool, tool.ID, c)
			if err != nil {
				return nil, err
			}
			m.values["breaks."+tool.ID+"."+c] = v
		}
		ci := slices.IndexFunc(matrix.Cols, func(h string) bool { return strings.EqualFold(h, tool.Name) })
		if ci < 0 {
			return nil, fmt.Errorf("benchsite: round %s: %s: table %q has no column named like tool %q (%s)", r.ID, rel, matrix.Heading, tool.Name, tool.ID)
		}
		for _, row := range matrix.Rows {
			v, err := cellAt(rel, matrix, row, matrix.Cols[ci])
			if err != nil {
				return nil, err
			}
			m.values["breaks."+row[0]+"."+tool.ID] = v
		}
	}
	m.values["breaks.count"] = strconv.Itoa(len(matrix.Rows))
	reps := -1
	for _, row := range matrix.Rows {
		for _, tool := range r.Tools {
			ci := slices.IndexFunc(matrix.Cols, func(h string) bool { return strings.EqualFold(h, tool.Name) })
			if ci < 0 {
				return nil, fmt.Errorf("benchsite: round %s: %s: table %q has no column for tool %s", r.ID, rel, matrix.Heading, tool.Name)
			}
			v, err := cellAt(rel, matrix, row, matrix.Cols[ci])
			if err != nil {
				return nil, err
			}
			n := 0
			for _, part := range strings.Split(v, ",") {
				if strings.TrimSpace(part) != "" {
					n++
				}
			}
			if reps >= 0 && n != reps {
				return nil, fmt.Errorf("benchsite: round %s: %s: break %q, tool %s: %d repetitions, other cells have %d", r.ID, rel, row[0], tool.ID, n, reps)
			}
			reps = n
		}
	}
	m.values["breaks.reps"] = strconv.Itoa(reps)
	for _, tool := range r.Tools[1:] {
		if a, b := m.values["breaks."+r.Tools[0].ID+".runs"], m.values["breaks."+tool.ID+".runs"]; a != b {
			return nil, fmt.Errorf("benchsite: round %s: %s: breaks.%s.runs is %q but breaks.%s.runs is %q", r.ID, rel, r.Tools[0].ID, a, tool.ID, b)
		}
	}

	rel = "report/05-negative-both.md"
	ts, err = tables(rel)
	if err != nil {
		return nil, err
	}
	negative, err := find(rel, ts, "Both locales", "tool")
	if err != nil {
		return nil, err
	}
	for _, tool := range r.Tools {
		for _, c := range []string{"pass", "n"} {
			v, err := cell(rel, negative, tool.ID, c)
			if err != nil {
				return nil, err
			}
			m.values["negative."+tool.ID+"."+c] = v
		}
	}

	rel = "report/06-arabic.md"
	ts, err = tables(rel)
	if err != nil {
		return nil, err
	}
	score, err := find(rel, ts, "Score per mode", "mode")
	if err != nil {
		return nil, err
	}
	for _, tool := range r.Tools {
		if _, err := cell(rel, score, tool.ID, "total"); err != nil {
			return nil, err
		}
	}
	if len(score.Rows) == 0 {
		return nil, fmt.Errorf("benchsite: round %s: %s: table %q has no rows", r.ID, rel, score.Heading)
	}
	for _, row := range score.Rows {
		for _, c := range scoreCols {
			v, err := cellAt(rel, score, row, c)
			if err != nil {
				return nil, err
			}
			m.values["arabic."+row[0]+"."+c] = v
		}
	}
	cases := ""
	for i, row := range score.Rows {
		total, err := cellAt(rel, score, row, "total")
		if err != nil {
			return nil, err
		}
		_, den, ok := strings.Cut(total, "/")
		if !ok {
			return nil, fmt.Errorf("benchsite: round %s: %s: total %q of score row %q has no \"/\"", r.ID, rel, total, row[0])
		}
		if i > 0 && den != cases {
			return nil, fmt.Errorf("benchsite: round %s: %s: score row %q has %s cases, the first row has %s", r.ID, rel, row[0], den, cases)
		}
		cases = den
	}
	m.values["arabic.cases"] = cases
	form, err := find(rel, ts, "Form by mode", "form")
	if err != nil {
		return nil, err
	}
	for _, row := range form.Rows {
		for _, mode := range form.Cols[1:] {
			v, err := cellAt(rel, form, row, mode)
			if err != nil {
				return nil, err
			}
			m.values["arabic.form."+row[0]+"."+mode] = v
		}
	}

	rel = "report/07-authoring.md"
	ts, err = tables(rel)
	if err != nil {
		return nil, err
	}
	authoring, err := find(rel, ts, "", "work")
	if err != nil {
		return nil, err
	}
	toolCol, err := col(rel, authoring.Cols, "tool")
	if err != nil {
		return nil, err
	}
	for _, tool := range r.Tools {
		for _, row := range authoring.Rows {
			if row[0] != "total" || len(row) != len(authoring.Cols) || !strings.EqualFold(row[toolCol], tool.Name) {
				continue
			}
			runs, err := cellAt(rel, authoring, row, "runs")
			if err != nil {
				return nil, err
			}
			wall, err := cellAt(rel, authoring, row, "wall minutes (sum)")
			if err != nil {
				return nil, err
			}
			m.values["authoring."+tool.ID+".runs"] = runs
			m.values["authoring."+tool.ID+".wall"] = wall
			break
		}
	}

	rel = "report/authoring.tsv"
	rows, err := tsv(rel)
	if err != nil {
		return nil, err
	}
	toolCol, err = col(rel, rows[0], "tool")
	if err != nil {
		return nil, err
	}
	wallCol, err := col(rel, rows[0], "wall_min")
	if err != nil {
		return nil, err
	}
	for _, row := range rows[1:] {
		if row[toolCol] == "Maestro (tolerant regex)" {
			m.values["authoring.regex.wall"] = row[wallCol]
			break
		}
	}

	rel = "clean/runs.tsv"
	rows, err = tsv(rel)
	if err != nil {
		return nil, err
	}
	kindCol, err := col(rel, rows[0], "kind")
	if err != nil {
		return nil, err
	}
	testCol, err := col(rel, rows[0], "test")
	if err != nil {
		return nil, err
	}
	iterCol, err := col(rel, rows[0], "iter")
	if err != nil {
		return nil, err
	}
	toolCol, err = col(rel, rows[0], "tool")
	if err != nil {
		return nil, err
	}
	tests := map[string]bool{}
	maxIter := 0
	type cleanKey struct{ kind, test, tool string }
	rowCount := map[cleanKey]int{}
	for _, row := range rows[1:] {
		if row[kindCol] == "clean-en" || row[kindCol] == "clean-ar" {
			rowCount[cleanKey{row[kindCol], row[testCol], row[toolCol]}]++
		}
		if row[kindCol] != "clean-en" {
			continue
		}
		tests[row[testCol]] = true
		n, err := strconv.Atoi(row[iterCol])
		if err != nil {
			return nil, fmt.Errorf("benchsite: round %s: %s: iter %q: %w", r.ID, rel, row[iterCol], err)
		}
		if n > maxIter {
			maxIter = n
		}
	}
	if len(tests) == 0 {
		return nil, fmt.Errorf("benchsite: round %s: %s: no rows with kind clean-en", r.ID, rel)
	}
	for _, kind := range []string{"clean-en", "clean-ar"} {
		for _, test := range slices.Sorted(maps.Keys(tests)) {
			for _, tool := range r.Tools {
				if n := rowCount[cleanKey{kind, test, tool.ID}]; n != maxIter {
					return nil, fmt.Errorf("benchsite: round %s: %s: test %s, tool %s, %s: %d rows, expected %d", r.ID, rel, test, tool.ID, kind, n, maxIter)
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

func (m *Metrics) Lookup(id string) (string, error) {
	v, ok := m.values[id]
	if !ok {
		return "", fmt.Errorf("benchsite: unknown metric %s", id)
	}
	return v, nil
}

func (m *Metrics) IDs() []string {
	return slices.Sorted(maps.Keys(m.values))
}

var aiNumericCols = []string{
	"wall_min", "turns", "tool_calls", "mcp_calls", "input_tokens", "output_tokens", "cache_read_tokens",
	"cache_write_tokens", "tokens_uncached", "tokens_cache", "tokens_total", "attempts", "failed_attempts",
	"fix_iterations", "first_pass", "en_pass", "ar_pass", "scenarios", "workarounds", "files", "helper_files",
	"lines", "code_lines",
}

// aiArmsHeader is the header of data/ai/arms.tsv, as the data contract fixes it.
var aiArmsHeader = []string{"tool", "agent", "agent_version", "model", "mcp", "started_at", "ended_at", "wall_min", "end_reason", "agent_runs", "turns", "tool_calls", "mcp_calls", "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "tokens_uncached", "tokens_cache", "tokens_total", "attempts", "infra_attempts", "failed_attempts", "fix_iterations", "first_pass", "en_pass", "ar_pass", "scenarios", "workarounds", "files", "helper_files", "lines", "code_lines", "other_models"}

// loadAuthoringMetrics reads data/ai/arms.tsv of an authoring round into ai.<tool>.<col> metrics.
func loadAuthoringMetrics(r Round) (*Metrics, error) {
	const rel = "data/ai/arms.tsv"
	b, err := os.ReadFile(filepath.Join(r.Dir, filepath.FromSlash(rel)))
	if err != nil {
		return nil, fmt.Errorf("benchsite: round %s: %w", r.ID, err)
	}
	var rows [][]string
	for n, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		cells := strings.Split(line, "\t")
		if len(rows) > 0 && len(cells) != len(rows[0]) {
			return nil, fmt.Errorf("benchsite: round %s: %s:%d: %d cells, the header has %d", r.ID, rel, n+1, len(cells), len(rows[0]))
		}
		rows = append(rows, cells)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("benchsite: round %s: %s: no header row", r.ID, rel)
	}
	header := rows[0]
	if !slices.Equal(header, aiArmsHeader) {
		return nil, fmt.Errorf("benchsite: round %s: %s: header is not the data contract's (want %s)", r.ID, rel, strings.Join(aiArmsHeader, " "))
	}
	idx := map[string]int{}
	for _, c := range append([]string{"tool", "mcp"}, aiNumericCols...) {
		i := slices.Index(header, c)
		if i < 0 {
			return nil, fmt.Errorf("benchsite: round %s: %s: no column %q", r.ID, rel, c)
		}
		idx[c] = i
	}
	byTool := map[string][]string{}
	for _, row := range rows[1:] {
		if _, dup := byTool[row[idx["tool"]]]; dup {
			return nil, fmt.Errorf("benchsite: round %s: %s: tool %q twice", r.ID, rel, row[idx["tool"]])
		}
		byTool[row[idx["tool"]]] = row
	}
	m := &Metrics{values: map[string]string{}}
	for _, tool := range r.Tools {
		row, ok := byTool[tool.ID]
		if !ok {
			return nil, fmt.Errorf("benchsite: round %s: %s: no row for tool %q", r.ID, rel, tool.ID)
		}
		for _, c := range aiNumericCols {
			m.values["ai."+tool.ID+"."+c] = row[idx[c]]
		}
		m.values["ai."+tool.ID+".mcp"] = row[idx["mcp"]]
	}
	if r.Agent == nil {
		return nil, fmt.Errorf("benchsite: round %s: an authoring round needs \"agent\"", r.ID)
	}
	if r.Sample == "" {
		return nil, fmt.Errorf("benchsite: round %s: an authoring round needs \"sample\"", r.ID)
	}
	m.values["ai.agent.name"] = r.Agent.Name
	m.values["ai.agent.version"] = r.Agent.Version
	m.values["ai.agent.model"] = r.Agent.Model
	m.values["ai.sample"] = r.Sample
	m.values["ai.app.name"] = r.App.Name
	m.values["ai.app.version"] = r.App.Version
	m.values["ai.date"] = r.Date
	for _, tool := range r.Tools {
		if tool.Version != "" {
			m.values["ai.tool."+tool.ID+".version"] = tool.Version
		}
	}
	return m, nil
}

// Merge returns a new Metrics holding both sets; a key in both must have the same value.
func (m *Metrics) Merge(o *Metrics) (*Metrics, error) {
	out := &Metrics{values: map[string]string{}}
	for _, src := range []*Metrics{m, o} {
		if src == nil {
			continue
		}
		for k, v := range src.values {
			if prev, ok := out.values[k]; ok && prev != v {
				return nil, fmt.Errorf("benchsite: metric %s is %q in one round and %q in another", k, prev, v)
			}
			out.values[k] = v
		}
	}
	return out, nil
}
