package cli

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/artifact"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func (a *app) cacheRoots() artifact.Roots {
	cfg := a.loaded.Config
	return artifact.Roots{
		Artifacts: cfg.ArtifactsDir,
		Runs:      filepath.Join(filepath.Dir(cfg.ArtifactsDir), "runs"),
		Baselines: cfg.BaselinesDir,
		Cache:     filepath.Join(a.loaded.Home, "cache"),
		Leases:    filepath.Join(a.loaded.Home, "run", "leases"),
	}
}

func (a *app) cachePolicy(cmd *cobra.Command, olderThan time.Duration) (artifact.Policy, error) {
	if !cmd.Flags().Changed("older-than") {
		olderThan = time.Duration(a.loaded.Config.Privacy.RetentionDays) * 24 * time.Hour
	}
	if olderThan <= 0 {
		return artifact.Policy{}, errcode.New(errcode.InvalidInput, "--older-than must be greater than zero")
	}
	return artifact.Policy{OlderThan: olderThan, Now: time.Now}, nil
}

func (a *app) newCacheCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cache",
		Short: "Inspect and prune local Fahis caches",
	}

	var listOlder time.Duration
	list := &cobra.Command{
		Use:   "list",
		Short: "List cached artifacts and downloaded tools",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			pol, err := a.cachePolicy(cmd, listOlder)
			if err != nil {
				return err
			}
			entries, err := artifact.Scan(a.cacheRoots(), pol)
			if err != nil {
				return err
			}
			if entries == nil {
				entries = []artifact.Entry{}
			}
			var total, expired int64
			nExpired := 0
			for _, e := range entries {
				total += e.Size
				if e.State == artifact.EntryExpired {
					nExpired++
					expired += e.Size
				}
			}
			if a.jsonOut {
				return writeJSON(a.stdout, map[string]any{
					"olderThan": pol.OlderThan.String(), "entries": entries, "totalBytes": total, "expiredBytes": expired,
				})
			}
			for _, e := range entries {
				_, _ = fmt.Fprintf(a.stdout, "%-9s %-18s %10d  %s  %s/%s\n", e.State, e.Kind, e.Size,
					e.ModTime.Format(time.RFC3339), e.Root, e.Path)
			}
			_, _ = fmt.Fprintf(a.stdout, "%d entries, %d bytes; %d expired (%d bytes) older than %s\n",
				len(entries), total, nExpired, expired, pol.OlderThan)
			return nil
		},
	}
	list.Flags().DurationVar(&listOlder, "older-than", 168*time.Hour, "Mark entries older than duration as expired (default: privacy.retentionDays)")

	var (
		pruneOlder time.Duration
		dryRun     bool
	)
	prune := &cobra.Command{
		Use:   "prune",
		Short: "Prune expired cached artifacts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			pol, err := a.cachePolicy(cmd, pruneOlder)
			if err != nil {
				return err
			}
			pruned, err := artifact.Prune(a.cacheRoots(), pol, dryRun)
			if err != nil {
				return err
			}
			if pruned == nil {
				pruned = []artifact.Entry{}
			}
			var bytes int64
			for _, e := range pruned {
				bytes += e.Size
			}
			if a.jsonOut {
				return writeJSON(a.stdout, map[string]any{
					"dryRun": dryRun, "olderThan": pol.OlderThan.String(), "pruned": pruned, "bytes": bytes,
				})
			}
			verb, total := "pruned", "pruned"
			if dryRun {
				verb, total = "would prune", "would prune"
			}
			for _, e := range pruned {
				_, _ = fmt.Fprintf(a.stdout, "%s %s/%s (%d bytes)\n", verb, e.Root, e.Path, e.Size)
			}
			_, _ = fmt.Fprintf(a.stdout, "%s %d files, %d bytes\n", total, len(pruned), bytes)
			return nil
		},
	}
	pf := prune.Flags()
	pf.DurationVar(&pruneOlder, "older-than", 168*time.Hour, "Prune entries older than duration (default: privacy.retentionDays)")
	pf.BoolVar(&dryRun, "dry-run", false, "Show what would be pruned without deleting")

	cmd.AddCommand(list, prune)
	return cmd
}
