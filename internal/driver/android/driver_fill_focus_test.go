package android

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// T23b: a fill acts only on a proven focused editable subject, and an append is verified against the field's
// earlier content (REVIEW-p1-integrate-gpt.md findings 1 and 2).

const t23bSecret = "s3cr3t-T23b"

// otherEditorIME makes the fake IME behave as if another editor (not the target) holds an input connection:
// every commit is accepted and lands in other.
func otherEditorIME(srv *imeFakeServer, other *webFieldFake) {
	imeWithEditorAfter(srv, other, func() bool { return true }, nil)
}

func noSecretDelivered(t *testing.T, srv *imeFakeServer, fields ...*webFieldFake) {
	t.Helper()
	for _, c := range imeCmds(srv) {
		if c.Text == t23bSecret {
			t.Errorf("the secret reached the IME: %+v", c)
		}
	}
	for _, f := range fields {
		if f.text == t23bSecret {
			t.Errorf("the secret reached a field")
		}
	}
}

func TestFill_NonEditableTarget_RefusedBeforeAnyMutation(t *testing.T) {
	shortFillWaits(t)
	for _, class := range []string{"android.widget.TextView", "android.widget.Button", ""} {
		for _, mode := range []string{"auto", "set_text", "ime"} {
			for _, secret := range []bool{false, true} {
				f := &webFieldFake{class: class}
				if class == "" {
					f.class = "android.view.View"
				}
				other := &webFieldFake{focused: true}
				d, srv := newWebFillDriver(t, f, true)
				otherEditorIME(srv, other)
				a := webFill(t23bSecret, mode, true)
				a.Secret = secret
				res, err := d.Execute(context.Background(), a)
				e, ok := errcode.As(err)
				if !ok || e.Code != errcode.PreconditionFailed || e.Outcome != errcode.NotStarted {
					t.Errorf("%s/%s/secret=%v: err = %v, want PRECONDITION_FAILED/not_started", f.class, mode, secret, err)
				}
				if res.Outcome == driver.OutcomeConfirmed {
					t.Errorf("%s/%s/secret=%v: res = %+v, want no success", f.class, mode, secret, res)
				}
				if n := len(imeCmds(srv)); n != 0 || f.setTexts != 0 || f.clears != 0 || f.clicks != 0 || f.tapped() {
					t.Errorf("%s/%s/secret=%v: commits=%d set_text=%d clears=%d clicks=%d tapped=%v, want no mutation",
						f.class, mode, secret, n, f.setTexts, f.clears, f.clicks, f.tapped())
				}
				noSecretDelivered(t, srv, f, other)
			}
		}
	}
}

func TestFill_UnreadableClass_Refused(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{}
	d, srv := newWebFillDriver(t, f, true)
	// The fake 404s the class attribute when its path is altered: use a handle the fake does not know.
	a := webFill("abc", "ime", true)
	a.Handle = "el-unknown"
	_, err := d.Execute(context.Background(), a)
	if errcode.CodeOf(err) != errcode.PreconditionFailed || len(imeCmds(srv)) != 0 {
		t.Errorf("err = %v commits=%d, want PRECONDITION_FAILED and no commit", err, len(imeCmds(srv)))
	}
}

func TestFillIME_TargetNeverFocused_NothingCommitted(t *testing.T) {
	shortFillWaits(t)
	for _, mode := range []string{"ime", "auto"} {
		for _, secret := range []bool{false, true} {
			f := &webFieldFake{focusOn: "never", mangle: mode == "auto"}
			other := &webFieldFake{focused: true}
			d, srv := newWebFillDriver(t, f, true)
			otherEditorIME(srv, other) // another editor accepts every commit
			a := webFill(t23bSecret, mode, true)
			a.Secret = secret
			res, err := d.Execute(context.Background(), a)
			// Gap audit L5: a protected auto fill no longer sends set_text to a field that never took focus.
			if errcode.CodeOf(err) != errcode.PreconditionFailed || res.Outcome == driver.OutcomeConfirmed {
				t.Errorf("%s/secret=%v: res=%+v err = %v, want PRECONDITION_FAILED", mode, secret, res, err)
			}
			if f.setTexts != 0 {
				t.Errorf("%s/secret=%v: %d set_text calls on a field that never took focus, want 0", mode, secret, f.setTexts)
			}
			if n := len(imeCmds(srv)); n != 0 {
				t.Errorf("%s/secret=%v: %d IME commits, want 0", mode, secret, n)
			}
			if mode == "ime" && (f.clicks != 1 || len(f.taps) != 1) {
				t.Errorf("ime/secret=%v: clicks=%d taps=%d, want one click and one tap", secret, f.clicks, len(f.taps))
			}
			noSecretDelivered(t, srv, other)
		}
	}
}

