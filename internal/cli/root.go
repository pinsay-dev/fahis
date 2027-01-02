// Package cli implements the Fahis command-line interface (SPEC §7).
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/redact"
	fahistarget "github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testingbot"
)

type exitOnlyError struct {
	code int
}

func (e exitOnlyError) Error() string {
	return fmt.Sprintf("exit %d", e.code)
}

type jsonErrorEnvelope struct {
	OK    bool            `json:"ok"`
	Error jsonErrorDetail `json:"error"`
}

type jsonErrorDetail struct {
	Code      errcode.Code    `json:"code"`
	Message   string          `json:"message"`
	Retryable bool            `json:"retryable"`
	Outcome   errcode.Outcome `json:"outcome"`
}

type deps struct {
	getenv      func(string) string
	runner      android.Runner
	appleRunner apple.Runner // nil in production: prepareApple uses apple.ExecRunner (tests inject a fake)
	goos        string
	lookPath    func(string) (string, error) // nil: exec.LookPath (tests inject another)
	opener      fahistarget.Opener           // nil: the default opener (tests inject another)
}

func defaultDeps() deps {
	return deps{
		getenv: os.Getenv,
		runner: android.ExecRunner{},
		goos:   runtime.GOOS,
	}
}

type app struct {
	stdout io.Writer
	stderr io.Writer
	deps   deps

	// Global flags (SPEC §7.1).
	configPath  string
	langFlag    string
	logLevel    string
	noColor     bool
	jsonOut     bool
	showVersion bool

	// Resolved runtime state.
	lang              i18n.Lang
	loaded            config.Loaded
	configLoaded      bool
	redactPolicy      redact.Policy // of redactWriter; errors in --json output go through it too
	redactWriter      io.WriteCloser
	logger            *slog.Logger
	suppressJSONError bool
	tbPoolV           *fahistarget.TestingBotPool
}

// Execute runs the fahis CLI with args, writing output to stdout and diagnostics/logs to stderr,
// and returns the process exit code (SPEC §7.3).
func Execute(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return execute(ctx, args, stdout, stderr, defaultDeps())
}

func execute(ctx context.Context, args []string, stdout, stderr io.Writer, d deps) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if d.getenv == nil {
		d.getenv = os.Getenv
	}
	if d.goos == "" {
		d.goos = runtime.GOOS
	}

	preLang, preJSON := prescanGlobalFlags(args, d.getenv)
	a := &app{
		stdout:   stdout,
		stderr:   stderr,
		deps:     d,
		logLevel: "info",
		lang:     preLang,
		jsonOut:  preJSON,
	}
	a.setRedactionPolicy(redact.Policy{})
	defer func() {
		if a.redactWriter != nil {
			_ = a.redactWriter.Close()
		}
	}()

	root := a.newRootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(a.redactWriter)

	err := root.ExecuteContext(ctx)
	if err == nil {
		return errcode.ExitOK
	}

	var eo exitOnlyError
	if errors.As(err, &eo) {
		return eo.code
	}

	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return errcode.ExitCancelled
	}

	return a.reportError(err)
}

func (a *app) setRedactionPolicy(p redact.Policy) {
	if a.redactWriter != nil {
		_ = a.redactWriter.Close()
	}
	a.redactPolicy = p
	a.redactWriter = redact.NewWriter(a.stderr, p)
	lvl := parseSlogLevel(a.logLevel)
	a.logger = slog.New(slog.NewTextHandler(a.redactWriter, &slog.HandlerOptions{Level: lvl}))
}

