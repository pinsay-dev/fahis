package android

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// longReadBack is shortFillWaits with a read-back window far longer than the test needs, for tests that must pass: their read-back ends
// as soon as the text matches, so the counts they check depend on the fake's reads, not on how fast the machine runs (PR #35).
func longReadBack(t *testing.T) {
	t.Helper()
	shortFillWaits(t)
	fillReadBackWait = 10 * time.Second
}

// settleClock is longReadBack with readSettled on a clock of its own: every look at it is 10 ms later, and advance adds to it. The settle
// time then depends on the number of reads, not on how fast the machine runs.
func settleClock(t *testing.T) (advance func(time.Duration)) {
	t.Helper()
	longReadBack(t)
	fillSettleWait = time.Second
	var at atomic.Int64
	base := time.Now()
	settleNow = func() time.Time { return base.Add(time.Duration(at.Add(int64(10 * time.Millisecond)))) }
	t.Cleanup(func() { settleNow = time.Now })
	return func(d time.Duration) { at.Add(int64(d)) }
}

func TestFill_StaleCacheUntilFind_SetTextVerified(t *testing.T) {
	longReadBack(t)
	f := &webFieldFake{staleUntilFind: true, focused: true}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("zzzz", "auto", true))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.Verification != driver.VerificationVerified || res.InputMode != "set_text" {
		t.Errorf("res = %+v, want verified set_text", res)
	}
	if f.clears != 0 || len(imeCmds(srv)) != 0 {
		t.Errorf("clears=%d IME commits=%d, want 0 and 0", f.clears, len(imeCmds(srv)))
	}
	if f.finds != 1 {
		t.Errorf("finds = %d, want exactly one refresh find", f.finds)
	}
}

func TestFill_StaleCacheUntilFind_SetTextModeVerified(t *testing.T) {
	longReadBack(t)
	f := &webFieldFake{staleUntilFind: true, focused: true}
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("zzzz", "set_text", true))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.Verification != driver.VerificationVerified || res.InputMode != "set_text" {
		t.Errorf("res = %+v, want verified set_text", res)
	}
}

func TestFill_StaleCacheUntilFind_IMEModeVerified(t *testing.T) {
	longReadBack(t)
	f := &webFieldFake{staleUntilFind: true, focused: true}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("zzzz", "ime", true))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.Verification != driver.VerificationVerified || res.InputMode != "ime" {
		t.Errorf("res = %+v, want verified ime", res)
	}
	cmds := imeCmds(srv)
	if len(cmds) != 1 || cmds[0].Text != "zzzz" {
		t.Errorf("IME commits = %+v, want one commit of zzzz", cmds)
	}
}

func TestFill_StaleCacheUntilFind_WrongTextStillFails(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{staleUntilFind: true, focused: true, mangle: true}
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("zzzz", "set_text", true))
	if errcode.CodeOf(err) != errcode.InputVerificationUnavailable || res.Verification != driver.VerificationMismatch {
		t.Fatalf("err = %v res = %+v, want INPUT_VERIFICATION_UNAVAILABLE mismatch", err, res)
	}
}

func TestFill_StaleCacheUntilFind_AppendBaseAfterFocus(t *testing.T) {
	settleClock(t)
	onFocus := "abcd"
	f := &webFieldFake{staleUntilFind: true, focusText: &onFocus}
	f.text, f.shown, f.cached = "abc", "abc", "abc"
	d, _ := newWebFillDriver(t, f, false)
	if _, err := d.Execute(context.Background(), webFill("X", "set_text", false)); err != nil {
		t.Fatalf("fill: %v", err)
	}
	if f.text != "abcdX" {
		t.Errorf("field = %q, want abcdX: the base read after the focus step must see what the app wrote on focus", f.text)
	}
}

func TestEraseText_StaleCacheUntilFind_Verified(t *testing.T) {
	longReadBack(t)
	f := &webFieldFake{staleUntilFind: true, focused: true}
	f.text, f.shown, f.cached = "abcd", "abcd", "abcd"
	d, _ := newWebFillDriver(t, f, false)
	if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: "el-web", Chars: 2}); err != nil {
		t.Fatalf("erase_text: %v", err)
	}
	if f.text != "ab" || f.finds != 1 {
		t.Errorf("text=%q finds=%d, want ab and one refresh", f.text, f.finds)
	}
}