func TestFillIME_FocusOnlyAfterTap_OneCommit(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{focusOn: "tap", lagReads: 2}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("مرحبا", "ime", true))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if !res.UsedCoordinates || res.Verification != driver.VerificationVerified {
		t.Errorf("res = %+v, want verified with coordinates", res)
	}
	if f.clicks != 1 || len(f.taps) != 1 || len(imeCmds(srv)) != 1 {
		t.Errorf("clicks=%d taps=%d commits=%d, want 1, 1, 1", f.clicks, len(f.taps), len(imeCmds(srv)))
	}
}

func TestFillIME_AlreadyFocused_NoClick(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{focused: true}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	if _, err := d.Execute(context.Background(), webFill("abc", "ime", true)); err != nil {
		t.Fatalf("fill: %v", err)
	}
	if f.clicks != 0 || f.tapped() {
		t.Errorf("clicks=%d tapped=%v, want neither on a focused field", f.clicks, f.tapped())
	}
}

func TestFillIME_LosesFocusBetweenRetries_Stops(t *testing.T) {
	shortFillWaits(t)
	// Focus is proven (read 1) and re-checked (read 2), the first commit gets no_editor, the tap keeps focus
	// (read 3, in the wait), the re-check before the second attempt (read 4) finds focus gone.
	f := &webFieldFake{focused: true, loseFocusAt: 4}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return false }, nil)
	_, err := d.Execute(context.Background(), webFill("abc", "ime", true))
	if errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), "lost input focus") {
		t.Fatalf("err = %v, want PRECONDITION_FAILED (lost input focus)", err)
	}
	if n := len(imeCmds(srv)); n != 1 {
		t.Errorf("IME commits = %d, want 1 (no attempt after focus was lost)", n)
	}
}

func TestFillAppend_AllModesKeepContent(t *testing.T) {
	shortFillWaits(t)
	for _, mode := range []string{"set_text", "ime", "auto"} {
		f := &webFieldFake{}
		f.text, f.shown = "old-", "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return true }, nil)
		res, err := d.Execute(context.Background(), webFill("new", mode, false))
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if res.Verification != driver.VerificationVerified || f.text != "old-new" || f.clears != 0 {
			t.Errorf("%s: res=%+v text=%q clears=%d, want verified old-new without a clear", mode, res, f.text, f.clears)
		}
		if mode == "auto" && (res.InputMode != "set_text" || len(imeCmds(srv)) != 0) {
			t.Errorf("auto: res=%+v commits=%d, want verified by set_text alone", res, len(imeCmds(srv)))
		}
		for _, r := range f.setTextReplace {
			if !r {
				t.Errorf("%s: set_text sent replace:false (UIA2 would replace the content anyway)", mode)
			}
		}
	}
}

func TestFillAppend_ShowingHintCountsAsEmpty(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{showingHint: true}
	f.text, f.shown = "Your name", "Your name"
	f.setTextApply = func(_, text string, _ bool) string { return text } // UIA2 drops the hint
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("Ann", "set_text", false))
	if err != nil || res.Verification != driver.VerificationVerified {
		t.Fatalf("res=%+v err=%v, want verified Ann", res, err)
	}
}

