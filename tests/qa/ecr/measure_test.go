package ecr

// qa's checks for SPEC AC26 (Amendments 1 and 2, PLAN D13): the GitHub Actions measurement of Maestro vs Fahis
// replay of mobile-agent-testers' demo-app traces. Device-free: they read bench/ecr-demo-app/ and the workflow, run
// its stdlib unittest and stats.py on qa's own rows, and lint the workflow. No workflow is dispatched here.
// The post-merge report check (MEASURE-DEMO-APP.md against each run's summary.json) runs only when
// QA_MEASURE_DIR names the folder that holds MEASURE-DEMO-APP.md and measure-demo-app/run1, run2.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	benchDir     = "bench/ecr-demo-app"
	measureFlow  = ".github/workflows/measure-ecr-demo-app.yml"
	upstreamRef  = "9c921cbf3fcb0012d61cb6aa94cc4f94e1714cac"
	ecrRef       = "96b41f0072a1e8ad55e4cb2f32a51b197e20f845"
	maestroPin   = "2.13.0"
	privPrefix   = "/" + "Users/" // a private home path; built so this file does not match the repo-wide private-path grep
	measureLimit = "One demo app (mobile-agent-testers' Tiny Todo at the pinned commit), GitHub-hosted runners (shared hardware; numbers move between runs and runner images), one emulator profile and one simulator. Host memory and CPU are the measured command's process tree on the runner (for Maestro that includes its JVM; GNU/BSD time reports the largest single process's resident memory, not a sum). Work done on the device is not measured. Maestro is not measured on iOS because mobile-agent-testers replays only on Android. Fahis is made by the people who run this measurement."
)

// oneLine folds every run of white space (line breaks of a wrapped Markdown paragraph included) to one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("%s: %v (T14 adds it)", rel, err)
	}
	return string(b)
}

// command is exec.CommandContext bounded by the test's context and a two-minute limit.
func command(t *testing.T, name string, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	return exec.CommandContext(ctx, name, args...)
}

func needTool(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s not on PATH; the runner runs this check where it is", name)
	}
	return p
}

