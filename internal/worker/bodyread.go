package worker

import (
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// bodyReadBudget bounds the read of a JSON request body (T70i). The server sets no ReadTimeout (it would bound
// uploads incorrectly), so each body read gets its own connection read deadline. A var so tests can lower it.
var bodyReadBudget = 30 * time.Second

// uploadMinRate is the slowest upload rate the worker waits for: an upload of n bytes gets
// bodyReadBudget + n/uploadMinRate seconds.
const uploadMinRate = 1 << 20

// uploadReadBudget is the body-read deadline of an upload of n bytes; n is already bounded by maxArtifactBytes.
func uploadReadBudget(n int64) time.Duration {
	return bodyReadBudget + time.Duration(n)*time.Second/uploadMinRate
}

// setBodyDeadline sets the connection's read deadline budget from now and returns the function to call when the
// read ends: after a complete read it clears the deadline, so the operation that follows keeps only its own budget;
// after a failed read it leaves the deadline, because net/http drains an unread body before closing and that drain
// must not block.
func setBodyDeadline(w http.ResponseWriter, budget time.Duration) func(err error) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(budget))
	return func(err error) {
		if err == nil {
			_ = rc.SetReadDeadline(time.Time{})
		}
	}
}

// announcesBody reports whether r carries a body: a positive Content-Length or a chunked transfer.
func announcesBody(r *http.Request) bool {
	return r.ContentLength > 0 || len(r.TransferEncoding) > 0
}

// boundBody runs first for every request, before any check that may refuse it (T70n): net/http drains an unread
// body before it completes a response, so every request starts under a connection read deadline of bodyReadBudget.
// A request without a body has nothing to drain, so its deadline is cleared at once and a long operation keeps only
// its own budget; a body-carrying request keeps it until readBody or handleUpload sets and clears its own. Only POST
// and PUT routes take a body: any other method that announces one is answered 400 with the connection closed.
// It reports whether the request may go on; otherwise it has written the answer.
func (s *Server) boundBody(w http.ResponseWriter, r *http.Request) bool {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(bodyReadBudget))
	if !announcesBody(r) {
		_ = rc.SetReadDeadline(time.Time{})
		return true
	}
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		return true
	}
	w.Header().Set("Connection", "close")
	s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "a "+r.Method+" request takes no body")
	return false
}

// isReadTimeout reports whether err is a body read that hit its read deadline.
func isReadTimeout(err error) bool {
	return errors.Is(err, os.ErrDeadlineExceeded)
}

// failBodyTimeout answers a stalled body: 408 with the worker envelope, and the connection is closed.
func (s *Server) failBodyTimeout(w http.ResponseWriter, budget time.Duration) {
	w.Header().Set("Connection", "close")
	s.write(w, http.StatusRequestTimeout, failEnv(errcode.ActionTimeout,
		"the request body was not received within "+budget.Round(time.Millisecond).String(), errcode.NotStarted))
}