func TestFillAppend_UnreadablePre_NothingChanged(t *testing.T) {
	shortFillWaits(t)
	d, _ := newWebFillDriver(t, &webFieldFake{}, false)
	// The fake knows el-web only; make reads fail by pointing the handle at a node whose class reads but text
	// does not: wrap the handler.
	f := &webFieldFake{}
	f.text = "old-"
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/text") {
			http.NotFound(w, r)
			return
		}
		f.handler(w, r)
	})
	d.cfg.UIA2 = uia2
	_, err := d.Execute(context.Background(), webFill("new", "set_text", false))
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.InputVerificationUnavailable || e.Outcome != errcode.NotStarted {
		t.Fatalf("err = %v, want INPUT_VERIFICATION_UNAVAILABLE/not_started", err)
	}
	if f.setTexts != 0 || f.text != "old-" {
		t.Errorf("set_text=%d text=%q, want nothing changed", f.setTexts, f.text)
	}
}

func TestFillAppend_Mismatches(t *testing.T) {
	shortFillWaits(t)

	t.Run("set_text mangles", func(t *testing.T) {
		f := &webFieldFake{mangle: true}
		f.text, f.shown = "old-", "old-"
		d, _ := newWebFillDriver(t, f, true)
		res, err := d.Execute(context.Background(), webFill("new", "set_text", false))
		if errcode.CodeOf(err) != errcode.InputVerificationUnavailable || res.Verification != driver.VerificationMismatch {
			t.Errorf("res=%+v err=%v, want mismatch", res, err)
		}
	})

	t.Run("auto, field changed", func(t *testing.T) {
		f := &webFieldFake{mangle: true}
		f.text, f.shown = "old-", "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return true }, nil)
		res, err := d.Execute(context.Background(), webFill("new", "auto", false))
		if errcode.CodeOf(err) != errcode.InputVerificationUnavailable || res.Outcome != driver.OutcomeFailed {
			t.Errorf("res=%+v err=%v, want INPUT_VERIFICATION_UNAVAILABLE failed", res, err)
		}
		if f.clears != 0 || len(imeCmds(srv)) != 0 {
			t.Errorf("clears=%d commits=%d, want 0 and 0", f.clears, len(imeCmds(srv)))
		}
	})

	t.Run("auto, set_text ignored, cursor at end", func(t *testing.T) {
		f := &webFieldFake{setTextNoop: true}
		f.text, f.shown = "old-", "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return true }, nil)
		res, err := d.Execute(context.Background(), webFill("new", "auto", false))
		if err != nil || res.InputMode != "ime" || res.Verification != driver.VerificationVerified {
			t.Fatalf("res=%+v err=%v, want verified by the IME", res, err)
		}
		cmds := imeCmds(srv)
		if f.text != "old-new" || f.clears != 0 || len(cmds) != 1 || cmds[0].Replace || cmds[0].Text != "new" {
			t.Errorf("text=%q clears=%d commits=%+v, want old-new, no clear, one insert of new", f.text, f.clears, cmds)
		}
	})

	t.Run("auto, set_text ignored, cursor not at end", func(t *testing.T) {
		f := &webFieldFake{setTextNoop: true, selection: &[2]int{1, 1}}
		f.text, f.shown = "old-", "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return true }, nil)
		_, err := d.Execute(context.Background(), webFill("new", "auto", false))
		if errcode.CodeOf(err) != errcode.InputVerificationUnavailable {
			t.Errorf("err = %v, want INPUT_VERIFICATION_UNAVAILABLE", err)
		}
		if f.text != "old-" || f.clears != 0 || len(imeCmds(srv)) != 0 {
			t.Errorf("text=%q clears=%d commits=%d, want old- kept, no clear, no commit", f.text, f.clears, len(imeCmds(srv)))
		}
	})

	t.Run("auto, set_text ignored, no selection evidence", func(t *testing.T) {
		f := &webFieldFake{setTextNoop: true, noSelection: true}
		f.text, f.shown = "old-", "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return true }, nil)
		_, err := d.Execute(context.Background(), webFill("new", "auto", false))
		if errcode.CodeOf(err) != errcode.InputVerificationUnavailable || f.text != "old-" || len(imeCmds(srv)) != 0 {
			t.Errorf("err=%v text=%q commits=%d, want refusal with old- kept", err, f.text, len(imeCmds(srv)))
		}
	})
}

