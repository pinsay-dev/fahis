package android

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

func readRecordFile(t *testing.T, path string) forwardRecord {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read record: %v", err)
	}
	var rec forwardRecord
	if err := strictjson.Decode(data, &rec, strictjson.Options{MaxBytes: maxForwardRecordBytes}); err != nil {
		t.Fatalf("decode record: %v\n%s", err, data)
	}
	return rec
}

func recordPath(t *testing.T, home, serial, local string) string {
	t.Helper()
	p, err := forwardRecordPath(home, serial, local)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// T70d: every forward this process creates is recorded under FAHIS_HOME/run/forwards/<serial>/ (0600 in a 0700
// directory) with the owner's process identity, and removing the forward deletes the record.
func TestForwardRecordWrittenAndRemoved(t *testing.T) {
	home := t.TempDir()
	dev := newFakeDevice()
	adb := NewADB("adb", dev, WithHome(home))
	ctx := context.Background()
	self, err := session.CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}

	if err := adb.Forward(ctx, "192.168.1.5:5555", "localabstract:fahis_ime_v1_0", "localabstract:fahis_ime_v1_0"); err != nil {
		t.Fatalf("Forward: %v", err)
	}
	port, err := adb.ForwardAny(ctx, "192.168.1.5:5555", "tcp:6790")
	if err != nil {
		t.Fatalf("ForwardAny: %v", err)
	}
	anyLocal := fmt.Sprintf("tcp:%d", port)

	imePath := recordPath(t, home, "192.168.1.5:5555", "localabstract:fahis_ime_v1_0")
	if want := filepath.Join(home, "run", "forwards", "192.168.1.5%3A5555", "localabstract%3Afahis_ime_v1_0.json"); imePath != want {
		t.Fatalf("record path %s, want %s", imePath, want)
	}
	want := forwardRecord{V: 1, Serial: "192.168.1.5:5555", Local: "localabstract:fahis_ime_v1_0", Remote: "localabstract:fahis_ime_v1_0", PID: self.PID, ProcStart: self.CreatedMs}
	if got := readRecordFile(t, imePath); got != want {
		t.Fatalf("record %+v, want %+v", got, want)
	}
	anyPath := recordPath(t, home, "192.168.1.5:5555", anyLocal)
	if got := readRecordFile(t, anyPath); got.Local != anyLocal || got.Remote != "tcp:6790" || got.PID != self.PID {
		t.Fatalf("ForwardAny record %+v", got)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(imePath)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("record mode %v, want 0600", fi.Mode().Perm())
		}
		di, err := os.Stat(filepath.Dir(imePath))
		if err != nil {
			t.Fatal(err)
		}
		if di.Mode().Perm() != 0o700 {
			t.Fatalf("record dir mode %v, want 0700", di.Mode().Perm())
		}
	}

	if err := adb.RemoveForward(ctx, "192.168.1.5:5555", anyLocal); err != nil {
		t.Fatalf("RemoveForward: %v", err)
	}
	if _, err := os.Stat(anyPath); !os.IsNotExist(err) {
		t.Fatalf("record of the removed forward still there: %v", err)
	}
	if err := adb.RemoveOwnedForwards(ctx); err != nil {
		t.Fatalf("RemoveOwnedForwards: %v", err)
	}
	if _, err := os.Stat(imePath); !os.IsNotExist(err) {
		t.Fatalf("record still there after RemoveOwnedForwards: %v", err)
	}
	if left, _ := os.ReadDir(filepath.Dir(imePath)); len(left) != 0 {
		t.Fatalf("files left in the record dir: %v", left)
	}
}

// Without a home (the NewADB call sites in tests, tools without FAHIS_HOME) nothing is persisted.
func TestForwardWithoutHomeWritesNothing(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	adb := NewADB("adb", newFakeDevice())
	if err := adb.Forward(context.Background(), "S1", "tcp:7000", "tcp:6790"); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(cwd); len(entries) != 0 {
		t.Fatalf("files written without a home: %v", entries)
	}
	if removed, err := adb.ReclaimDeadForwards(context.Background(), "S1"); err != nil || len(removed) != 0 {
		t.Fatalf("ReclaimDeadForwards without home: %v %v", removed, err)
	}
}

// A forward whose record cannot be written is removed again, so no forward exists that a crash could leak.
func TestForwardRecordWriteFailureRemovesForward(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "run"), []byte("not a dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	dev := newFakeDevice()
	adb := NewADB("adb", dev, WithHome(home))
	if err := adb.Forward(context.Background(), "S1", "tcp:7000", "tcp:6790"); err == nil {
		t.Fatal("Forward succeeded without its record")
	}
	if _, ok := dev.forward("tcp:7000"); ok {
		t.Fatal("unrecorded forward left in place")
	}
	if _, err := adb.ForwardAny(context.Background(), "S1", "tcp:6790"); err == nil {
		t.Fatal("ForwardAny succeeded without its record")
	}
	if len(dev.forwards) != 0 {
		t.Fatalf("unrecorded forwards left: %v", dev.forwards)
	}
}

