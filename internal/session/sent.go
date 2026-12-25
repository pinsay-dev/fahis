package session

import (
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// Sent is one key command or text entry the session gave to the driver. It never holds the text.
type Sent struct {
	Op        string // press_dpad, press_key, fill or erase_text
	Key       string // of a key command
	Repeat    int
	At        time.Time     // when the driver sent it
	Took      time.Duration // until the driver answered
	Confirmed bool          // the browser or device answered without an error; not that the app got the key
}

// OnSent makes the session call fn after every key command and text entry; nil ends it. fn runs during the action.
func (s *Session) OnSent(fn func(Sent)) {
	s.stateMu.Lock()
	s.sentFn = fn
	s.stateMu.Unlock()
}

// noteSent calls the registered OnSent callback (if any) without holding stateMu.
func (s *Session) noteSent(sent Sent) {
	s.stateMu.Lock()
	fn := s.sentFn
	s.stateMu.Unlock()
	if fn != nil {
		fn(sent)
	}
}

// isSentOp reports whether op is a key command or text entry whose dispatch OnSent records.
func isSentOp(op string) bool {
	switch op {
	case action.OpPressDPad, action.OpPressKey, action.OpFill, action.OpEraseText:
		return true
	}
	return false
}

// sentTiming is when the driver sent the command and how long the answer took. The time is the driver's own
// DispatchedAt, because a driver may ask the device something first (Android asks which window is in front). A time
// outside the call, or none, gives start.
func sentTiming(start, end time.Time, res driver.ActionResult) (time.Time, time.Duration) {
	at := start
	if d := res.DispatchedAt; !d.IsZero() && !d.Before(start) && !d.After(end) {
		at = d
	}
	return at, end.Sub(at)
}
