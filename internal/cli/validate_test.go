package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const cliHeader = "schemaVersion: 1\nname: t\nplatforms: [android]\napp:\n  android: com.example.app\n"
const cliTap = "steps:\n  - id: t\n    tap:\n      target: {selector: {accessibilityId: x}}\n"
const cliAssert = cliTap + "  - id: a\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: x}}\n"

func writeCLIFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestValidateReportsEveryFile(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	writeCLIFile(t, dir, "a.fahis.yaml", cliHeader+"status: validated\n"+cliAssert)
	writeCLIFile(t, dir, "b.fahis.yaml", cliHeader+"status: draft\n"+cliTap)
	writeCLIFile(t, dir, "c.fahis.yaml", "schemaVersion: 1\nnope: true\n")

	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"validate", dir, "--json", "--lang", "en"}, &stdout, &stderr)
	if code != errcode.ExitInvalidInput {
		t.Fatalf("exit = %d, want 2; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var out struct {
		Files []struct {
			Path, Status string
			Valid        bool
			Issues       []struct{ StepID, Message string }
		}
	}
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		t.Fatalf("%v\n%s", err, stdout.String())
	}
	if len(out.Files) != 3 {
		t.Fatalf("every file must be reported: %+v", out.Files)
	}
	want := []struct {
		status string
		valid  bool
	}{{"validated", true}, {"draft", false}, {"invalid", false}}
	for i, w := range want {
		if out.Files[i].Status != w.status || out.Files[i].Valid != w.valid {
			t.Fatalf("file %d (%s): status=%s valid=%v", i, out.Files[i].Path, out.Files[i].Status, out.Files[i].Valid)
		}
	}

	// Non-strict accepts the draft; the invalid file still fails.
	stdout.Reset()
	code = Execute(context.Background(), []string{"validate", "--strict=false", filepath.Join(dir, "a.fahis.yaml"), filepath.Join(dir, "b.fahis.yaml")}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "draft") {
		t.Fatalf("exit=%d out=%s", code, stdout.String())
	}
}

func TestRunRefusesDraftWithExit2(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	p := writeCLIFile(t, dir, "d.fahis.yaml", cliHeader+"status: draft\n"+cliTap)
	cfg := writeConfig(t, `{"schemaVersion": 1, "language": "en", "allowedApps": ["com.example.app"],
		"targets": {"dev": {"platform": "android", "device": "emulator-5580", "app": "com.example.app"}}}`)
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"run", p, "--config", cfg, "--output", filepath.Join(dir, "runs")}, &stdout, &stderr)
	if code != errcode.ExitInvalidInput || !strings.Contains(stderr.String(), "d.fahis.yaml") {
		t.Fatalf("exit=%d stderr=%s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "runs")); !os.IsNotExist(err) {
		t.Fatal("nothing may be written for a refused run")
	}
}

func TestRunUnavailableFlags(t *testing.T) {
	isolateEnv(t)
	for _, args := range [][]string{
		{"run", "x.fahis.yaml", "--headed"},
	} {
		var stdout, stderr bytes.Buffer
		if code := Execute(context.Background(), append(args, "--lang", "en"), &stdout, &stderr); code != errcode.ExitPrerequisite {
			t.Fatalf("%v: exit=%d stderr=%s", args, code, stderr.String())
		}
	}
}

