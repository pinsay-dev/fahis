package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/healer"
	"github.com/pinsay-dev/fahis/internal/reporter"
)

func (a *app) newHealCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "heal",
		Short: "Propose and apply selector repair patches",
	}

	var (
		proposeOut string
		runsDir    string
		testPath   string
	)
	propose := &cobra.Command{
		Use:   "propose RUN_ID",
		Short: "Propose a selector repair patch from a failed run (the run stays failed)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if proposeOut == "" {
				return errcode.New(errcode.InvalidInput, "heal propose: --out PATH is required")
			}
			dir, err := os.Getwd()
			if err != nil {
				return errcode.Wrap(errcode.DriverError, "cannot read the working directory", err)
			}
			patch, err := healer.Propose(healer.ProposeOptions{RunsDir: runsDir, RunID: args[0], Test: testPath, Dir: dir, Root: a.flowRoot(), Log: cmd.ErrOrStderr()})
			if err != nil {
				return err
			}
			data, err := patch.Encode()
			if err != nil {
				return err
			}
			if err := reporter.WriteNew(proposeOut, data); err != nil {
				return err
			}
			if a.jsonOut {
				return writeJSON(a.stdout, patch)
			}
			n := map[string]int{}
			for _, p := range patch.Proposals {
				n[p.StepID]++
				ns, _ := json.Marshal(p.NewSelector)
				_, _ = fmt.Fprintf(a.stdout, "%s #%d %.2f %s %s\n", p.StepID, n[p.StepID], p.Score, p.Confidence, ns)
			}
			_, _ = fmt.Fprintf(a.stdout, "review the patch, keep one proposal per step (or pass --choose), then: fahis heal apply %s\n", proposeOut)
			return nil
		},
	}
	pf := propose.Flags()
	pf.StringVar(&proposeOut, "out", "", "Output patch file path (any path you choose; never overwritten)")
	pf.StringVar(&runsDir, "output", ".fahis/runs", "Runs output directory")
	pf.StringVar(&testPath, "test", "", "Test file to repair when the run failed in several")

	var (
		applyCheck bool
		choose     []string
	)
	apply := &cobra.Command{
		Use:   "apply PATCH",
		Short: "Apply a selector repair patch to its source test",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			picks := map[string]int{}
			for _, c := range choose {
				i := strings.LastIndex(c, "=")
				n, err := strconv.Atoi(c[i+1:])
				if i <= 0 || err != nil || n < 1 {
					return errcode.New(errcode.InvalidInput, fmt.Sprintf("--choose wants STEP=N with N >= 1 (got %q)", c))
				}
				if _, dup := picks[c[:i]]; dup {
					return errcode.New(errcode.InvalidInput, fmt.Sprintf("--choose names step %s twice", c[:i]))
				}
				picks[c[:i]] = n
			}
			data, err := readPatchFile(args[0])
			if err != nil {
				return err
			}
			patch, err := healer.DecodePatch(data)
			if err != nil {
				return err
			}
			dir, err := os.Getwd()
			if err != nil {
				return errcode.Wrap(errcode.DriverError, "cannot read the working directory", err)
			}
			res, err := healer.Apply(patch, healer.ApplyOptions{Dir: dir, Root: a.flowRoot(), Choose: picks, Check: applyCheck, Match: a.loaded.Config.MatchProfile()})
			if err != nil {
				return err
			}
			if !applyCheck {
				if sel, err := healer.Select(patch, picks); err == nil {
					for _, p := range sel {
						if p.Confidence == healer.Low {
							_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "step %s: low-confidence proposal applied by choice\n", p.StepID)
						}
					}
				}
			}
			if a.jsonOut {
				return writeJSON(a.stdout, res)
			}
			steps := strings.Join(res.Steps, ", ")
			if applyCheck {
				_, _ = fmt.Fprintf(a.stdout, "patch applies cleanly to %s (steps: %s)\n", res.SourcePath, steps)
			} else {
				_, _ = fmt.Fprintf(a.stdout, "patched %s (steps: %s); applied repairs require a new run: fahis run %s\n", res.SourcePath, steps, res.SourcePath)
			}
			return nil
		},
	}
	af := apply.Flags()
	af.BoolVar(&applyCheck, "check", false, "Check whether the patch applies cleanly without modifying files")
	af.StringArrayVar(&choose, "choose", nil, "Keep proposal N of a step: STEP=N (repeatable)")

	cmd.AddCommand(propose, apply)
	return cmd
}

func readPatchFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("cannot open the patch %s", path))
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, healer.MaxPatchBytes+1))
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("cannot read the patch %s", path), err)
	}
	if len(data) > healer.MaxPatchBytes {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("the patch %s is larger than %d bytes", path, healer.MaxPatchBytes))
	}
	return data, nil
}
