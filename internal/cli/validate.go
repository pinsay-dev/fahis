package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

type validateIssue struct {
	StepID  string `json:"stepId"`
	Message string `json:"message"`
}

type validateFile struct {
	Path   string          `json:"path"`
	Status string          `json:"status"` // validated, draft or invalid
	Valid  bool            `json:"valid"`
	Issues []validateIssue `json:"issues"`
}

// validateOne parses and statically validates one file. Strict mode (the default) also fails a draft.
func validateOne(path, root string, strict bool, match arabic.Profile) validateFile {
	vf := validateFile{Path: path, Issues: []validateIssue{}}
	t, err := testspec.ParseFile(path, root)
	if err != nil {
		msg := err.Error()
		if e, ok := errcode.As(err); ok {
			msg = e.Message
		}
		vf.Status = "invalid"
		vf.Issues = append(vf.Issues, validateIssue{Message: msg})
		return vf
	}
	t.ApplyProjectMatch(match)
	vf.Status = string(t.Status)
	for _, is := range t.Validate(strict) {
		vf.Issues = append(vf.Issues, validateIssue{StepID: is.StepID, Message: is.Message})
	}
	if strict && t.Status != testspec.StatusValidated && len(vf.Issues) == 0 {
		vf.Issues = append(vf.Issues, validateIssue{Message: "the test is a draft"})
	}
	// Strict fails on any finding or draft; non-strict reports a draft's findings and goes on.
	vf.Valid = len(vf.Issues) == 0 || (!strict && t.Status == testspec.StatusDraft)
	return vf
}

func (a *app) newValidateCmd() *cobra.Command {
	var strict bool
	cmd := &cobra.Command{
		Use:   "validate PATH...",
		Short: "Validate YAML test files",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			files, err := runner.ExpandPaths(args)
			if err != nil {
				return err
			}
			if len(files) == 0 {
				return errcode.New(errcode.InvalidInput, "no test files found (*.fahis.yaml or *.fahis.yml)")
			}
			out := make([]validateFile, 0, len(files))
			bad := false
			for _, f := range files {
				vf := validateOne(f, a.flowRoot(), strict, a.loaded.Config.MatchProfile())
				bad = bad || !vf.Valid
				out = append(out, vf)
			}
			if a.jsonOut {
				if err := writeJSON(a.stdout, map[string]any{"files": out}); err != nil {
					return err
				}
			} else {
				for _, vf := range out {
					label := "ok"
					if !vf.Valid {
						label = vf.Status
					} else if vf.Status == string(testspec.StatusDraft) {
						label = "draft"
					}
					_, _ = fmt.Fprintf(a.stdout, "%s  %s\n", label, vf.Path)
					for _, is := range vf.Issues {
						if is.StepID != "" {
							_, _ = fmt.Fprintf(a.stdout, "  step %s: %s\n", is.StepID, is.Message)
						} else {
							_, _ = fmt.Fprintf(a.stdout, "  %s\n", is.Message)
						}
					}
				}
			}
			if bad {
				return exitOnlyError{code: errcode.ExitInvalidInput}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&strict, "strict", true, "Fail on draft tests or unresolved warnings")
	return cmd
}
