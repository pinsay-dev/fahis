package android

import (
	"context"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Gap audit L1/L5 (2026-12-17): on a plain Flutter text field that is not focused, auto and set_text typed nothing
// and passed, because Flutter ignores set_text without focus while its accessibility node echoes the requested
// text. A focusable field is now focused, with the focus proven, before set_text is sent.

func TestFillSetText_UnfocusedFlutterField_FocusedFirst(t *testing.T) {
	for _, mode := range []string{"auto", "set_text"} {
		for _, pw := range []bool{false, true} {
			name := mode + "/text"
			if pw {
				name = mode + "/password"
			}
			t.Run(name, func(t *testing.T) {
				shortFillWaits(t)
				f := &webFieldFake{flutter: true, password: pw}
				d, srv := newWebFillDriver(t, f, true)
				res, err := d.Execute(context.Background(), webFill("نهر أزرق ٤٢", mode, true))
				if err != nil {
					t.Fatalf("fill: %v", err)
				}
				if f.text != "نهر أزرق ٤٢" {
					t.Fatalf("the app holds %q after a passed fill; want the text (res %+v)", f.text, res)
				}
				if f.clicks != 1 || f.setTexts != 1 || len(imeCmds(srv)) != 0 {
					t.Errorf("clicks=%d set_text=%d IME commits=%d, want 1, 1, 0", f.clicks, f.setTexts, len(imeCmds(srv)))
				}
				if res.InputMode != "set_text" || res.Outcome != driver.OutcomeConfirmed || res.UsedCoordinates {
					t.Errorf("res = %+v, want confirmed set_text without coordinates", res)
				}
			})
		}
	}
}

func TestFillSetText_FocusOnlyAfterTap_UsesCoordinates(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{flutter: true, focusOn: "tap"}
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("Blue river 42", "set_text", true))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if f.text != "Blue river 42" || !res.UsedCoordinates || len(f.taps) != 1 {
		t.Errorf("app=%q res=%+v taps=%d, want the text typed after one centre tap", f.text, res, len(f.taps))
	}
}

func TestFillSetText_FocusNeverProven_FailsWithoutSetText(t *testing.T) {
	for _, mode := range []string{"auto", "set_text"} {
		for _, pw := range []bool{false, true} {
			name := mode + "/text"
			if pw {
				name = mode + "/password"
			}
			t.Run(name, func(t *testing.T) {
				shortFillWaits(t)
				f := &webFieldFake{flutter: true, focusOn: "never", password: pw}
				d, srv := newWebFillDriver(t, f, true)
				res, err := d.Execute(context.Background(), webFill("Blue river 42", mode, true))
				if errcode.CodeOf(err) != errcode.PreconditionFailed {
					t.Fatalf("err = %v res = %+v (app holds %q), want PRECONDITION_FAILED", err, res, f.text)
				}
				if res.Outcome != driver.OutcomeFailed || !res.UsedCoordinates || f.setTexts != 0 || len(imeCmds(srv)) != 0 {
					t.Errorf("res=%+v set_text=%d IME commits=%d, want outcome failed, the tap reported, no write", res, f.setTexts, len(imeCmds(srv)))
				}
				if f.clicks != 1 || len(f.taps) != 1 {
					t.Errorf("clicks=%d taps=%d, want one click and one centre tap", f.clicks, len(f.taps))
				}
			})
		}
	}
}

// Controls: a field that is already focused is not clicked, and a field that cannot take focus (a native field that
// opens a picker) keeps the plain set_text.
func TestFillSetText_FocusedOrNotFocusable_NoClick(t *testing.T) {
	for _, f := range []*webFieldFake{{focused: true}, {notFocusable: true}} {
		shortFillWaits(t)
		d, _ := newWebFillDriver(t, f, false)
		res, err := d.Execute(context.Background(), webFill("Blue river 42", "set_text", true))
		if err != nil || res.Verification != driver.VerificationVerified {
			t.Fatalf("fill: res=%+v err=%v", res, err)
		}
		if f.clicks != 0 || len(f.taps) != 0 || f.setTexts != 1 {
			t.Errorf("focused=%v notFocusable=%v: clicks=%d taps=%d set_text=%d, want 0, 0, 1", f.focused, f.notFocusable, f.clicks, len(f.taps), f.setTexts)
		}
	}
}

// A field with an empty rect cannot be tapped: the fill fails and says why (review fix 1, nit 4).
func TestFillSetText_EmptyRect_SaysWhy(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{flutter: true, focusOn: "tap", rect: map[string]int{"x": 0, "y": 0, "width": 0, "height": 0}}
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("Blue river 42", "set_text", true))
	if errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), "rect is empty") {
		t.Fatalf("err = %v, want PRECONDITION_FAILED naming the empty rect", err)
	}
	if res.UsedCoordinates || len(f.taps) != 0 || f.setTexts != 0 {
		t.Errorf("res=%+v taps=%d set_text=%d, want no tap and no write", res, len(f.taps), f.setTexts)
	}
}

