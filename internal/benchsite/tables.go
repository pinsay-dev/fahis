package benchsite

import (
	"fmt"
	"slices"
	"strings"
)

const escapedPipe = "\x00"

type Table struct {
	Heading string // text of the nearest preceding "## " line, without "## "; "" if none
	Cols    []string
	Rows    [][]string
}

func ParseTables(md string) []Table {
	lines := strings.Split(md, "\n")
	var tables []Table
	heading := ""
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSuffix(lines[i], "\r")
		if strings.HasPrefix(line, "## ") {
			heading = strings.TrimPrefix(line, "## ")
			continue
		}
		if !strings.HasPrefix(line, "|") || i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "|---") {
			continue
		}
		t := Table{Heading: heading, Cols: splitRow(line)}
		for i += 2; i < len(lines) && strings.HasPrefix(lines[i], "|"); i++ {
			t.Rows = append(t.Rows, splitRow(lines[i]))
		}
		i--
		tables = append(tables, t)
	}
	return tables
}

func splitRow(line string) []string {
	line = strings.TrimSuffix(line, "\r")
	s := strings.TrimSuffix(strings.TrimPrefix(line, "| "), " |")
	cells := strings.Split(strings.ReplaceAll(s, `\|`, escapedPipe), " | ")
	for i, c := range cells {
		cells[i] = strings.ReplaceAll(c, escapedPipe, "|")
	}
	return cells
}

func FindTable(ts []Table, headingPrefix, firstCol string) (Table, error) {
	for _, t := range ts {
		if strings.HasPrefix(t.Heading, headingPrefix) && len(t.Cols) > 0 && t.Cols[0] == firstCol {
			return t, nil
		}
	}
	return Table{}, fmt.Errorf("benchsite: no table %q with first column %q", headingPrefix, firstCol)
}

func (t Table) Cell(rowKey, col string) (string, error) {
	for _, row := range t.Rows {
		if len(row) > 0 && strings.EqualFold(row[0], rowKey) {
			return t.cellAt(row, col)
		}
	}
	return "", fmt.Errorf("benchsite: table %q has no row %q (column %q)", t.Heading, rowKey, col)
}

func (t Table) cellAt(row []string, col string) (string, error) {
	key := ""
	if len(row) > 0 {
		key = row[0]
	}
	ci := slices.Index(t.Cols, col)
	if ci < 0 {
		return "", fmt.Errorf("benchsite: table %q has no column %q (row %q)", t.Heading, col, key)
	}
	if len(row) != len(t.Cols) {
		return "", fmt.Errorf("benchsite: table %q row %q has %d cells, the header has %d (column %q)", t.Heading, key, len(row), len(t.Cols), col)
	}
	return row[ci], nil
}
