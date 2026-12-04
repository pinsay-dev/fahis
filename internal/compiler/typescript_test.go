package compiler

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// basicJournal: tap by id, an Arabic text selector, a fill with a secret reference, a wait with stableForMs, an assertion.
const basicJournal = `{"seq":1,"at":"2026-12-03T10:00:00Z","kind":"session_start","outcome":"confirmed","durationMs":0,"platform":"android","appId":"dev.pinsay.fahis.demo"}
{"seq":2,"at":"2026-12-03T10:00:01Z","kind":"action","op":"tap","action":{"op":"tap","target":{"selector":{"accessibilityId":"open-login"}}},"subject":{"accessibilityId":"open-login","role":"button","match":"exact","order":1,"bounds":[0.1,0.1,0.9,0.2],"uniqueBy":"accessibilityId"},"outcome":"confirmed","durationMs":50}
{"seq":3,"at":"2026-12-03T10:00:02Z","kind":"action","op":"fill","action":{"op":"fill","target":{"selector":{"accessibilityId":"password"}},"secretEnv":"FAHIS_DEMO_PASSWORD","replace":true,"inputMode":"auto"},"subject":{"accessibilityId":"password","role":"input","match":"exact","order":2,"bounds":[0.1,0.3,0.9,0.35],"redacted":true,"sensitive":true,"uniqueBy":"accessibilityId"},"outcome":"confirmed","durationMs":110}
{"seq":4,"at":"2026-12-03T10:00:03Z","kind":"action","op":"tap","action":{"op":"tap","target":{"selector":{"role":"button","text":{"value":"تسجيل الدخول","match":"ar-search"}}}},"subject":{"role":"button","text":"تسجيل الدخول","name":"تسجيل الدخول","match":"ar-search","order":3,"bounds":[0.1,0.4,0.9,0.47],"uniqueBy":"role+text"},"outcome":"confirmed","durationMs":90}
{"seq":5,"at":"2026-12-03T10:00:04Z","kind":"wait","op":"wait","action":{"op":"wait","predicate":{"kind":"visible","selector":{"accessibilityId":"home-title"}},"timeoutMs":5000,"pollMs":100,"stableForMs":300},"outcome":"confirmed","durationMs":400}
{"seq":6,"at":"2026-12-03T10:00:05Z","kind":"assert","op":"assert","action":{"op":"assert","predicate":{"kind":"text","selector":{"accessibilityId":"home-title"},"expected":"مرحبًا","match":"exact"}},"outcome":"confirmed","durationMs":20}
`

