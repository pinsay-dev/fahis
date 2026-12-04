package tizen

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
)

// Session is a connected web TV driver plus the port forward it needs.
type Session struct {
	Driver *webtv.Driver

	cli    CLI
	serial string
	local  int
	client *webtv.Client
	once   sync.Once
	err    error
}

// cleanupTimeout is the separate budget of every forward removal; it survives cancellation of the caller.
var cleanupTimeout = 10 * time.Second

func removeForward(ctx context.Context, c CLI, serial string, local int) error {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	return c.RemoveForward(cctx, serial, local)
}

// Connect debug-launches the app, forwards its debug port to localPort and attaches the CDP driver to the
// one page of the app (its package id is a path segment of the page URL). The forward is owned from the moment
// it is requested: on any failure after that, even one from Forward itself, it is removed.
func Connect(ctx context.Context, c CLI, serial string, id driver.AppID, localPort int) (*Session, error) {
	if err := checkPort(localPort, "local"); err != nil {
		return nil, err
	}
	pkg, err := packageOf(id)
	if err != nil {
		return nil, err
	}
	remote, err := c.DebugLaunch(ctx, serial, id)
	if err != nil {
		return nil, err
	}
	s := &Session{cli: c, serial: serial, local: localPort}
	fail := func(err error) (*Session, error) {
		if s.client != nil {
			_ = s.client.Close()
		}
		if rerr := removeForward(ctx, c, serial, localPort); rerr != nil {
			err = errors.Join(err, rerr)
		}
		return nil, err
	}
	if err := c.Forward(ctx, serial, localPort, remote); err != nil {
		return fail(err)
	}
	base := "http://127.0.0.1:" + strconv.Itoa(localPort)
	targets, err := webtv.PageTargets(ctx, base)
	if err != nil {
		return fail(err)
	}
	target, err := webtv.SelectAppPage(targets, pkg)
	if err != nil {
		return fail(err)
	}
	if s.client, err = webtv.Dial(ctx, target.WebSocketDebuggerURL); err != nil {
		return fail(err)
	}
	if s.Driver, err = webtv.New(ctx, s.client, webtv.Options{Platform: driver.Tizen, AppID: string(id), Back: webtv.TizenBack}); err != nil {
		return fail(err)
	}
	return s, nil
}

// Close closes the driver and removes the forward. It is idempotent and returns the first result each time.
func (s *Session) Close(ctx context.Context) error {
	s.once.Do(func() {
		derr := s.Driver.Close(ctx)
		rerr := removeForward(ctx, s.cli, s.serial, s.local)
		s.err = errors.Join(derr, rerr)
	})
	return s.err
}
