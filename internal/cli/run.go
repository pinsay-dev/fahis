package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
	fahistarget "github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/worker"
)

func (a *app) newRunCmd() *cobra.Command {
	var (
		targets         []string
		workers         string
		headed          bool
		timeout         time.Duration
		retries         int
		reports         []string
		output          string
		healing         string
		recordBaselines bool
		allowOptional   bool
		failFast        bool
		tags            []string
		vars            = varFlag{}
	)
	cmd := &cobra.Command{
		Use:   "run PATH...",
		Short: "Execute validated YAML test suites",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			changed := cmd.Flags().Changed
			for _, r := range reports {
				if r != "json" && r != "junit" && r != "html" && r != "md" {
					return errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown report format %q (json, junit, html or md)", r))
				}
			}
			if healing != "off" && healing != "propose" {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown --healing mode %q (off or propose)", healing))
			}
			switch {
			case headed:
				return a.unavailable("run --headed", 3)
			}
			files, err := runner.ExpandPaths(args)
			if err != nil {
				return err
			}
			if len(files) == 0 {
				return errcode.New(errcode.InvalidInput, "no test files found (*.fahis.yaml or *.fahis.yml)")
			}
			lock, err := buildinfo.LoadLock(fahis.DriversLock)
			if err != nil {
				return err
			}
			sdkRoot, _, _ := a.discoverAndroidSDKRoot() // empty when absent: the Opener reports it when needed
			w := a.loaded.Config.Resources.Workers
			if changed("workers") {
				w = workers
			}
			defer shutdownApple(cmd.ErrOrStderr())
			defer a.shutdownTestingBot()
			res, err := runner.Run(cmd.Context(), files, runner.Options{
				Config: a.loaded.Config, Opener: a.opener(), Targets: targets, Timeout: timeout,
				Retries: retries, AllowOptional: allowOptional, FailFast: failFast, Tags: tags, Vars: vars, Workers: w, Healing: healing,
				Home: a.loaded.Home, SDKRoot: sdkRoot, Lock: lock, Log: cmd.ErrOrStderr(),
				ProjectRoot: a.flowRoot(), RecordBaselines: recordBaselines, RunsDir: output,
			})
			if err != nil {
				return err
			}
			// run.json is the record `fahis report` reads, so it is always written.
			written, err := reporter.Write(filepath.Join(output, res.RunID), res, append([]string{"json"}, reports...), reporter.RenderOptions{Lang: a.lang, LoadArtifact: reporter.RunDirLoader(filepath.Join(output, res.RunID))})
			if err != nil {
				return err
			}
			path := written[0]
			if err := writeHealStates(filepath.Join(output, res.RunID), res); err != nil {
				return err
			}
			// stdout carries the redacted record (the same document as run.json), never the raw result: secret
			// values can sit in step messages, cleanup errors and observed values (SPEC §12.1, §17.2).
			rec := reporter.BuildRecord(res)
			if a.jsonOut {
				if err := writeJSON(a.stdout, rec); err != nil {
					return err
				}
			} else {
				a.printRun(rec, path, written...)
			}
			if res.ExitCode != errcode.ExitOK {
				return exitOnlyError{code: res.ExitCode}
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringArrayVar(&targets, "target", nil, "Target name (repeatable)")
	f.StringVar(&workers, "workers", "auto", "Worker concurrency: auto or N")
	f.BoolVar(&headed, "headed", false, "Run virtual devices with a visible window")
	f.DurationVar(&timeout, "timeout", 2*time.Minute, "Per-test deadline")
	f.IntVar(&retries, "retries", 0, "Retry count on test failure")
	f.StringSliceVar(&reports, "report", []string{"json", "junit", "html"}, "Report formats: json, junit, html, md")
	f.StringVar(&output, "output", ".fahis/runs", "Runs output directory")
	f.StringVar(&healing, "healing", "propose", "Healing mode: off or propose")
	f.BoolVar(&recordBaselines, "record-baselines", false, "Record candidate visual baselines")
	f.BoolVar(&allowOptional, "allow-optional", false, "Allow unsupported optional steps to skip")
	f.BoolVar(&failFast, "fail-fast", false, "Stop admitting new tests after first failure")
	f.Var(&vars, "var", "Override a declared variable: name=value (repeatable)")
	f.StringArrayVar(&tags, "tag", nil, "Run only tests with this tag, one tag per flag (repeatable, logical OR)")
	return cmd
}

// writeHealStates stores the redacted failure state of each repairable test next to the run record (0600, never
// overwriting). Names and texts get the same secret-value scrub the run record gets.
func writeHealStates(runDir string, res *runner.RunResult) error {
	pol := reporter.ScrubPolicy(res)
	for _, t := range res.Tests {
		if t.HealState == nil || t.Repair == nil {
			continue
		}
		st := *t.HealState
		st.Elements = slices.Clone(st.Elements)
		for i := range st.Elements {
			st.Elements[i].Name = redact.Text(st.Elements[i].Name, pol)
			st.Elements[i].ShortName = redact.Text(st.Elements[i].ShortName, pol)
			st.Elements[i].Text = redact.Text(st.Elements[i].Text, pol)
		}
		data, err := json.MarshalIndent(&st, "", "  ")
		if err != nil {
			return errcode.Wrap(errcode.DriverError, "cannot encode the healing state", err)
		}
		if err := reporter.WriteNewIn(filepath.Dir(runDir), filepath.Base(runDir)+"/"+t.Repair.StateFile, data); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) printRun(rec *reporter.Record, path string, written ...string) {
	counts := map[runner.Result]int{}
	for _, t := range rec.Tests {
		counts[t.Result]++
		target := ""
		if t.Target != "" {
			target = " [" + t.Target + "]"
		}
		label := string(t.Result)
		if x := t.Expectation; t.Result == runner.Passed && x != nil && x.Matched {
			label += fmt.Sprintf(" (expected failure at %s: %s)", x.ActualStep, x.ActualCode)
		}
		_, _ = fmt.Fprintf(a.stdout, "%-20s %s%s\n", label, t.Path, target)
		if len(t.Attempts) == 0 {
			continue
		}
		seen := map[string]bool{}
		for _, at := range t.Attempts {
			for _, w := range at.Warnings {
				if !seen[w] {
					seen[w] = true
					_, _ = fmt.Fprintf(a.stdout, "  setup warning: %s\n", w)
				}
			}
		}
		last := t.Attempts[len(t.Attempts)-1]
		showFailures := t.Result != runner.Passed && t.Result != runner.Skipped
		for _, s := range last.Steps {
			failed := showFailures && s.Status == string(runner.StepFailed)
			if failed {
				_, _ = fmt.Fprintf(a.stdout, "  step %s: %s %s\n", s.ID, s.ErrorCode, s.Message)
				for _, l := range reporter.EvidenceLines(s) {
					_, _ = fmt.Fprintf(a.stdout, "    %s\n", l)
				}
				if art, ok := reporter.FailureShot(t, s.ID); ok {
					_, _ = fmt.Fprintf(a.stdout, "    screenshot: %s\n", filepath.Join(filepath.Dir(path), filepath.FromSlash(art.Path)))
				}
			} else if len(s.Warnings) > 0 {
				_, _ = fmt.Fprintf(a.stdout, "  step %s (%s):\n", s.ID, s.Op)
			}
			for _, w := range s.Warnings {
				_, _ = fmt.Fprintf(a.stdout, "    warning: %s\n", w)
			}
		}
		if d := t.Device; d != nil && d.Provider == "testingbot" {
			_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "run.cloud.testingbot", d.Name, d.OS, d.SessionID, d.DashboardURL))
		}
		if t.Result == runner.Passed || t.Result == runner.Skipped {
			continue
		}
		if t.Repair.Status == "available" {
			_, _ = fmt.Fprintf(a.stdout, "  repair: fahis heal propose %s --out <file>\n", rec.RunID)
		}
		if t.CleanupError != "" {
			_, _ = fmt.Fprintf(a.stdout, "  cleanup: %s\n", t.CleanupError)
		}
	}
	_, _ = fmt.Fprintf(a.stdout, "%d tests: %d passed, %d failed, %d flaky, %d infrastructure_error, %d skipped (%s)\n",
		len(rec.Tests), counts[runner.Passed], counts[runner.Failed], counts[runner.Flaky],
		counts[runner.InfrastructureError], counts[runner.Skipped], path)
	for _, w := range written {
		switch filepath.Base(w) {
		case reporter.HTMLFile:
			_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "run.report.path", w))
		case reporter.MDFile:
			_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "run.report.summary", w))
		}
	}
}

