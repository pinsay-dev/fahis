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
