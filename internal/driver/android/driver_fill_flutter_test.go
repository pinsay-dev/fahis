package android

import (
	"context"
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
			t.Run(mode, func(t *testing.T) {
				shortFillWaits(t)
				f := &webFieldFake{flutter: true, focusOn: "never", password: pw}
				d, srv := newWebFillDriver(t, f, true)
				res, err := d.Execute(context.Background(), webFill("Blue river 42", mode, true))
				if errcode.CodeOf(err) != errcode.PreconditionFailed {
					t.Fatalf("err = %v res = %+v (app holds %q), want PRECONDITION_FAILED", err, res, f.text)
				}
				if res.Outcome == driver.OutcomeConfirmed || f.setTexts != 0 || len(imeCmds(srv)) != 0 {
					t.Errorf("res=%+v set_text=%d IME commits=%d, want no write and no confirmed outcome", res, f.setTexts, len(imeCmds(srv)))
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
