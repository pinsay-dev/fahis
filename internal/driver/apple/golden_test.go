package apple

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// realScale is the screenshot-pixels-per-point scale of each real fixture, as written in testdata/PROVENANCE.md.
var realScale = map[string]float64{
	"ios_demo_home_ar.xml":   3,
	"ios_demo_home_en.xml":   3,
	"ios_demo_form_ar.xml":   3,
	"ios_demo_form_en.xml":   3,
	"tvos_demo_cards_ar.xml": 2,
	"tvos_demo_cards_en.xml": 2,
}

var updateGolden = flag.Bool("update", false, "update golden files")

// TestAppleGolden parses each WDA XML fixture, distills it and compares the JSON with testdata/golden/apple.
// Real captures use the scale measured on their simulator (realScale, matching testdata/PROVENANCE.md); the synthetic
// iOS files use 3 and the synthetic tvOS file 1.
func TestAppleGolden(t *testing.T) {
	base := filepath.Join("..", "..", "..", "testdata")
	real, err := filepath.Glob(filepath.Join(base, "apple", "real", "*.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(real) == 0 {
		t.Fatal("no real fixtures in testdata/apple/real")
	}
	inputs := append([]string{}, real...)
	for _, n := range []string{"ios_login_ar", "ios_login_en", "tvos_cards"} {
		inputs = append(inputs, filepath.Join(base, "apple", "synthetic", n+".xml"))
	}
	goldenDir := filepath.Join(base, "golden", "apple")
	for _, in := range inputs {
		name := strings.TrimSuffix(filepath.Base(in), ".xml")
		if strings.Contains(in, string(filepath.Separator)+"real"+string(filepath.Separator)) {
			name = "real_" + name
		}
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(in)
			if err != nil {
				t.Fatal(err)
			}
			platform, scale := driver.IOS, 3.0
			if strings.HasPrefix(filepath.Base(in), "tvos_") {
				platform, scale = driver.TVOS, 1.0
			}
			if s, ok := realScale[filepath.Base(in)]; ok {
				scale = s
			} else if strings.HasPrefix(name, "real_") {
				t.Fatalf("%s has no entry in realScale", filepath.Base(in))
			}
			root, n, err := ParseSource(src, SourceOptions{Scale: scale, Platform: platform})
			if err != nil {
				t.Fatalf("ParseSource: %v", err)
			}
			decorate(root) // as Driver.Observe does: handles, and wrappers with a visible child count as displayed
			obs := driver.RawObservation{
				Platform:  platform,
				Context:   driver.ContextNative,
				Viewport:  driver.Viewport{Width: root.Bounds.Width(), Height: root.Bounds.Height(), Unit: "px"},
				Root:      root,
				NodeCount: n,
			}
			res, err := distiller.Distill(&obs, distiller.Options{})
			if err != nil {
				t.Fatalf("Distill: %v", err)
			}
			got, err := json.MarshalIndent(res, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, '\n')
			golden := filepath.Join(goldenDir, name+".json")
			if *updateGolden {
				if err := os.MkdirAll(goldenDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			if string(got) != string(want) {
				t.Fatalf("golden mismatch for %s:\ngot:\n%s\nwant:\n%s", name, got, want)
			}
		})
	}
}
