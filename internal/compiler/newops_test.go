package compiler

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

func TestNewOpsRoundTrip(t *testing.T) {
	entries := fixture(t, "new_ops")
	out, err := Compile(entries, Options{Name: "new_ops"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != testspec.StatusDraft {
		t.Errorf("status = %s", out.Status)
	}
	want := "add_media at seq 7: copy a.png, b.mp4 next to the test file"
	if !slices.Contains(out.Warnings, want) {
		t.Errorf("warning %q missing in %v", want, out.Warnings)
	}
	y := string(out.YAML)
	if !strings.Contains(y, "$${raw}") || strings.Contains(y, "/Users/") || strings.Contains(y, "/tmp/") {
		t.Errorf("url not escaped or host path leaked:\n%s", y)
	}
	test, err := testspec.Parse(out.YAML, "new_ops")
	if err != nil {
		t.Fatalf("%v\n%s", err, y)
	}
	var acts []action.Action
	for _, e := range entries {
		if e.Kind == KindAction {
			acts = append(acts, *e.Action)
		}
	}
	if len(test.Steps) != len(acts) {
		t.Fatalf("steps = %d, actions = %d\n%s", len(test.Steps), len(acts), y)
	}
	for i, s := range test.Steps {
		got, w := s.Action, acts[i]
		switch w.Op {
		case action.OpAddMedia:
			w.Files = []string{"a.png", "b.mp4"}
		case action.OpOpenLink:
			w.URL = strings.ReplaceAll(w.URL, "${", "$${")
		}
		if got.Op != w.Op || got.URL != w.URL || got.AppID != w.AppID || got.Key != w.Key ||
			!slices.Equal(got.Files, w.Files) || !maps.Equal(got.Permissions, w.Permissions) {
			t.Errorf("step %d: got %+v, want %+v", i+1, got, w)
		}
		if (got.Chars == nil) != (w.Chars == nil) || (got.ClearState == nil) != (w.ClearState == nil) ||
			(got.Repeat == nil) != (w.Repeat == nil) {
			t.Errorf("step %d: chars/clearState/repeat differ", i+1)
		}
	}
}
