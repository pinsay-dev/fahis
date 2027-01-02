package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/ecr"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
)

// ecrFlags are the compile options both ecr commands take.
type ecrFlags struct {
	platforms  []string
	appAndroid string
	appIOS     string
	match      string
	locale     string
}

func (f *ecrFlags) add(cmd *cobra.Command) {
	fl := cmd.Flags()
	fl.StringSliceVar(&f.platforms, "platform", nil, "Platforms to compile for: android, ios (default: the trace's, else both)")
	fl.StringVar(&f.appAndroid, "app-android", "", "Android application id (default: the trace's launchApp appId)")
	fl.StringVar(&f.appIOS, "app-ios", "", "iOS bundle id (default: the trace's launchApp appId)")
	fl.StringVar(&f.match, "match", "", "Text match mode: ar, exact, nfc, ar-search or ar-legacy (default: ar for an Arabic persona, else exact)")
	fl.StringVar(&f.locale, "locale", "", "App locale (BCP-47) the test sets before it launches the app")
}

func (f *ecrFlags) options() (ecr.Options, error) {
	for _, p := range f.platforms {
		if p != "android" && p != "ios" {
			return ecr.Options{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("--platform %q is not android or ios", p))
		}
	}
	o := ecr.Options{AppAndroid: f.appAndroid, AppIOS: f.appIOS, Match: f.match, Locale: f.locale}
	if len(f.platforms) > 0 {
		o.Platforms = f.platforms
	}
	return o, nil
}

// ecrCompiled is what compiling one trace produced and where it was written.
type ecrCompiled struct {
	Trace       string           `json:"trace"`
	Path        string           `json:"path"`
	Map         string           `json:"map"`
	Steps       int              `json:"steps"`
	Oracles     int              `json:"oracles"`
	Diagnostics []ecr.Diagnostic `json:"diagnostics"`

	art *ecr.Artifact
	tr  *ecr.Trace
}

// compileOnly reads, decodes and compiles a trace and writes nothing.
func compileOnly(file string, opts ecr.Options) (*ecr.Trace, *ecr.Artifact, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s: cannot read the trace", file), err)
	}
	tr, err := ecr.Decode(data, file)
	if err != nil {
		return nil, nil, err
	}
	art, err := ecr.Compile(tr, opts)
	if err != nil {
		return nil, nil, err
	}
	return tr, art, nil
}

func writeCompiled(file, dir string, tr *ecr.Trace, art *ecr.Artifact) (*ecrCompiled, error) {
	if dir == "" {
		dir = filepath.Dir(file)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("cannot create %s", dir), err)
	}
	yamlPath := filepath.Join(dir, art.Name+".fahis.yaml")
	mapPath := filepath.Join(dir, art.Name+".fahis.map.json")
	for _, f := range []struct {
		path string
		data []byte
	}{{yamlPath, art.YAML}, {mapPath, art.MapJSON}} {
		if err := writeIfDifferent(f.path, f.data); err != nil {
			return nil, err
		}
	}
	diags := art.Map.Diagnostics
	if diags == nil {
		diags = []ecr.Diagnostic{}
	}
	return &ecrCompiled{Trace: tr.ID, Path: yamlPath, Map: mapPath, Steps: len(tr.Steps), Oracles: art.Oracles, Diagnostics: diags, art: art, tr: tr}, nil
}

func writeIfDifferent(path string, data []byte) error {
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("cannot write %s", path), err)
	}
	return nil
}

func (a *app) newECRCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ecr",
		Short: "Compile and replay Explore-Compile-Replay traces",
	}
	cmd.AddCommand(a.newECRCompileCmd(), a.newECRReplayCmd())
	return cmd
}

