package runner

import (
	"testing"
)

const pressDone = "  - id: done\n    press_dpad: {key: IME_DONE}\n"

// IME_DONE on an android target fails the step before any step runs, with the code and a message that names the key.
func TestKeyboardKeyRefusedOffTizenBeforeAnyStep(t *testing.T) {
	op := newOpener(staticScene(titleNode, goNode))
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+pressDone+assertTitle))
	a := lastAttempt(tr)
	s := stepByID(a, "done")
	if tr.Result != Failed || s == nil || s.Status != StepFailed || s.ErrorCode != "UNSUPPORTED_CAPABILITY" ||
		!contains(s.Message, "step done: ") || !contains(s.Message, "key IME_DONE") || !contains(s.Message, "Samsung TV keyboard") {
		t.Fatalf("%s %+v steps %v", tr.Result, s, stepIDs(a))
	}
	if len(a.Steps) != 1 || op.driverAt(0).executed != nil {
		t.Fatalf("steps %v executed %v", stepIDs(a), op.driverAt(0).executed)
	}
}

func TestKeyboardKeyOptionalIsSkippedWithAllowOptional(t *testing.T) {
	steps := pressDone + "    optional: true\n" + assertTitle
	o := testOptions(newOpener(staticScene(titleNode)))
	o.AllowOptional = true
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
	if s := stepByID(lastAttempt(tr), "done"); tr.Result != Passed || s == nil || s.Status != StepSkipped {
		t.Fatalf("%s %+v", tr.Result, s)
	}
	// Without --allow-optional the run is refused.
	tr = runOne(t, testOptions(newOpener(staticScene(titleNode))), writeTest(t, t.TempDir(), "b.fahis.yaml", "", steps))
	if s := stepByID(lastAttempt(tr), "done"); tr.Result != Failed || s == nil || s.ErrorCode != "UNSUPPORTED_CAPABILITY" {
		t.Fatalf("%s %+v", tr.Result, s)
	}
}
