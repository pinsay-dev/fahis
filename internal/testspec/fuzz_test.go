package testspec

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzParse: Parse never panics, and every accepted input re-validates (a validated test has no findings) and
// expands on every declared platform.
func FuzzParse(f *testing.F) {
	files, _ := filepath.Glob(filepath.Join(fixtureDir, "*.fahis.yaml"))
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	f.Add([]byte(""))
	f.Add([]byte("a: [[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[["))
	f.Add([]byte("\xEF\xBB\xBFschemaVersion: 1\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		tt, err := Parse(data, "fuzz")
		if err != nil {
			return
		}
		issues := tt.Validate(true)
		if tt.Status == StatusValidated && len(issues) != 0 {
			t.Fatalf("validated test has findings: %v", issues)
		}
		for _, p := range tt.Platforms {
			if _, _, err := tt.Expand(p); err != nil {
				t.Fatalf("accepted test fails to expand on %s: %v", p, err)
			}
		}
	})
}