func (a *app) newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "fahis",
		Short:         "Fahis — mobile and TV UI automation CLI",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return a.initRuntime(cmd)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.showVersion {
				return a.runVersion(false)
			}
			return cmd.Help()
		},
	}

	pf := root.PersistentFlags()
	pf.StringVar(&a.configPath, "config", "", "Path to fahis.config.json (default: discovered)")
	pf.StringVar(&a.langFlag, "lang", "", "Output language: ar or en (default: config, otherwise ar)")
	pf.StringVar(&a.logLevel, "log-level", "info", "Log level: error, warn, info, debug")
	pf.BoolVar(&a.noColor, "no-color", false, "Disable ANSI colors")
	pf.BoolVar(&a.jsonOut, "json", false, "Emit machine-readable JSON output")
	root.Flags().BoolVar(&a.showVersion, "version", false, "Print version information")

	// Disable Cobra's built-in completion command in favor of SPEC §7.2 completion command.
	root.CompletionOptions.DisableDefaultCmd = true

	// Phase 1 commands.
	root.AddCommand(
		a.newVersionCmd(),
		a.newCompletionCmd(),
		a.newDoctorCmd(),
		a.newDevicesCmd(),
		a.newDeviceCmd(),
		a.newAppCmd(),
		a.newTargetCmd(),
		a.newDocsCmd(),
	)

	// Later-phase commands (explicit UNAVAILABLE_FEATURE stubs).
	root.AddCommand(
		a.newInitCmd(),
		a.newMCPCmd(),
		a.newSaveCmd(),
		a.newECRCmd(),
		a.newValidateCmd(),
		a.newRunCmd(),
		a.newHealCmd(),
		a.newReportCmd(),
		a.newWorkerCmd(),
		a.newCacheCmd(),
	)

	return root
}

func (a *app) initRuntime(cmd *cobra.Command) error {
	// Validate --log-level.
	switch a.logLevel {
	case "error", "warn", "info", "debug":
	default:
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid --log-level %q (supported: error, warn, info, debug)", a.logLevel))
	}

	// Validate --lang if explicitly set.
	if a.langFlag != "" {
		parsed, err := i18n.Parse(a.langFlag)
		if err != nil {
			return errcode.New(errcode.InvalidInput, err.Error())
		}
		a.lang = parsed
	} else if envLang := a.deps.getenv("FAHIS_LANG"); envLang != "" {
		if parsed, err := i18n.Parse(envLang); err == nil {
			a.lang = parsed
		}
	}

	// Skip config loading for version/completion/help unless --config was explicitly specified.
	skipConfig := (cmd.Name() == "completion" || cmd.Name() == "help" || cmd.Name() == "version" || a.showVersion) && a.configPath == ""
	if !skipConfig {
		loaded, err := config.Load(config.Options{
			ExplicitPath: a.configPath,
			Env:          a.deps.getenv,
			Flags: config.Overrides{
				Language: a.langFlag,
			},
		})
		if err != nil {
			return err
		}
		a.loaded = loaded
		a.configLoaded = true

		// Resolve language: flag > FAHIS_LANG > config > ar.
		if parsed, err := i18n.Parse(loaded.Config.Language); err == nil {
			a.lang = parsed
		}

		// Configure redacting log writer with any allowed secret env values.
		var secrets []string
		for _, envName := range loaded.Config.AllowedSecretEnv {
			if val := a.deps.getenv(envName); val != "" {
				secrets = append(secrets, val)
			}
		}
		for _, envName := range testingbot.EnvNames {
			val := a.deps.getenv(envName)
			// LoadCredentials trims the value, so the trimmed form is what authenticates.
			for _, v := range []string{val, strings.TrimSpace(val)} {
				if v != "" && !slices.Contains(secrets, v) {
					secrets = append(secrets, v)
				}
			}
		}
		a.setRedactionPolicy(redact.Policy{
			SecretValues: secrets,
			DetectEmail:  true,
			DetectPhone:  true,
		})
		cmd.Root().SetErr(a.redactWriter)
	} else {
		// Re-apply log level to the writer even when config is skipped.
		a.setRedactionPolicy(redact.Policy{
			DetectEmail: true,
			DetectPhone: true,
		})
		cmd.Root().SetErr(a.redactWriter)
	}

	return nil
}

