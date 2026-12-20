package runner

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// A --tag that selects no test is INVALID_INPUT (exit 2), like zero test files: an empty run must not pass green in
// CI when the tag was mistyped. Nothing is opened.
func TestTagsSelectingNothingIsInvalidInput(t *testing.T) {
	dir := t.TempDir()
	pa := writeTest(t, dir, "a.fahis.yaml", "tags: [smoke, login]\n", assertTitle)
	pb := writeTest(t, dir, "b.fahis.yaml", "tags: [smoke]\n", assertTitle)
	pc := writeTest(t, dir, "c.fahis.yaml", "", assertTitle)
	op := newOpener(staticScene(titleNode))
	o := testOptions(op)
	o.Tags = []string{"smok", "logn"}
	res, err := Run(context.Background(), []string{pa, pb, pc}, o)
	if codeOf(err) != errcode.InvalidInput {
		t.Fatalf("err = %v, res = %+v; want INVALID_INPUT", err, res)
	}
	want := `no test has --tag "smok", "logn" (3 test files, tags in them: login, smoke)`
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("message = %q, want it to contain %q", err.Error(), want)
	}
	if op.openCount() != 0 {
		t.Fatalf("a device was opened %d times", op.openCount())
	}

	// No file has any tag: the message says so.
	o.Tags = []string{"smoke"}
	_, err = Run(context.Background(), []string{pc}, o)
	if codeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "(1 test file, tags in them: none)") {
		t.Fatalf("err = %v", err)
	}

	// A repeated tag is named once; a tag that differs only by a space shows it (quoted).
	o.Tags = []string{"smok", "smok", " smoke"}
	_, err = Run(context.Background(), []string{pa, pb}, o)
	if codeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), `no test has --tag "smok", " smoke" (2 test files`) {
		t.Fatalf("err = %v", err)
	}

	// --tag smoke,login is one tag: the message says to give one tag per flag.
	o.Tags = []string{"smoke,login"}
	_, err = Run(context.Background(), []string{pa, pb}, o)
	if codeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(),
		`("smoke,login" is one tag: give one tag per flag, --tag smoke --tag login)`) {
		t.Fatalf("err = %v", err)
	}

	// Only commas: no flags to suggest, and no dangling ", )".
	o.Tags = []string{", ,"}
	_, err = Run(context.Background(), []string{pa, pb}, o)
	if codeOf(err) != errcode.InvalidInput || !strings.HasSuffix(err.Error(), `(", ," is one tag: give one tag per flag)`) {
		t.Fatalf("err = %v", err)
	}

	// A piece a shell would split or expand is single-quoted, so the suggestion pastes as the literal tags.
	o.Tags = []string{"my tag,$REVIEW_TAG,it's,a;b,`x`,وسم,smoke"}
	_, err = Run(context.Background(), []string{pa, pb}, o)
	wantFlags := `--tag 'my tag' --tag '$REVIEW_TAG' --tag 'it'\''s' --tag 'a;b' --tag '` + "`x`" + `' --tag وسم --tag smoke)`
	if codeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "give one tag per flag, "+wantFlags) {
		t.Fatalf("err = %v", err)
	}
	if sh, lerr := exec.LookPath("sh"); lerr == nil && runtime.GOOS != "windows" {
		out, xerr := exec.Command(sh, "-c", `printf '%s\n' `+strings.TrimSuffix(wantFlags, ")")).Output()
		want := "--tag\nmy tag\n--tag\n$REVIEW_TAG\n--tag\nit's\n--tag\na;b\n--tag\n`x`\n--tag\nوسم\n--tag\nsmoke\n"
		if xerr != nil || string(out) != want {
			t.Fatalf("the shell reads the suggestion as %q (%v), want %q", out, xerr, want)
		}
	}

	// A piece with a control character cannot be pasted on one line: no flags are suggested, and the message stays
	// on one line.
	o.Tags = []string{"my tag,lo\ngin,smoke"}
	_, err = Run(context.Background(), []string{pa, pb}, o)
	if codeOf(err) != errcode.InvalidInput || strings.Contains(err.Error(), "\n") ||
		!strings.HasSuffix(err.Error(), `("my tag,lo\ngin,smoke" is one tag: give one tag per flag)`) {
		t.Fatalf("err = %v", err)
	}

	// The files' tags are listed bare unless quoting changes them or they hold a comma or space: a tag with a newline
	// does not break the message's line, nor a comma its list.
	pl := writeTest(t, t.TempDir(), "c.fahis.yaml", "tags: [\"lo\\ngin\", \"a,b\", smoke]\n", assertTitle)
	o.Tags = []string{"x"}
	_, err = Run(context.Background(), []string{pl}, o)
	if codeOf(err) != errcode.InvalidInput || strings.Contains(err.Error(), "\n") ||
		!strings.Contains(err.Error(), `tags in them: "a,b", "lo\ngin", smoke)`) {
		t.Fatalf("err = %v", err)
	}
}

