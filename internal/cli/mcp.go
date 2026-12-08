package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/mcp"
	fahistarget "github.com/pinsay-dev/fahis/internal/target"
)

func (a *app) newMCPCmd() *cobra.Command {
	var (
		transport      string
		listen         string
		tokenFile      string
		tlsCert        string
		tlsKey         string
		allowedOrigins []string
		target         string
		readOnly       bool
	)
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Start the Fahis MCP server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			switch transport {
			case "stdio":
				if a.jsonOut {
					a.suppressJSONError = true
					return errcode.New(errcode.InvalidInput, i18n.T(a.lang, "cli.json_rejected_for_stdio_mcp"))
				}
			case "http":
			default:
				return errcode.New(errcode.InvalidInput, "invalid --transport (supported: stdio, http)")
			}
			if target != "" {
				if _, ok := a.loaded.Config.Targets[target]; !ok {
					return errcode.New(errcode.InvalidInput, "--target "+target+" is not a configured target")
				}
			}
			lock, err := buildinfo.LoadLock(fahis.DriversLock)
			if err != nil {
				return err
			}
			sdkRoot, _, _ := a.discoverAndroidSDKRoot() // empty when absent: the Opener reports it when needed
			srv, err := mcp.New(mcp.Config{
				Config: a.loaded.Config,
				Reload: func() (config.Config, error) {
					l, err := config.Load(config.Options{
						ExplicitPath: a.configPath,
						Env:          a.deps.getenv,
						Flags:        config.Overrides{Language: a.langFlag},
					})
					return l.Config, err
				},
				Opener:      fahistarget.Routed{Local: fahistarget.ByPlatform{Android: fahistarget.Android{}, Apple: fahistarget.Apple{}}, Cloud: &fahistarget.TestingBot{Getenv: a.deps.getenv}, RemoteRefusal: "MCP sessions on worker targets are not available in this version: run fahis mcp on the worker host"},
				Home:        a.loaded.Home,
				SDKRoot:     sdkRoot,
				Lock:        lock,
				Docs:        fahis.Docs,
				ReadOnly:    readOnly,
				ProjectRoot: projectRootOf(a),
				Logger:      cmd.ErrOrStderr(),
				Target:      target,
				HTTP: mcp.HTTPConfig{
					Listen:         listen,
					TokenFile:      tokenFile,
					TLSCert:        tlsCert,
					TLSKey:         tlsKey,
					AllowedOrigins: allowedOrigins,
				},
			})
			if err != nil {
				return err
			}
			// After the server stops serving (it closes its sessions first), stop the WDAs kept between them.
			defer shutdownApple(cmd.ErrOrStderr())
			if transport == "http" {
				return serveMCPHTTP(cmd.Context(), srv, listen, tlsCert, tlsKey)
			}
			err = srv.ServeStdio(cmd.Context(), cmd.InOrStdin(), a.stdout)
			if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
				return nil
			}
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&transport, "transport", "stdio", "MCP transport: stdio or http")
	f.StringVar(&listen, "listen", mcp.DefaultListen, "HTTP listen address")
	f.StringVar(&tokenFile, "token-file", "", "Bearer token file for HTTP transport")
	f.StringVar(&tlsCert, "tls-cert", "", "TLS certificate path")
	f.StringVar(&tlsKey, "tls-key", "", "TLS private key path")
	f.StringArrayVar(&allowedOrigins, "allowed-origin", nil, "Allowed Origin header for HTTP transport (repeatable)")
	f.StringVar(&target, "target", "", "Only allow this target name in start_session")
	f.BoolVar(&readOnly, "read-only", false, "Observation only: no UI mutations or exports")
	return cmd
}

func serveMCPHTTP(ctx context.Context, srv *mcp.Server, listen, certFile, keyFile string) error {
	handler, err := srv.HTTPHandler()
	if err != nil {
		return err
	}
	hs := &http.Server{Addr: listen, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() {
		if certFile != "" {
			errc <- hs.ListenAndServeTLS(certFile, keyFile)
		} else {
			errc <- hs.ListenAndServe()
		}
	}()
	select {
	case err := <-errc:
		srv.Close()
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdown)
		srv.Close()
		return nil
	}
}
