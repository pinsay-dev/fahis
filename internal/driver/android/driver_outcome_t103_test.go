package android

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// T103: the Android result stays truthful on the auto-replace and explicit-IME paths T101 left
// (REVIEW-p2-mcp-fix3-gpt.md findings 1 and 2).

// An auto replace whose set_text was acknowledged but whose field cannot be read back never enters the
// Clear/IME fallback: the set_text may have taken effect, so the result is unknown (no retry) with one write.
func TestT103_AutoReplaceSetTextThenUnreadable_Unknown(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{text: "old", shown: "old"}
	var srv *imeFakeServer
	unreadable := textUnreadableAfterWrite(f, &srv)
	d, _, s := newT101Driver(t, f, true, func(next http.HandlerFunc) http.HandlerFunc {
		inner := unreadable(next)
		return func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/element/el-web/clear") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"value":{"error":"stale element reference","message":"gone","stacktrace":""}}`))
				return
			}
			inner(w, r)
		}
	})
	srv = s
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("new", "auto", true))
	wantErrOutcome(t, err, errcode.InputVerificationUnavailable, errcode.Unknown)
	if res.Outcome != driver.OutcomeUnknown || res.Verification != driver.VerificationUnavailable {
		t.Errorf("res = %+v, want unknown/unavailable", res)
	}
	if f.setTexts != 1 || f.clears != 0 || len(imeCmds(srv)) != 0 {
		t.Errorf("set_text=%d clears=%d IME commits=%d, want one set_text and nothing more", f.setTexts, f.clears, len(imeCmds(srv)))
	}
}

// failFocusedReadsAfter answers the first n reads of the focused attribute normally and fails every later one.
func failFocusedReadsAfter(n int) func(next http.HandlerFunc) http.HandlerFunc {
	var mu sync.Mutex
	reads := 0
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/attribute/focused") {
				mu.Lock()
				reads++
				fail := reads > n
				mu.Unlock()
				if fail {
					http.Error(w, "boom", http.StatusInternalServerError)
					return
				}
			}
			next(w, r)
		}
	}
}

func wantNotStartedNoMutation(t *testing.T, res driver.ActionResult, err error, f *webFieldFake, srv *imeFakeServer) {
	t.Helper()
	if e, ok := errcode.As(err); !ok || e.Outcome != errcode.NotStarted {
		t.Fatalf("err = %v, want outcome not_started", err)
	}
	if res.Outcome != "" {
		t.Errorf("res.Outcome = %q, want none (nothing started)", res.Outcome)
	}
	if n := len(imeCmds(srv)); n != 0 || f.setTexts != 0 || f.clears != 0 || f.clicks != 0 || f.tapped() {
		t.Errorf("commits=%d set_text=%d clears=%d clicks=%d tapped=%v, want no mutating request",
			n, f.setTexts, f.clears, f.clicks, f.tapped())
	}
}

// Explicit IME fill on a focused field: focusEditor's read succeeds, commitIME's pre-commit read fails.
func TestT103_IMEPreCommitFocusReadFails_NotStarted(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{focused: true}
	d, _, srv := newT101Driver(t, f, true, failFocusedReadsAfter(1))
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("abc", "ime", true))
	wantNotStartedNoMutation(t, res, err, f, srv)
}

// Explicit IME fill on a focused field whose IME connection is gone: Commit refuses before sending a byte.
func TestT103_IMEDisconnected_NotStarted(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{focused: true}
	d, _, srv := newT101Driver(t, f, true, func(next http.HandlerFunc) http.HandlerFunc { return next })
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	_ = d.cfg.IME.Close(context.Background())
	res, err := d.Execute(context.Background(), webFill("abc", "ime", true))
	wantNotStartedNoMutation(t, res, err, f, srv)
}

// T104 (REVIEW-p2-mcp-fix4-gpt.md finding 1): explicit IME fill on a focused field that reads unfocused at
// commitIME's pre-commit check: nothing was sent, so no outcome and not_started.
func TestT104_IMELosesFocusBeforeFirstCommit_NotStarted(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{focused: true, loseFocusAt: 2}
	d, _, srv := newT101Driver(t, f, true, func(next http.HandlerFunc) http.HandlerFunc { return next })
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("abc", "ime", true))
	if errcode.CodeOf(err) != errcode.PreconditionFailed {
		t.Fatalf("err = %v, want PRECONDITION_FAILED (lost input focus)", err)
	}
	wantNotStartedNoMutation(t, res, err, f, srv)
}

// After an earlier text write the same refusal stays a known failure: an auto replace whose set_text read back
// a mismatch, cleared to empty, then finds focus gone before the IME commit.
func TestT104_AutoReplaceLosesFocusAfterClear_Failed(t *testing.T) {
	shortFillWaits(t)
	// Read 1: before set_text (gap audit L1/L5); read 2: before the clear; from read 3 on focus is lost.
	f := &webFieldFake{text: "old", shown: "old", mangle: true, focused: true, loseFocusAt: 3}
	d, _, srv := newT101Driver(t, f, true, func(next http.HandlerFunc) http.HandlerFunc { return next })
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("new", "auto", true))
	if errcode.CodeOf(err) != errcode.PreconditionFailed {
		t.Fatalf("err = %v, want PRECONDITION_FAILED (lost input focus)", err)
	}
	if res.Outcome != driver.OutcomeFailed {
		t.Errorf("res.Outcome = %q, want failed (text was already written)", res.Outcome)
	}
	if f.setTexts != 1 || f.clears != 1 || len(imeCmds(srv)) != 0 {
		t.Errorf("set_text=%d clears=%d commits=%d, want 1/1/0", f.setTexts, f.clears, len(imeCmds(srv)))
	}
}