// The tags the files have are listed up to 20, then counted.
func TestTagsSelectingNothingCapsTheList(t *testing.T) {
	dir := t.TempDir()
	// Exactly 20: all listed, no count.
	var twenty []string
	for i := range 20 {
		twenty = append(twenty, fmt.Sprintf("t%02d", i))
	}
	p20 := writeTest(t, dir, "b.fahis.yaml", "tags: ["+strings.Join(twenty, ", ")+"]\n", assertTitle)
	o20 := testOptions(newOpener(staticScene(titleNode)))
	o20.Tags = []string{"x"}
	if _, err := Run(context.Background(), []string{p20}, o20); codeOf(err) != errcode.InvalidInput ||
		!strings.Contains(err.Error(), "t18, t19)") || strings.Contains(err.Error(), "more") {
		t.Fatalf("20 tags: err = %v", err)
	}

	var tags []string
	for i := range 25 {
		tags = append(tags, fmt.Sprintf("t%02d", i))
	}
	p := writeTest(t, dir, "a.fahis.yaml", "tags: ["+strings.Join(tags, ", ")+"]\n", assertTitle)
	o := testOptions(newOpener(staticScene(titleNode)))
	o.Tags = []string{"x"}
	_, err := Run(context.Background(), []string{p}, o)
	if codeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "t18, t19 and 5 more)") ||
		strings.Contains(err.Error(), "t20") {
		t.Fatalf("err = %v", err)
	}
}

// A run where one --tag matches and another matches nothing still runs, and names the dead tag on the log.
func TestUnmatchedTagWarns(t *testing.T) {
	dir := t.TempDir()
	pa := writeTest(t, dir, "a.fahis.yaml", "tags: [smoke]\n", assertTitle)
	o := testOptions(newOpener(staticScene(titleNode)))
	var log bytes.Buffer
	o.Log = &log
	o.Tags = []string{"smoke", "smok"}
	res, err := Run(context.Background(), []string{pa}, o)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tests) != 1 || res.ExitCode != errcode.ExitOK {
		t.Fatalf("tests = %d, exit = %d", len(res.Tests), res.ExitCode)
	}
	if !strings.Contains(log.String(), `warning: no test has --tag "smok"`) {
		t.Fatalf("log = %q", log.String())
	}

	// Two dead tags, one of them repeated: one line, each named once. A repeated live tag warns nothing.
	log.Reset()
	o.Tags = []string{"smoke", "smok", "logn", "smok"}
	if _, err := Run(context.Background(), []string{pa}, o); err != nil {
		t.Fatal(err)
	}
	if got := log.String(); !strings.HasPrefix(got, "warning: no test has --tag \"smok\", \"logn\"\n") ||
		strings.Count(got, "warning:") != 1 {
		t.Fatalf("log = %q", got)
	}

	log.Reset()
	o.Tags = []string{"smoke", "smoke"}
	if _, err := Run(context.Background(), []string{pa}, o); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log.String(), "--tag") {
		t.Fatalf("a matching tag warned: %q", log.String())
	}
}
