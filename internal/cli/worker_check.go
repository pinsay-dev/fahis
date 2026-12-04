package cli

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/worker"
)

// workerClient builds the client for the config's workers[name].
func (a *app) workerClient(name string, timeout time.Duration) (*worker.Client, error) {
	w, ok := a.loaded.Config.Workers[name]
	if !ok {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown worker %q: it is not in the config's workers", name))
	}
	return worker.NewClient(name, w, timeout)
}

type workerCheckReport struct {
	Worker  string               `json:"worker"`
	OK      bool                 `json:"ok"`
	Info    worker.Info          `json:"info"`
	SkewMs  int64                `json:"skewMs"`
	Devices []worker.DeviceState `json:"devices"`
}

func (a *app) newWorkerCheckCmd() *cobra.Command {
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "check NAME",
		Short: "Check connectivity and health of a remote worker",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			c, err := a.workerClient(name, timeout)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
			defer cancel()
			info, err := c.Info(ctx)
			if err != nil {
				return err
			}
			now := time.Now()
			wt, err := time.Parse(time.RFC3339Nano, info.Time)
			if err != nil {
				return errcode.New(errcode.WorkerError, "worker "+name+": time is not an RFC 3339 timestamp")
			}
			skew := wt.Sub(now)
			if skew.Abs() > worker.ClockSkew {
				return errcode.New(errcode.WorkerError, fmt.Sprintf("worker %s: clock differs by %s", name, skew.Abs().Round(time.Millisecond)))
			}
			if info.Protocol != worker.ProtocolVersion {
				return errcode.New(errcode.WorkerError, fmt.Sprintf("worker %s: protocol %d is not supported (want %d)", name, info.Protocol, worker.ProtocolVersion))
			}
			devs, err := c.Devices(ctx)
			if err != nil {
				return err
			}
			if devs.Devices == nil {
				devs.Devices = []worker.DeviceState{}
			}
			if a.jsonOut {
				return writeJSON(a.stdout, workerCheckReport{Worker: name, OK: true, Info: info, SkewMs: skew.Milliseconds(), Devices: devs.Devices})
			}
			_, _ = fmt.Fprintf(a.stdout, "worker %s: ok (protocol %d, %s, %s/%s, skew %d ms)\n",
				name, info.Protocol, info.Version, info.OS, info.Arch, skew.Milliseconds())
			for _, d := range devs.Devices {
				_, _ = fmt.Fprintf(a.stdout, "%s\t%s\t%s\n", d.ID, d.Platform, d.State)
			}
			return nil
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", 10*time.Second, "Health check timeout")
	return cmd
}

// workerDevices lists a remote worker's policy devices in the shape of local devices.
func (a *app) workerDevices(ctx context.Context, name string, platforms []driver.Platform) error {
	c, err := a.workerClient(name, 10*time.Second)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	devs, err := c.Devices(ctx)
	if err != nil {
		return err
	}
	found := make([]driver.Device, 0, len(devs.Devices))
	for _, d := range devs.Devices {
		p := driver.Platform(d.Platform)
		if len(platforms) > 0 && !slices.Contains(platforms, p) {
			continue
		}
		found = append(found, driver.Device{ID: driver.DeviceID(d.ID), Platform: p, State: d.State, Worker: name, Virtual: false})
	}
	if a.jsonOut {
		return writeJSON(a.stdout, devicesReport{Devices: found})
	}
	for _, d := range found {
		_, _ = fmt.Fprintf(a.stdout, "%s\t%s\t%s\tphysical\n", d.ID, d.Platform, d.State)
	}
	return nil
}