func writeRecord(t *testing.T, home string, rec forwardRecord) string {
	t.Helper()
	path := recordPath(t, home, rec.Serial, rec.Local)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// T70d: on open, the forwards of dead owners are removed only while adb still lists exactly the recorded mapping;
// a live owner's forward and every other serial's records are untouched.
func TestReclaimDeadForwards(t *testing.T) {
	home := t.TempDir()
	self, err := session.CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	// This PID with another start time: the owner process is gone (the PID was reused).
	dead := func(serial, local, remote string) forwardRecord {
		return forwardRecord{V: 1, Serial: serial, Local: local, Remote: remote, PID: self.PID, ProcStart: self.CreatedMs - 1000}
	}
	dev := newFakeDevice()
	dev.forwards["localabstract:fahis_ime_v1_0"] = fakeFwd{"S1", "localabstract:fahis_ime_v1_0"} // dead, still listed
	dev.forwards["tcp:41000"] = fakeFwd{"S1", "tcp:6790"}                                        // dead, still listed
	dev.forwards["tcp:41001"] = fakeFwd{"S9", "tcp:6790"}                                        // dead record, local now another serial's
	dev.forwards["tcp:41002"] = fakeFwd{"S1", "tcp:5000"}                                        // dead record, other remote
	dev.forwards["tcp:41004"] = fakeFwd{"S1", "tcp:6790"}                                        // live owner
	dev.forwards["tcp:41005"] = fakeFwd{"S2", "tcp:6790"}                                        // dead owner, other serial

	ime := writeRecord(t, home, dead("S1", "localabstract:fahis_ime_v1_0", "localabstract:fahis_ime_v1_0"))
	uia := writeRecord(t, home, dead("S1", "tcp:41000", "tcp:6790"))
	taken := writeRecord(t, home, dead("S1", "tcp:41001", "tcp:6790"))
	changed := writeRecord(t, home, dead("S1", "tcp:41002", "tcp:6790"))
	gone := writeRecord(t, home, dead("S1", "tcp:41003", "tcp:6790"))
	liveRec := forwardRecord{V: 1, Serial: "S1", Local: "tcp:41004", Remote: "tcp:6790", PID: self.PID, ProcStart: self.CreatedMs}
	live := writeRecord(t, home, liveRec)
	other := writeRecord(t, home, dead("S2", "tcp:41005", "tcp:6790"))

	adb := NewADB("adb", dev, WithHome(home))
	removed, err := adb.ReclaimDeadForwards(context.Background(), "S1")
	if err != nil {
		t.Fatalf("ReclaimDeadForwards: %v", err)
	}
	if got := strings.Join(removed, ","); got != "localabstract:fahis_ime_v1_0,tcp:41000" {
		t.Fatalf("removed %q", got)
	}
	var removes []string
	for _, c := range dev.snapshot() {
		if argsHave(c, "forward", "--remove") {
			removes = append(removes, strings.Join(c, " "))
		}
	}
	if got := strings.Join(removes, "|"); got != "-s S1 forward --remove localabstract:fahis_ime_v1_0|-s S1 forward --remove tcp:41000" {
		t.Fatalf("remove calls %q", got)
	}
	for local, want := range map[string]fakeFwd{
		"tcp:41001": {"S9", "tcp:6790"}, "tcp:41002": {"S1", "tcp:5000"}, "tcp:41004": {"S1", "tcp:6790"}, "tcp:41005": {"S2", "tcp:6790"},
	} {
		if f, ok := dev.forward(local); !ok || f != want {
			t.Fatalf("forward %s changed: %+v ok=%v", local, f, ok)
		}
	}
	for _, p := range []string{ime, uia, taken, changed, gone} {
		if exists(p) {
			t.Fatalf("dead owner's record %s kept", filepath.Base(p))
		}
	}
	if !exists(live) {
		t.Fatal("live owner's record deleted")
	}
	if !exists(other) {
		t.Fatal("another serial's record deleted")
	}
	if n := dev.countCalls(func(c []string) bool { return strings.Join(c, " ") == "forward --list" }); n != 1 {
		t.Fatalf("forward --list calls = %d, want 1", n)
	}
}

// A failed removal keeps the record so the next session retries; a malformed record is reported and skipped
// without stopping the others.
func TestReclaimKeepsRecordOnFailureAndSkipsMalformed(t *testing.T) {
	home := t.TempDir()
	self, err := session.CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	dev := newFakeDevice()
	dev.forwards["tcp:41000"] = fakeFwd{"S1", "tcp:6790"}
	dev.failRemove = 1
	rec := writeRecord(t, home, forwardRecord{V: 1, Serial: "S1", Local: "tcp:41000", Remote: "tcp:6790", PID: self.PID, ProcStart: 1})
	bad := filepath.Join(filepath.Dir(rec), "tcp%3A41009.json")
	if err := os.WriteFile(bad, []byte(`{"v":1,"serial":`), 0o600); err != nil {
		t.Fatal(err)
	}
	misnamed := filepath.Join(filepath.Dir(rec), "tcp%3A41010.json")
	data, _ := json.Marshal(forwardRecord{V: 1, Serial: "S1", Local: "tcp:41011", Remote: "tcp:6790", PID: self.PID, ProcStart: 1})
	if err := os.WriteFile(misnamed, data, 0o600); err != nil {
		t.Fatal(err)
	}

	adb := NewADB("adb", dev, WithHome(home))
	removed, err := adb.ReclaimDeadForwards(context.Background(), "S1")
	if err == nil || !strings.Contains(err.Error(), "malformed") || !strings.Contains(err.Error(), "does not match") || !strings.Contains(err.Error(), "transient") {
		t.Fatalf("want the removal failure and both bad records reported, got %v", err)
	}
	if len(removed) != 0 || !exists(rec) {
		t.Fatalf("removed=%v, record kept=%v", removed, exists(rec))
	}
	if !exists(bad) || !exists(misnamed) {
		t.Fatal("unreadable records were deleted")
	}
	// The next session retries and succeeds.
	removed, err = adb.ReclaimDeadForwards(context.Background(), "S1")
	if len(removed) != 1 || exists(rec) {
		t.Fatalf("retry: removed=%v err=%v record kept=%v", removed, err, exists(rec))
	}
	if _, ok := dev.forward("tcp:41000"); ok {
		t.Fatal("forward still there after the retry")
	}
}
