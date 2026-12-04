package compiler

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

var update = flag.Bool("update", false, "write golden files")

var wantStatus = map[string]testspec.Status{
	"login_flow": testspec.StatusValidated, "literal_secret": testspec.StatusDraft,
	"failed_mutation": testspec.StatusDraft, "failed_lookup": testspec.StatusValidated,
	"no_assertion": testspec.StatusDraft, "arabic_rtl": testspec.StatusValidated,
	"no_unique_selector": testspec.StatusDraft, "repeated_waits": testspec.StatusValidated,
	"new_ops": testspec.StatusDraft,
}

func fixture(t *testing.T, name string) []Entry {
	t.Helper()
	entries, err := Open("../../testdata/compiler/" + name + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestGolden(t *testing.T) {
	files, err := filepath.Glob("../../testdata/compiler/*.jsonl")
	if err != nil || len(files) != len(wantStatus) {
		t.Fatalf("fixtures = %v, %v", files, err)
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		t.Run(name, func(t *testing.T) {
			out, err := Compile(fixture(t, name), Options{Name: name, AllowedSecretEnv: []string{"FAHIS_DEMO_PASSWORD"}})
			if err != nil {
				t.Fatal(err)
			}
			if out.Status != wantStatus[name] {
				t.Errorf("status = %s, want %s; warnings %v", out.Status, wantStatus[name], out.Warnings)
			}
			if _, err := testspec.Parse(out.YAML, name); err != nil {
				t.Fatalf("output does not parse: %v\n%s", err, out.YAML)
			}
			golden := filepath.Join("../../testdata/golden/compiler", name+".fahis.yaml")
			if *update {
				if err := os.WriteFile(golden, out.YAML, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out.YAML, want) {
				t.Errorf("golden mismatch for %s:\n%s", name, out.YAML)
			}
		})
	}
}

func TestWarningsAndFacts(t *testing.T) {
	compile := func(name string) Output {
		out, err := Compile(fixture(t, name), Options{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	warned := func(name, want string) {
		t.Helper()
		for _, w := range compile(name).Warnings {
			if w == want {
				return
			}
		}
		t.Errorf("%s: warning %q missing in %v", name, want, compile(name).Warnings)
	}
	warned("literal_secret", "fill at seq 2 needs a secret reference")
	warned("failed_mutation", "mutation at seq 2 had outcome uncertain; review it")
	warned("failed_lookup", "omitted failed assert at seq 3")
	warned("no_unique_selector", "no unique persistent selector at seq 2")
	warned("no_assertion", "no assertion step survived; add one before validating")

	if y := string(compile("literal_secret").YAML); !strings.Contains(y, "FAHIS_UNRESOLVED_1") || !strings.Contains(y, "secret: unresolved_1") {
		t.Errorf("unresolved secret not declared:\n%s", y)
	}
	if y := string(compile("login_flow").YAML); !strings.Contains(y, "secret: fahis_demo_password") || strings.Contains(y, "secretEnv") {
		t.Errorf("secret reference:\n%s", y)
	}
	if y := string(compile("failed_lookup").YAML); strings.Contains(y, "wrong-title") {
		t.Errorf("failed assertion is in the runnable path:\n%s", y)
	}
	y := string(compile("repeated_waits").YAML)
	if strings.Count(y, "spinner") != 1 || !strings.Contains(y, "timeoutMs: 9000") || !strings.Contains(y, "content") {
		t.Errorf("waits not compacted:\n%s", y)
	}
}

func TestCompileErrors(t *testing.T) {
	if _, err := Compile(nil, Options{Name: "x", Platform: "android", AppID: "a"}); err == nil {
		t.Error("empty journal compiled")
	}
	if _, err := Compile(fixture(t, "login_flow"), Options{}); err == nil {
		t.Error("nameless compile")
	}
	if _, err := Compile([]Entry{{Kind: KindAssert}}, Options{Name: "x"}); err == nil {
		t.Error("compile without platform")
	}
}

func TestSecretEnvOutsidePolicyIsDraft(t *testing.T) {
	out, err := Compile(fixture(t, "login_flow"), Options{Name: "x", AllowedSecretEnv: []string{"OTHER"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != testspec.StatusDraft {
		t.Errorf("status %s", out.Status)
	}
}

func TestVariableEscape(t *testing.T) {
	entries := fixture(t, "no_assertion")
	entries = append(entries, Entry{Seq: 9, Kind: KindAction, Op: "fill", Outcome: OutcomeConfirmed,
		Action:  &action.Action{Op: "fill", Target: &action.Target{Ref: "snap_0001:1"}, Text: strp("cost ${x}")},
		Subject: &Evidence{UniqueBy: "accessibilityId", Fingerprint: testspec.Fingerprint{AccessibilityID: "amount", Role: "input"}}})
	out, err := Compile(entries, Options{Name: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out.YAML), `"cost $${x}"`) {
		t.Errorf("literal ${ not escaped: %s", out.YAML)
	}
}

func strp(s string) *string { return &s }

// TestJournalDirectorySymlink: <root>/sessions as a symlink to elsewhere is refused and no journal lands outside
// (security finding 4, reproduction (a)).
func TestJournalDirectorySymlink(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "sessions")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating symlinks needs privileges here: %v", err)
		}
		t.Fatal(err)
	}
	j, err := Create(root, "sessions/s1")
	if err == nil {
		_ = j.Close()
		t.Fatal("journal created through an escaping symlink")
	}
	if errcode.CodeOf(err) != errcode.DriverError {
		t.Errorf("code %v", errcode.CodeOf(err))
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("journal written outside the root: %v", ents)
	}
}

func TestJournalFile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sessions", "s1")
	j, err := Create(root, "sessions/s1")
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(j.Path())
	if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("file mode %v %v", st, err)
	}
	if ds, _ := os.Stat(dir); runtime.GOOS != "windows" && ds.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v", ds.Mode().Perm())
	}
	if _, err := Create(root, "sessions/s1"); err == nil {
		t.Error("second Create replaced an existing journal")
	}
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	for _, k := range []string{KindSessionStart, KindAction} {
		if err := j.Append(Entry{At: now, Kind: k, Outcome: OutcomeConfirmed}); err != nil {
			t.Fatal(err)
		}
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if err := j.Append(Entry{Kind: KindAction, Outcome: OutcomeConfirmed}); err == nil {
		t.Error("append after close")
	}
	got, err := Open(j.Path())
	if err != nil || len(got) != 2 || got[0].Seq != 1 || got[1].Seq != 2 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestOpenIsStrict(t *testing.T) {
	cases := map[string]string{
		"unknown field":      `{"seq":1,"kind":"action","outcome":"confirmed","durationMs":0,"bogus":1}`,
		"duplicate field":    `{"seq":1,"seq":2,"kind":"action","outcome":"confirmed","durationMs":0}`,
		"bad kind":           `{"seq":1,"kind":"zzz","outcome":"confirmed","durationMs":0}`,
		"bad outcome":        `{"seq":1,"kind":"action","outcome":"maybe","durationMs":0}`,
		"not json":           `hello`,
		"text on unresolved": `{"seq":1,"kind":"action","op":"fill","action":{"op":"fill","text":"x"},"unresolvedSecret":true,"outcome":"confirmed","durationMs":0}`,
	}
	good := `{"seq":1,"kind":"session_start","outcome":"confirmed","durationMs":0}`
	for name, line := range cases {
		_, err := Decode([]byte(good + "\n" + line + "\n"))
		e, ok := errcode.As(err)
		if !ok || e.Code != errcode.InvalidInput || !strings.Contains(e.Message, "line 2") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOpenTooBig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "j.jsonl")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxJournalBytes + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := Open(p); err == nil {
		t.Error("oversized journal opened")
	}
}

func TestRedactAction(t *testing.T) {
	lit := "hunter2"
	fill := action.Action{Op: action.OpFill, Text: &lit}
	if a, ref, un := RedactAction(fill, true, nil); a.Text != nil || ref != "" || !un {
		t.Errorf("sensitive: %+v %q %v", a, ref, un)
	}
	if a, _, un := RedactAction(fill, false, []string{"xx", "hunter2"}); a.Text != nil || !un {
		t.Errorf("secret value: %+v %v", a, un)
	}
	if a, _, un := RedactAction(fill, false, []string{""}); a.Text == nil || un {
		t.Errorf("plain: %+v %v", a, un)
	}
	env := action.Action{Op: action.OpFill, SecretEnv: "PW"}
	if a, ref, un := RedactAction(env, true, nil); a.SecretEnv != "PW" || ref != "PW" || un {
		t.Errorf("secretEnv: %+v %q %v", a, ref, un)
	}
	if lit != "hunter2" {
		t.Error("input mutated")
	}
}