func TestQAMeasureDemoApp(t *testing.T) {
	t.Run("mobile-agent-testers AC26 — bench/ecr-demo-app scripts parse and its stdlib unittest passes", func(t *testing.T) {
		for _, f := range []string{"measure.sh", "loop.sh", "stats.py", "stats_test.py", "README.md",
			"testdata/runs-sample.tsv", "fahis.config.android.json", "fahis.config.ios.json"} {
			readRepoFile(t, benchDir+"/"+f)
		}
		for _, f := range []string{"fahis.config.android.json", "fahis.config.ios.json"} {
			var v any
			if err := json.Unmarshal([]byte(readRepoFile(t, benchDir+"/"+f)), &v); err != nil {
				t.Errorf("%s is not JSON: %v", f, err)
			}
		}
		bash := needTool(t, "bash")
		for _, f := range []string{"measure.sh", "loop.sh"} {
			if out, err := command(t, bash, "-n", filepath.Join(repoRoot(), benchDir, f)).CombinedOutput(); err != nil || len(out) > 0 {
				t.Errorf("bash -n %s: %v %s", f, err, out)
			}
			if s := readRepoFile(t, benchDir+"/"+f); !strings.Contains(s, "set -euo pipefail") {
				t.Errorf("%s lacks set -euo pipefail", f)
			}
		}
		py := needTool(t, "python3")
		cmd := command(t, py, "-m", "unittest", "-v", "stats_test.py")
		cmd.Dir = filepath.Join(repoRoot(), benchDir)
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "OK") {
			t.Fatalf("python3 -m unittest stats_test.py: %v\n%s", err, out)
		}
		// stdlib only: no third-party import in stats.py.
		src := readRepoFile(t, benchDir+"/stats.py")
		std := map[string]bool{"argparse": true, "json": true, "statistics": true, "csv": true, "os": true, "sys": true,
			"pathlib": true, "collections": true, "math": true, "typing": true, "__future__": true, "dataclasses": true, "io": true, "re": true, "itertools": true}
		for _, m := range regexp.MustCompile(`(?m)^\s*(?:from|import)\s+([A-Za-z_][\w]*)`).FindAllStringSubmatch(src, -1) {
			if !std[m[1]] {
				t.Errorf("stats.py imports %q: not in qa's stdlib list (check it is the standard library)", m[1])
			}
		}
	})

	t.Run("mobile-agent-testers AC26 — the workflow lints, runs on dispatch with pinned inputs and on its own PR paths, read-only, both jobs, artifacts checked for the test password", func(t *testing.T) {
		raw := readRepoFile(t, measureFlow)
		if p, err := exec.LookPath("actionlint"); err == nil {
			cmd := command(t, p, measureFlow)
			cmd.Dir = repoRoot()
			if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
				t.Errorf("actionlint: %v\n%s", err, out)
			}
		} else {
			t.Log("actionlint not on PATH: lint skipped here; the runner runs it")
		}
		var wf map[string]any
		if err := yaml.Unmarshal([]byte(raw), &wf); err != nil {
			t.Fatalf("workflow YAML: %v", err)
		}
		get := func(m any, keys ...string) any {
			for _, k := range keys {
				mm, ok := m.(map[string]any)
				if !ok {
					return nil
				}
				m = mm[k]
			}
			return m
		}
		inputs := get(wf, "on", "workflow_dispatch", "inputs")
		for name, want := range map[string]string{"iterations": "10", "upstream_ref": upstreamRef, "ecr_ref": ecrRef, "maestro_version": maestroPin} {
			if got := fmt.Sprint(get(inputs, name, "default")); got != want {
				t.Errorf("workflow_dispatch input %s default = %q, want %q", name, got, want)
			}
		}
		paths := fmt.Sprint(get(wf, "on", "pull_request", "paths"))
		for _, p := range []string{measureFlow, "bench/ecr-demo-app/**"} {
			if !strings.Contains(paths, p) {
				t.Errorf("pull_request.paths %s lacks %s", paths, p)
			}
		}
		if perms := get(wf, "permissions"); fmt.Sprint(get(perms, "contents")) != "read" || len(perms.(map[string]any)) != 1 {
			t.Errorf("permissions = %v, want only contents: read", perms)
		}
		if c := fmt.Sprint(get(wf, "concurrency")); !strings.Contains(c, "measure-ecr-demo-app") {
			t.Errorf("concurrency = %s", c)
		}
		for job, runner := range map[string]string{"android": "ubuntu-latest", "ios": "macos-latest"} {
			if got := fmt.Sprint(get(wf, "jobs", job, "runs-on")); got != runner {
				t.Errorf("job %s runs-on %q, want %q", job, got, runner)
			}
		}
		for _, s := range []string{"reactivecircus/android-emulator-runner@v2", "api-level: 34", "x86_64",
			"retention-days: 90", "loop.sh android", "loop.sh ios", "pierridotite/mobile-agent-testers"} {
			if !strings.Contains(raw, s) {
				t.Errorf("workflow lacks %q", s)
			}
		}
		// Each job scans its own artifact folder for the test password, and its summary and upload run only after
		// that scan succeeded.
		for _, job := range []string{"android", "ios"} {
			steps, _ := get(wf, "jobs", job, "steps").([]any)
			scan, summary, upload := -1, -1, -1
			for i, s := range steps {
				run := fmt.Sprint(get(s, "run"))
				uses := fmt.Sprint(get(s, "uses"))
				cond := fmt.Sprint(get(s, "if"))
				switch {
				case fmt.Sprint(get(s, "id")) == "scan":
					if scan >= 0 {
						t.Errorf("job %s: two steps with id scan", job)
					}
					scan = i
					if !strings.Contains(run, secretValue) || !strings.Contains(run, "measure-"+job) || !strings.Contains(run, "exit 1") {
						t.Errorf("job %s: the scan step does not fail on the test password in measure-%s: %s", job, job, run)
					}
					if cond != "always()" {
						t.Errorf("job %s: the scan step runs if %q, want always()", job, cond)
					}
					checkScanRuns(t, job, run)
				case strings.Contains(run, "GITHUB_STEP_SUMMARY") || strings.HasPrefix(uses, "actions/upload-artifact@v4"):
					if strings.Contains(run, "GITHUB_STEP_SUMMARY") {
						summary = i
					} else {
						upload = i
						if p := fmt.Sprint(get(s, "with", "path")); !strings.Contains(p, "measure-"+job) {
							t.Errorf("job %s: uploads %q, not the scanned measure-%s folder", job, p, job)
						}
					}
					if scan < 0 || i < scan {
						t.Errorf("job %s: step %d publishes before the scan", job, i)
					}
					if !strings.Contains(cond, "steps.scan.outcome == 'success'") || strings.Contains(cond, "||") {
						t.Errorf("job %s: step %d publishes if %q, want it to require steps.scan.outcome == 'success'", job, i, cond)
					}
				}
			}
			if scan < 0 || summary < 0 || upload < 0 {
				t.Errorf("job %s: scan step %d, summary step %d, upload step %d: want all three", job, scan, summary, upload)
			}
		}
		if strings.Contains(raw, "secrets.") {
			t.Errorf("workflow reads a repository secret; AC26 needs none beyond the default token")
		}
		if regexp.MustCompile(`(?m)^\s*-?\s*run:.*(gh (pr|issue|api)|git push)`).MatchString(raw) {
			t.Errorf("workflow writes to GitHub (gh pr/issue/api or git push)")
		}
	})

	t.Run("mobile-agent-testers AC26 — stats.py on qa's own rows gives the medians, verdict counts and agreement by hand, and the limits verbatim", func(t *testing.T) {
		py := needTool(t, "python3")
		dir := t.TempDir()
		hdr := "run_id\tplatform\titer\torder\tengine\ttrace\texit\tverdict\texpected\tagree\twall_s\thost_cpu_s\tpeak_rss_mb\tload1\tstarted_at\n"
		row := func(it, order int, engine, trace, verdict, expected, agree string, wall, cpu, rss float64) string {
			return fmt.Sprintf("1\tandroid\t%d\t%d\t%s\t%s\t0\t%s\t%s\t%s\t%g\t%g\t%g\t1.5\t2026-12-15T00:00:00Z\n",
				it, order, engine, trace, verdict, expected, agree, wall, cpu, rss)
		}
		rows := hdr +
			row(1, 2, "maestro", "tiny-todo-one-tasks", "bug", "bug", "yes", 31, 13, 701) +
			row(2, 1, "maestro", "tiny-todo-one-tasks", "bug", "bug", "yes", 37, 17, 707) +
			row(3, 2, "maestro", "tiny-todo-one-tasks", "error", "bug", "no", 33, 11, 703) +
			row(1, 1, "fahis", "tiny-todo-one-tasks", "bug", "bug", "yes", 9, 2, 41) +
			row(2, 2, "fahis", "tiny-todo-one-tasks", "bug", "bug", "yes", 7, 4, 47) +
			row(3, 1, "fahis", "tiny-todo-one-tasks", "bug", "bug", "yes", 8, 3, 43)
		files := map[string]string{
			"runs.tsv":     rows,
			"compile.tsv":  "engine\ttrace\tn\twall_s\nmaestro\ttiny-todo-one-tasks\t1\t2.5\nfahis\ttiny-todo-one-tasks\t1\t0.25\n",
			"expected.tsv": "trace\texpected\tbug_ref\ntiny-todo-one-tasks\tbug\tBug #8\n",
			"spec.json":    `{"RUNNER_OS":"Linux","ImageOS":"ubuntu24","iterations":3,"GITHUB_RUN_ID":"1"}`,
		}
		for n, c := range files {
			if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out := filepath.Join(dir, "out")
		cmd := command(t, py, filepath.Join(repoRoot(), benchDir, "stats.py"),
			filepath.Join(dir, "runs.tsv"), filepath.Join(dir, "compile.tsv"), filepath.Join(dir, "spec.json"),
			filepath.Join(dir, "expected.tsv"), "--out", out)
		if o, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("stats.py: %v\n%s", err, o)
		}
		md, err := os.ReadFile(filepath.Join(out, "summary.md"))
		if err != nil {
			t.Fatal(err)
		}
		// T14's summary.json: overall[] per platform × engine, metrics.<wall_s|host_cpu_s|peak_rss_mb>.<all|agreeing>.median.
		var sum measureSummary
		b, err := os.ReadFile(filepath.Join(out, "summary.json"))
		if err != nil || json.Unmarshal(b, &sum) != nil {
			t.Fatalf("summary.json: %v %s", err, b)
		}
		if !strings.Contains(oneLine(string(md)), measureLimit) {
			t.Errorf("summary.md lacks the limits text verbatim")
		}
		if len(sum.Overall) != 2 || len(sum.PerTrace) != 2 {
			t.Fatalf("summary.json: %d overall and %d per_trace groups, want 2 and 2 (android × fahis, maestro)", len(sum.Overall), len(sum.PerTrace))
		}
		for _, c := range []struct {
			what            string
			engine, measure string
			agreeing        bool
			want            float64
		}{
			{"Maestro median wall, all attempts (31,37,33)", "maestro", "wall_s", false, 33},
			{"Maestro median wall, agreeing attempts (31,37)", "maestro", "wall_s", true, 34},
			{"Fahis median wall (9,7,8)", "fahis", "wall_s", false, 8},
			{"Maestro median host CPU (13,17,11)", "maestro", "host_cpu_s", false, 13},
			{"Fahis median host CPU (2,4,3)", "fahis", "host_cpu_s", false, 3},
			{"Maestro median peak RSS (701,707,703)", "maestro", "peak_rss_mb", false, 703},
			{"Fahis median peak RSS (41,47,43)", "fahis", "peak_rss_mb", false, 43},
		} {
			for _, groups := range [][]measureGroup{sum.Overall, sum.PerTrace} {
				g := findGroup(groups, "android", c.engine)
				if g == nil {
					t.Errorf("summary.json: no android × %s group", c.engine)
					continue
				}
				sp := g.Metrics[c.measure].All
				if c.agreeing {
					sp = g.Metrics[c.measure].Agreeing
				}
				if sp == nil || sp.Median != c.want {
					t.Errorf("summary.json: %s = %+v, want median %g", c.what, sp, c.want)
				}
			}
		}
		// Maestro agreed 2 of 3 (one error row), Fahis 3 of 3.
		if g := findGroup(sum.Overall, "android", "maestro"); g == nil || g.Agree != 2 || g.AgreeOf != 3 || g.Verdicts["error"] != 1 || g.Verdicts["bug"] != 2 {
			t.Errorf("summary.json: Maestro overall %+v, want agree 2 of 3, verdicts bug 2 / error 1", g)
		}
		if g := findGroup(sum.Overall, "android", "fahis"); g == nil || g.Agree != 3 || g.AgreeOf != 3 || g.Verdicts["bug"] != 3 {
			t.Errorf("summary.json: Fahis overall %+v, want agree 3 of 3, verdicts bug 3", g)
		}
		if !strings.Contains(string(md), "error") {
			t.Errorf("summary.md does not show the error verdict")
		}
	})

	t.Run("mobile-agent-testers AC26 — the README carries the limits verbatim and the test password is only in loop.sh's params line", func(t *testing.T) {
		if !strings.Contains(oneLine(readRepoFile(t, benchDir+"/README.md")), measureLimit) {
			t.Errorf("README.md lacks the limits text verbatim")
		}
		cmd := command(t, "git", "grep", "-nE", privPrefix+"|"+secretValue, "--", "bench/", measureFlow)
		cmd.Dir = repoRoot()
		out, err := cmd.Output()
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 && len(out) == 0 {
			err = nil // git grep: no match
		}
		if err != nil {
			t.Fatalf("git grep: %v", err)
		}
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if l == "" || strings.HasPrefix(l, benchDir+"/loop.sh:") && strings.Contains(l, "PASSWORD") {
				continue
			}
			if strings.HasPrefix(l, measureFlow+":") && strings.Contains(l, "grep") && !strings.Contains(l, privPrefix) {
				continue // the pre-upload check that the password is in no artifact
			}
			t.Errorf("private path or test password outside loop.sh's params line: %s", l)
		}
	})

	t.Run("mobile-agent-testers AC26 — MEASURE-DEMO-APP.md links both runs and quotes each run's overall medians from its summary.json", func(t *testing.T) {
		wf := os.Getenv("QA_MEASURE_DIR")
		if wf == "" {
			t.Skip("post-merge check (T15): set QA_MEASURE_DIR to the folder holding MEASURE-DEMO-APP.md and measure-demo-app/")
		}
		b, err := os.ReadFile(filepath.Join(wf, "MEASURE-DEMO-APP.md"))
		if err != nil {
			t.Fatal(err)
		}
		md := string(b)
		if strings.Contains(md, secretValue) || strings.Contains(md, privPrefix) {
			t.Errorf("MEASURE-DEMO-APP.md holds the test password or a private path")
		}
		if !strings.Contains(oneLine(md), measureLimit) {
			t.Errorf("MEASURE-DEMO-APP.md lacks the limits paragraph verbatim")
		}
		if !strings.Contains(md, "https://github.com/pinsay-dev/fahis/blob/main/"+measureFlow) {
			t.Errorf("MEASURE-DEMO-APP.md lacks the workflow file link on main")
		}
		// Run N: the link `- Run N (...): .../actions/runs/<id>` and the section `## Run N (`<id>`, ...)`.
		seen := map[string]string{}
		for n, k := range []string{"run1", "run2"} {
			label := fmt.Sprintf("Run %d", n+1)
			link := regexp.MustCompile(`(?m)^- ` + label + ` \([^)]*\): https://github\.com/pinsay-dev/fahis/actions/runs/(\d+)\s*$`).FindStringSubmatch(md)
			if link == nil {
				t.Errorf("MEASURE-DEMO-APP.md has no `- %s (...): <run link>` line", label)
				continue
			}
			id := link[1]
			if prev, dup := seen[id]; dup {
				t.Errorf("%s and %s link the same workflow run %s", prev, label, id)
			}
			seen[id] = label
			section := measureSection(md, label, id)
			if section == "" {
				t.Errorf("MEASURE-DEMO-APP.md has no `## %s (`%s`` section", label, id)
				continue
			}
			var sums []string
			err := filepath.WalkDir(filepath.Join(wf, "measure-demo-app", k), func(p string, d os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !d.IsDir() && d.Name() == "summary.json" {
					sums = append(sums, p)
				}
				return nil
			})
			if err != nil {
				t.Fatalf("%s: %v", k, err)
			}
			sort.Strings(sums)
			if len(sums) == 0 {
				t.Errorf("%s: no summary.json downloaded", k)
				continue
			}
			for _, p := range sums {
				var sp map[string]any
				if err := json.Unmarshal(read(t, filepath.Join(filepath.Dir(p), "spec.json")), &sp); err != nil {
					t.Fatalf("%s: spec.json: %v", p, err)
				}
				if got := fmt.Sprint(sp["GITHUB_RUN_ID"]); got != id {
					t.Errorf("%s: GITHUB_RUN_ID %s, but %s links run %s", p, got, label, id)
				}
				var sum measureSummary
				if err := json.Unmarshal(read(t, p), &sum); err != nil {
					t.Fatalf("%s: %v", p, err)
				}
				if len(sum.Overall) == 0 {
					t.Errorf("%s: no overall group", p)
				}
				// Each overall group's cells are checked in that run's section, on that platform's overall table,
				// on that engine's `all traces` row, in that metric's column.
				for _, g := range sum.Overall {
					row := measureOverallRow(section, g.Platform, g.Engine)
					if row == nil {
						t.Errorf("%s: %s has no overall row for %s × %s", p, label, g.Platform, g.Engine)
						continue
					}
					if want := fmt.Sprintf("%d of %d", g.Agree, g.AgreeOf); row[measureColAgree] != want {
						t.Errorf("%s %s × %s: agree %q, summary.json %s", label, g.Platform, g.Engine, row[measureColAgree], want)
					}
					// The table's n is the group's attempt count; a metric's own n can be lower (NA timings).
					if row[measureColN] != strconv.Itoa(g.N) {
						t.Errorf("%s %s × %s: n %q, summary.json n %d", label, g.Platform, g.Engine, row[measureColN], g.N)
					}
					for m, col := range map[string]int{"wall_s": measureColWall, "host_cpu_s": measureColCPU, "peak_rss_mb": measureColRSS} {
						sp := g.Metrics[m].All
						if sp == nil {
							t.Errorf("%s %s × %s: no %s median in summary.json", label, g.Platform, g.Engine, m)
							continue
						}
						if !sameRounded(row[col], sp.Median) {
							t.Errorf("%s %s × %s: %s median %q, summary.json %v", label, g.Platform, g.Engine, m, row[col], sp.Median)
						}
						// The report has no agreeing-attempts columns (measureHeader); when every attempt agreed, the
						// agreeing median is the same set's median, so the quoted cell must match it too.
						if ag := g.Metrics[m].Agreeing; g.Agree == g.N && g.N > 0 {
							if ag == nil || !sameRounded(row[col], ag.Median) {
								t.Errorf("%s %s × %s: all %d attempts agree, but %s agreeing median %v differs from the quoted %q", label, g.Platform, g.Engine, g.N, m, ag, row[col])
							}
						}
					}
				}
			}
		}
	})
}

