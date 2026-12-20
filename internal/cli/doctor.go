package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/doctor"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

type doctorSummary struct {
	Pass          int `json:"pass"`
	Warn          int `json:"warn"`
	Fail          int `json:"fail"`
	NotApplicable int `json:"notApplicable"`
}

type doctorReport struct {
	OK      bool            `json:"ok"`
	Checks  []doctor.Result `json:"checks"`
	Summary doctorSummary   `json:"summary"`
}

func (a *app) newDoctorCmd() *cobra.Command {
	var (
		rawPlatforms   []string
		device         string
		fix            bool
		yes            bool
		acceptLicenses []string
		sdkRoot        string
		image          string
		avd            string
		offline        bool
		testingBot     bool
	)

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Run read-only host and platform diagnostic checks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !fix {
				for _, name := range []string{"image", "avd"} {
					if cmd.Flags().Changed(name) {
						return errcode.New(errcode.InvalidInput, "--"+name+" applies only with --fix")
					}
				}
			}

			platforms, err := parsePlatforms(rawPlatforms)
			if err != nil {
				return err
			}

			lock, _ := buildinfo.LoadLock(fahis.DriversLock)
			if fix {
				if err := a.runDoctorFix(cmd, platforms, doctor.InstallOptions{
					Home: a.loaded.Home, SDKRoot: sdkRoot, Yes: yes, Offline: offline, Lock: lock, Image: image, AVD: avd, Lang: a.lang,
				}, acceptLicenses, device); err != nil {
					return err
				}
			} else if yes || len(acceptLicenses) > 0 {
				return errcode.New(errcode.InvalidInput, "--yes and --accept-license apply only with --fix")
			}
			var tbEnv *doctor.TestingBotEnv
			if testingBot || hasTestingBotTarget(a.loaded.Config) {
				tbEnv = &doctor.TestingBotEnv{Targets: map[string]config.TestingBot{}, Platforms: map[string]string{}}
				for _, n := range sortedTargetNames(a.loaded.Config) {
					if tb := a.loaded.Config.Targets[n].TestingBot; tb != nil {
						if len(tbEnv.Targets) == 0 {
							tbEnv.APIURL = tb.APIURL
						}
						tbEnv.Targets[n] = *tb
						tbEnv.Platforms[n] = a.loaded.Config.Targets[n].Platform
					}
				}
			}
			tizenDevTools := map[string]string{}
			tizenTV := false
			for name, t := range a.loaded.Config.Targets {
				if t.Platform != string(driver.Tizen) {
					continue
				}
				if t.DevTools != "" {
					tizenDevTools[name] = t.DevTools
				} else {
					tizenTV = true
				}
			}
			results := doctor.Run(cmd.Context(), doctor.Env{
				TestingBot:    tbEnv,
				Lang:          a.lang,
				Home:          a.loaded.Home,
				SDKRoot:       sdkRoot,
				Device:        device,
				Platforms:     platforms,
				Lock:          lock,
				Run:           a.deps.runner,
				Getenv:        a.deps.getenv,
				GOOS:          a.deps.goos,
				TizenDevTools: tizenDevTools, TizenTV: tizenTV,
			})

			var summary doctorSummary
			for _, r := range results {
				switch r.Status {
				case doctor.Pass:
					summary.Pass++
				case doctor.Warn:
					summary.Warn++
				case doctor.Fail:
					summary.Fail++
				case doctor.NotApplicable:
					summary.NotApplicable++
				}
			}

			exitCode := doctor.ExitCode(results)
			if a.jsonOut {
				if err := writeJSON(a.stdout, doctorReport{
					OK:      exitCode == 0,
					Checks:  results,
					Summary: summary,
				}); err != nil {
					return err
				}
			} else {
				for _, r := range results {
					statusLabel := i18n.T(a.lang, "doctor.status."+string(r.Status))
					_, _ = fmt.Fprintf(a.stdout, "[%s] %s: %s\n", statusLabel, r.ID, r.Summary)
					if r.Evidence != "" && (r.Status == doctor.Warn || r.Status == doctor.Fail) {
						_, _ = fmt.Fprintf(a.stdout, "  evidence: %s\n", r.Evidence)
					}
					if r.Fix != "" && (r.Status == doctor.Warn || r.Status == doctor.Fail) {
						_, _ = fmt.Fprintf(a.stdout, "  fix: %s\n", r.Fix)
					}
				}
				_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "doctor.summary", summary.Pass, summary.Warn, summary.Fail))
			}

			if exitCode != 0 {
				return exitOnlyError{code: exitCode}
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringArrayVar(&rawPlatforms, "platform", nil, "Target platform to check (repeatable)")
	f.StringVar(&device, "device", "", "Target device ID for device-specific checks")
	f.BoolVar(&fix, "fix", false, "Install the managed Android SDK and AVD, or prepare iOS WebDriverAgent (prints the plan first)")
	f.BoolVar(&yes, "yes", false, "Authorize the printed install plan (never a licence)")
	f.StringArrayVar(&acceptLicenses, "accept-license", nil, "Accept an SDK licence by ID=SHA256 of its exact text (repeatable)")
	f.StringVar(&sdkRoot, "sdk-root", "", "Explicit Android SDK root path")
	f.StringVar(&image, "image", "", "Locked Android system image package for doctor --fix (default: the AVD's image)")
	f.StringVar(&avd, "avd", "fahis-api-35", "Locked AVD name for doctor --fix (fahis-api-35 or fahis-tv-34)")
	f.BoolVar(&offline, "offline", false, "Run without network access")
	f.BoolVar(&testingBot, "testingbot", false, "Also check the TestingBot account and device catalog")

	return cmd
}

