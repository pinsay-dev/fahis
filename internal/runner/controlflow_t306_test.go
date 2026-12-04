package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const t306Test = "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\ncaptures: [c]\nsteps:\n"
const t306Tail = "  - id: z\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: x}}\n"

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

func TestLoadAllRefusesControlFlow(t *testing.T) {
	sel := "{selector: {accessibilityId: a}}"
	for name, step := range map[string]string{
		"run_flow":     "  - id: blk\n    run_flow: {steps: [{id: k, tap: {target: " + sel + "}}]}\n",
		"repeat":       "  - id: blk\n    repeat: {times: 2, steps: [{id: k, tap: {target: " + sel + "}}]}\n",
		"copy_text":    "  - id: blk\n    copy_text: {target: " + sel + ", from: text, into: c}\n",
		"skipIfAbsent": "  - id: blk\n    tap: {target: " + sel + "}\n    skipIfAbsent: true\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "a.fahis.yaml")
			if err := os.WriteFile(p, []byte(t306Test+step+t306Tail), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := loadAll([]string{p}, "", nil)
			if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), `step "blk": control flow needs T307`) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}