// errorCode is the code reportError reports for err.
func errorCode(err error) errcode.Code {
	if e, ok := errcode.As(err); ok {
		return e.Code
	}
	return errcode.InvalidInput
}

// errorExitCode is the exit code reportError gives err, without printing.
func errorExitCode(err error) int {
	if e, ok := errcode.As(err); ok {
		return errcode.ExitCode(e.Code)
	}
	return errcode.ExitInvalidInput
}

// errorMessage is the message reportError prints for err, redacted as on stderr.
func (a *app) errorMessage(err error) string {
	code, detail := errcode.InvalidInput, err.Error()
	if e, ok := errcode.As(err); ok {
		code, detail = e.Code, e.Message
	}
	return redact.Text(i18n.T(a.lang, "error."+string(code), detail), a.redactPolicy)
}

// hideSecrets replaces the secret values in s, and nothing else: for stdout, where names and numbers are the answer.
func (a *app) hideSecrets(s string) string {
	return redact.Text(s, redact.Policy{SecretValues: a.redactPolicy.SecretValues})
}

func (a *app) reportError(err error) int {
	var (
		code      errcode.Code
		detail    string
		outcome   errcode.Outcome
		retryable bool
		exitCode  int
	)

	if e, ok := errcode.As(err); ok {
		code = e.Code
		detail = e.Message
		outcome = e.Outcome
		retryable = errcode.Retryable(code)
		exitCode = errcode.ExitCode(code)
	} else {
		// Cobra flag/argument/command parsing errors map to INVALID_INPUT (exit 2).
		code = errcode.InvalidInput
		detail = err.Error()
		outcome = errcode.NotStarted
		retryable = false
		exitCode = errcode.ExitInvalidInput
	}

	msg := i18n.T(a.lang, "error."+string(code), detail)

	if a.jsonOut && !a.suppressJSONError {
		env := jsonErrorEnvelope{
			OK: false,
			Error: jsonErrorDetail{
				Code:      code,
				Message:   redact.Text(msg, a.redactPolicy),
				Retryable: retryable,
				Outcome:   outcome,
			},
		}
		_ = writeJSON(a.stdout, env)
	} else {
		w := io.Writer(a.stderr)
		if a.redactWriter != nil {
			w = a.redactWriter
		}
		_, _ = fmt.Fprintln(w, msg)
	}

	return exitCode
}

func (a *app) unavailable(feature string, _ int) error {
	return errcode.New(errcode.UnavailableFeature, i18n.T(a.lang, "cli.unavailable_feature", feature))
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func parseSlogLevel(s string) slog.Level {
	switch s {
	case "error":
		return slog.LevelError
	case "warn":
		return slog.LevelWarn
	case "debug":
		return slog.LevelDebug
	default:
		return slog.LevelInfo
	}
}

// prescanGlobalFlags extracts --lang and --json from raw args before Cobra runs,
// so early flag-parse errors still honor the user's requested language and JSON mode.
func prescanGlobalFlags(args []string, getenv func(string) string) (i18n.Lang, bool) {
	lang := i18n.AR
	if envLang := getenv("FAHIS_LANG"); envLang != "" {
		if parsed, err := i18n.Parse(envLang); err == nil {
			lang = parsed
		}
	}
	jsonOut := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		switch {
		case arg == "--json":
			jsonOut = true
		case strings.HasPrefix(arg, "--json="):
			v := strings.TrimPrefix(arg, "--json=")
			jsonOut = v == "true" || v == "1"
		case arg == "--lang" && i+1 < len(args):
			if parsed, err := i18n.Parse(args[i+1]); err == nil {
				lang = parsed
			}
			i++
		case strings.HasPrefix(arg, "--lang="):
			if parsed, err := i18n.Parse(strings.TrimPrefix(arg, "--lang=")); err == nil {
				lang = parsed
			}
		}
	}
	return lang, jsonOut
}