// runDoctorFix prints the install plan for the Android platform and installs it (SPEC §16.2, §16.3). Other
// platforms have nothing automatic.
func (a *app) runDoctorFix(cmd *cobra.Command, platforms []driver.Platform, o doctor.InstallOptions, accept []string, device string) error {
	var err error
	if o.Accept, err = parseAcceptLicenses(accept); err != nil {
		return err
	}
	out := a.stdout
	if a.jsonOut {
		out = a.stderr
	}
	wantAndroid := len(platforms) == 0
	wantIOS := false
	for _, p := range platforms {
		switch p {
		case driver.Android, driver.AndroidTV:
			wantAndroid = true
		case driver.IOS:
			wantIOS = true
		default:
			_, _ = fmt.Fprintln(out, i18n.T(a.lang, "doctor.fix.nothing", string(p)))
		}
	}
	if !wantAndroid {
		if wantIOS {
			return a.prepareApple(cmd.Context(), out, device, o.Offline)
		}
		return nil
	}
	o.In, o.Out = os.Stdin, out
	o.Interactive = isTerminal(os.Stdin) && isTerminal(a.stdout)
	plan, err := doctor.BuildPlan(cmd.Context(), o)
	if err != nil {
		return err
	}
	plan.Print(out, a.lang)
	if err := doctor.Install(cmd.Context(), o, plan); err != nil {
		return err
	}
	if wantIOS {
		return a.prepareApple(cmd.Context(), out, device, o.Offline)
	}
	return nil
}

func isTerminal(w any) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// parseAcceptLicenses parses repeatable ID=SHA256 values; anything else is INVALID_INPUT.
func parseAcceptLicenses(raw []string) (map[string]string, error) {
	out := map[string]string{}
	for _, s := range raw {
		id, hash, ok := strings.Cut(s, "=")
		if !ok || id == "" || len(hash) != 64 || strings.Trim(hash, "0123456789abcdef") != "" {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("--accept-license %q must be ID=SHA256 (64 lowercase hex characters)", s))
		}
		if prev, dup := out[id]; dup && prev != hash {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("--accept-license %s given twice with different hashes", id))
		}
		out[id] = hash
	}
	return out, nil
}

func parsePlatforms(raw []string) ([]driver.Platform, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]driver.Platform, 0, len(raw))
	for _, s := range raw {
		p := driver.Platform(s)
		if !p.Valid() {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported platform %q", s))
		}
		out = append(out, p)
	}
	return out, nil
}

func hasTestingBotTarget(c config.Config) bool {
	for _, t := range c.Targets {
		if t.TestingBot != nil {
			return true
		}
	}
	return false
}
