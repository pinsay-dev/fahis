package benchsite

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
)

// Coverage is docs/benchmark/coverage.json: what each tool covers, one cell per tool and attribute.
type Coverage struct {
	Checked    string     `json:"checked"`
	Attributes []CovAttr  `json:"attributes"`
	Entries    []CovEntry `json:"entries"`
}

type CovAttr struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // "bool" (yes/no/partial/unknown) or "text"
}

type CovEntry struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	URL      string             `json:"url"`
	Measured bool               `json:"measured"`
	Planned  bool               `json:"planned"`
	Maker    string             `json:"maker"`
	Cells    map[string]CovCell `json:"cells"`
}

type CovCell struct {
	Value   string     `json:"value"`
	ValueAR string     `json:"value_ar"`
	TextEN  string     `json:"text_en"`
	TextAR  string     `json:"text_ar"`
	Source  string     `json:"source"`
	Matrix  [][]string `json:"matrix"`
	Level   string     `json:"level"`
}

func LoadCoverage(path string) (Coverage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Coverage{}, err
	}
	var c Coverage
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Coverage{}, fmt.Errorf("%s: %w", path, err)
	}
	if dec.More() {
		return Coverage{}, fmt.Errorf("%s: more than one JSON value", path)
	}
	for _, e := range c.Entries {
		for _, a := range c.Attributes {
			if _, ok := e.Cells[a.ID]; !ok {
				return Coverage{}, fmt.Errorf("%s: entry %s has no cell for attribute %s", path, e.ID, a.ID)
			}
		}
	}
	return c, nil
}