func TestFill_FirstReadMatches_NoRefresh(t *testing.T) {
	longReadBack(t)
	f := &webFieldFake{focused: true}
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("zzzz", "set_text", true))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.Verification != driver.VerificationVerified || f.finds != 0 {
		t.Errorf("verification=%q finds=%d, want verified and no refresh find", res.Verification, f.finds)
	}
}

func TestFill_ReadsLag_OneRefreshPerReread(t *testing.T) {
	longReadBack(t)
	f := &webFieldFake{focused: true, lagReads: 3}
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("zzzz", "set_text", true))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.Verification != driver.VerificationVerified || f.finds != 3 || f.textReads != 4 {
		t.Errorf("verification=%q finds=%d textReads=%d, want verified, 3 refreshes and 4 reads", res.Verification, f.finds, f.textReads)
	}
}

func TestFill_RefreshFails_OutcomeUnchanged(t *testing.T) {
	for _, status := range []int{404, 500} {
		t.Run("right field verifies", func(t *testing.T) {
			longReadBack(t)
			f := &webFieldFake{focused: true, lagReads: 2, refreshStatus: status}
			d, _ := newWebFillDriver(t, f, false)
			res, err := d.Execute(context.Background(), webFill("zzzz", "set_text", true))
			if err != nil {
				t.Fatalf("fill: %v", err)
			}
			if res.Verification != driver.VerificationVerified || f.finds < 1 {
				t.Errorf("verification=%q finds=%d, want verified after a tried refresh", res.Verification, f.finds)
			}
		})
		t.Run("mangled field still fails", func(t *testing.T) {
			shortFillWaits(t)
			f := &webFieldFake{focused: true, mangle: true, refreshStatus: status}
			d, _ := newWebFillDriver(t, f, false)
			res, err := d.Execute(context.Background(), webFill("zzzz", "set_text", true))
			if errcode.CodeOf(err) != errcode.InputVerificationUnavailable || res.Verification != driver.VerificationMismatch {
				t.Errorf("err = %v res = %+v, want INPUT_VERIFICATION_UNAVAILABLE mismatch", err, res)
			}
			if f.finds < 1 {
				t.Errorf("finds = %d, want at least one tried refresh", f.finds)
			}
		})
	}
}

// set_text changes nothing until the field takes focus, so the read-back ends on a mismatch and focusEditor's
// click makes the text appear; only a refreshed one-shot read sees it, else the field is cleared for the IME.
func TestFill_StaleCacheUntilFind_TextArrivesBeforeFallback_NoClear(t *testing.T) {
	shortFillWaits(t)
	want := "zzzz"
	f := &webFieldFake{staleUntilFind: true, notFocusable: true, setTextNoop: true, focusText: &want}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("zzzz", "auto", true))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.InputMode != "set_text" || res.Verification != driver.VerificationVerified || f.clears != 0 || len(imeCmds(srv)) != 0 {
		t.Errorf("res = %+v clears=%d IME commits=%d, want a verified set_text, nothing cleared, no IME commit", res, f.clears, len(imeCmds(srv)))
	}
}

// The append fallback: without the refresh the stale read still shows the base while the selection sits at the
// end of the text, and the fill is refused.
func TestFill_StaleCacheUntilFind_AppendTextArrivesBeforeFallback_NoRefusal(t *testing.T) {
	shortFillWaits(t)
	want := "X"
	f := &webFieldFake{staleUntilFind: true, notFocusable: true, setTextNoop: true, focusText: &want}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("X", "auto", false))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.InputMode != "set_text" || res.Verification != driver.VerificationVerified || f.clears != 0 || len(imeCmds(srv)) != 0 {
		t.Errorf("res = %+v clears=%d IME commits=%d, want a verified set_text, nothing cleared, no IME commit", res, f.clears, len(imeCmds(srv)))
	}
}

