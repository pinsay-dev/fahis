package session

import (
	"context"

	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// consoleDriver is a driver that can read the browser's console log (webtv.Driver).
type consoleDriver interface {
	ReadConsole(ctx context.Context) (webtv.ConsoleLog, error)
}

// CanReadConsole reports whether the session's driver can read the browser's console log.
func (s *Session) CanReadConsole() bool {
	if s == nil {
		return false
	}
	_, ok := s.Driver.(consoleDriver)
	return ok
}

// ReadConsole reads what the browser kept of the page's console. Reading is not an action: the snapshots stay valid.
func (s *Session) ReadConsole(ctx context.Context) (webtv.ConsoleLog, error) {
	if err := s.acquire(ctx); err != nil {
		return webtv.ConsoleLog{}, err
	}
	defer s.release()

	if s.Closed() {
		return webtv.ConsoleLog{}, errcode.New(errcode.SessionNotFound, "session is closed")
	}
	s.pauseIdle()
	defer s.renewIdle()

	cd, ok := s.Driver.(consoleDriver)
	if !ok {
		return webtv.ConsoleLog{}, errcode.New(errcode.UnsupportedCapability, "this target cannot read the console of the page")
	}
	log, err := cd.ReadConsole(ctx)
	return log, err
}
