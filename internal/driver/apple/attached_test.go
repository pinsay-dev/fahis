package apple

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestCreateAttachedSessionSendsEmptyAlwaysMatch(t *testing.T) {
	f := newFakeWDA(t)
	c, err := NewClient(f.srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.CreateAttachedSession(t.Context())
	if err != nil || id != fakeSession {
		t.Fatalf("CreateAttachedSession = %q, %v", id, err)
	}
	if c.SessionID() != fakeSession {
		t.Fatalf("session id not stored: %q", c.SessionID())
	}
	r := f.last()
	if r.Method != "POST" || r.Path != "/session" {
		t.Fatalf("request = %+v", r)
	}
	var body struct {
		Capabilities struct {
			AlwaysMatch map[string]any `json:"alwaysMatch"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
		t.Fatal(err)
	}
	if body.Capabilities.AlwaysMatch == nil || len(body.Capabilities.AlwaysMatch) != 0 {
		t.Fatalf("alwaysMatch = %v, want empty object (body %s)", body.Capabilities.AlwaysMatch, r.Body)
	}
}

func fakeVerifiedSource(t *testing.T, cache string, src LockedSource, hash string, project bool) {
	t.Helper()
	dir := filepath.Join(cache, "wda", src.Version)
	if project {
		if err := os.MkdirAll(filepath.Join(dir, "package", wdaProject), 0o755); err != nil {
			t.Fatal(err)
		}
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".verified"), []byte(hash+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestVerifiedWDASource(t *testing.T) {
	src := WDASource
	cache := t.TempDir()
	if _, err := VerifiedWDASource(cache, src); errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("empty cache: %v", err)
	}
	fakeVerifiedSource(t, cache, src, src.SHA256, true)
	got, err := VerifiedWDASource(cache, src)
	if err != nil || got != filepath.Join(cache, "wda", src.Version, "package") {
		t.Fatalf("verified: %q, %v", got, err)
	}

	wrong := t.TempDir()
	fakeVerifiedSource(t, wrong, src, "deadbeef", true)
	if _, err := VerifiedWDASource(wrong, src); errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("wrong hash: %v", err)
	}

	noProj := t.TempDir()
	fakeVerifiedSource(t, noProj, src, src.SHA256, false)
	if _, err := VerifiedWDASource(noProj, src); errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("missing project: %v", err)
	}
}

func TestWDADerivedData(t *testing.T) {
	if got, want := WDADerivedData("/c", WDASource, driver.IOS), filepath.Join("/c", "wda", WDASource.Version, "dd-ios"); got != want {
		t.Fatalf("ios = %q", got)
	}
	if got, want := WDADerivedData("/c", WDASource, driver.TVOS), filepath.Join("/c", "wda", WDASource.Version, "dd-tvos"); got != want {
		t.Fatalf("tvos = %q", got)
	}
}

func TestWDABuildBuilt(t *testing.T) {
	dd := t.TempDir()
	b := WDABuild{DerivedData: dd}
	if b.Built(driver.IOS) || b.Built(driver.TVOS) || b.Built(driver.Android) {
		t.Fatal("empty derived data reported built")
	}
	prod := filepath.Join(dd, "Build", "Products")
	if err := os.MkdirAll(prod, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(prod, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("WebDriverAgentRunner_tvOS_appletvsimulator27.2-arm64.xctestrun")
	if b.Built(driver.IOS) || !b.Built(driver.TVOS) {
		t.Fatalf("tvos file only: ios=%v tvos=%v", b.Built(driver.IOS), b.Built(driver.TVOS))
	}
	write("WebDriverAgentRunner_iphonesimulator27.2-arm64.xctestrun")
	if !b.Built(driver.IOS) {
		t.Fatal("ios xctestrun not seen")
	}
	if (WDABuild{}).Built(driver.IOS) {
		t.Fatal("no derived data reported built")
	}
}
