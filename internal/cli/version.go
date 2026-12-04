package cli

import (
	"fmt"
	"runtime/debug"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
)

type lockDependency struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	SHA256  string `json:"sha256,omitempty"`
	Policy  string `json:"policy"`
}

type goModuleDependency struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Replace string `json:"replace,omitempty"`
}

type versionReport struct {
	buildinfo.Info
	Components []lockDependency     `json:"components,omitempty"`
	GoModules  []goModuleDependency `json:"goModules,omitempty"`
}

func (a *app) newVersionCmd() *cobra.Command {
	var showDeps bool
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print Fahis version and build information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runVersion(showDeps)
		},
	}
	cmd.Flags().BoolVar(&showDeps, "dependencies", false, "Include locked driver components and Go module dependencies")
	return cmd
}

func (a *app) runVersion(showDeps bool) error {
	report := versionReport{
		Info: buildinfo.Get(),
	}

	if showDeps {
		lock, err := buildinfo.LoadLock(fahis.DriversLock)
		if err != nil {
			return err
		}
		report.Components = make([]lockDependency, 0, len(lock.Components))
		for _, c := range lock.Components {
			report.Components = append(report.Components, lockDependency{
				Name:    c.Name,
				Version: c.Version,
				SHA256:  c.SHA256,
				Policy:  c.Policy,
			})
		}

		report.GoModules = make([]goModuleDependency, 0)
		if bi, ok := debug.ReadBuildInfo(); ok {
			for _, dep := range bi.Deps {
				entry := goModuleDependency{
					Path:    dep.Path,
					Version: dep.Version,
				}
				if dep.Replace != nil {
					entry.Replace = dep.Replace.Path
					if dep.Replace.Version != "" {
						entry.Replace += "@" + dep.Replace.Version
					}
				}
				report.GoModules = append(report.GoModules, entry)
			}
		}
	}

	if a.jsonOut {
		return writeJSON(a.stdout, report)
	}

	_, _ = fmt.Fprintln(a.stdout, buildinfo.String())
	if showDeps {
		_, _ = fmt.Fprintln(a.stdout, "\nLocked components:")
		for _, c := range report.Components {
			if c.Policy == "host_installed_only" {
				_, _ = fmt.Fprintf(a.stdout, "  %s %s (%s) host-installed, not downloaded\n", c.Name, c.Version, c.Policy)
				continue
			}
			_, _ = fmt.Fprintf(a.stdout, "  %s %s (%s) sha256=%s\n", c.Name, c.Version, c.Policy, c.SHA256)
		}
		_, _ = fmt.Fprintln(a.stdout, "\nGo modules:")
		for _, m := range report.GoModules {
			if m.Replace != "" {
				_, _ = fmt.Fprintf(a.stdout, "  %s %s => %s\n", m.Path, m.Version, m.Replace)
			} else {
				_, _ = fmt.Fprintf(a.stdout, "  %s %s\n", m.Path, m.Version)
			}
		}
	}
	return nil
}