// measureSummary is the part of bench/ecr-demo-app/stats.py's summary.json that qa checks.
type measureSummary struct {
	PerTrace []measureGroup `json:"per_trace"`
	Overall  []measureGroup `json:"overall"`
}

type measureSpread struct {
	Median float64 `json:"median"`
	N      int     `json:"n"`
}

type measureGroup struct {
	Platform string         `json:"platform"`
	Engine   string         `json:"engine"`
	Trace    string         `json:"trace"`
	N        int            `json:"n"`
	Agree    int            `json:"agree"`
	AgreeOf  int            `json:"agree_of"`
	Verdicts map[string]int `json:"verdicts"`
	Metrics  map[string]struct {
		All      *measureSpread `json:"all"`
		Agreeing *measureSpread `json:"agreeing"`
	} `json:"metrics"`
}

// Columns of MEASURE-DEMO-APP.md's result tables: Engine | Trace | n | Verdicts | Agree | Median wall | Min-max |
// Median host CPU | Median peak host memory.
const (
	measureColN     = 2
	measureColAgree = 4
	measureColWall  = 5
	measureColCPU   = 7
	measureColRSS   = 8
)

// measureHeader is the result tables' header. MEASURE-DEMO-APP.md quotes medians over all attempts only;
// stats.py's agreeing-attempts medians stay in each run's summary.md. A table with another header (say, one that
// adds agreeing columns) is not read, so the report check fails until it checks the new columns too.
var measureHeader = []string{"Engine", "Trace", "n", "Verdicts", "Agree with BUGS.md", "Median wall s", "Min-max wall s",
	"Median host CPU s", "Median peak host memory MB"}

