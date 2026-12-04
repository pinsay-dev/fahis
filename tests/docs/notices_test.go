package docs_test

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// mainModule is Fahis itself; it is not a third-party dependency.
const mainModule = "github.com/pinsay-dev/fahis"

// TestNoticesCoverLinkedModules checks that every module linked into ./cmd/fahis has a row in
// THIRD_PARTY_NOTICES.md, and that the row names the module's version. It builds nothing: it only reads the module
// list that go list reports for each target OS, so modules that exist only on Windows (go-ole, wmi, mousetrap) are
// checked too.
func TestNoticesCoverLinkedModules(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("the go tool is not on PATH; this host-independent check runs on macOS and Linux")
	}
	notices, err := os.ReadFile("../../THIRD_PARTY_NOTICES.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, goos := range []string{"darwin", "linux", "windows"} {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{.Path}} {{.Version}}{{end}}", "./cmd/fahis")
		cmd.Dir = "../.."
		cmd.Env = append(os.Environ(), "GOOS="+goos)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list (GOOS=%s): %v", goos, err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			path, version, _ := strings.Cut(strings.TrimSpace(line), " ")
			// The main module has no version row; a module without a version has nothing to compare.
			if path == "" || path == mainModule || version == "" {
				continue
			}
			row := regexp.MustCompile(`(?m)^\| ` + regexp.QuoteMeta(path) + `[ |(].*$`).Find(notices)
			if row == nil {
				t.Errorf("%s is linked into ./cmd/fahis (GOOS=%s) but has no row in THIRD_PARTY_NOTICES.md", path, goos)
				continue
			}
			if !strings.Contains(string(row), "| "+version+" |") {
				t.Errorf("%s %s is linked into ./cmd/fahis (GOOS=%s) but its THIRD_PARTY_NOTICES.md row does not name that version", path, version, goos)
			}
		}
	}
}
