package session

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func liveRecord(t *testing.T, resource string) Ownership {
	t.Helper()
	self, err := CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		t.Fatalf("CurrentIdentity: %v", err)
	}
	return Ownership{Kind: "android-emulator", Resource: resource, Name: "fahis-api-34", ConsolePort: 5556, Process: self, Owner: self, StartedAt: time.Now().UTC()}
}

// Finding 2: a record copied to another resource's file name is not trusted for that resource.
func TestOwnershipGetRejectsCopiedRecord(t *testing.T) {
	dir := t.TempDir()
	store := OwnershipStore{Dir: dir}
	if err := store.Put(liveRecord(t, "emulator-5556")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "android-emulator-emulator-5556.json"))
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "android-emulator-emulator-5554.json")
	if err := os.WriteFile(copied, data, 0o600); err != nil {
		t.Fatal(err)
	}
	_, ok, err := store.Get("android-emulator", "emulator-5554")
	if errcode.CodeOf(err) != errcode.PolicyDenied || ok {
		t.Fatalf("Get copied record: ok=%v code=%v err=%v, want POLICY_DENIED", ok, errcode.CodeOf(err), err)
	}
	if _, err := os.Stat(copied); err != nil {
		t.Fatalf("rejected record must be kept: %v", err)
	}
	if _, err := store.List(); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("List with copied record: code=%v err=%v, want POLICY_DENIED", errcode.CodeOf(err), err)
	}
}

// Finding 2: a symlinked record is never read, even when it points at a valid record for the same resource.
func TestOwnershipGetRejectsSymlinkedRecord(t *testing.T) {
	tmp := t.TempDir()
	elsewhere := OwnershipStore{Dir: filepath.Join(tmp, "elsewhere")}
	if err := elsewhere.Put(liveRecord(t, "emulator-5554")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	store := OwnershipStore{Dir: filepath.Join(tmp, "owned")}
	if err := os.MkdirAll(store.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(store.Dir, "android-emulator-emulator-5554.json")
	if err := os.Symlink(filepath.Join(elsewhere.Dir, "android-emulator-emulator-5554.json"), link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	_, ok, err := store.Get("android-emulator", "emulator-5554")
	if errcode.CodeOf(err) != errcode.PolicyDenied || ok {
		t.Fatalf("Get symlinked record: ok=%v code=%v err=%v, want POLICY_DENIED", ok, errcode.CodeOf(err), err)
	}
	if _, err := store.List(); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("List with symlinked record: code=%v err=%v, want POLICY_DENIED", errcode.CodeOf(err), err)
	}
}

func TestOwnershipGetRejectsMalformedRecords(t *testing.T) {
	cases := map[string]string{
		"duplicate member": `{"kind":"android-emulator","resource":"emulator-5554","resource":"emulator-5554","name":"a","process":{"pid":1,"createdMs":1},"owner":{"pid":1,"createdMs":1},"startedAt":"2026-12-03T00:00:00Z"}`,
		"case variant":     `{"kind":"android-emulator","Resource":"emulator-5554","name":"a","process":{"pid":1,"createdMs":1},"owner":{"pid":1,"createdMs":1},"startedAt":"2026-12-03T00:00:00Z"}`,
		"unknown member":   `{"kind":"android-emulator","resource":"emulator-5554","name":"a","extra":1,"process":{"pid":1,"createdMs":1},"owner":{"pid":1,"createdMs":1},"startedAt":"2026-12-03T00:00:00Z"}`,
		"no process":       `{"kind":"android-emulator","resource":"emulator-5554","name":"a","owner":{"pid":1,"createdMs":1},"startedAt":"2026-12-03T00:00:00Z"}`,
		"wrong kind":       `{"kind":"other","resource":"emulator-5554","name":"a","process":{"pid":1,"createdMs":1},"owner":{"pid":1,"createdMs":1},"startedAt":"2026-12-03T00:00:00Z"}`,
		"trailing data":    `{"kind":"android-emulator","resource":"emulator-5554","name":"a","process":{"pid":1,"createdMs":1},"owner":{"pid":1,"createdMs":1},"startedAt":"2026-12-03T00:00:00Z"} {}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			store := OwnershipStore{Dir: t.TempDir()}
			if err := os.WriteFile(filepath.Join(store.Dir, "android-emulator-emulator-5554.json"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			_, ok, err := store.Get("android-emulator", "emulator-5554")
			if errcode.CodeOf(err) != errcode.PolicyDenied || ok {
				t.Fatalf("ok=%v code=%v err=%v, want POLICY_DENIED", ok, errcode.CodeOf(err), err)
			}
		})
	}
}

// Finding 2: a console-port claim is exclusive across holders; a stale claim (dead holder) is reclaimed.
func TestOwnershipClaimExclusiveAndStale(t *testing.T) {
	store := OwnershipStore{Dir: t.TempDir()}
	release, ok, err := store.Claim("android-emulator", "emulator-5554")
	if err != nil || !ok {
		t.Fatalf("first Claim: ok=%v err=%v", ok, err)
	}
	if _, ok, err := store.Claim("android-emulator", "emulator-5554"); err != nil || ok {
		t.Fatalf("competing Claim: ok=%v err=%v, want ok=false", ok, err)
	}
	if err := release(); err != nil {
		t.Fatalf("release: %v", err)
	}
	release2, ok, err := store.Claim("android-emulator", "emulator-5554")
	if err != nil || !ok {
		t.Fatalf("Claim after release: ok=%v err=%v", ok, err)
	}
	_ = release2()

	// A claim left by a process that is gone (same pid, other start time) is stale.
	self, _ := CurrentIdentity(int32(os.Getpid()))
	self.CreatedMs++
	stale := `{"kind":"android-emulator","resource":"emulator-5556","owner":{"pid":` + strconv.Itoa(int(self.PID)) + `,"createdMs":` + strconv.FormatInt(self.CreatedMs, 10) + `}}`
	if err := os.WriteFile(filepath.Join(store.Dir, "android-emulator-emulator-5556.claim"), []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}
	release3, ok, err := store.Claim("android-emulator", "emulator-5556")
	if err != nil || !ok {
		t.Fatalf("Claim over stale claim: ok=%v err=%v", ok, err)
	}
	_ = release3()

	// Claims are not ownership records.
	if recs, err := store.List(); err != nil || len(recs) != 0 {
		t.Fatalf("List = %v, %v; want no records", recs, err)
	}
}
