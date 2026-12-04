package cli

import (
	"context"
	"fmt"
	"net"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	fahistarget "github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/worker"
)

func (a *app) newWorkerCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "worker",
		Short: "Run and check remote device workers",
	}

	var (
		listen      string
		tlsCert     string
		tlsKey      string
		clientCA    string
		policy      string
		maxSessions int
	)
	serve := &cobra.Command{
		Use:   "serve",
		Short: "Start a remote device worker server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, f := range []struct{ name, value string }{
				{"--tls-cert", tlsCert}, {"--tls-key", tlsKey}, {"--client-ca", clientCA}, {"--policy", policy},
			} {
				if f.value == "" {
					return errcode.New(errcode.InvalidInput, "worker serve requires "+f.name)
				}
			}
			if maxSessions < 1 {
				return errcode.New(errcode.InvalidInput, "--max-sessions must be at least 1")
			}
			pol, err := worker.LoadPolicy(policy)
			if err != nil {
				return err
			}
			tlsCfg, err := worker.ServerTLS(tlsCert, tlsKey, clientCA)
			if err != nil {
				return err
			}
			lock, err := buildinfo.LoadLock(fahis.DriversLock)
			if err != nil {
				return err
			}
			sdkRoot, _, _ := a.discoverAndroidSDKRoot() // empty when absent: the Opener reports it when needed
			var inventory func(ctx context.Context) ([]driver.Device, error)
			if adb, err := a.newADB(); err == nil {
				inventory = adb.Devices
			}
			srv, err := worker.New(worker.Config{
				Policy:      pol,
				MaxSessions: maxSessions,
				Opener:      fahistarget.Android{},
				Inventory:   inventory,
				Home:        a.loaded.Home,
				SDKRoot:     sdkRoot,
				Lock:        lock,
				Logger:      cmd.ErrOrStderr(),
			})
			if err != nil {
				return err
			}
			ln, err := net.Listen("tcp", listen)
			if err != nil {
				return errcode.Wrap(errcode.PrerequisiteMissing, "worker could not listen on "+listen, err)
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "fahis worker: listening on https://%s\n", ln.Addr())
			return srv.Serve(cmd.Context(), ln, tlsCfg)
		},
	}
	sf := serve.Flags()
	sf.StringVar(&listen, "listen", "127.0.0.1:7443", "mTLS listen address")
	sf.StringVar(&tlsCert, "tls-cert", "", "Server TLS certificate path")
	sf.StringVar(&tlsKey, "tls-key", "", "Server TLS private key path")
	sf.StringVar(&clientCA, "client-ca", "", "Client CA certificate path")
	sf.StringVar(&policy, "policy", "", "Worker policy file path")
	sf.IntVar(&maxSessions, "max-sessions", 1, "Maximum concurrent sessions")

	cmd.AddCommand(serve, a.newWorkerCheckCmd())
	return cmd
}