// checkScanRuns runs a job's scan step body with bash, as the runner would, against a measure-<job> folder that
// holds the test password (the step must fail) and one that does not (it must pass). A scan that is bypassed (an
// early `exit 0`, a body replaced with `true`) or that greps another folder fails here.
func checkScanRuns(t *testing.T, job, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		// `bash` there may be WSL's, which cannot read a Windows temp path; the Linux and macOS jobs run it.
		t.Log("scan step not executed on Windows")
		return
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Log("bash not on PATH: scan step not executed here")
		return
	}
	for _, leak := range []bool{true, false} {
		tmp := t.TempDir()
		dir := filepath.Join(tmp, "measure-"+job, "run")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		content := "no secrets here\n"
		if leak {
			content = `{"PASSWORD": "` + secretValue + `"}` + "\n"
		}
		if err := os.WriteFile(filepath.Join(dir, "params.json"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := command(t, bash, "-e", "-c", body)
		cmd.Env = append(os.Environ(), "RUNNER_TEMP="+filepath.ToSlash(tmp))
		out, err := cmd.CombinedOutput()
		if leak && err == nil {
			t.Errorf("job %s: the scan step passed with the test password in measure-%s: %s", job, job, out)
		}
		if !leak && err != nil {
			t.Errorf("job %s: the scan step failed on a clean measure-%s: %v\n%s", job, job, err, out)
		}
	}
}

// measureSection is the text of the `## <label> (`<id>`, ...)` section, up to the next `## ` heading.
func measureSection(md, label, id string) string {
	start := strings.Index(md, "\n## "+label+" (`"+id+"`")
	if start < 0 {
		return ""
	}
	rest := md[start+1:]
	if end := strings.Index(rest[3:], "\n## "); end >= 0 {
		rest = rest[:end+3]
	}
	return rest
}

// measureOverallRow returns the cells of the `| <engine> | all traces | ...` row in the platform's overall table of
// one run's section (`### Android overall` or `### iOS ...`), or nil.
func measureOverallRow(section, platform, engine string) []string {
	head := map[string]string{"android": "### Android overall", "ios": "### iOS"}[platform]
	if head == "" {
		return nil
	}
	for _, sub := range strings.Split(section, "\n### ")[1:] {
		if !strings.HasPrefix("### "+sub, head) {
			continue
		}
		header := false
		for _, l := range strings.Split(sub, "\n") {
			cells := strings.Split(strings.Trim(strings.TrimSpace(l), "|"), "|")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			if len(cells) > 0 && cells[0] == "Engine" {
				header = strings.Join(cells, "|") == strings.Join(measureHeader, "|")
			}
			if header && len(cells) == len(measureHeader) && cells[0] == engine && cells[1] == "all traces" {
				return cells
			}
		}
	}
	return nil
}

// sameRounded reports whether cell is v rounded to the cell's own number of decimals.
func sameRounded(cell string, v float64) bool {
	f, err := strconv.ParseFloat(cell, 64)
	if err != nil {
		return false
	}
	dec := 0
	if i := strings.IndexByte(cell, '.'); i >= 0 {
		dec = len(cell) - i - 1
	}
	return math.Abs(f-v) <= 0.5*math.Pow(10, -float64(dec))+1e-9
}

func findGroup(gs []measureGroup, platform, engine string) *measureGroup {
	for i := range gs {
		if gs[i].Platform == platform && gs[i].Engine == engine {
			return &gs[i]
		}
	}
	return nil
}