func compileTS(t *testing.T, entries []Entry, name string) Output {
	t.Helper()
	out, err := Compile(entries, Options{Name: name, AllowedSecretEnv: []string{"FAHIS_DEMO_PASSWORD"}, TypeScript: true})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func basicEntries(t *testing.T) []Entry {
	t.Helper()
	p := filepath.Join(t.TempDir(), "journal.jsonl")
	if err := os.WriteFile(p, []byte(basicJournal), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

var (
	tsKey      = regexp.MustCompile(`(?m)^(\s*)([A-Za-z_$][A-Za-z0-9_$]*): `)
	tsTrailing = regexp.MustCompile(`,(\s*[}\]])`)
)

// tsToJSON reads the exported object literal back as JSON.
func tsToJSON(t *testing.T, ts []byte) any {
	t.Helper()
	s := string(ts)
	_, rest, ok := strings.Cut(s, "export const test = ")
	if !ok {
		t.Fatal("no export const test")
	}
	lit, _, ok := strings.Cut(rest, " satisfies TestDefinition;")
	if !ok {
		t.Fatal("no satisfies footer")
	}
	lit = tsKey.ReplaceAllString(lit, `$1"$2": `)
	lit = tsTrailing.ReplaceAllString(lit, "$1")
	var v any
	if err := json.Unmarshal([]byte(lit), &v); err != nil {
		t.Fatalf("object literal is not JSON: %v\n%s", err, lit)
	}
	return v
}

func yamlToJSON(t *testing.T, y []byte) any {
	t.Helper()
	var v any
	if err := yaml.Unmarshal(y, &v); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTypeScriptGolden(t *testing.T) {
	cases := map[string]struct {
		entries func(*testing.T) []Entry
		status  testspec.Status
	}{
		"basic": {basicEntries, testspec.StatusValidated},
		"draft": {func(t *testing.T) []Entry { return fixture(t, "literal_secret") }, testspec.StatusDraft},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			out := compileTS(t, c.entries(t), name)
			if out.Status != c.status {
				t.Fatalf("status = %s, want %s", out.Status, c.status)
			}
			golden := filepath.Join("testdata", "export", name+".fahis.ts")
			if *update {
				if err := os.WriteFile(golden, out.TypeScript, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(out.TypeScript, want) {
				t.Errorf("golden mismatch for %s:\n%s", name, out.TypeScript)
			}
			if !reflect.DeepEqual(tsToJSON(t, out.TypeScript), yamlToJSON(t, out.YAML)) {
				t.Errorf("TypeScript and YAML differ for %s", name)
			}
		})
	}
}

func TestTypeScriptCarriesTheTest(t *testing.T) {
	out := compileTS(t, basicEntries(t), "basic")
	ts := string(out.TypeScript)
	for _, want := range []string{
		`import type { TestDefinition } from "@pinsay/fahis-sdk";`,
		`secret: "fahis_demo_password"`, `fahis_demo_password: "FAHIS_DEMO_PASSWORD"`, `stableForMs: 300`,
		`"تسجيل الدخول"`, `match: "ar-search"`, `status: "validated"`, `fingerprints: {`,
		"} satisfies TestDefinition;\n\nexport default test;\n",
	} {
		if !strings.Contains(ts, want) {
			t.Errorf("missing %q in:\n%s", want, ts)
		}
	}
	if strings.Contains(ts, "secretEnv") {
		t.Errorf("secretEnv leaked into the export:\n%s", ts)
	}
}

func TestTypeScriptNeverHasSecretValues(t *testing.T) {
	journal := `{"seq":1,"at":"2026-12-03T10:00:00Z","kind":"session_start","outcome":"confirmed","durationMs":0,"platform":"android","appId":"a.b"}
{"seq":2,"at":"2026-12-03T10:00:01Z","kind":"action","op":"fill","action":{"op":"fill","target":{"selector":{"accessibilityId":"pw"}},"secretEnv":"MY_SECRET_ENV","replace":true},"subject":{"accessibilityId":"pw","role":"input","match":"exact","uniqueBy":"accessibilityId"},"outcome":"confirmed","durationMs":1}
{"seq":3,"at":"2026-12-03T10:00:02Z","kind":"assert","op":"assert","action":{"op":"assert","predicate":{"kind":"exists","selector":{"accessibilityId":"home"}}},"outcome":"confirmed","durationMs":1}
`
	p := filepath.Join(t.TempDir(), "journal.jsonl")
	if err := os.WriteFile(p, []byte(journal), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MY_SECRET_ENV", "s3cret-value-123")
	entries, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Compile(entries, Options{Name: "x", TypeScript: true})
	if err != nil {
		t.Fatal(err)
	}
	ts := string(out.TypeScript)
	if strings.Contains(ts, "s3cret-value-123") || !strings.Contains(ts, `my_secret_env: "MY_SECRET_ENV"`) || !strings.Contains(ts, `secret: "my_secret_env"`) {
		t.Fatalf("secret handling:\n%s", ts)
	}
}

func saveFormat(t *testing.T, proj, out, format string) (string, error) {
	t.Helper()
	jp := filepath.Join(t.TempDir(), "journal.jsonl")
	if err := os.WriteFile(jp, []byte(basicJournal), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Save(SaveOptions{JournalPath: jp, Out: out, BaseDir: proj, ProjectRoot: proj, Format: format,
		AllowedSecretEnv: []string{"FAHIS_DEMO_PASSWORD"}})
	return res.Path, err
}

func TestSaveTypeScript(t *testing.T) {
	proj := t.TempDir()
	if _, err := saveFormat(t, proj, "t.fahis.yaml", "typescript"); errcode.CodeOf(err) != errcode.InvalidInput ||
		!strings.Contains(err.Error(), "the output path must end in .fahis.ts") {
		t.Fatalf("yaml suffix with typescript: %v", err)
	}
	if _, err := saveFormat(t, proj, "t.fahis.ts", "yaml"); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf(".fahis.ts with yaml: %v", err)
	}
	path, err := saveFormat(t, proj, "tests/t.fahis.ts", "typescript")
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 && filepath.Separator == '/' {
		t.Fatalf("mode = %v", st.Mode())
	}
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), "// Exported by fahis") {
		t.Fatalf("not the TS export:\n%s", b)
	}
	if _, err := saveFormat(t, proj, "../outside/t.fahis.ts", "typescript"); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("outside the project: %v", err)
	}
}
