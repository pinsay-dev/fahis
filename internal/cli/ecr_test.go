package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const ecrHead = `{"schema":"ecr.trace/0","id":"login","adapter":{"id":"mobile-maestro"},"provenance":{"exploredAt":"2026-11-25T14:00:00.000Z"},"persona":{"id":"p","profile":"p","goal":"g"},`

const ecrOpen = `{"id":"open","action":{"kind":"launchApp","appId":"com.example.app"}`

const (
	ecrNoOracle = ecrHead + `"steps":[` + ecrOpen + `}]}`
	ecrWithOK   = ecrHead + `"steps":[` + ecrOpen + `,"checkpoints":[{"id":"home","check":{"kind":"visible","target":{"text":"Home"}}}]}]}`
	ecrParams   = ecrHead + `"params":[{"name":"USER","secret":false},{"name":"PASSWORD","secret":true}],"steps":[` + ecrOpen + `,"checkpoints":[{"id":"home","check":{"kind":"visible","target":{"text":"Home"}}}]}]}`
	ecrRefused  = ecrHead + `"steps":[` + ecrOpen + `},{"id":"tap","action":{"kind":"tapOn","target":{"point":"50%,40%"}}}]}`
)

func runECR(t *testing.T, d deps, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var o, e bytes.Buffer
	code = execute(context.Background(), args, &o, &e, d)
	return code, o.String(), e.String()
}

func TestECRCompile(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	trace := filepath.Join("..", "ecr", "testdata", "upstream", "mat-tiny-todo-one-tasks.trace.json")
	out := filepath.Join(dir, "out")
	code, stdout, stderr := runECR(t, deps{}, "ecr", "compile", trace, "--out", out, "--platform", "android,ios")
	if code != 0 {
		t.Fatalf("exit %d: %s%s", code, stdout, stderr)
	}
	yamlPath := filepath.Join(out, "tiny-todo-one-tasks.fahis.yaml")
	mapPath := filepath.Join(out, "tiny-todo-one-tasks.fahis.map.json")
	want := "compiled tiny-todo-one-tasks -> " + yamlPath + " (11 steps, 6 oracles)\n"
	if stdout != want {
		t.Fatalf("stdout %q, want %q", stdout, want)
	}
	before := map[string][]byte{}
	mtimes := map[string]time.Time{}
	for _, p := range []string{yamlPath, mapPath} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		st, _ := os.Stat(p)
		if runtime.GOOS != "windows" && st.Mode().Perm() != 0o644 {
			t.Errorf("%s mode %v", p, st.Mode().Perm())
		}
		before[p], mtimes[p] = b, st.ModTime()
	}
	if st, _ := os.Stat(out); runtime.GOOS != "windows" && st.Mode().Perm() != 0o755 {
		t.Errorf("folder mode %v", st.Mode().Perm())
	}
	// A second compile leaves the same bytes and does not touch the files.
	time.Sleep(20 * time.Millisecond)
	if code, _, stderr = runECR(t, deps{}, "ecr", "compile", trace, "--out", out, "--platform", "android,ios"); code != 0 {
		t.Fatalf("second compile exit %d: %s", code, stderr)
	}
	for p, b := range before {
		now, _ := os.ReadFile(p)
		st, _ := os.Stat(p)
		if !bytes.Equal(now, b) || !st.ModTime().Equal(mtimes[p]) {
			t.Errorf("%s changed on the second compile", p)
		}
	}

	// --json
	code, stdout, _ = runECR(t, deps{}, "--json", "ecr", "compile", trace, "--out", out)
	var doc struct {
		OK       bool `json:"ok"`
		Compiled []struct {
			Trace       string            `json:"trace"`
			Path        string            `json:"path"`
			Map         string            `json:"map"`
			Steps       int               `json:"steps"`
			Oracles     int               `json:"oracles"`
			Diagnostics []json.RawMessage `json:"diagnostics"`
		} `json:"compiled"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil || code != 0 || !doc.OK || len(doc.Compiled) != 1 {
		t.Fatalf("json exit %d err %v: %s", code, err, stdout)
	}
	c := doc.Compiled[0]
	if c.Trace != "tiny-todo-one-tasks" || c.Path != yamlPath || c.Map != mapPath || c.Steps != 11 || c.Oracles != 6 || c.Diagnostics == nil {
		t.Fatalf("compiled = %+v", c)
	}
}

func TestECRCompileRefusedWritesNothing(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	trace := filepath.Join(dir, "refused.trace.json")
	if err := os.WriteFile(trace, []byte(ecrRefused), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	code, _, stderr := runECR(t, deps{}, "ecr", "compile", trace, "--out", out)
	if code != errcode.ExitInvalidInput || !strings.Contains(stderr, "step tap") {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("the output folder exists after a refusal: %v", err)
	}
	if code, _, _ = runECR(t, deps{}, "ecr", "compile", trace, "--platform", "tvos"); code != errcode.ExitInvalidInput {
		t.Fatalf("bad platform: exit %d", code)
	}
}

func TestECRCompileJSONOneDocument(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	good := filepath.Join("..", "ecr", "testdata", "upstream", "mat-tiny-todo-one-tasks.trace.json")
	bad := filepath.Join("..", "ecr", "testdata", "upstream", "ecr-anna-renames-an-item-mobile.trace.json")
	type doc struct {
		OK       bool              `json:"ok"`
		Compiled []json.RawMessage `json:"compiled"`
		Refused  []struct {
			Trace   string `json:"trace"`
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"refused"`
	}
	run := func(wantCode int, args ...string) doc {
		t.Helper()
		code, stdout, _ := runECR(t, deps{}, append([]string{"--json", "ecr", "compile", "--out", filepath.Join(dir, "out")}, args...)...)
		var d doc
		if err := json.Unmarshal([]byte(stdout), &d); err != nil || code != wantCode || d.Compiled == nil || d.Refused == nil {
			t.Fatalf("exit %d err %v: %s", code, err, stdout)
		}
		return d
	}
	d := run(errcode.ExitInvalidInput, good, bad)
	if d.OK || len(d.Compiled) != 1 || len(d.Refused) != 1 || d.Refused[0].Code != "INVALID_INPUT" || d.Refused[0].Trace != bad || d.Refused[0].Message == "" {
		t.Fatalf("one good, one refused: %+v", d)
	}
	if d = run(errcode.ExitInvalidInput, bad, bad); d.OK || len(d.Compiled) != 0 || len(d.Refused) != 2 {
		t.Fatalf("two refused: %+v", d)
	}
	if d = run(errcode.ExitInvalidInput, bad); d.OK || len(d.Refused) != 1 {
		t.Fatalf("one refused: %+v", d)
	}
	if d = run(0, good); !d.OK || len(d.Compiled) != 1 || len(d.Refused) != 0 {
		t.Fatalf("one good: %+v", d)
	}
}