// shutdownApple stops the WebDriverAgents this process kept between sessions. A failure is a warning on stderr
// and never changes the exit code.
func shutdownApple(stderr io.Writer) {
	if err := fahistarget.ShutdownApple(); err != nil {
		fmt.Fprintf(stderr, "warning: WebDriverAgent shutdown: %v\n", err)
	}
}

// opener is the target opener the run command uses: worker targets through the worker client, others by platform (ByPlatform), unless a test injected another.
func (a *app) opener() fahistarget.Opener {
	if a.deps.opener != nil {
		return a.deps.opener
	}
	return fahistarget.Routed{
		Local:  fahistarget.ByPlatform{Android: fahistarget.Android{}, Apple: fahistarget.Apple{}},
		Remote: worker.Opener{},
		Cloud:  &fahistarget.TestingBot{Pool: a.tbPool(), Getenv: a.deps.getenv},
	}
}

// tbPool is the run's one TestingBot session pool, created on first use. Its warnings go to stderr through the redactor.
func (a *app) tbPool() *fahistarget.TestingBotPool {
	if a.tbPoolV == nil {
		a.tbPoolV = fahistarget.NewTestingBotPool(func(msg string) {
			_, _ = fmt.Fprintln(a.redactWriter, "warning: "+msg)
		})
	}
	return a.tbPoolV
}

// shutdownTestingBot sends the verdicts of the pooled TestingBot sessions and deletes them. A failure is a warning.
func (a *app) shutdownTestingBot() {
	if a.tbPoolV == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a.tbPoolV.Shutdown(ctx)
}

// varFlag collects repeatable --var name=value flags.
type varFlag map[string]string

func (v *varFlag) String() string { return "" }

func (v *varFlag) Type() string { return "name=value" }

func (v *varFlag) Set(s string) error {
	name, val, ok := strings.Cut(s, "=")
	if !ok {
		return fmt.Errorf("--var %q: want name=value", s)
	}
	if !varNamePattern.MatchString(name) {
		return fmt.Errorf("--var %q: name must match [A-Za-z_][A-Za-z0-9_]*", name)
	}
	(*v)[name] = val
	return nil
}

var varNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
