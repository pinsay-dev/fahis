package ecr

// qa's checks for SPEC AC26 (Amendments 1 and 2, PLAN D13): the GitHub Actions measurement of Maestro vs Fahis
// replay of mobile-agent-testers' demo-app traces. Device-free: they read bench/ecr-demo-app/ and the workflow, run
// its stdlib unittest and stats.py on qa's own rows, and lint the workflow. No workflow is dispatched here.
// The post-merge report check (MEASURE-DEMO-APP.md against each run's summary.json) runs only when
// QA_MEASURE_DIR names the folder that holds MEASURE-DEMO-APP.md and measure-demo-app/run1, run2.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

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
			if out, err := exec.Command(bash, "-n", filepath.Join(repoRoot(), benchDir, f)).CombinedOutput(); err != nil || len(out) > 0 {
				t.Errorf("bash -n %s: %v %s", f, err, out)
			}
			if s := readRepoFile(t, benchDir+"/"+f); !strings.Contains(s, "set -euo pipefail") {
				t.Errorf("%s lacks set -euo pipefail", f)
			}
		}
		py := needTool(t, "python3")
		cmd := exec.Command(py, "-m", "unittest", "-v", "stats_test.py")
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
			cmd := exec.Command(p, measureFlow)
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
			"actions/upload-artifact@v4", "retention-days: 90", "GITHUB_STEP_SUMMARY", "only-for-this-test",
			"loop.sh android", "loop.sh ios", "pierridotite/mobile-agent-testers"} {
			if !strings.Contains(raw, s) {
				t.Errorf("workflow lacks %q", s)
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
		cmd := exec.Command(py, filepath.Join(repoRoot(), benchDir, "stats.py"),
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
		cmd := exec.Command("git", "grep", "-nE", privPrefix+"|"+secretValue, "--", "bench/", measureFlow)
		cmd.Dir = repoRoot()
		out, _ := cmd.Output()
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
		ids := map[string]bool{}
		for _, m := range regexp.MustCompile(`https://github\.com/pinsay-dev/fahis/actions/runs/(\d+)`).FindAllStringSubmatch(md, -1) {
			ids[m[1]] = true
		}
		if len(ids) < 2 {
			t.Fatalf("MEASURE-DEMO-APP.md links %d workflow run(s), want 2", len(ids))
		}
		for _, k := range []string{"run1", "run2"} {
			var sums []string
			filepath.WalkDir(filepath.Join(wf, "measure-demo-app", k), func(p string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() && d.Name() == "summary.json" {
					sums = append(sums, p)
				}
				return nil
			})
			sort.Strings(sums)
			if len(sums) == 0 {
				t.Errorf("%s: no summary.json downloaded", k)
				continue
			}
			for _, p := range sums {
				spec, _ := os.ReadFile(filepath.Join(filepath.Dir(p), "spec.json"))
				var sp map[string]any
				json.Unmarshal(spec, &sp)
				if id := fmt.Sprint(sp["GITHUB_RUN_ID"]); !ids[id] {
					t.Errorf("%s: run %s is not linked in MEASURE-DEMO-APP.md", p, id)
				}
				var sum measureSummary
				sb, _ := os.ReadFile(p)
				if err := json.Unmarshal(sb, &sum); err != nil {
					t.Errorf("%s: %v", p, err)
					continue
				}
				// every overall median (platform × engine × metric, all and agreeing attempts) as summary.json holds it
				var meds []float64
				for _, g := range sum.Overall {
					meds = append(meds, sum.metricsOf(g)...)
				}
				if len(meds) == 0 {
					t.Errorf("%s: no overall median found", p)
				}
				for _, v := range meds {
					if !strings.Contains(md, strconv.FormatFloat(v, 'f', -1, 64)) {
						t.Errorf("%s: overall median %v is not in MEASURE-DEMO-APP.md", p, v)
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
	Agree    int            `json:"agree"`
	AgreeOf  int            `json:"agree_of"`
	Verdicts map[string]int `json:"verdicts"`
	Metrics  map[string]struct {
		All      *measureSpread `json:"all"`
		Agreeing *measureSpread `json:"agreeing"`
	} `json:"metrics"`
}

func findGroup(gs []measureGroup, platform, engine string) *measureGroup {
	for i := range gs {
		if gs[i].Platform == platform && gs[i].Engine == engine {
			return &gs[i]
		}
	}
	return nil
}

// metricsOf lists a group's medians (all and agreeing attempts) in a fixed order.
func (measureSummary) metricsOf(g measureGroup) []float64 {
	var out []float64
	for _, m := range []string{"wall_s", "host_cpu_s", "peak_rss_mb"} {
		for _, sp := range []*measureSpread{g.Metrics[m].All, g.Metrics[m].Agreeing} {
			if sp != nil {
				out = append(out, sp.Median)
			}
		}
	}
	return out
}
