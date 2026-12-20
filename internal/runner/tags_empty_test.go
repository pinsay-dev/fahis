package runner

import (
	"bytes"
	"context"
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
	want := "no tests match --tag smok, logn (3 test files, tags in them: login, smoke)"
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("message = %q, want it to contain %q", err.Error(), want)
	}
	if op.openCount() != 0 {
		t.Fatalf("a device was opened %d times", op.openCount())
	}

	// No file has any tag: the message says so.
	o.Tags = []string{"smoke"}
	_, err = Run(context.Background(), []string{pc}, o)
	if codeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "(1 test files, tags in them: none)") {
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
	if !strings.Contains(log.String(), "warning: --tag smok matches no test") {
		t.Fatalf("log = %q", log.String())
	}

	log.Reset()
	o.Tags = []string{"smoke"}
	if _, err := Run(context.Background(), []string{pa}, o); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log.String(), "--tag") {
		t.Fatalf("a matching tag warned: %q", log.String())
	}
}
