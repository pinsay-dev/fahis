package distiller

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

var updateGolden = flag.Bool("update", false, "update golden files")

func TestDistillGolden(t *testing.T) {
	pattern := filepath.Join("..", "..", "testdata", "distiller", "*.raw.json")
	inputs, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatalf("glob %s: %v", pattern, err)
	}
	if len(inputs) == 0 {
		t.Fatalf("no golden inputs matched %s", pattern)
	}

	goldenDir := filepath.Join("..", "..", "testdata", "golden", "distiller")
	for _, inPath := range inputs {
		base := filepath.Base(inPath)
		name := strings.TrimSuffix(base, ".raw.json")
		t.Run(name, func(t *testing.T) {
			rawBytes, err := os.ReadFile(inPath)
			if err != nil {
				t.Fatalf("read %s: %v", inPath, err)
			}
			var obs driver.RawObservation
			if err := json.Unmarshal(rawBytes, &obs); err != nil {
				t.Fatalf("unmarshal %s: %v", inPath, err)
			}

			res, err := Distill(&obs, Options{})
			if err != nil {
				t.Fatalf("Distill(%s): %v", name, err)
			}

			got, err := json.MarshalIndent(res, "", "  ")
			if err != nil {
				t.Fatalf("marshal result: %v", err)
			}
			got = append(got, '\n')

			goldenPath := filepath.Join(goldenDir, name+".json")
			if *updateGolden {
				if err := os.MkdirAll(goldenDir, 0o755); err != nil {
					t.Fatalf("mkdir %s: %v", goldenDir, err)
				}
				if err := os.WriteFile(goldenPath, got, 0o644); err != nil {
					t.Fatalf("write %s: %v", goldenPath, err)
				}
				return
			}

			want, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden %s: %v", goldenPath, err)
			}
			if string(got) != string(want) {
				t.Fatalf("golden mismatch for %s:\ngot:\n%s\nwant:\n%s", name, string(got), string(want))
			}
		})
	}
}
