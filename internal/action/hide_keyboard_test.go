package action

import (
	"encoding/json"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestHideKeyboardTakesNoField(t *testing.T) {
	ok := Action{Op: OpHideKeyboard}
	if err := ok.Normalize(); err != nil {
		t.Fatalf("hide_keyboard: %v", err)
	}
	for name, a := range map[string]Action{
		"key":    {Op: OpHideKeyboard, Key: "back"},
		"repeat": {Op: OpHideKeyboard, Repeat: intPtr(2)},
		"target": {Op: OpHideKeyboard, Target: refTarget("snap_0001:1")},
		"appId":  {Op: OpHideKeyboard, AppID: "x"},
	} {
		if err := a.Normalize(); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want INVALID_INPUT", name, err)
		}
	}
	var viaJSON Action
	if err := json.Unmarshal([]byte(`{"op":"hide_keyboard","key":""}`), &viaJSON); err == nil {
		if err = viaJSON.Normalize(); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("empty member: err = %v, want INVALID_INPUT", err)
		}
	}
	var plain Action
	if err := json.Unmarshal([]byte(`{"op":"hide_keyboard"}`), &plain); err != nil {
		t.Fatal(err)
	}
	if err := plain.Normalize(); err != nil {
		t.Fatalf("MCP shape: %v", err)
	}
}