func TestECRCompileCollidingOutputs(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	write := func(name, id string) string {
		p := filepath.Join(dir, name)
		body := strings.Replace(ecrWithOK, `"id":"login"`, `"id":"`+id+`"`, 1)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := write("a.trace.json", "a b"), write("b.trace.json", "a/b")
	out := filepath.Join(dir, "out")
	code, _, stderr := runECR(t, deps{}, "ecr", "compile", a, b, "--out", out)
	if code != errcode.ExitInvalidInput || strings.Count(stderr, "would also be written by") != 2 ||
		!strings.Contains(stderr, "a.trace.json: its compiled test") || !strings.Contains(stderr, "b.trace.json: its compiled test") {
		t.Fatalf("collision: exit %d stderr %q", code, stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("a refused trace wrote into --out: %v", err)
	}

	// The same trace file twice compiles to the same bytes: written once, reported twice.
	code, stdout, stderr := runECR(t, deps{}, "ecr", "compile", a, a, "--out", out)
	if code != 0 || strings.Count(stdout, "compiled a b -> ") != 2 {
		t.Fatalf("same file twice: exit %d stdout %q stderr %q", code, stdout, stderr)
	}
	files, _ := filepath.Glob(filepath.Join(out, "*.fahis.yaml"))
	if len(files) != 1 {
		t.Fatalf("yaml files %v, want one", files)
	}
}

func TestECRCompileCollisionIgnoresCaseAndKeepsArgumentOrder(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	write := func(name, id string) string {
		p := filepath.Join(dir, name)
		body := strings.Replace(ecrWithOK, `"id":"login"`, `"id":"`+id+`"`, 1)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	upper, lower := write("upper.trace.json", "Login"), write("lower.trace.json", "login")
	out := filepath.Join(dir, "out")
	code, _, stderr := runECR(t, deps{}, "ecr", "compile", upper, lower, "--out", out)
	if code != errcode.ExitInvalidInput || strings.Count(stderr, "would also be written by") != 2 {
		t.Fatalf("case-folded collision: exit %d stderr %q", code, stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("a refused trace wrote into --out: %v", err)
	}

	collideA, collideB := write("a.trace.json", "a b"), write("b.trace.json", "a/b")
	missing := filepath.Join(dir, "missing.trace.json")
	code, stdout, _ := runECR(t, deps{}, "--json", "ecr", "compile", collideA, missing, collideB, "--out", out)
	var d struct {
		Refused []struct {
			Trace string `json:"trace"`
		} `json:"refused"`
	}
	if err := json.Unmarshal([]byte(stdout), &d); err != nil || code != errcode.ExitInvalidInput {
		t.Fatalf("exit %d err %v: %s", code, err, stdout)
	}
	if len(d.Refused) != 3 || d.Refused[0].Trace != collideA || d.Refused[1].Trace != missing || d.Refused[2].Trace != collideB {
		t.Fatalf("refused order %+v, want [%s %s %s]", d.Refused, collideA, missing, collideB)
	}
}

func TestECRReplaySecretEnvIsNotAnOrdinaryParameter(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	body := strings.Replace(ecrWithOK, `"steps":[`, `"params":[{"name":"WORD","secret":false}],"steps":[`, 1)
	trace := filepath.Join(dir, "word.trace.json")
	if err := os.WriteFile(trace, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := writeConfig(t, `{"schemaVersion": 1, "language": "en", "allowedApps": ["com.example.app"], "allowedSecretEnv": ["ECR_PARAM_WORD"],
		"targets": {"dev": {"platform": "android", "device": "emulator-5580", "app": "com.example.app"}}}`)
	runs := filepath.Join(dir, "runs")
	t.Setenv("ECR_PARAM_WORD", "x")
	code, _, stderr := runECR(t, deps{opener: failingOpener{msg: "no device"}}, "--config", cfg, "ecr", "replay", trace,
		"--target", "dev", "--out", filepath.Join(dir, "ecr"), "--output", runs)
	want := "ECR_PARAM_WORD is a secret in allowedSecretEnv, but the trace declares WORD as an ordinary parameter: Fahis passes that value only as a secret"
	if code != errcode.ExitSecurity || !strings.Contains(stderr, want) {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	if files, _ := filepath.Glob(filepath.Join(runs, "*")); len(files) != 0 {
		t.Fatalf("a run started: %v", files)
	}
	// T39: the refusal comes before anything is written (no compiled test, no source map).
	if files, _ := filepath.Glob(filepath.Join(dir, "ecr", "*")); len(files) != 0 {
		t.Fatalf("a refused replay wrote compiled files: %v", files)
	}

	// The same parameter from the --params file is not refused.
	t.Setenv("ECR_PARAM_WORD", "")
	file := filepath.Join(dir, "params.json")
	if err := os.WriteFile(file, []byte(`{"WORD": "x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, stderr = runECR(t, deps{opener: failingOpener{msg: "no device"}}, "--config", cfg, "ecr", "replay", trace,
		"--target", "dev", "--out", filepath.Join(dir, "ecr"), "--output", runs, "--params", file)
	if strings.Contains(stderr, "is a secret in allowedSecretEnv") {
		t.Fatalf("a file value was refused: %s", stderr)
	}
}

func replayConfig(t *testing.T) string {
	t.Helper()
	return writeConfig(t, `{"schemaVersion": 1, "language": "en", "allowedApps": ["com.example.app"],
		"targets": {"dev": {"platform": "android", "device": "emulator-5580", "app": "com.example.app"}}}`)
}

func TestECRReplayRefusals(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cfg := replayConfig(t)
	noOracle := write("no-oracle.trace.json", ecrNoOracle)
	withParams := write("params.trace.json", ecrParams)
	out := filepath.Join(dir, "ecr")

	code, _, stderr := runECR(t, deps{}, "--config", cfg, "ecr", "replay", noOracle, "--target", "dev", "--out", out)
	if code != errcode.ExitInvalidInput || !strings.Contains(stderr, "the trace has no oracle: Fahis replays only a trace that checks something") {
		t.Fatalf("no oracle: exit %d stderr %q", code, stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("replay wrote into --out before refusing a no-oracle trace: %v", err)
	}
	if code, _, stderr = runECR(t, deps{}, "--config", cfg, "ecr", "replay", withParams, "--out", out); code != errcode.ExitInvalidInput || !strings.Contains(stderr, "--target") {
		t.Fatalf("no target: exit %d stderr %q", code, stderr)
	}
	t.Setenv("ECR_PARAM_USER", "")
	t.Setenv("ECR_PARAM_PASSWORD", "")
	code, _, stderr = runECR(t, deps{}, "--config", cfg, "ecr", "replay", withParams, "--target", "dev", "--out", out)
	if code != errcode.ExitInvalidInput || !strings.Contains(stderr, "PASSWORD, USER") {
		t.Fatalf("missing params: exit %d stderr %q", code, stderr)
	}
	// One value from the environment, one from the file: still missing none; a bad file is named.
	bad := write("bad.json", `["USER"]`)
	code, _, stderr = runECR(t, deps{}, "--config", cfg, "ecr", "replay", withParams, "--target", "dev", "--out", out, "--params", bad)
	if code != errcode.ExitInvalidInput || !strings.Contains(stderr, "bad.json") {
		t.Fatalf("bad params file: exit %d stderr %q", code, stderr)
	}
	nonString := write("nonstring.json", `{"USER": 5}`)
	code, _, stderr = runECR(t, deps{}, "--config", cfg, "ecr", "replay", withParams, "--target", "dev", "--out", out, "--params", nonString)
	if code != errcode.ExitInvalidInput || !strings.Contains(stderr, "nonstring.json") {
		t.Fatalf("non-string params file: exit %d stderr %q", code, stderr)
	}
	partial := write("partial.json", `{"USER": "layla"}`)
	t.Setenv("ECR_PARAM_PASSWORD", "from-env")
	_, _, stderr = runECR(t, deps{opener: failingOpener{msg: "no device"}}, "--config", cfg, "ecr", "replay", withParams, "--target", "dev", "--out", out, "--output", filepath.Join(dir, "runs"), "--params", partial)
	if strings.Contains(stderr, "were not given") {
		t.Fatalf("params were given but reported missing: %s", stderr)
	}
}

// There is no fake opener that passes a test in this package (only failingOpener and noOpener), so the replay
// is run through the one that fails to open the device: the infrastructure path, its lines and its exit code.
func TestECRReplayInfrastructureFailure(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	trace := filepath.Join(dir, "login.trace.json")
	if err := os.WriteFile(trace, []byte(ecrWithOK), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := replayConfig(t)
	runs := filepath.Join(dir, "runs")
	report := filepath.Join(dir, "report.json")
	code, stdout, stderr := runECR(t, deps{opener: failingOpener{msg: "no device"}}, "--config", cfg, "ecr", "replay", trace,
		"--target", "dev", "--out", filepath.Join(dir, "ecr"), "--output", runs, "--report", report)
	if code != errcode.ExitInfrastructure {
		t.Fatalf("exit %d, want %d; stdout %q stderr %q", code, errcode.ExitInfrastructure, stdout, stderr)
	}
	if !strings.Contains(stderr, "\nFAIL  login (fahis, ") || !strings.Contains(stderr, "\n      action_failed  step open: DRIVER_ERROR\n") {
		t.Fatalf("stderr %q", stderr)
	}
	files, _ := filepath.Glob(filepath.Join(runs, "*", "run.json"))
	if len(files) != 1 || !strings.Contains(stdout, "run: "+files[0]+"\n") {
		t.Fatalf("stdout %q, run files %v", stdout, files)
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		OK      bool   `json:"ok"`
		Trace   string `json:"trace"`
		Outcome string `json:"outcome"`
		Result  struct {
			Verdict     string `json:"verdict"`
			Divergences []struct {
				Type, StepId string
			} `json:"divergences"`
		} `json:"result"`
		Run string `json:"run"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || !doc.OK || doc.Trace != "login" || doc.Outcome != "fail" ||
		doc.Result.Verdict != "fail" || len(doc.Result.Divergences) != 1 || doc.Result.Divergences[0].Type != "action_failed" || doc.Run != files[0] {
		t.Fatalf("report (err %v): %s", err, data)
	}
}