func TestRunVarFlag(t *testing.T) {
	var v varFlag = map[string]string{}
	for _, s := range []string{"a=1", "b=2", "a=3=4"} {
		if err := v.Set(s); err != nil {
			t.Fatal(err)
		}
	}
	if len(v) != 2 || v["a"] != "3=4" || v["b"] != "2" {
		t.Fatalf("vars = %v", v)
	}
	for _, bad := range []string{"bad", "1x=2", "a-b=2", "=x"} {
		if err := (&v).Set(bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
	isolateEnv(t)
	var stdout, stderr bytes.Buffer
	if code := Execute(context.Background(), []string{"run", "--var", "bad", "x.fahis.yaml"}, &stdout, &stderr); code != errcode.ExitInvalidInput {
		t.Fatalf("exit = %d, want 2; %s %s", code, stdout.String(), stderr.String())
	}
}

// T323 #7: validate confines flow files to the project folder (the config's folder), not the test's folder.
func TestValidateFlowsUseProjectRoot(t *testing.T) {
	isolateEnv(t)
	proj := t.TempDir()
	cfg := writeCLIFile(t, proj, "fahis.config.json", "{}")
	writeCLIFile(t, proj, "common.fahis-flow.yaml", "schemaVersion: 1\nkind: flow\nname: C\nsteps:\n  - id: x\n    tap:\n      target: {selector: {accessibilityId: x}}\n")
	sub := filepath.Join(proj, "tests")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	call := func(f string) string {
		return cliHeader + "status: validated\nsteps:\n  - id: c\n    run_flow: {file: " + f + "}\n" +
			"  - id: a\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: x}}\n"
	}
	in := writeCLIFile(t, sub, "in.fahis.yaml", call("../common.fahis-flow.yaml"))
	out := writeCLIFile(t, sub, "out.fahis.yaml", call("../../common.fahis-flow.yaml"))
	var stdout, stderr bytes.Buffer
	if code := Execute(context.Background(), []string{"validate", "--config", cfg, in}, &stdout, &stderr); code != 0 {
		t.Fatalf("inside the project: exit %d\n%s%s", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := Execute(context.Background(), []string{"validate", "--config", cfg, out}, &stdout, &stderr); code == 0 || !strings.Contains(stdout.String()+stderr.String(), "outside the project folder") {
		t.Fatalf("outside the project: exit %d\n%s%s", code, stdout.String(), stderr.String())
	}
}

func TestValidatePromote(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	clean := cliHeader + "status: draft   # keep me\n" + cliAssert
	validated := cliHeader + "status: validated\n" + cliAssert
	warned := cliHeader + "status: draft\n" + cliTap
	nokey := cliHeader + "  # status: draft\n" + cliAssert
	a := writeCLIFile(t, dir, "a.fahis.yaml", clean)
	b := writeCLIFile(t, dir, "b.fahis.yaml", validated)
	c := writeCLIFile(t, dir, "c.fahis.yaml", warned)

	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"validate", "--promote", a, b, c, "--lang", "en"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "promoted: "+a) || strings.Contains(stdout.String(), "promoted: "+b) || strings.Contains(stdout.String(), "promoted: "+c) {
		t.Fatalf("unexpected output: %s", stdout.String())
	}
	got, _ := os.ReadFile(a)
	if want := strings.Replace(clean, "status: draft   # keep me", "status: validated   # keep me", 1); string(got) != want {
		t.Fatalf("promoted file differs by more than the status line:\n%s", got)
	}
	if got, _ := os.ReadFile(b); string(got) != validated {
		t.Fatal("validated file was changed")
	}
	if got, _ := os.ReadFile(c); string(got) != warned {
		t.Fatal("draft with a warning was promoted")
	}

	// No top-level status line to rewrite: reported, file untouched.
	d := writeCLIFile(t, dir, "d.fahis.yaml", nokey)
	stdout.Reset()
	Execute(context.Background(), []string{"validate", "--promote", d, "--lang", "en"}, &stdout, &stderr)
	if got, _ := os.ReadFile(d); string(got) != nokey {
		t.Fatal("file without a status line was changed")
	}
	_ = stdout
}

// validate --lang ar prints its findings in Arabic; --lang en and --json keep their text, whatever the language.
func TestValidateTextFollowsLang(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	files := []string{
		writeCLIFile(t, dir, "v.fahis.yaml", cliHeader+"status: validated\n"+cliTap), // validated, no assertion
		writeCLIFile(t, dir, "d.fahis.yaml", cliHeader+"status: draft\n"+cliTap),     // draft with a finding
		writeCLIFile(t, dir, "p.fahis.yaml", cliHeader+"status: draft\n"+cliAssert),  // plain draft
	}
	run := func(args ...string) string {
		var stdout, stderr bytes.Buffer
		Execute(context.Background(), append([]string{"validate"}, append(args, files...)...), &stdout, &stderr)
		return stdout.String()
	}
	ar := run("--lang", "ar")
	for _, english := range []string{"a validated test must pass", "has no required assertion", "the test is a draft", "add an assert step"} {
		if strings.Contains(ar, english) {
			t.Errorf("--lang ar holds the English %q:\n%s", english, ar)
		}
	}
	for _, arabic := range []string{"اختبار بحالة validated يجب أن ينجح في التحقق الثابت", "المنصة android ليس فيها تحقق مطلوب", "الاختبار مسودة"} {
		if !strings.Contains(ar, arabic) {
			t.Errorf("--lang ar lacks %q:\n%s", arabic, ar)
		}
	}
	en := run("--lang", "en")
	for _, want := range []string{
		"a validated test must pass static validation: platform android has no required assertion: add an assert step that always runs on android and is not optional (a wait does not count)",
		"platform android has no required assertion",
		"the test is a draft",
	} {
		if !strings.Contains(en, want) {
			t.Errorf("--lang en lacks %q:\n%s", want, en)
		}
	}
	if json := run("--json", "--lang", "en"); run("--json", "--lang", "ar") != json {
		t.Errorf("--json differs between languages:\n%s", json)
	}
}
