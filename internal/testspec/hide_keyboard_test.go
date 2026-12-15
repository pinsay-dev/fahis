package testspec

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestHideKeyboardStep(t *testing.T) {
	_, test, err := t304Test(t, "  - id: h\n    hide_keyboard: {}\n")
	if err != nil {
		t.Fatalf("hide_keyboard: {} must parse: %v", err)
	}
	found := false
	for _, st := range test.Steps {
		found = found || st.ID == "h" && st.Action.Op == action.OpHideKeyboard
	}
	if !found {
		t.Fatalf("no hide_keyboard step in %+v", test.Steps)
	}
	if err := schemaCheck(t, compileSchema(t), []byte(t304Head+"  - id: h\n    hide_keyboard: {}\n"), "t"); err != nil {
		t.Fatalf("schema rejects hide_keyboard: {}: %v", err)
	}
	if err := schemaCheck(t, compileSchema(t), []byte(t304Head+"  - id: h\n    hide_keyboard: {key: x}\n"), "t"); err == nil {
		t.Error("schema accepts a field on hide_keyboard")
	}
	for name, steps := range map[string]string{
		"field":        "  - id: h\n    hide_keyboard: {key: x}\n",
		"finally":      "finally:\n  - id: f\n    hide_keyboard: {}\n",
		"skipIfAbsent": "  - id: h\n    skipIfAbsent: true\n    hide_keyboard: {}\n",
	} {
		if _, _, err := t304Test(t, steps); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want INVALID_INPUT", name, err)
		}
	}
}
