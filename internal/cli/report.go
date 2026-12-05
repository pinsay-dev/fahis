package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/artifact"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/reporter"
)

var runIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func (a *app) newReportCmd() *cobra.Command {
	var (
		format string
		out    string
		open   bool
		output string
	)
	cmd := &cobra.Command{
		Use:   "report RUN_ID",
		Short: "Render a report from a completed run",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if format != "json" && format != "junit" && format != "html" && format != "md" {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown report format %q (json, junit, html or md)", format))
			}
			if open {
				return a.unavailable("report --open", 3)
			}
			if out == "" {
				return errcode.New(errcode.InvalidInput, "report: --out PATH is required")
			}
			if !runIDPattern.MatchString(args[0]) {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid run id %q", args[0]))
			}
			src := filepath.Join(output, args[0], reporter.JSONFile)
			info, err := os.Stat(src)
			if err != nil {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("no run record at %s", src))
			}
			if !info.Mode().IsRegular() {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s is not a regular file", src))
			}
			f, err := os.OpenFile(src, os.O_RDONLY|openNonBlock, 0)
			if err != nil {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("no run record at %s", src))
			}
			defer f.Close()
			opened, err := f.Stat()
			if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s is not a regular file", src))
			}
			rec, err := reporter.ParseRecord(f)
			if err != nil {
				if errcode.CodeOf(err) == errcode.ResourceLimit {
					return err
				}
				return errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("%s is not a valid run record", src), err)
			}
			runDir := filepath.Join(output, args[0])
			for i := range rec.Tests {
				for j := range rec.Tests[i].Artifacts {
					if art := &rec.Tests[i].Artifacts[j]; art.Path != "" {
						art.Expired = artifact.StateOf(runDir, art.Path) == artifact.StateExpired
					}
				}
			}
			data, err := reporter.Render(rec, format, reporter.RenderOptions{Lang: a.lang, LoadArtifact: reporter.RunDirLoader(runDir)})
			if err != nil {
				return err
			}
			if err := reporter.WriteNew(out, data); err != nil {
				return err
			}
			if a.jsonOut {
				return writeJSON(a.stdout, map[string]string{"runId": rec.RunID, "format": format, "path": out})
			}
			_, _ = fmt.Fprintln(a.stdout, out)
			return nil
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&format, "format", "html", "Report format: html, md, json or junit")
	fl.StringVar(&out, "out", "", "Output report file path (never overwritten)")
	fl.BoolVar(&open, "open", false, "Open the rendered report (html; not available yet)")
	fl.StringVar(&output, "output", ".fahis/runs", "Runs output directory")
	return cmd
}