func TestFillIMEAppend_Selection(t *testing.T) {
	shortFillWaits(t)

	t.Run("cursor in the middle", func(t *testing.T) {
		f := &webFieldFake{focused: true, selection: &[2]int{2, 2}}
		f.text, f.shown = "مرحبا", "مرحبا"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return true }, nil)
		res, err := d.Execute(context.Background(), webFill("X", "ime", false))
		if err != nil || res.Verification != driver.VerificationVerified || f.text != "مرXحبا" {
			t.Errorf("res=%+v err=%v text=%q, want verified مرXحبا", res, err, f.text)
		}
	})

	t.Run("selection replaced", func(t *testing.T) {
		f := &webFieldFake{focused: true, selection: &[2]int{0, 3}}
		f.text, f.shown = "old-", "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return true }, nil)
		res, err := d.Execute(context.Background(), webFill("new", "ime", false))
		if err != nil || res.Verification != driver.VerificationVerified || f.text != "new-" {
			t.Errorf("res=%+v err=%v text=%q, want verified new-", res, err, f.text)
		}
	})

	t.Run("no selection evidence, inserted once", func(t *testing.T) {
		f := &webFieldFake{focused: true, noSelection: true}
		f.text, f.shown = "old-", "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return true }, nil)
		res, err := d.Execute(context.Background(), webFill("new", "ime", false))
		if err != nil || res.Verification != driver.VerificationVerified || f.text != "old-new" {
			t.Errorf("res=%+v err=%v text=%q, want verified old-new", res, err, f.text)
		}
	})

	t.Run("no selection evidence, content lost", func(t *testing.T) {
		f := &webFieldFake{focused: true, noSelection: true}
		f.text, f.shown = "old-", "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return true }, nil)
		srv.behave = func(c imeCommand) (*imeResponse, bool) {
			f.mu.Lock()
			f.edit(c.Text) // the editor dropped what it held
			f.mu.Unlock()
			return &imeResponse{ID: c.ID, Status: imeStatusOK, CodePoints: len([]rune(c.Text))}, false
		}
		res, err := d.Execute(context.Background(), webFill("new", "ime", false))
		if errcode.CodeOf(err) != errcode.InputVerificationUnavailable || res.Verification != driver.VerificationMismatch {
			t.Errorf("res=%+v err=%v, want mismatch", res, err)
		}
	})
}

func TestInsertedOnceAndSplice(t *testing.T) {
	for _, tc := range []struct {
		pre, text, got string
		want           bool
	}{
		{"old-", "new", "old-new", true},
		{"old-", "new", "newold-", true},
		{"old-", "new", "olnewd-", true},
		{"old-", "new", "new", false},
		{"old-", "new", "old-newnew", false},
		{"", "abc", "abc", true},
		{"مر", "X", "مXر", true},
	} {
		if got := insertedOnce(tc.pre, tc.text, tc.got); got != tc.want {
			t.Errorf("insertedOnce(%q,%q,%q) = %v, want %v", tc.pre, tc.text, tc.got, got, tc.want)
		}
	}
	if s, ok := spliceUTF16("a😀b", 2, 2, "X"); ok {
		t.Errorf("splice inside a surrogate pair = %q, want refused", s)
	}
	if s, ok := spliceUTF16("a😀b", 3, 3, "X"); !ok || s != "a😀Xb" {
		t.Errorf("splice after the pair = %q %v, want a😀Xb", s, ok)
	}
	if _, ok := spliceUTF16("ab", 1, 5, "X"); ok {
		t.Error("out-of-range splice accepted")
	}
}

func TestFillAppend_HintFallbackWhenShowingHintUnreadable(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{noShowingHint: true, hint: "Your name"}
	f.text, f.shown = "Your name", "Your name" // Android reports an empty field's hint as its text
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("Ann", "set_text", false))
	if err != nil || res.Verification != driver.VerificationVerified || f.text != "Ann" {
		t.Fatalf("res=%+v err=%v text=%q, want verified Ann", res, err, f.text)
	}

	g := &webFieldFake{noShowingHint: true, hint: "Your name"}
	g.text, g.shown = "old-", "old-"
	d, _ = newWebFillDriver(t, g, false)
	res, err = d.Execute(context.Background(), webFill("new", "set_text", false))
	if err != nil || res.Verification != driver.VerificationVerified || g.text != "old-new" {
		t.Fatalf("res=%+v err=%v text=%q, want verified old-new", res, err, g.text)
	}
}