func (a *app) newECRCompileCmd() *cobra.Command {
	var (
		out   string
		flags ecrFlags
	)
	cmd := &cobra.Command{
		Use:   "compile TRACE...",
		Short: "Compile Explore-Compile-Replay traces to Fahis tests with a source map",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts, err := flags.options()
			if err != nil {
				return err
			}
			var done []*ecrCompiled
			type failure struct {
				idx  int
				file string
				err  error
			}
			var failures []failure
			type pending struct {
				idx  int
				file string
				tr   *ecr.Trace
				art  *ecr.Artifact
				path string
				key  string
			}
			var todo []pending
			for ai, file := range args {
				tr, art, err := compileOnly(file, opts)
				if err != nil {
					failures = append(failures, failure{ai, file, err})
					continue
				}
				dir := out
				if dir == "" {
					dir = filepath.Dir(file)
				}
				path := filepath.Clean(filepath.Join(dir, art.Name+".fahis.yaml"))
				todo = append(todo, pending{ai, file, tr, art, path, strings.ToLower(path)})
			}
			groups := map[string][]int{}
			for i, p := range todo {
				groups[p.key] = append(groups[p.key], i)
			}
			refuse := map[int]bool{}
			for _, idx := range groups {
				same := true
				for _, i := range idx[1:] {
					if !bytes.Equal(todo[i].art.YAML, todo[idx[0]].art.YAML) || !bytes.Equal(todo[i].art.MapJSON, todo[idx[0]].art.MapJSON) {
						same = false
					}
				}
				if same {
					continue
				}
				for _, i := range idx {
					refuse[i] = true
				}
			}
			var written []pending
			for i, p := range todo {
				if !refuse[i] {
					written = append(written, p)
					continue
				}
				var others []string
				for _, j := range groups[p.key] {
					if j != i {
						others = append(others, todo[j].file)
					}
				}
				failures = append(failures, failure{p.idx, p.file, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s: its compiled test %s would also be written by %s; give the traces different ids or --out folders", p.file, p.path, strings.Join(others, ", ")))})
			}
			for _, p := range written {
				c, err := writeCompiled(p.file, out, p.tr, p.art)
				if err != nil {
					failures = append(failures, failure{p.idx, p.file, err})
					continue
				}
				done = append(done, c)
			}
			sort.SliceStable(failures, func(i, j int) bool { return failures[i].idx < failures[j].idx })
			if !a.jsonOut && len(done) == 0 && len(failures) == 1 {
				return failures[0].err
			}
			if a.jsonOut {
				refused := []map[string]any{}
				codes := make([]int, 0, len(failures))
				for _, f := range failures {
					refused = append(refused, map[string]any{"trace": a.hideSecrets(f.file), "code": string(errorCode(f.err)), "message": a.errorMessage(f.err)})
					codes = append(codes, errorExitCode(f.err))
				}
				if done == nil {
					done = []*ecrCompiled{}
				}
				if err := writeJSON(a.stdout, map[string]any{"ok": len(refused) == 0, "compiled": done, "refused": refused}); err != nil {
					return err
				}
				if len(codes) > 0 {
					a.suppressJSONError = true
					return exitOnlyError{code: errcode.Aggregate(codes)}
				}
				return nil
			} else {
				for _, c := range done {
					_, _ = fmt.Fprintf(a.stdout, "compiled %s -> %s (%d steps, %d oracles)\n", c.Trace, c.Path, c.Steps, c.Oracles)
					for _, d := range c.Diagnostics {
						_, _ = fmt.Fprintf(a.stdout, "note: step %s: %s: %s\n", d.StepID, d.Code, d.Message)
					}
				}
			}
			codes := make([]int, 0, len(failures))
			for _, f := range failures {
				codes = append(codes, a.reportError(f.err))
			}
			if len(codes) > 0 {
				return exitOnlyError{code: errcode.Aggregate(codes)}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "Output folder (default: the trace's folder)")
	flags.add(cmd)
	return cmd
}

// envNameKey is how the host compares environment names: Windows ignores case, Linux and macOS do not.
func envNameKey(goos, name string) string {
	if goos == "windows" {
		return strings.ToUpper(name)
	}
	return name
}

// secretEnvGuard refuses an ordinary parameter whose value would come from an ECR_PARAM_<NAME> variable listed in
// allowedSecretEnv: Fahis passes such a value only as a secret. The names match as the host's environment does
// (on Windows without regard to case, as os.Getenv reads them). A value from --params is an ordinary value.
func secretEnvGuard(goos string, params []ecr.Param, fromFile map[string]bool, allowedSecretEnv []string) error {
	allowed := map[string]bool{}
	for _, n := range allowedSecretEnv {
		allowed[envNameKey(goos, n)] = true
	}
	for _, p := range params {
		if !p.Secret && !fromFile[p.Name] && allowed[envNameKey(goos, "ECR_PARAM_"+p.Name)] {
			return errcode.New(errcode.PolicyDenied, fmt.Sprintf("ECR_PARAM_%s is a secret in allowedSecretEnv, but the trace declares %s as an ordinary parameter: Fahis passes that value only as a secret", p.Name, p.Name))
		}
	}
	return nil
}

// replayParams reads the replay's parameter values: environment ECR_PARAM_<NAME> first, then the --params file.
// fromFile lists the names whose value came from the file.
func replayParams(declared []ecr.Param, file string) (values map[string]string, fromFile map[string]bool, err error) {
	var given map[string]string
	if file != "" {
		data, rerr := os.ReadFile(file)
		if rerr != nil {
			return nil, nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("--params %s: cannot read the file", file), rerr)
		}
		var raw map[string]any
		if jerr := json.Unmarshal(data, &raw); jerr != nil || raw == nil {
			return nil, nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("--params %s: want a JSON object of string values", file))
		}
		given = map[string]string{}
		for name, v := range raw {
			s, ok := v.(string)
			if !ok {
				return nil, nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("--params %s: the value of %q is not a string", file, name))
			}
			given[name] = s
		}
	}
	values, fromFile = map[string]string{}, map[string]bool{}
	var missing []string
	for _, p := range declared {
		if v := os.Getenv("ECR_PARAM_" + p.Name); v != "" {
			values[p.Name] = v
		} else if v, ok := given[p.Name]; ok {
			values[p.Name] = v
			fromFile[p.Name] = true
		} else {
			missing = append(missing, p.Name)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("the trace needs %d parameter value(s) that were not given: %s (set ECR_PARAM_<NAME> or list them in --params FILE)", len(missing), strings.Join(missing, ", ")))
	}
	return values, fromFile, nil
}