// PR #35: a refresh can wait for the screen to go idle on the device; it must not stretch the read-back past fillReadBackWait.
func TestFill_SlowRefresh_ReadBackKeepsItsBudget(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{focused: true, mangle: true, refreshDelay: 3 * time.Second}
	d, _ := newWebFillDriver(t, f, false)
	start := time.Now()
	res, err := d.Execute(context.Background(), webFill("zzzz", "set_text", true))
	if el := time.Since(start); el > fillReadBackWait+time.Second {
		t.Errorf("took %v, want at most fillReadBackWait (%v) + 1 s", el, fillReadBackWait)
	}
	if errcode.CodeOf(err) != errcode.InputVerificationUnavailable || res.Verification != driver.VerificationMismatch {
		t.Errorf("err = %v res = %+v, want INPUT_VERIFICATION_UNAVAILABLE mismatch", err, res)
	}
}

// PR #35: the one-shot refresh after the keyboard wait is bounded too: a slow one does not hold the fallback.
func TestFill_SlowRefresh_FallbackReadBounded(t *testing.T) {
	shortFillWaits(t)
	want := "zzzz"
	f := &webFieldFake{staleUntilFind: true, notFocusable: true, setTextNoop: true, focusText: &want, refreshDelay: 3 * time.Second}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	start := time.Now()
	_, _ = d.Execute(context.Background(), webFill("zzzz", "auto", true))
	if el := time.Since(start); el > 3*fillReadBackWait+time.Second {
		t.Errorf("took %v, want at most three read-back windows (%v) + 1 s", el, 3*fillReadBackWait)
	}
}

// The refresh before the append base read (after the focus step) is bounded: a slow one does not hold the fill.
func TestFill_SlowRefresh_AppendBaseReadBounded(t *testing.T) {
	shortFillWaits(t)
	onFocus := "abcd"
	f := &webFieldFake{staleUntilFind: true, focusText: &onFocus, refreshDelay: 3 * time.Second}
	f.text, f.shown, f.cached = "abc", "abc", "abc"
	d, _ := newWebFillDriver(t, f, false)
	start := time.Now()
	_, err := d.Execute(context.Background(), webFill("X", "set_text", false))
	if el := time.Since(start); el > 2*fillReadBackWait+time.Second {
		t.Errorf("took %v, want at most two read-back windows (%v) + 1 s", el, 2*fillReadBackWait)
	}
	if errcode.CodeOf(err) != errcode.InputVerificationUnavailable {
		t.Errorf("err = %v, want INPUT_VERIFICATION_UNAVAILABLE: no refresh answered, so the text is never seen", err)
	}
}

// The refresh in the append fallback, after the keyboard wait, is bounded too.
func TestFill_SlowRefresh_AppendFallbackReadBounded(t *testing.T) {
	shortFillWaits(t)
	want := "X"
	f := &webFieldFake{staleUntilFind: true, notFocusable: true, setTextNoop: true, focusText: &want, refreshDelay: 3 * time.Second}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	start := time.Now()
	_, err := d.Execute(context.Background(), webFill("X", "auto", false))
	if el := time.Since(start); el > 2*fillReadBackWait+time.Second {
		t.Errorf("took %v, want at most two read-back windows (%v) + 1 s", el, 2*fillReadBackWait)
	}
	if errcode.CodeOf(err) != errcode.InputVerificationUnavailable || f.clears != 0 || len(imeCmds(srv)) != 0 {
		t.Errorf("err = %v clears=%d IME commits=%d, want INPUT_VERIFICATION_UNAVAILABLE, nothing cleared, no IME commit", err, f.clears, len(imeCmds(srv)))
	}
}

// 4b: a page can report what it wrote on focus only some reads later (its main thread is busy): the base must settle first.
func TestFill_NodeLagsAfterFocus_AppendBaseSettles(t *testing.T) {
	settleClock(t)
	onFocus := "abcd"
	f := &webFieldFake{lagReads: 3, focusText: &onFocus}
	f.text, f.shown = "abc", "abc"
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("X", "set_text", false))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if f.text != "abcdX" || res.Verification != driver.VerificationVerified {
		t.Errorf("field = %q (%s), want a verified abcdX: the base must hold what the app wrote on focus", f.text, res.Verification)
	}
}

func TestEraseText_NodeLagsAfterFocus_BaseSettles(t *testing.T) {
	settleClock(t)
	onFocus := "abcd"
	f := &webFieldFake{lagReads: 3, focusText: &onFocus}
	f.text, f.shown = "abc", "abc"
	d, _ := newWebFillDriver(t, f, false)
	if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: "el-web", Chars: 1}); err != nil {
		t.Fatalf("erase_text: %v", err)
	}
	if f.text != "abc" {
		t.Errorf("field = %q, want abc", f.text)
	}
}

