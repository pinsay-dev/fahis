package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/compiler"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// projectRoot is the directory of the loaded project config file, else the working directory.
func (a *app) projectRoot() (string, error) {
	if a.loaded.ProjectPath != "" {
		return filepath.Dir(a.loaded.ProjectPath), nil
	}
	return os.Getwd()
}

// flowRoot is the folder that holds the discovered project config, where run_flow files may live; "" when no
// config was found (a test's flows then stay inside the test's own folder).
func (a *app) flowRoot() string {
	if a.loaded.ProjectPath == "" {
		return ""
	}
	return filepath.Dir(a.loaded.ProjectPath)
}

func (a *app) newSaveCmd() *cobra.Command {
	var (
		out       string
		name      string
		format    string
		overwrite bool
	)
	cmd := &cobra.Command{
		Use:   "save SESSION_ID",
		Short: "Compile a recorded session journal into a test file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if out == "" {
				return errcode.New(errcode.InvalidInput, "--out is required")
			}
			journal, err := compiler.JournalPath(a.loaded.Config.ArtifactsDir, args[0])
			if err != nil {
				return err
			}
			root, err := a.projectRoot()
			if err != nil {
				return errcode.Wrap(errcode.InvalidInput, "the working directory is unknown", err)
			}
			cwd, err := os.Getwd()
			if err != nil {
				return errcode.Wrap(errcode.InvalidInput, "the working directory is unknown", err)
			}
			res, err := compiler.Save(compiler.SaveOptions{
				JournalPath: journal, Out: out, BaseDir: cwd, ProjectRoot: root, Name: name, Format: format,
				Overwrite: overwrite, AllowedSecretEnv: a.loaded.Config.AllowedSecretEnv,
			})
			if err != nil {
				return err
			}
			warnings := res.Warnings
			if warnings == nil {
				warnings = []string{}
			}
			if a.jsonOut {
				return writeJSON(a.stdout, map[string]any{
					"ok": true, "path": res.Path, "status": string(res.Status), "warnings": warnings,
				})
			}
			_, _ = fmt.Fprintf(a.stdout, "%s (%s)\n", res.Path, res.Status)
			for _, w := range warnings {
				_, _ = fmt.Fprintf(a.stdout, "warning: %s\n", w)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&out, "out", "", "Output test file path (.fahis.yaml/.fahis.yml, or .fahis.ts with --format typescript; inside the project)")
	f.StringVar(&name, "name", "", "Test name (default: the output file name)")
	f.StringVar(&format, "format", "yaml", "Output format: yaml or typescript")
	f.BoolVar(&overwrite, "overwrite", false, "Overwrite existing output file")
	return cmd
}

// projectRootOf is the project root for the MCP server; "" lets the server use its working directory.
func projectRootOf(a *app) string {
	if a.loaded.ProjectPath != "" {
		return filepath.Dir(a.loaded.ProjectPath)
	}
	return ""
}
