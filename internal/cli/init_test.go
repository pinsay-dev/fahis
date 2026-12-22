package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func runInitCmd(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	isolateEnv(t)
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), append([]string{"init"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	m := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			m[rel] = readFile(t, p)
		}
		return nil
	})
	return m
}

func equalSnap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

var allInitFiles = []string{"fahis.config.json", ".cursor/rules/fahis.mdc", "CLAUDE.md", ".github/copilot-instructions.md"}

func TestInitFresh(t *testing.T) {
	dir := t.TempDir()
	code, stdout, stderr := runInitCmd(t, dir, "--lang", "en")
	if code != 0 {
		t.Fatalf("exit %d stderr=%s", code, stderr)
	}
	for _, f := range allInitFiles {
		if !strings.Contains(stdout, "created "+f) {
			t.Errorf("stdout lacks created %s: %s", f, stdout)
		}
		p := filepath.Join(dir, filepath.FromSlash(f))
		st, err := os.Stat(p)
		if err != nil {
			t.Fatalf("missing %s", f)
		}
		if runtime.GOOS != "windows" && st.Mode().Perm() != 0o644 {
			t.Errorf("%s mode %v, want 0644", f, st.Mode().Perm())
		}
	}
	mdc := readFile(t, filepath.Join(dir, ".cursor/rules/fahis.mdc"))
	if !strings.Contains(mdc, cursorMarker) {
		t.Errorf("mdc lacks generated marker")
	}
	for _, f := range []string{"CLAUDE.md", ".github/copilot-instructions.md"} {
		s := readFile(t, filepath.Join(dir, f))
		if !strings.HasPrefix(s, sectionBegin+"\n") || !strings.HasSuffix(s, sectionEnd+"\n") {
			t.Errorf("%s is not just a marked section", f)
		}
	}
}