// A field focused before set_text that loses focus before the auto fallback: the fallback's own focusEditor tries to
// focus it again (one click, one centre tap) and, when focus stays lost, stops before any clear or IME commit.
func TestFillAuto_FallbackRefocusesAfterFocusLost(t *testing.T) {
	shortFillWaits(t)
	// Read 1 (before set_text) is true; from read 2 (the fallback's focus check) on, the field reads unfocused.
	f := &webFieldFake{mangle: true, focused: true, loseFocusAt: 2}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("مرحبا", "auto", true))
	if errcode.CodeOf(err) != errcode.PreconditionFailed || res.Outcome != driver.OutcomeFailed {
		t.Fatalf("res=%+v err=%v, want PRECONDITION_FAILED with outcome failed", res, err)
	}
	if f.setTexts != 1 || f.clicks != 1 || len(f.taps) != 1 || f.clears != 0 || len(imeCmds(srv)) != 0 {
		t.Errorf("set_text=%d clicks=%d taps=%d clears=%d commits=%d, want 1/1/1/0/0", f.setTexts, f.clicks, len(f.taps), f.clears, len(imeCmds(srv)))
	}
}

// PR #20 review (CodeRabbit): an append reads the field's content before the focus step, and the app can change the
// content while it takes focus. The append must build on the content the field holds after focus, not overwrite it.
func TestFillSetText_AppendRereadsBaseAfterFocus(t *testing.T) {
	shortFillWaits(t)
	onFocus := "new-"
	f := &webFieldFake{text: "old-", focusText: &onFocus}
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("Blue river 42", "set_text", false))
	if err != nil {
		t.Fatalf("fill: res=%+v err=%v", res, err)
	}
	if f.text != "new-Blue river 42" {
		t.Errorf("the app holds %q, want %q (the content set on focus kept, the text appended)", f.text, "new-Blue river 42")
	}
}

// PR #20 review (CodeRabbit): when the click does not focus the field and its centre lies under the visible on-screen
// keyboard, the centre tap would reach the keyboard. It is not sent: the fill fails, nothing is tapped or written.
func TestFillSetText_CentreUnderKeyboard_NoTap(t *testing.T) {
	shortFillWaits(t)
	gboard := []byte(readADBFixture(t, gboardFixture))
	windows := readDumpsysFixture(t)
	runner := &driverFakeRunner{handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
		if strings.Contains(strings.Join(args, " "), "dumpsys window InputMethod") {
			return gboard, nil, nil
		}
		return windows, nil, nil
	}}
	// Centre (540, 1800) is inside the keyboard's touchable region (0,1496)-(1080,2400).
	f := &webFieldFake{flutter: true, focusOn: "tap", rect: map[string]int{"x": 42, "y": 1749, "width": 996, "height": 102}}
	uia2, _ := newDriverTestUIA2Server(t, f.handler)
	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2})
	res, err := d.Execute(context.Background(), webFill("Blue river 42", "set_text", true))
	if errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), "keyboard") {
		t.Fatalf("err = %v, want PRECONDITION_FAILED naming the keyboard", err)
	}
	if len(f.taps) != 0 || f.setTexts != 0 || res.UsedCoordinates || res.Outcome != driver.OutcomeFailed {
		t.Errorf("res=%+v taps=%d set_text=%d, want outcome failed, no tap, no write", res, len(f.taps), f.setTexts)
	}
}

// PR #20 review (CodeRabbit, internal review nit 1): when the append base cannot be read again after the focus step,
// the field was already clicked, so the result says failed and the message says so (it said not_started, "nothing
// was changed"). A field the focus step did not touch is read once, as before.
func TestFillSetText_AppendRereadFails_AfterClickSaysFailed(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{text: "old-", staleAfterClick: true}
	d, _ := newWebFillDriver(t, f, false)
	res, err := d.Execute(context.Background(), webFill("Blue river 42", "set_text", false))
	if err == nil || !strings.Contains(err.Error(), "after the focus step") {
		t.Fatalf("err = %v, want the re-read failure naming the focus step", err)
	}
	if res.Outcome != driver.OutcomeFailed || f.clicks != 1 || f.setTexts != 0 {
		t.Errorf("res=%+v clicks=%d set_text=%d, want outcome failed after one click, no write", res, f.clicks, f.setTexts)
	}
	if e, ok := errcode.As(err); !ok || e.Outcome != errcode.Failed {
		t.Errorf("error outcome = %+v, want failed", e)
	}
}

func TestFillSetText_AppendNoFocusStep_ReadsBaseOnce(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{text: "old-", notFocusable: true}
	d, _ := newWebFillDriver(t, f, false)
	if _, err := d.Execute(context.Background(), webFill("Blue river 42", "set_text", false)); err != nil {
		t.Fatalf("fill: %v", err)
	}
	reads := f.textReads
	f2 := &webFieldFake{text: "old-", focused: true}
	d2, _ := newWebFillDriver(t, f2, false)
	if _, err := d2.Execute(context.Background(), webFill("Blue river 42", "set_text", false)); err != nil {
		t.Fatalf("fill (focused): %v", err)
	}
	// One base read plus the read-back; a second base read would make it three.
	if reads != 2 || f2.textReads != 2 || f.text != "old-Blue river 42" {
		t.Errorf("text reads = %d (not focusable), %d (focused); want 2 each; app %q", reads, f2.textReads, f.text)
	}
}
