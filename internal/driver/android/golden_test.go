package android

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

var updateGolden = flag.Bool("update", false, "update golden snapshot files")

var goldenFixedTime = time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

// syntheticSkip lists intentionally invalid XML fixtures used for ParseSource error tests.
var syntheticSkip = map[string]bool{
	"dtd.xml":       true,
	"malformed.xml": true,
}

func TestAndroidSnapshotGoldens(t *testing.T) {
	realFiles, err := filepath.Glob(filepath.Join("..", "..", "..", "testdata", "android", "real", "*.xml"))
	if err != nil {
		t.Fatalf("glob real fixtures: %v", err)
	}
	if len(realFiles) != 14 {
		t.Fatalf("expected 14 real fixtures, got %d", len(realFiles))
	}

	synthFiles, err := filepath.Glob(filepath.Join("..", "..", "..", "testdata", "android", "synthetic", "*.xml"))
	if err != nil {
		t.Fatalf("glob synthetic fixtures: %v", err)
	}

	var fixtures []string
	fixtures = append(fixtures, realFiles...)
	for _, f := range synthFiles {
		if syntheticSkip[filepath.Base(f)] {
			continue
		}
		fixtures = append(fixtures, f)
	}
	sort.Strings(fixtures)

	goldenDir := filepath.Join("..", "..", "..", "testdata", "golden", "snapshot")
	if *updateGolden {
		if err := os.MkdirAll(goldenDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(%s): %v", goldenDir, err)
		}
	}

	sensitiveIDs := []string{"password"}
	policy := redact.Policy{
		SensitiveIDs: sensitiveIDs,
		DetectEmail:  true,
		DetectPhone:  true,
	}

	for _, fixturePath := range fixtures {
		base := strings.TrimSuffix(filepath.Base(fixturePath), ".xml")
		t.Run(base, func(t *testing.T) {
			rawXML, err := os.ReadFile(fixturePath)
			if err != nil {
				t.Fatalf("read fixture %s: %v", fixturePath, err)
			}

			root, meta, nodeCount, err := ParseSource(bytes.NewReader(rawXML), SourceLimits{})
			if err != nil {
				t.Fatalf("ParseSource(%s): %v", fixturePath, err)
			}

			appID := firstPackage(root)
			platform := driver.Android
			if strings.HasPrefix(base, "tv_") {
				platform = driver.AndroidTV
			}
			obs := &driver.RawObservation{
				Platform: platform,
				AppID:    appID,
				Context:  driver.ContextNative,
				Viewport: driver.Viewport{
					Width:    meta.Width,
					Height:   meta.Height,
					Unit:     "px",
					Rotation: meta.Rotation,
				},
				Root:       root,
				NodeCount:  nodeCount,
				CapturedAt: goldenFixedTime,
			}

			distRes, err := distiller.Distill(obs, distiller.Options{
				SensitiveIDs: sensitiveIDs,
			})
			if err != nil {
				t.Fatalf("Distill(%s): %v", base, err)
			}

			if _, err := redact.Elements(distRes.Elements, policy); err != nil {
				t.Fatalf("redact.Elements(%s): %v", base, err)
			}

			store := snapshot.NewStore("sess_golden")
			snap, err := store.Capture(obs, distRes.Elements)
			if err != nil {
				t.Fatalf("Capture(%s): %v", base, err)
			}

			got, err := json.MarshalIndent(snap, "", "  ")
			if err != nil {
				t.Fatalf("MarshalIndent(%s): %v", base, err)
			}
			got = append(got, '\n')

			goldenPath := filepath.Join(goldenDir, base+".json")
			if *updateGolden {
				if err := os.WriteFile(goldenPath, got, 0o644); err != nil {
					t.Fatalf("WriteFile(%s): %v", goldenPath, err)
				}
			}

			want, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden %s (run with -update to generate): %v", goldenPath, err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("golden mismatch for %s (run with -update if intentional)", goldenPath)
			}

			gotStr := string(got)
			if strings.Contains(gotStr, "Dummy-Passw0rd") {
				t.Errorf("golden %s contains Dummy-Passw0rd", base)
			}
			if strings.Contains(strings.ToLower(gotStr), "secret") {
				t.Errorf("golden %s contains secret", base)
			}

			keys := make(map[string]struct{}, len(snap.Elements))
			for i, el := range snap.Elements {
				if el.Key == "" {
					t.Errorf("element[%d] has empty key", i)
				}
				if el.Ref == "" {
					t.Errorf("element[%d] has empty ref", i)
				}
				keys[el.Key] = struct{}{}
			}
			for i, el := range snap.Elements {
				if el.ParentKey != "" {
					if _, ok := keys[el.ParentKey]; !ok {
						t.Errorf("element[%d] (%s) parentKey %q not found in snapshot", i, el.Key, el.ParentKey)
					}
				}
			}
		})
	}
}

func firstPackage(n *driver.RawNode) string {
	if n == nil {
		return ""
	}
	if n.Package != "" {
		return n.Package
	}
	for _, c := range n.Children {
		if pkg := firstPackage(c); pkg != "" {
			return pkg
		}
	}
	return ""
}
