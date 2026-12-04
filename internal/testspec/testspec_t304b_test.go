package testspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func t304bFile(t *testing.T, vars, steps string) (*Test, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\n" +
		vars + "steps:\n" + steps + "  - id: z\n    assert:\n      predicate:\n        kind: exists\n        selector:\n          accessibilityId: x\n"
	path := filepath.Join(dir, "t.fahis.yaml")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return ParseFile(path, "")
}

func TestVariablesInURLAppIDFiles(t *testing.T) {
	test, err := t304bFile(t, "variables:\n  base: \"https://x.test\"\n  user: bob\n  pkg: com.other.app\n  dir: \".\"\n",
		"  - id: l\n    open_link: {url: \"${base}/login?u=${user}\"}\n"+
			"  - id: c\n    clear_state: {appId: \"${pkg}\"}\n"+
			"  - id: m\n    add_media: {files: [\"${dir}/a.png\"]}\n")
	if err != nil {
		t.Fatal(err)
	}
	steps, _, err := test.Expand(driver.Android)
	if err != nil {
		t.Fatal(err)
	}
	if u := steps[0].Action.URL; u != "https://x.test/login?u=bob" {
		t.Errorf("url = %q", u)
	}
	if a := steps[0].Action.AppID; a != "com.example.app" {
		t.Errorf("open_link appId = %q", a)
	}
	if a := steps[1].Action.AppID; a != "com.other.app" {
		t.Errorf("appId = %q", a)
	}
	if a := steps[2].Action; !filepath.IsAbs(a.MediaRoot) || len(a.Files) != 1 || filepath.IsAbs(a.Files[0]) || filepath.Base(a.Files[0]) != "a.png" {
		t.Errorf("media root %q files = %v", a.MediaRoot, a.Files)
	}
}

func TestVariablesInNewFieldsErrors(t *testing.T) {
	cases := map[string]struct{ vars, steps, want string }{
		"undeclared":     {"", "  - id: l\n    open_link: {url: \"${missing}/x\"}\n", "variable ${missing} is not declared"},
		"bad scheme":     {"variables: {base: \"javascript:x\"}\n", "  - id: l\n    open_link: {url: \"${base}\"}\n", "scheme"},
		"escaping files": {"variables: {dir: \"../..\"}\n", "  - id: m\n    add_media: {files: [\"${dir}/a.png\"]}\n", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			test, err := t304bFile(t, c.vars, c.steps)
			if err == nil {
				_, _, err = test.Expand(driver.Android)
			}
			if err == nil || errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want INVALID_INPUT containing %q", err, c.want)
			}
		})
	}
}