func TestInitGeneratedConfigValidates(t *testing.T) {
	dir := t.TempDir()
	if code, _, stderr := runInitCmd(t, dir, "--lang", "en", "--platform", "android", "--platform", "ios"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	raw := readFile(t, filepath.Join(dir, "fahis.config.json"))
	if !strings.HasSuffix(raw, "}\n") || strings.Contains(raw, "\r") || !strings.Contains(raw, "\n  \"schemaVersion\": 1") {
		t.Errorf("config not 2-space indent + LF: %q", raw)
	}
	loaded, err := config.Load(config.Options{
		ExplicitPath: filepath.Join(dir, "fahis.config.json"),
		Env:          func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := loaded.Config.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if loaded.Config.Language != "en" {
		t.Errorf("language = %q, want en", loaded.Config.Language)
	}
}

func TestInitUnknownPlatformAndAgentExit2(t *testing.T) {
	dir := t.TempDir()
	if code, _, _ := runInitCmd(t, dir, "--platform", "palm"); code != errcode.ExitInvalidInput {
		t.Errorf("platform exit = %d, want 2", code)
	}
	if code, _, _ := runInitCmd(t, dir, "--agents", "cursor,vim"); code != errcode.ExitInvalidInput {
		t.Errorf("agents exit = %d, want 2", code)
	}
	if code, _, _ := runInitCmd(t, filepath.Join(dir, "missing")); code != errcode.ExitInvalidInput {
		t.Errorf("missing dir exit = %d, want 2", code)
	}
	if len(snapshot(t, dir)) != 0 {
		t.Errorf("refused init wrote files")
	}
}

func TestInitIdempotent(t *testing.T) {
	dir := t.TempDir()
	runInitCmd(t, dir, "--lang", "en")
	first := snapshot(t, dir)
	code, stdout, _ := runInitCmd(t, dir, "--lang", "en")
	if code != 0 || strings.Contains(stdout, "created") || strings.Contains(stdout, "updated") {
		t.Fatalf("second run exit %d: %s", code, stdout)
	}
	if !equalSnap(first, snapshot(t, dir)) {
		t.Errorf("second run changed files")
	}
	runInitCmd(t, dir, "--lang", "en", "--force")
	forced := snapshot(t, dir)
	runInitCmd(t, dir, "--lang", "en", "--force")
	if !equalSnap(forced, snapshot(t, dir)) || !equalSnap(first, forced) {
		t.Errorf("--force run is not byte-equal")
	}
}

func TestInitForceReplacesGeneratedOnly(t *testing.T) {
	dir := t.TempDir()
	runInitCmd(t, dir, "--lang", "en")
	mdc := filepath.Join(dir, ".cursor/rules/fahis.mdc")
	good := readFile(t, mdc)
	writeTestFile(t, mdc, strings.Replace(good, "Observe", "TAMPERED", 1))
	cfg := filepath.Join(dir, "fahis.config.json")
	writeTestFile(t, cfg, "{\"schemaVersion\": 1, \"language\": \"en\"}\n")

	runInitCmd(t, dir, "--lang", "en")
	if !strings.Contains(readFile(t, mdc), "TAMPERED") {
		t.Errorf("generated file replaced without --force")
	}
	code, stdout, _ := runInitCmd(t, dir, "--lang", "en", "--force")
	if code != 0 || readFile(t, mdc) != good {
		t.Errorf("--force did not restore generated file (exit %d)", code)
	}
	if !strings.Contains(stdout, "updated .cursor/rules/fahis.mdc") || !strings.Contains(stdout, "kept fahis.config.json") {
		t.Errorf("stdout = %s", stdout)
	}
	if readFile(t, cfg) != "{\"schemaVersion\": 1, \"language\": \"en\"}\n" {
		t.Errorf("config touched even though present")
	}
}

func TestInitPreservesUnrelatedContent(t *testing.T) {
	for _, tc := range []struct{ name, before string }{
		{"no markers", "# Project\r\nrules  \n\tkeep me"},
		{"no markers trailing newline", "# Project\n\nrules\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "CLAUDE.md")
			writeTestFile(t, p, tc.before)
			if code, _, stderr := runInitCmd(t, dir, "--lang", "en", "--agents", "claude"); code != 0 {
				t.Fatalf("exit %d %s", code, stderr)
			}
			got := readFile(t, p)
			if !strings.HasPrefix(got, tc.before) || !strings.Contains(got, sectionBegin+"\n") {
				t.Errorf("content not preserved: %q", got)
			}
		})
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "CLAUDE.md")
	before, after := "# Top\r\n\ttabs kept  \n\n", "\n## After\nmore\r\n"
	writeTestFile(t, p, before)
	runInitCmd(t, dir, "--lang", "ar", "--agents", "claude")
	withSection := readFile(t, p)
	// Put unrelated content after the section too, then switch language with --force.
	writeTestFile(t, p, withSection+after)
	snap := readFile(t, p)
	if code, stdout, _ := runInitCmd(t, dir, "--lang", "en", "--agents", "claude"); code != 0 || !strings.Contains(stdout, "kept CLAUDE.md") {
		t.Fatalf("no --force must keep: %d %s", code, stdout)
	}
	if readFile(t, p) != snap {
		t.Fatalf("file changed without --force")
	}
	runInitCmd(t, dir, "--lang", "en", "--agents", "claude", "--force")
	got := readFile(t, p)
	if !strings.HasPrefix(got, before+"\n"+sectionBegin+"\n") || !strings.HasSuffix(got, sectionEnd+"\n"+after) {
		t.Errorf("before/after content not byte-preserved: %q", got)
	}
	if !strings.Contains(got, "Observe with `get_screen`") || strings.Contains(got, "فحص") {
		t.Errorf("section not replaced with en text")
	}
}

func TestInitNeverOverwritesForeignMdc(t *testing.T) {
	dir := t.TempDir()
	mdc := filepath.Join(dir, ".cursor/rules/fahis.mdc")
	writeTestFile(t, mdc, "---\ndescription: mine\n---\nmy own rules\n")
	for _, args := range [][]string{{}, {"--force"}} {
		code, _, stderr := runInitCmd(t, append([]string{dir, "--lang", "en"}, args...)...)
		if code != errcode.ExitInvalidInput {
			t.Fatalf("args %v exit = %d, want 2", args, code)
		}
		if !strings.Contains(stderr, "not generated by fahis") {
			t.Errorf("stderr = %q", stderr)
		}
	}
	if readFile(t, mdc) != "---\ndescription: mine\n---\nmy own rules\n" {
		t.Errorf("foreign file modified")
	}
	if len(snapshot(t, dir)) != 1 {
		t.Errorf("other files written despite refusal")
	}
}

func TestInitMalformedMarkersExit2(t *testing.T) {
	cases := map[string]string{
		"begin without end": "a\n" + sectionBegin + "\nb\n",
		"two begins":        sectionBegin + "\n" + sectionBegin + "\n" + sectionEnd + "\n",
		"end before begin":  sectionEnd + "\n" + sectionBegin + "\n",
		"end only":          sectionEnd + "\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, ".github/copilot-instructions.md")
			writeTestFile(t, p, content)
			for _, force := range []bool{false, true} {
				args := []string{dir, "--lang", "en"}
				if force {
					args = append(args, "--force")
				}
				code, _, _ := runInitCmd(t, args...)
				if code != errcode.ExitInvalidInput {
					t.Fatalf("force=%v exit = %d, want 2", force, code)
				}
			}
			if readFile(t, p) != content {
				t.Errorf("file modified")
			}
			if len(snapshot(t, dir)) != 1 {
				t.Errorf("other files written despite refusal")
			}
		})
	}
}

