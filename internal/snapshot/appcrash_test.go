package snapshot

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAppCrashRoundTrip(t *testing.T) {
	with := obs("app", "Main")
	with.AppCrash = "process 1 ended"
	a := mustCapture(t, NewStore("s"), with, screen(loginScreen()))
	b := mustCapture(t, NewStore("s"), obs("app", "Main"), screen(loginScreen()))

	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var back Snapshot
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.AppCrash != "process 1 ended" {
		t.Fatalf("AppCrash = %q", back.AppCrash)
	}

	rawNone, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawNone), "appCrash") {
		t.Fatalf("empty AppCrash serialized: %s", rawNone)
	}

	if a.SnapshotID != b.SnapshotID || len(a.Elements) != len(b.Elements) {
		t.Fatalf("ids %q vs %q", a.SnapshotID, b.SnapshotID)
	}
	for i := range a.Elements {
		if a.Elements[i].Key != b.Elements[i].Key || a.Elements[i].Ref != b.Elements[i].Ref {
			t.Fatalf("element %d differs with AppCrash set", i)
		}
	}
}