func (a *app) newECRReplayCmd() *cobra.Command {
	var (
		target  string
		params  string
		out     string
		output  string
		timeout time.Duration
		report  string
		flags   ecrFlags
	)
	cmd := &cobra.Command{
		Use:   "replay TRACE",
		Short: "Compile a trace, replay it on a target and compare it with what the exploration saw",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if target == "" {
				return errcode.New(errcode.InvalidInput, "--target is required")
			}
			opts, err := flags.options()
			if err != nil {
				return err
			}
			if out == "" {
				out = filepath.Join(".fahis", "ecr")
			}
			tr0, art0, err := compileOnly(args[0], opts)
			if err != nil {
				return err
			}
			if !art0.HasOracle {
				return errcode.New(errcode.InvalidInput, "the trace has no oracle: Fahis replays only a trace that checks something")
			}
			// The parameters and the secret-env guard come before anything is written (T39); writeCompiled keeps
			// tr0 as c.tr, so these are the params the run uses.
			values, fromFile, err := replayParams(tr0.Params, params)
			if err != nil {
				return err
			}
			if err := secretEnvGuard(runtime.GOOS, tr0.Params, fromFile, a.loaded.Config.AllowedSecretEnv); err != nil {
				return err
			}
			c, err := writeCompiled(args[0], out, tr0, art0)
			if err != nil {
				return err
			}
			vars := map[string]string{}
			for _, p := range c.tr.Params {
				if !p.Secret {
					vars[p.Name] = values[p.Name]
				} else if fromFile[p.Name] {
					if err := os.Setenv("ECR_PARAM_"+p.Name, values[p.Name]); err != nil {
						return errcode.Wrap(errcode.DriverError, "cannot pass a secret parameter to the run", err)
					}
				}
			}

			lock, err := buildinfo.LoadLock(fahis.DriversLock)
			if err != nil {
				return err
			}
			sdkRoot, _, _ := a.discoverAndroidSDKRoot()
			defer shutdownApple(cmd.ErrOrStderr())
			defer a.shutdownTestingBot()
			res, err := runner.Run(cmd.Context(), []string{c.Path}, runner.Options{
				Config: a.loaded.Config, Opener: a.opener(), Targets: []string{target}, Timeout: timeout,
				Retries: 0, Vars: vars, Workers: a.loaded.Config.Resources.Workers, Healing: "off",
				Home: a.loaded.Home, SDKRoot: sdkRoot, Lock: lock, Log: cmd.ErrOrStderr(),
				ProjectRoot: a.flowRoot(), RunsDir: output,
			})
			if err != nil {
				return err
			}
			written, err := reporter.Write(filepath.Join(output, res.RunID), res, []string{"json"}, reporter.RenderOptions{Lang: a.lang, LoadArtifact: reporter.RunDirLoader(filepath.Join(output, res.RunID))})
			if err != nil {
				return err
			}
			if len(res.Tests) != 1 {
				return errcode.New(errcode.InvalidInput, "replay needs exactly one --target")
			}
			outcome, result := ecr.Outcome(&c.art.Map, &res.Tests[0])

			if a.jsonOut || report != "" {
				doc := map[string]any{
					"ok": true, "trace": c.Trace, "outcome": outcome, "result": result,
					"compiled": c, "run": written[0],
				}
				if report != "" {
					var buf bytes.Buffer
					enc := json.NewEncoder(&buf)
					enc.SetIndent("", "  ")
					enc.SetEscapeHTML(false)
					if err := enc.Encode(doc); err != nil {
						return errcode.Wrap(errcode.DriverError, "cannot encode the report", err)
					}
					if err := os.WriteFile(report, buf.Bytes(), 0o644); err != nil {
						return errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("cannot write %s", report), err)
					}
				}
				if a.jsonOut {
					if err := writeJSON(a.stdout, doc); err != nil {
						return err
					}
				}
			}
			if !a.jsonOut {
				ecr.WriteLines(cmd.OutOrStdout(), cmd.ErrOrStderr(), c.Trace, outcome, result, ecr.BugIDs(&c.art.Map))
				_, _ = fmt.Fprintf(a.stdout, "run: %s\n", written[0])
			}
			if outcome == ecr.OutcomeFail {
				code := res.Tests[0].ExitCode
				if code == errcode.ExitOK {
					code = errcode.ExitTestFailure
				}
				return exitOnlyError{code: code}
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&target, "target", "", "Target name (required)")
	f.StringVar(&params, "params", "", "JSON file of parameter values (name -> string); ECR_PARAM_<NAME> wins")
	f.StringVar(&out, "out", "", "Folder for the compiled test and its map (default .fahis/ecr)")
	f.StringVar(&output, "output", ".fahis/runs", "Runs output directory")
	f.DurationVar(&timeout, "timeout", 2*time.Minute, "Per-test deadline")
	f.StringVar(&report, "report", "", "Also write the result as JSON to this file")
	flags.add(cmd)
	return cmd
}
