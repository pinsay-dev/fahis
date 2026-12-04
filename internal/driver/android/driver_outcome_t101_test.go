package android

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// T101: an Android result says whether a mutation started and whether its effect is known
// (REVIEW-p2-mcp-fix2-gpt.md findings 1 and 2).

// newT101Driver is newWebFillDriver with the field's handler wrapped by wrap.
func newT101Driver(t *testing.T, f *webFieldFake, withIME bool, wrap func(next http.HandlerFunc) http.HandlerFunc) (*Driver, *UIA2, *imeFakeServer) {
	t.Helper()
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
	}
	uia2, _ := newDriverTestUIA2Server(t, wrap(f.handler))
	cfg := Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2}
	var srv *imeFakeServer
	if withIME {
		var ime *IME
		ime, _, srv = newConnectedTestIME(t)
		cfg.IME = ime
	}
	return New(cfg), uia2, srv
}

// textUnreadableAfterWrite fails every text read once the field has had a set_text or an IME commit.
func textUnreadableAfterWrite(f *webFieldFake, srv **imeFakeServer) func(next http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/element/el-web/text") {
				f.mu.Lock()
				written := f.setTexts > 0
				f.mu.Unlock()
				if !written && *srv != nil {
					written = len(imeCmds(*srv)) > 0
				}
				if written {
					http.Error(w, "boom", http.StatusInternalServerError)
					return
				}
			}
			next(w, r)
		}
	}
}

func wantErrOutcome(t *testing.T, err error, code errcode.Code, outcome errcode.Outcome) {
	t.Helper()
	e, ok := errcode.As(err)
	if !ok || e.Code != code || e.Outcome != outcome {
		t.Fatalf("err = %v (%+v), want %s/%s", err, e, code, outcome)
	}
}

func TestT101_AppendSetTextThenUnreadable_Unknown(t *testing.T) {
	shortFillWaits(t)
	for _, mode := range []string{"set_text", "auto"} {
		t.Run(mode, func(t *testing.T) {
			f := &webFieldFake{text: "ab", shown: "ab"}
			var srv *imeFakeServer
			d, _, s := newT101Driver(t, f, mode == "auto", textUnreadableAfterWrite(f, &srv))
			srv = s
			if srv != nil {
				imeWithEditorAfter(srv, f, func() bool { return true }, nil)
			}
			res, err := d.Execute(context.Background(), webFill("cd", mode, false))
			wantErrOutcome(t, err, errcode.InputVerificationUnavailable, errcode.Unknown)
			if res.Outcome != driver.OutcomeUnknown || res.Verification != driver.VerificationUnavailable {
				t.Errorf("res = %+v, want unknown/unavailable", res)
			}
			if f.setTexts != 1 || f.clears != 0 {
				t.Errorf("set_text=%d clears=%d, want exactly one set_text and no clear", f.setTexts, f.clears)
			}
			if srv != nil && len(imeCmds(srv)) != 0 {
				t.Errorf("IME commits = %d, want 0", len(imeCmds(srv)))
			}
			if f.text != "abcd" {
				t.Errorf("field = %q, want the one append", f.text)
			}
		})
	}
}

func TestT101_IMEFillThenUnreadable_Unknown(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{focused: true}
	var srv *imeFakeServer
	d, _, s := newT101Driver(t, f, true, textUnreadableAfterWrite(f, &srv))
	srv = s
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("abc", "ime", true))
	wantErrOutcome(t, err, errcode.InputVerificationUnavailable, errcode.Unknown)
	if res.Outcome != driver.OutcomeUnknown || res.Verification != driver.VerificationUnavailable || res.InputMode != "ime" {
		t.Errorf("res = %+v, want unknown/unavailable/ime", res)
	}
	if n := len(imeCmds(srv)); n != 1 {
		t.Errorf("IME commits = %d, want 1", n)
	}
}

// An observed mismatch stays a known failure (guard: the retry of a real mismatch is kept).
func TestT101_AppendSetTextObservedMismatch_Failed(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{text: "ab", shown: "ab", mangle: true}
	d, _, _ := newT101Driver(t, f, false, func(next http.HandlerFunc) http.HandlerFunc { return next })
	res, err := d.Execute(context.Background(), webFill("cd", "set_text", false))
	wantErrOutcome(t, err, errcode.InputVerificationUnavailable, errcode.Failed)
	if res.Outcome != driver.OutcomeFailed || res.Verification != driver.VerificationMismatch {
		t.Errorf("res = %+v, want failed/mismatch", res)
	}
	if f.setTexts != 1 {
		t.Errorf("set_text = %d, want 1", f.setTexts)
	}
}

func TestT101_IMEFocusReadFails_NotStarted(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{}
	d, _, srv := newT101Driver(t, f, true, func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/attribute/focused") {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			next(w, r)
		}
	})
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("abc", "ime", true))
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

func tapEl() driver.ResolvedAction {
	return driver.ResolvedAction{Kind: driver.KindTap, Handle: "el-web"}
}

func TestT101_ClickWithoutSession_NotStarted(t *testing.T) {
	f := &webFieldFake{}
	d, uia2, _ := newT101Driver(t, f, false, func(next http.HandlerFunc) http.HandlerFunc { return next })
	uia2.SessionID = ""
	res, err := d.Execute(context.Background(), tapEl())
	wantErrOutcome(t, err, errcode.SessionNotFound, errcode.NotStarted)
	if res.Outcome != "" {
		t.Errorf("res.Outcome = %q, want none (nothing sent)", res.Outcome)
	}
	if f.clicks != 0 {
		t.Errorf("clicks = %d, want 0", f.clicks)
	}
}

func TestT101_ClickAnsweredWithW3CError_Failed(t *testing.T) {
	f := &webFieldFake{}
	d, _, _ := newT101Driver(t, f, false, func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/element/el-web/click") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"value":{"error":"unknown error","message":"click refused","stacktrace":""}}`))
				return
			}
			next(w, r)
		}
	})
	res, err := d.Execute(context.Background(), tapEl())
	wantErrOutcome(t, err, errcode.DriverError, errcode.Failed)
	if res.Outcome != driver.OutcomeFailed {
		t.Errorf("res.Outcome = %q, want failed", res.Outcome)
	}
}
