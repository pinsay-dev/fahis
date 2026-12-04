package runner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// T323 #7: the loader confines flow files to Options.ProjectRoot.
func TestLoadAllProjectRoot(t *testing.T) {
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "common.fahis-flow.yaml"),
		[]byte("schemaVersion: 1\nkind: flow\nname: Common\nsteps:\n  - id: x\n    tap: {target: {selector: {accessibilityId: title}}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	call := func(f string) string { return "  - id: c\n    run_flow: {file: " + f + "}\n" + assertTitle }
	in := writeTest(t, filepath.Join(proj, "tests"), "a.fahis.yaml", "", call("../common.fahis-flow.yaml"))
	out := writeTest(t, filepath.Join(proj, "tests"), "b.fahis.yaml", "", call("../../common.fahis-flow.yaml"))
	if _, err := loadAll([]string{in}, proj, "", nil); err != nil {
		t.Fatalf("inside the project: %v", err)
	}
	if _, err := loadAll([]string{in}, "", "", nil); err == nil {
		t.Fatal("no project root: the test's folder confines the flow")
	}
	if _, err := loadAll([]string{out}, proj, "", nil); err == nil || !strings.Contains(err.Error(), "outside the project folder") {
		t.Fatalf("err = %v", err)
	}
}