// A field that already has focus gets no focus step, so nothing waits for it to settle.
func TestFill_FocusedField_NoSettleWait(t *testing.T) {
	settleClock(t)
	f := &webFieldFake{focused: true}
	f.text, f.shown = "abc", "abc"
	d, _ := newWebFillDriver(t, f, false)
	if _, err := d.Execute(context.Background(), webFill("X", "set_text", false)); err != nil {
		t.Fatalf("fill: %v", err)
	}
	if f.text != "abcX" || f.finds != 0 || f.textReads != 2 {
		t.Errorf("field=%q finds=%d textReads=%d, want abcX, no refresh and 2 reads (base, read-back)", f.text, f.finds, f.textReads)
	}
}

// 4b: the server can hold the hint read, which follows the text read, for seconds (seen on a Galaxy S21): that time says nothing about the
// text, so it does not count as settled.
func TestFill_SlowHintRead_DoesNotCountAsSettled(t *testing.T) {
	advance := settleClock(t)
	fillSettleWait = 500 * time.Millisecond
	onFocus := "abcd"
	f := &webFieldFake{lagReads: 2, focusText: &onFocus, noShowingHint: true, onHint: func() { advance(600 * time.Millisecond) }}
	f.text, f.shown = "abc", "abc"
	d, _ := newWebFillDriver(t, f, false)
	if _, err := d.Execute(context.Background(), webFill("X", "set_text", false)); err != nil {
		t.Fatalf("fill: %v", err)
	}
	if f.text != "abcdX" {
		t.Errorf("field = %q, want abcdX: two old reads with a slow hint read after them are not a settled field", f.text)
	}
}

// 4b: when a slow read runs past the bound, the field is read once more, so the base is never older than the bound.
func TestFill_SlowHintReadPastBound_ReadsOnceMore(t *testing.T) {
	advance := settleClock(t)
	fillReadBackWait = 5 * time.Second
	fillSettleWait = 4 * time.Second
	onFocus := "abcd"
	f := &webFieldFake{lagReads: 1, focusText: &onFocus, noShowingHint: true, onHint: func() { advance(6 * time.Second) }}
	f.text, f.shown = "abc", "abc"
	d, _ := newWebFillDriver(t, f, false)
	if _, err := d.Execute(context.Background(), webFill("X", "set_text", false)); err != nil {
		t.Fatalf("fill: %v", err)
	}
	if f.text != "abcdX" {
		t.Errorf("field = %q, want abcdX", f.text)
	}
}

// PR #38: the delete keys go to whatever has focus, and a page can move it while the base settles: nothing is deleted then.
func TestEraseText_FocusLostWhileSettling_NoKeys(t *testing.T) {
	settleClock(t)
	f := &webFieldFake{loseFocusAt: 4}
	f.text, f.shown = "abcd", "abcd"
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: "el-web", Chars: 2})
	if errcode.CodeOf(err) != errcode.PreconditionFailed || res.Outcome != driver.OutcomeFailed {
		t.Errorf("err = %v outcome = %q, want PRECONDITION_FAILED, failed", err, res.Outcome)
	}
	if f.text != "abcd" {
		t.Errorf("field = %q, want abcd: no key may be sent", f.text)
	}
}

// PR #38: a Flutter field that lost the focus while its base settled ignores set_text and still echoes the text: nothing may be sent.
func TestFill_FocusLostWhileSettling_NothingTyped(t *testing.T) {
	settleClock(t)
	f := &webFieldFake{flutter: true, loseFocusAt: 4}
	f.text, f.shown = "abc", "abc"
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("X", "set_text", false))
	if errcode.CodeOf(err) != errcode.PreconditionFailed || res.Outcome != driver.OutcomeFailed {
		t.Errorf("err = %v outcome = %q, want PRECONDITION_FAILED, failed", err, res.Outcome)
	}
	if f.setTexts != 0 || f.text != "abc" {
		t.Errorf("set_text calls = %d field = %q, want 0 and abc", f.setTexts, f.text)
	}
}