func TestFillAppend_ProtectedField(t *testing.T) {
	shortFillWaits(t)

	t.Run("set_text refused", func(t *testing.T) {
		f := &webFieldFake{}
		f.text = "old-"
		d, srv := newWebFillDriver(t, f, true)
		a := webFill(t23bSecret, "set_text", false)
		a.Secret = true
		_, err := d.Execute(context.Background(), a)
		e, ok := errcode.As(err)
		if !ok || e.Code != errcode.UnsupportedCapability || e.Outcome != errcode.NotStarted {
			t.Fatalf("err = %v, want UNSUPPORTED_CAPABILITY/not_started", err)
		}
		if f.setTexts != 0 || len(imeCmds(srv)) != 0 || f.text != "old-" {
			t.Errorf("set_text=%d commits=%d text=%q, want nothing changed", f.setTexts, len(imeCmds(srv)), f.text)
		}
	})

	t.Run("auto goes through the IME and keeps the content", func(t *testing.T) {
		f := &webFieldFake{focused: true}
		f.text = "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return true }, nil)
		a := webFill(t23bSecret, "auto", false)
		a.Secret = true
		res, err := d.Execute(context.Background(), a)
		if err != nil || res.InputMode != "ime" || res.Verification != driver.VerificationUnavailable {
			t.Fatalf("res=%+v err=%v, want ime with unavailable verification", res, err)
		}
		if f.setTexts != 0 || f.text != "old-"+t23bSecret {
			t.Errorf("set_text=%d, content kept=%v, want no set_text and the content kept", f.setTexts, f.text == "old-"+t23bSecret)
		}
	})

	t.Run("auto without the IME refused", func(t *testing.T) {
		f := &webFieldFake{}
		f.text = "old-"
		d, _ := newWebFillDriver(t, f, false)
		a := webFill(t23bSecret, "auto", false)
		a.Secret = true
		if _, err := d.Execute(context.Background(), a); errcode.CodeOf(err) != errcode.UnsupportedCapability || f.setTexts != 0 {
			t.Errorf("err=%v set_text=%d, want UNSUPPORTED_CAPABILITY and no set_text", err, f.setTexts)
		}
	})
}

// Integrate fix pass, new finding 2: the centre tap commitIME makes after a first no_editor can move the cursor
// of a non-empty field. The auto append fallback then refuses with nothing committed; an explicit IME append
// verifies against the splice at the cursor the tap left.
func TestFillAppend_TapAfterNoEditorMovesCursor(t *testing.T) {
	shortFillWaits(t)

	t.Run("auto fallback refuses", func(t *testing.T) {
		f := &webFieldFake{focused: true, setTextNoop: true, tapSelection: &[2]int{1, 1}}
		f.text, f.shown = "old-", "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return f.tapped() }, nil)
		_, err := d.Execute(context.Background(), webFill("new", "auto", false))
		if errcode.CodeOf(err) != errcode.InputVerificationUnavailable || !strings.Contains(err.Error(), "cursor left") {
			t.Fatalf("err = %v, want INPUT_VERIFICATION_UNAVAILABLE (cursor left the end)", err)
		}
		if !f.tapped() || f.text != "old-" || f.clears != 0 {
			t.Errorf("tapped=%v text=%q clears=%d, want the tap, old- kept, no clear", f.tapped(), f.text, f.clears)
		}
		for _, c := range imeCmds(srv) {
			if c.Text == "new" && f.text != "old-" {
				t.Errorf("text committed after the cursor moved: %+v", c)
			}
		}
	})

	t.Run("explicit IME append re-derives the splice", func(t *testing.T) {
		f := &webFieldFake{focused: true, tapSelection: &[2]int{1, 1}}
		f.text, f.shown = "old-", "old-"
		d, srv := newWebFillDriver(t, f, true)
		imeWithEditorAfter(srv, f, func() bool { return f.tapped() }, nil)
		res, err := d.Execute(context.Background(), webFill("X", "ime", false))
		if err != nil || res.Verification != driver.VerificationVerified || f.text != "oXld-" {
			t.Errorf("res=%+v err=%v text=%q, want verified oXld- (inserted where the tap left the cursor)", res, err, f.text)
		}
	})
}
