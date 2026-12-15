package ecr

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// mobile-agent-testers reads `fahis ecr replay` with the two regexes of its scripts/ecr_replay.py at 9c921cb
// (HEAD and DIVERGENCE, translated to Go; PLAN D6 step 5 keeps the lines byte-compatible with `ecr replay`).
var (
	reMatHead       = regexp.MustCompile(`^(pass|bug|fixed|FAIL)\s+\S+ \(\S+, (\d+) ms\)`)
	reMatDivergence = regexp.MustCompile(`^\s{6}([a-z_]+)(?:  step ([^\s:]+))?(?:  oracle ([^\s:]+))?(?::|$)`)
)

// replayProject is a project for the one-tasks trace: target "dev" on a device no one answers, the secret
// variable allowed.
func replayProject(t *testing.T) (dir, trace string) {
	t.Helper()
	dir = project(t, []string{"com.example.tinytodo"}, []string{"ECR_PARAM_PASSWORD"})
	trace = write(t, dir, "traces/tiny-todo-one-tasks.trace.json", read(t, upstream("mat-tiny-todo-one-tasks.trace.json")))
	return dir, trace
}

// TestQAECRReplayCLI — SPEC AC5 and AC8 on `fahis ecr replay` with no device: params, the no-oracle rule, and no
// secret anywhere in what a replay prints or writes, even when it cannot reach the device.
func TestQAECRReplayCLI(t *testing.T) {
	t.Run("mobile-agent-testers AC5 — a declared param with no value is refused before any device work, naming it and never a value", func(t *testing.T) {
		dir, trace := replayProject(t)
		r := fahis(t, dir, "ecr", "replay", trace, "--target", "dev")
		if r.code != 2 {
			t.Fatalf("no params: exit %d, want 2: %s", r.code, r)
		}
		for _, n := range []string{"NAME", "EMAIL", "PASSWORD"} {
			if !strings.Contains(r.all(), n) {
				t.Errorf("the refusal does not name %s: %s", n, r)
			}
		}
		// The environment fills what the file leaves out (ECR_PARAM_<NAME>).
		params := write(t, dir, "p.json", []byte(`{"EMAIL": "anna@example.com", "PASSWORD": "`+secretValue+`"}`))
		r = fahisIn(t, dir, []string{"ECR_PARAM_NAME=Anna"}, "ecr", "replay", trace, "--target", "dev", "--params", params)
		if strings.Contains(r.all(), "NAME") && r.code == 2 {
			t.Errorf("ECR_PARAM_NAME was not taken: %s", r)
		}
		// --target is required.
		if r := fahis(t, dir, "ecr", "replay", trace, "--params", params); r.code != 2 || !strings.Contains(r.all(), "--target") || strings.Contains(r.all(), "unknown command") {
			t.Errorf("no --target: exit %d, want 2: %s", r.code, r)
		}
		// A params file that is not an object of strings.
		bad := write(t, dir, "bad.json", []byte(`{"NAME": 1}`))
		if r := fahis(t, dir, "ecr", "replay", trace, "--target", "dev", "--params", bad); r.code != 2 || !strings.Contains(r.all(), "bad.json") {
			t.Errorf("params file with a number: %s", r)
		}
	})

	t.Run("mobile-agent-testers AC5 — a replay that cannot reach its device prints and writes no secret value; its result lines read as mobile-agent-testers reads them", func(t *testing.T) {
		dir, trace := replayProject(t)
		params := write(t, t.TempDir(), "params.json", read(t, upstream("mat-tiny-todo-one-tasks.params.json")))
		report := filepath.Join(dir, "replay-fahis.json")
		r := fahis(t, dir, "ecr", "replay", trace, "--target", "dev", "--params", params, "--out", filepath.Join(dir, "compiled"),
			"--output", filepath.Join(dir, "runs"), "--report", report, "--timeout", "30s")
		if r.code == 0 || r.code == 2 {
			t.Errorf("no device: exit %d, want a failure that is not a refusal: %s", r.code, r)
		}
		if strings.Contains(r.all(), secretValue) || strings.Contains(r.all(), "ECR_PARAM_PASSWORD=") {
			t.Errorf("the output holds the secret: %s", r)
		}
		for _, f := range files(t, dir) {
			if bytes.Contains(read(t, filepath.Join(dir, f)), []byte(secretValue)) {
				t.Errorf("%s holds the secret value", f)
			}
		}
		// PLAN D6 step 4: a run with no failed step (the device never opened) is `FAIL … action_failed step open`.
		var head, div []string
		for _, l := range strings.Split(r.stdout+r.stderr, "\n") {
			if m := reMatHead.FindStringSubmatch(l); m != nil {
				head = m
			} else if m := reMatDivergence.FindStringSubmatch(l); m != nil && head != nil && div == nil {
				div = m
			}
		}
		if head == nil || head[1] != "FAIL" || div == nil || div[1] != "action_failed" || div[2] != "open" {
			t.Errorf("result lines read as %v / %v, want FAIL then action_failed step open:\n%s", head, div, r)
		}
		if !regexp.MustCompile(`(?m)^run: .+run\.json$`).MatchString(r.stdout) {
			t.Errorf("no `run: <run.json>` line:\n%s", r)
		}
		raw, err := os.ReadFile(report)
		if err != nil {
			t.Fatalf("--report %s was not written: %v", report, err)
		}
		var rep struct {
			OK      bool   `json:"ok"`
			Trace   string `json:"trace"`
			Outcome string `json:"outcome"`
		}
		if err := json.Unmarshal(raw, &rep); err != nil || rep.Trace != "tiny-todo-one-tasks" || rep.Outcome != "fail" {
			t.Errorf("--report %s: %v %+v, want trace tiny-todo-one-tasks, outcome fail", raw, err, rep)
		}
	})

	t.Run("mobile-agent-testers AC4 — a trace with no oracle compiles as a draft and is never replayed (Fahis replays only a test that checks something)", func(t *testing.T) {
		x := small()
		x.steps[0] = step("open", launch("com.example.tinytodo"))
		dir := project(t, []string{"com.example.tinytodo"}, nil)
		p := write(t, dir, "draft.trace.json", x.json(t))
		c := compileOK(t, p)
		if c.doc["status"] != "draft" || !bytes.Contains(c.yaml, []byte("# No oracle")) {
			t.Errorf("no-oracle trace: status %v, want draft with a `# No oracle` line", c.doc["status"])
		}
		r := fahis(t, dir, "ecr", "replay", p, "--target", "dev")
		if r.code != 2 || !strings.Contains(r.all(), "the trace has no oracle") {
			t.Errorf("replay of a no-oracle trace: %s", r)
		}
	})
}
