package android

import (
	"context"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestFill_StaleCacheUntilFind_SetTextVerified(t *testing.T) {
	shortFillWaits(t)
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
	if f.finds < 1 {
		t.Errorf("finds = %d, want at least one refresh find", f.finds)
	}
}

func TestFill_StaleCacheUntilFind_SetTextModeVerified(t *testing.T) {
	shortFillWaits(t)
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
	shortFillWaits(t)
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