func TestInitAgentsFilter(t *testing.T) {
	dir := t.TempDir()
	if code, _, stderr := runInitCmd(t, dir, "--agents", "cursor", "--lang", "en"); code != 0 {
		t.Fatalf("exit %d %s", code, stderr)
	}
	got := snapshot(t, dir)
	if len(got) != 3 {
		t.Fatalf("files = %v, want config + mdc + cursor mcp only", got)
	}
	if _, ok := got[filepath.FromSlash(".cursor/rules/fahis.mdc")]; !ok {
		t.Errorf("mdc missing")
	}
}

func TestInitLanguageText(t *testing.T) {
	ar, en := t.TempDir(), t.TempDir()
	runInitCmd(t, ar, "--lang", "ar")
	runInitCmd(t, en, "--lang", "en")
	for _, f := range allInitFiles[1:] {
		a, e := readFile(t, filepath.Join(ar, f)), readFile(t, filepath.Join(en, f))
		if a == e {
			t.Errorf("%s: ar and en identical", f)
		}
		if !strings.Contains(a, "الشاشة") || strings.Contains(e, "الشاشة") {
			t.Errorf("%s: wrong language text", f)
		}
		for _, k := range []string{"get_screen", "assert_state", "secretEnv", "fill.secret", "save_test", "heal propose", "ar-search", "layout_direction"} {
			if !strings.Contains(a, k) || !strings.Contains(e, k) {
				t.Errorf("%s: missing %s", f, k)
			}
		}
	}
}

func TestInitConfigKeptWhenPresent(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "fahis.config.json")
	writeTestFile(t, cfg, "{\"schemaVersion\":1,\"language\":\"en\"}")
	code, stdout, stderr := runInitCmd(t, dir, "--force", "--agents", "claude")
	if code != 0 || !strings.Contains(stdout, "kept fahis.config.json") {
		t.Fatalf("exit %d out=%s err=%s", code, stdout, stderr)
	}
	if readFile(t, cfg) != "{\"schemaVersion\":1,\"language\":\"en\"}" {
		t.Errorf("config modified")
	}
}

