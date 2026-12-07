package runner

import (
	"reflect"
	"testing"
)

func TestAttemptKeepsOpenWarnings(t *testing.T) {
	const note = "replaced the automation helper io.appium.uiautomator2.server 10.7.6 (versionCode 285) with the pinned v10.6.6 (the installed one was another version or signer)"
	op := newOpener(staticScene(titleNode, goNode))
	op.warnings = []string{note}
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle+stopApp)
	tr := runOne(t, testOptions(op), p)
	if tr.Result != Passed || len(tr.Attempts) != 1 {
		t.Fatalf("result=%s attempts=%d", tr.Result, len(tr.Attempts))
	}
	if got := tr.Attempts[0].Warnings; !reflect.DeepEqual(got, []string{note}) {
		t.Fatalf("attempt warnings = %q, want the open note", got)
	}
}

func TestAttemptWithoutOpenWarningsHasNone(t *testing.T) {
	op := newOpener(staticScene(titleNode, goNode))
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle+stopApp)
	tr := runOne(t, testOptions(op), p)
	if tr.Attempts[0].Warnings != nil {
		t.Fatalf("attempt warnings = %q, want nil", tr.Attempts[0].Warnings)
	}
}
