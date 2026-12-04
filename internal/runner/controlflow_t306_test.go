package runner

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExpandPathsSkipsFlowFiles(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a.fahis.yaml", "b.fahis.yml", "x.fahis-flow.yaml", "y.fahis-flow.yml", "sub/z.fahis-flow.yaml"} {
		p := filepath.Join(dir, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ExpandPaths([]string{dir})
	if err != nil || len(got) != 2 || filepath.Base(got[0]) != "a.fahis.yaml" || filepath.Base(got[1]) != "b.fahis.yml" {
		t.Fatalf("got %v, %v", got, err)
	}
}
