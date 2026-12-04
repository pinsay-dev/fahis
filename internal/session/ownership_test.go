package session

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestOwnershipStoreCRUD(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "owned")
	store := OwnershipStore{Dir: dir}

	now := time.Now().UTC().Truncate(time.Second)
	rec := Ownership{
		Kind:      "android-emulator",
		Resource:  "emulator-5556",
		Name:      "Pixel_8",
		Process:   ProcessIdentity{PID: 12345, CreatedMs: 1700000000000},
		Owner:     ProcessIdentity{PID: 54321, CreatedMs: 1700000000100},
		SessionID: "sess_01",
		StartedAt: now,
	}

	if err := store.Put(rec); err != nil {
		t.Fatalf("Put: %v", err)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, "android-emulator-emulator-5556.json"))
		if err != nil {
			t.Fatalf("stat record: %v", err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("record mode = %o, want 0600", got)
		}
		dirInfo, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat dir: %v", err)
		}
		if got := dirInfo.Mode().Perm(); got != 0o700 {
			t.Fatalf("dir mode = %o, want 0700", got)
		}
	}

	got, ok, err := store.Get("android-emulator", "emulator-5556")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !ok {
		t.Fatal("Get returned ok=false, want true")
	}
	if got != rec {
		t.Fatalf("Get mismatch:\ngot:  %+v\nwant: %+v", got, rec)
	}

	list, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0] != rec {
		t.Fatalf("List = %+v, want [%+v]", list, rec)
	}

	if err := store.Delete("android-emulator", "emulator-5556"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, ok, err = store.Get("android-emulator", "emulator-5556")
	if err != nil {
		t.Fatalf("Get after Delete: %v", err)
	}
	if ok {
		t.Fatal("Get after Delete returned ok=true, want false")
	}

	list, err = store.List()
	if err != nil {
		t.Fatalf("List after Delete: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("List after Delete = %+v, want empty", list)
	}
}

func TestOwnershipInvalidResource(t *testing.T) {
	store := OwnershipStore{Dir: t.TempDir()}

	invalid := []string{
		"",
		"../escape",
		"a/b",
		"emulator 5556",
		strings.Repeat("a", 129),
	}
	for _, res := range invalid {
		err := store.Put(Ownership{Kind: "android-emulator", Resource: res})
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("Put(resource=%q) code = %q, want %q", res, errcode.CodeOf(err), errcode.InvalidInput)
		}
		if _, _, err := store.Get("android-emulator", res); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("Get(resource=%q) code = %q, want %q", res, errcode.CodeOf(err), errcode.InvalidInput)
		}
		if err := store.Delete("android-emulator", res); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("Delete(resource=%q) code = %q, want %q", res, errcode.CodeOf(err), errcode.InvalidInput)
		}
	}
}

func TestProcessIdentityAlive(t *testing.T) {
	id, err := CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		t.Fatalf("CurrentIdentity(self): %v", err)
	}
	if !id.Alive() {
		t.Fatalf("self identity %+v reported Alive()=false", id)
	}

	reused := id
	reused.CreatedMs++
	if reused.Alive() {
		t.Fatalf("modified CreatedMs identity %+v reported Alive()=true", reused)
	}
}
