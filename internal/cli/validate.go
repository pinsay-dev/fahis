package cli

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// validateIssue is one finding. Message is the English text, which --json prints in every language; text is the
// same finding in the language of the text output.
type validateIssue struct {
	StepID  string `json:"stepId"`
	Message string `json:"message"`
	text    string
}

type validateFile struct {
	Path   string          `json:"path"`
	Status string          `json:"status"` // validated, draft or invalid
	Valid  bool            `json:"valid"`
	Issues []validateIssue `json:"issues"`
}

// issueText is the finding's message in lang.
func issueText(lang i18n.Lang, is testspec.Issue) string {
	if is.ID == "" {
		return is.Message
	}
	return i18n.T(lang, is.ID, is.Args...)
}

// joinIssues states the findings of a refused validated test in lang, each after its step when it has one.
func joinIssues(lang i18n.Lang, issues []testspec.Issue) string {
	parts := make([]string, len(issues))
	for i, is := range issues {
		parts[i] = issueText(lang, is)
		if is.StepID != "" {
			parts[i] = i18n.T(lang, "validate.step", is.StepID, parts[i])
		}
	}
	sep := "; "
	if lang == i18n.AR {
		sep = "؛ "
	}
	return strings.Join(parts, sep)
}

// validateOne parses and statically validates one file. Strict mode (the default) also fails a draft. lang is the
// language of the text output.
func validateOne(path, root string, strict bool, match arabic.Profile, lang i18n.Lang) validateFile {
	vf := validateFile{Path: path, Issues: []validateIssue{}}
	t, err := testspec.ParseFile(path, root)
	if err != nil {
		msg := err.Error()
		if e, ok := errcode.As(err); ok {
			msg = e.Message
		}
		text := msg
		var ve *testspec.ValidatedError
		if errors.As(err, &ve) {
			text = path + ": " + i18n.T(lang, "validate.must_pass") + ": " + joinIssues(lang, ve.Issues)
		}
		vf.Status = "invalid"
		vf.Issues = append(vf.Issues, validateIssue{Message: msg, text: text})
		return vf
	}
	t.ApplyProjectMatch(match)
	vf.Status = string(t.Status)
	for _, is := range t.Validate(strict) {
		vf.Issues = append(vf.Issues, validateIssue{StepID: is.StepID, Message: is.Message, text: issueText(lang, is)})
	}
	if strict && t.Status != testspec.StatusValidated && len(vf.Issues) == 0 {
		vf.Issues = append(vf.Issues, validateIssue{Message: i18n.T(i18n.EN, "validate.draft"), text: i18n.T(lang, "validate.draft")})
	}
	// Strict fails on any finding or draft; non-strict reports a draft's findings and goes on.
	vf.Valid = len(vf.Issues) == 0 || (!strict && t.Status == testspec.StatusDraft)
	return vf
}

var draftStatusLine = regexp.MustCompile(`^status:[ \t]*draft([ \t]*(#.*)?)$`)

// promoteDraft rewrites the first top-level "status: draft" line of the file to "status: validated", keeping a
// trailing comment and every other byte. It reports false when no such line exists.
func promoteDraft(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	lines := strings.SplitAfter(string(data), "\n")
	for i, line := range lines {
		body := strings.TrimRight(line, "\r\n")
		m := draftStatusLine.FindStringSubmatch(body)
		if m == nil {
			continue
		}
		lines[i] = "status: validated" + m[1] + line[len(body):]
		return true, os.WriteFile(path, []byte(strings.Join(lines, "")), info.Mode().Perm())
	}
	return false, nil
}

func (a *app) newValidateCmd() *cobra.Command {
	var strict, promote bool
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
			if promote {
				strict = false
			}
			secrets := redact.Policy{SecretValues: a.redactPolicy.SecretValues}
			out := make([]validateFile, 0, len(files))
			var notes []string
			bad := false
			for _, f := range files {
				vf := validateOne(f, a.flowRoot(), strict, a.loaded.Config.MatchProfile(), a.lang)
				for i := range vf.Issues { // a finding can quote the file: secret values are hidden, as in a run record
					is := &vf.Issues[i]
					is.Message, is.text = redact.Text(is.Message, secrets), redact.Text(is.text, secrets)
				}
				if promote && vf.Status == string(testspec.StatusDraft) && len(vf.Issues) == 0 {
					ok, err := promoteDraft(f)
					if err != nil {
						return err
					}
					if ok {
						vf.Status = string(testspec.StatusValidated)
						notes = append(notes, i18n.T(a.lang, "validate.promoted", f))
					} else {
						notes = append(notes, i18n.T(a.lang, "validate.not_promoted", f))
					}
				}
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
							_, _ = fmt.Fprintf(a.stdout, "  %s\n", i18n.T(a.lang, "validate.step", is.StepID, is.text))
						} else {
							_, _ = fmt.Fprintf(a.stdout, "  %s\n", is.text)
						}
					}
				}
			}
			if !a.jsonOut {
				for _, n := range notes {
					_, _ = fmt.Fprintln(a.stdout, n)
				}
			}
			if bad {
				return exitOnlyError{code: errcode.ExitInvalidInput}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&strict, "strict", true, "Fail on draft tests or unresolved warnings")
	cmd.Flags().BoolVar(&promote, "promote", false, "Set status: validated in draft files that pass validation")
	return cmd
}
