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

// B4: the process-changed flag round-trips, is omitted when false, and picks the message's wording.
func TestAppProcessChanged(t *testing.T) {
	o := obs("app", "Main")
	o.AppCrash, o.AppProcessChanged = "process 1 ended; no crash in the device's crash log", true
	a := mustCapture(t, NewStore("s"), o, screen(loginScreen()))
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var back Snapshot
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !back.AppProcessChanged {
		t.Fatalf("appProcessChanged lost: %s", raw)
	}
	if got := back.AppCrashMessage(); got != "the app under test's process changed (process 1 ended; no crash in the device's crash log)" {
		t.Fatalf("message %q", got)
	}

	c := obs("app", "Main")
	c.AppCrash = "process 1 ended; java.lang.IllegalStateException"
	b := mustCapture(t, NewStore("s"), c, screen(loginScreen()))
	rawB, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawB), "appProcessChanged") {
		t.Fatalf("false flag serialized: %s", rawB)
	}
	if got := b.AppCrashMessage(); got != "the app under test crashed (process 1 ended; java.lang.IllegalStateException)" {
		t.Fatalf("message %q", got)
	}
	if got := (Metadata{}).AppCrashMessage(); got != "" {
		t.Fatalf("no crash: %q", got)
	}
	if got := (Metadata{AppProcessChanged: true}).AppCrashMessage(); got != "" {
		t.Fatalf("flag without a crash: %q", got)
	}
	plain := mustCapture(t, NewStore("s"), obs("app", "Main"), screen(loginScreen()))
	if a.SnapshotID != plain.SnapshotID || len(a.Elements) != len(plain.Elements) {
		t.Fatalf("ids %q vs %q", a.SnapshotID, plain.SnapshotID)
	}
	for i := range a.Elements {
		if a.Elements[i].Key != plain.Elements[i].Key || a.Elements[i].Ref != plain.Elements[i].Ref {
			t.Fatalf("element %d differs with appProcessChanged set", i)
		}
	}
}
