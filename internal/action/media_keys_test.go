package action

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestPressDPadMediaKeys(t *testing.T) {
	for _, k := range []string{"MEDIA_PLAY", "MEDIA_PAUSE", "MEDIA_PLAY_PAUSE", "MEDIA_STOP", "MEDIA_FAST_FORWARD", "MEDIA_REWIND", "MEDIA_NEXT", "MEDIA_PREVIOUS"} {
		a := Action{Op: OpPressDPad, Key: k}
		if err := a.Normalize(); err != nil {
			t.Errorf("%s: %v", k, err)
		}
	}
	a := Action{Op: OpPressDPad, Key: "MEDIA_FOO"}
	err := a.Normalize()
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), `invalid press_dpad key "MEDIA_FOO"`) {
		t.Fatalf("got %v", err)
	}
}

func TestPressDPadColorKeys(t *testing.T) {
	for _, k := range []string{"RED", "GREEN", "YELLOW", "BLUE"} {
		a := Action{Op: OpPressDPad, Key: k}
		if err := a.Normalize(); err != nil {
			t.Errorf("%s: %v", k, err)
		}
		pk := Action{Op: OpPressKey, Key: k}
		if err := pk.Normalize(); err == nil {
			t.Errorf("press_key %s accepted", k)
		}
	}
	for _, k := range []string{"PURPLE", "red"} {
		a := Action{Op: OpPressDPad, Key: k}
		if errcode.CodeOf(a.Normalize()) != errcode.InvalidInput {
			t.Errorf("press_dpad %s accepted", k)
		}
	}
}

func TestPressDPadKeyboardKeys(t *testing.T) {
	for _, k := range []string{"IME_DONE", "IME_CANCEL"} {
		a := Action{Op: OpPressDPad, Key: k}
		if err := a.Normalize(); err != nil {
			t.Errorf("%s: %v", k, err)
		}
		r := 20
		a = Action{Op: OpPressDPad, Key: k, Repeat: &r}
		if err := a.Normalize(); err != nil {
			t.Errorf("%s repeat 20: %v", k, err)
		}
		pk := Action{Op: OpPressKey, Key: k}
		if err := pk.Normalize(); err == nil {
			t.Errorf("press_key %s accepted", k)
		}
	}
	for _, k := range []string{"IME_FOO", "ime_done"} {
		a := Action{Op: OpPressDPad, Key: k}
		if errcode.CodeOf(a.Normalize()) != errcode.InvalidInput {
			t.Errorf("press_dpad %s accepted", k)
		}
	}
}