func TestInitJSONOutput(t *testing.T) {
	dir := t.TempDir()
	code, stdout, stderr := runInitCmd(t, dir, "--json", "--agents", "claude")
	if code != 0 {
		t.Fatalf("exit %d %s", code, stderr)
	}
	var out struct {
		Files []struct{ Path, Action string } `json:"files"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("json: %v: %s", err, stdout)
	}
	if len(out.Files) != 6 || out.Files[0].Path != "fahis.config.json" || out.Files[1].Action != "created" {
		t.Errorf("files = %+v", out.Files)
	}
}

func TestSkillsMirrorTemplates(t *testing.T) {
	for _, lang := range []string{"ar", "en"} {
		for _, name := range []string{"fahis-planner", "fahis-generator", "fahis-healer"} {
			s := readFile(t, filepath.Join("..", "..", "skills", lang, name+".md"))
			if !strings.HasPrefix(s, "---\nname: "+name+"\n") {
				t.Errorf("%s/%s: bad front matter", lang, name)
			}
			for _, k := range []string{"get_screen", "secretEnv", "fill.secret", "fahis validate", "layout_direction", "ar-search"} {
				if name == "fahis-healer" && k == "get_screen" {
					continue
				}
				if !strings.Contains(s, k) {
					t.Errorf("%s/%s: missing %s", lang, name, k)
				}
			}
		}
	}
}

func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func TestInitRefusesParentLinkOutside(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	symlinkOrSkip(t, outside, filepath.Join(dir, ".github"))
	code, _, stderr := runInitCmd(t, dir, "--agents", "copilot", "--lang", "en")
	if code != errcode.ExitSecurity {
		t.Fatalf("exit = %d, want %d; stderr=%s", code, errcode.ExitSecurity, stderr)
	}
	if !strings.Contains(stderr, ".github/copilot-instructions.md links outside the project; init does not follow it") {
		t.Errorf("stderr = %q", stderr)
	}
	if len(snapshot(t, outside)) != 0 {
		t.Errorf("outside directory written to")
	}
	if ents, err := os.ReadDir(dir); err != nil || len(ents) != 1 {
		t.Errorf("init files created despite refusal: %v %v", ents, err)
	}
}

func TestInitRefusesLeafLinkOutside(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	ext := filepath.Join(outside, "AGENTS.md")
	writeTestFile(t, ext, "external\n")
	symlinkOrSkip(t, ext, filepath.Join(dir, "CLAUDE.md"))
	code, _, stderr := runInitCmd(t, dir, "--lang", "en")
	if code != errcode.ExitSecurity {
		t.Fatalf("exit = %d, want %d; stderr=%s", code, errcode.ExitSecurity, stderr)
	}
	if readFile(t, ext) != "external\n" {
		t.Errorf("external file modified")
	}
	if _, err := os.Lstat(filepath.Join(dir, "fahis.config.json")); err == nil {
		t.Errorf("config written despite refusal")
	}
}

func TestInitAllowsParentLinkInsideProject(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, "docs", filepath.Join(dir, ".github"))
	code, _, stderr := runInitCmd(t, dir, "--agents", "copilot", "--lang", "en")
	if code != 0 {
		t.Fatalf("exit = %d; stderr=%s", code, stderr)
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "docs", "copilot-instructions.md")), sectionBegin) {
		t.Errorf("file not written inside the project")
	}
}

func TestInitDirIsSymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "proj")
	symlinkOrSkip(t, real, link)
	code, _, stderr := runInitCmd(t, link, "--lang", "en")
	if code != 0 {
		t.Fatalf("exit = %d; stderr=%s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(real, "fahis.config.json")); err != nil {
		t.Errorf("config not written in the real directory: %v", err)
	}
}

func runInitDeps(t *testing.T, found bool, goos string, args ...string) (int, string, string) {
	t.Helper()
	isolateEnv(t)
	d := defaultDeps()
	d.goos = goos
	d.lookPath = func(string) (string, error) {
		if found {
			return "/bin/fahis", nil
		}
		return "", errors.New("not found")
	}
	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), append([]string{"init"}, args...), &stdout, &stderr, d)
	return code, stdout.String(), stderr.String()
}

const mcpStd = "{\n  \"mcpServers\": {\n    \"fahis\": {\n      \"args\": [\n        %s\n      ],\n      \"command\": \"%s\"\n    }\n  }\n}\n"

func TestInitMCPAndSkills(t *testing.T) {
	cases := []struct {
		name, goos string
		found      bool
		cmd, args  string
	}{
		{"found", "linux", true, "fahis", "\"mcp\""},
		{"npx", "linux", false, "npx", "\"-y\",\n        \"@pinsay/fahis\",\n        \"mcp\""},
		{"windows", "windows", false, "cmd", "\"/c\",\n        \"npx\",\n        \"-y\",\n        \"@pinsay/fahis\",\n        \"mcp\""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			code, stdout, stderr := runInitDeps(t, c.found, c.goos, dir, "--lang", "en", "--agents", "claude,cursor,copilot")
			if code != 0 {
				t.Fatalf("exit %d %s", code, stderr)
			}
			want := fmt.Sprintf(mcpStd, c.args, c.cmd)
			for _, f := range []string{".mcp.json", ".cursor/mcp.json"} {
				if got := readFile(t, filepath.Join(dir, f)); got != want {
					t.Errorf("%s = %q, want %q", f, got, want)
				}
			}
			wantCop := fmt.Sprintf("{\n  \"servers\": {\n    \"fahis\": {\n      \"args\": [\n        %s\n      ],\n      \"command\": \"%s\",\n      \"type\": \"stdio\"\n    }\n  }\n}\n", c.args, c.cmd)
			if got := readFile(t, filepath.Join(dir, ".vscode/mcp.json")); got != wantCop {
				t.Errorf("copilot = %q, want %q", got, wantCop)
			}
			for _, n := range initSkills {
				rel := ".claude/skills/" + n + "/SKILL.md"
				if !strings.Contains(stdout, "created "+rel) {
					t.Errorf("stdout lacks %s", rel)
				}
				if got := readFile(t, filepath.Join(dir, filepath.FromSlash(rel))); got != readFile(t, filepath.Join("..", "..", "skills", "en", n+".md")) {
					t.Errorf("%s differs from skills/en/%s.md", rel, n)
				}
			}
			if !strings.Contains(stdout, "Connected the fahis MCP server for: claude (.mcp.json), cursor (.cursor/mcp.json), copilot (.vscode/mcp.json).") {
				t.Errorf("stdout lacks approve line: %s", stdout)
			}
		})
	}
}

func TestInitMCPMerge(t *testing.T) {
	dir := t.TempDir()
	mcp := filepath.Join(dir, ".mcp.json")
	writeTestFile(t, mcp, `{"other":1,"mcpServers":{"x":{"command":"x"},"fahis":{"command":"mine"}}}`)
	if code, _, e := runInitDeps(t, true, "linux", dir, "--lang", "en", "--agents", "claude"); code != 0 {
		t.Fatal(e)
	}
	var raw map[string]any
	b := readFile(t, mcp)
	if err := json.Unmarshal([]byte(b), &raw); err != nil || raw["other"] != float64(1) {
		t.Fatalf("other key lost: %s", b)
	}
	if !strings.Contains(b, `"mine"`) || !strings.Contains(b, `"x"`) {
		t.Errorf("existing fahis entry or other server lost without --force: %s", b)
	}
	if code, _, e := runInitDeps(t, true, "linux", dir, "--lang", "en", "--agents", "claude", "--force"); code != 0 {
		t.Fatal(e)
	}
	b = readFile(t, mcp)
	if strings.Contains(b, `"mine"`) || !strings.Contains(b, `"x"`) || !strings.Contains(b, `"mcp"`) || !strings.Contains(b, `"other"`) {
		t.Errorf("--force result wrong: %s", b)
	}
}

func TestInitMCPMergeAddsFahis(t *testing.T) {
	dir := t.TempDir()
	mcp := filepath.Join(dir, ".vscode", "mcp.json")
	writeTestFile(t, mcp, `{"servers":{"x":{"command":"x"}}}`)
	code, stdout, e := runInitDeps(t, true, "linux", dir, "--lang", "en", "--agents", "copilot")
	if code != 0 || !strings.Contains(stdout, "updated .vscode/mcp.json") {
		t.Fatalf("exit %d %s %s", code, stdout, e)
	}
	b := readFile(t, mcp)
	if !strings.Contains(b, `"x"`) || !strings.Contains(b, `"stdio"`) {
		t.Errorf("merge wrong: %s", b)
	}
}

func TestInitMCPInvalidJSONUntouched(t *testing.T) {
	for _, body := range []string{"{not json", "[1]", "null", `{"mcpServers":[]}`} {
		dir := t.TempDir()
		mcp := filepath.Join(dir, ".mcp.json")
		writeTestFile(t, mcp, body)
		code, stdout, stderr := runInitDeps(t, false, "linux", dir, "--lang", "en", "--agents", "claude")
		if code != 0 {
			t.Fatalf("%q: exit %d", body, code)
		}
		if readFile(t, mcp) != body {
			t.Errorf("%q: file modified", body)
		}
		if !strings.Contains(stderr, "warning: .mcp.json is not valid JSON; add the fahis MCP server yourself: command npx -y @pinsay/fahis mcp") {
			t.Errorf("%q: stderr = %s", body, stderr)
		}
		if strings.Contains(stdout, "Connected") {
			t.Errorf("%q: approve line printed", body)
		}
	}
}

func TestInitRulesPointToFahisDocs(t *testing.T) {
	for _, lang := range []string{"en", "ar"} {
		dir := t.TempDir()
		runInitCmd(t, dir, "--lang", lang)
		for _, f := range []string{"CLAUDE.md", ".github/copilot-instructions.md", ".cursor/rules/fahis.mdc"} {
			s := readFile(t, filepath.Join(dir, filepath.FromSlash(f)))
			if !strings.Contains(s, "fahis docs yaml-tests") || strings.Contains(s, "github.com/pinsay-dev/fahis") {
				t.Errorf("%s/%s: rules text wrong", lang, f)
			}
		}
		if !strings.Contains(readFile(t, filepath.Join(dir, "CLAUDE.md")), ".claude/skills/fahis-*") {
			t.Errorf("%s: CLAUDE.md lacks skills sentence", lang)
		}
	}
}

func TestMCPCommandLookPath(t *testing.T) {
	npx := []string{"-y", "@pinsay/fahis", "mcp"}
	cases := []struct {
		name, goos, path string
		err              bool
		cmd              string
		args             []string
	}{
		{"node_modules", "linux", "/p/node_modules/.bin/fahis", false, "npx", npx},
		{"npx cache", "linux", "/home/u/.npm/_npx/ab/node_modules/.bin/fahis", false, "npx", npx},
		{"global", "linux", "/usr/local/bin/fahis", false, "fahis", []string{"mcp"}},
		{"missing", "linux", "", true, "npx", npx},
		{"windows", "windows", "", true, "cmd", append([]string{"/c", "npx"}, npx...)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := defaultDeps()
			d.goos = c.goos
			d.lookPath = func(string) (string, error) {
				if c.err {
					return "", errors.New("nope")
				}
				return c.path, nil
			}
			a := &app{deps: d}
			cmd, args := a.mcpCommand()
			if cmd != c.cmd || strings.Join(args, " ") != strings.Join(c.args, " ") {
				t.Errorf("got %s %v, want %s %v", cmd, args, c.cmd, c.args)
			}
		})
	}
}

func TestInitMCPKeepsOtherEntriesText(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".mcp.json"), []byte(`{"mcpServers":{"x":{"command":"a","env":{"A":"<b>&"}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runInitDeps(t, true, "linux", dir, "--lang", "en", "--agents", "claude")
	if code != 0 {
		t.Fatalf("exit %d %s", code, stderr)
	}
	if got := readFile(t, filepath.Join(dir, ".mcp.json")); !strings.Contains(got, `"A": "<b>&"`) {
		t.Errorf("escaped other entry: %s", got)
	}
}

func TestInitEmptyAgentsWritesOnlyConfig(t *testing.T) {
	dir := t.TempDir()
	if code, _, stderr := runInitCmd(t, dir, "--agents=", "--lang", "en"); code != 0 {
		t.Fatalf("exit %d %s", code, stderr)
	}
	got := snapshot(t, dir)
	if len(got) != 1 {
		t.Fatalf("files = %v, want fahis.config.json only", got)
	}
	if _, ok := got["fahis.config.json"]; !ok {
		t.Errorf("fahis.config.json missing")
	}
}

func TestInitHelpNamesEveryDefaultFile(t *testing.T) {
	dir := t.TempDir()
	code, stdout, stderr := runInitCmd(t, dir, "--lang", "en", "--json")
	if code != 0 {
		t.Fatalf("exit %d %s", code, stderr)
	}
	var res struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatal(err)
	}
	code, help, stderr := runInitCmd(t, "--help", "--lang", "en")
	if code != 0 {
		t.Fatalf("help exit %d %s", code, stderr)
	}
	help += stderr
	for _, f := range res.Files {
		if strings.Contains(help, f.Path) {
			continue
		}
		// A folder named in the help covers the files inside it (the skills).
		if !strings.Contains(help, filepath.ToSlash(filepath.Dir(filepath.Dir(f.Path)))+"/") {
			t.Errorf("init --help does not name %s", f.Path)
		}
	}
	for _, want := range []string{"--agents claude", "--agents="} {
		if !strings.Contains(help, want) {
			t.Errorf("init --help lacks %q", want)
		}
	}
	if !strings.Contains(help, "Agents to write files for (empty: only fahis.config.json)") {
		t.Errorf("init --help lacks the agents flag text")
	}
}
