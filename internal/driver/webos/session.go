package webos

import (
	"context"
	"sync"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Session is a connected web TV driver plus the inspector tunnel it needs.
type Session struct {
	Driver *webtv.Driver

	inspector *Inspector
	client    *webtv.Client
	once      sync.Once
	err       error
}

// loopbackTunnelQualified reports whether the ares-inspect version binds its forwarded inspector port to
// loopback only (SPEC §17.4). No version is qualified yet: 3.2.6 listens on every network interface.
func loopbackTunnelQualified(cliVersion string) bool { return false }

// Connect refuses to start anything while the vendor inspector forward is not loopback-bound (SPEC §17.4).
func Connect(ctx context.Context, c CLI, device string, id driver.AppID) (*Session, error) {
	if !loopbackTunnelQualified(ExpectedCLIVersion) {
		return nil, errcode.New(errcode.PolicyDenied, "ares-inspect "+ExpectedCLIVersion+" forwards the inspector on all network interfaces; webOS automation waits for a loopback-bound transport")
	}
	return connect(ctx, c, device, id)
}

// connect starts the inspector tunnel for the app and attaches the CDP driver to that app's page, the one
// the inspector named when it named one. On any failure the inspector process is stopped.
func connect(ctx context.Context, c CLI, device string, id driver.AppID) (*Session, error) {
	in, err := c.startInspector(ctx, device, id)
	if err != nil {
		return nil, err
	}
	s := &Session{inspector: in}
	fail := func(err error) (*Session, error) {
		if s.client != nil {
			_ = s.client.Close()
		}
		in.Stop()
		return nil, err
	}
	targets, err := webtv.PageTargets(ctx, in.BaseURL)
	if err != nil {
		return fail(err)
	}
	page, err := webtv.SelectAppPage(targets, string(id))
	if err != nil {
		return fail(err)
	}
	if in.TargetID != "" && page.ID != in.TargetID {
		return fail(errcode.New(errcode.DriverError, "the app page is not the target the inspector selected"))
	}
	if s.client, err = webtv.Dial(ctx, page.WebSocketDebuggerURL); err != nil {
		return fail(err)
	}
	if s.Driver, err = webtv.New(ctx, s.client, webtv.Options{Platform: driver.WebOS, AppID: string(id), Back: webtv.WebOSBack}); err != nil {
		return fail(err)
	}
	return s, nil
}

// Close closes the driver, then stops the inspector. It is idempotent and returns the first result each time.
func (s *Session) Close(ctx context.Context) error {
	s.once.Do(func() {
		derr := s.Driver.Close(ctx)
		s.inspector.Stop()
		s.err = derr
	})
	return s.err
}
