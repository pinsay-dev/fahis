package download

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// roundTripFunc lets tests serve responses without opening sockets.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// stagedBody returns data on its first Read, then calls after() before reporting EOF.
type stagedBody struct {
	data  []byte
	sent  bool
	after func()
}

func (b *stagedBody) Read(p []byte) (int, error) {
	if !b.sent {
		b.sent = true
		return copy(p, b.data), nil
	}
	if b.after != nil {
		b.after()
		b.after = nil
	}
	return 0, io.EOF
}

func (b *stagedBody) Close() error { return nil }

func okResponse(r *http.Request, body io.ReadCloser) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: body, Header: http.Header{}, Request: r}
}

func waitOrFail(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Errorf("timed out waiting for %s", what)
	}
}

// Finding 1: two fetches of the same Dest, one serving GOOD bytes and one serving EVIL bytes of the same length,
// interleaved so that B writes while A is between hashing and publishing. The published file must never hold
// bytes that were not verified.
func TestFetchConcurrentNeverPublishesUnverifiedBytes(t *testing.T) {
	good := []byte(strings.Repeat("G", 4096))
	evil := []byte(strings.Repeat("E", 4096))
	dest := filepath.Join(t.TempDir(), "cache", "artifact.apk")

	aWrote := make(chan struct{})
	bWrote := make(chan struct{})
	aDone := make(chan struct{})

	newClient := func(body io.ReadCloser) *http.Client {
		return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return okResponse(r, body), nil
		})}
	}
	req := Request{URL: "https://github.com/o/r/a.apk", SHA256: sha256Hex(good), MaxBytes: int64(len(good)), Dest: dest}

	var wg sync.WaitGroup
	var aErr, bErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		body := &stagedBody{data: good, after: func() {
			close(aWrote)
			waitOrFail(t, bWrote, "B to write")
		}}
		aErr = Fetch(context.Background(), newClient(body), req)
		close(aDone)
	}()
	waitOrFail(t, aWrote, "A to write")
	wg.Add(1)
	go func() {
		defer wg.Done()
		body := &stagedBody{data: evil, after: func() {
			close(bWrote)
			waitOrFail(t, aDone, "A to finish")
		}}
		bErr = Fetch(context.Background(), newClient(body), req)
	}()
	wg.Wait()

	if aErr != nil {
		t.Fatalf("A (good bytes) Fetch: %v", aErr)
	}
	if errcode.CodeOf(bErr) != errcode.PolicyDenied {
		t.Fatalf("B (evil bytes) code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(bErr), bErr)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != string(good) {
		t.Fatalf("published bytes are not the verified bytes (first byte %q)", got[:1])
	}
	assertNoTempFiles(t, filepath.Dir(dest))
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".dl-") || strings.HasSuffix(e.Name(), ".partial") {
			t.Fatalf("temporary file left behind: %s", e.Name())
		}
	}
}

func fakeClient(payload []byte) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return okResponse(r, io.NopCloser(strings.NewReader(string(payload)))), nil
	})}
}

// Finding 1: a pre-planted ".partial" symlink must never be written through.
func TestFetchDoesNotFollowPartialSymlink(t *testing.T) {
	payload := []byte("verified payload")
	tmp := t.TempDir()
	outside := filepath.Join(tmp, "outside.txt")
	if err := os.WriteFile(outside, []byte("OUTSIDE"), 0o600); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(tmp, "cache")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(cache, "a.apk")
	if err := os.Symlink(outside, dest+".partial"); err != nil {
		t.Skipf("symlink: %v", err)
	}
	req := Request{URL: "https://github.com/o/r/a.apk", SHA256: sha256Hex(payload), MaxBytes: int64(len(payload)), Dest: dest}
	if err := Fetch(context.Background(), fakeClient(payload), req); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if b, _ := os.ReadFile(outside); string(b) != "OUTSIDE" {
		t.Fatalf("outside file was overwritten: %q", b)
	}
	assertRegularWith(t, dest, payload)
}

// Finding 1: a symlink at the final name is replaced, never followed, and never counted as a cache hit even when
// its target holds the expected bytes.
func TestFetchReplacesFinalNameSymlink(t *testing.T) {
	payload := []byte("verified payload")
	for _, tc := range []struct {
		name    string
		outside []byte
	}{
		{"target with other bytes", []byte("OUTSIDE")},
		{"target with the expected bytes", payload},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tmp := t.TempDir()
			outside := filepath.Join(tmp, "outside.bin")
			if err := os.WriteFile(outside, tc.outside, 0o600); err != nil {
				t.Fatal(err)
			}
			cache := filepath.Join(tmp, "cache")
			if err := os.MkdirAll(cache, 0o700); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(cache, "a.apk")
			if err := os.Symlink(outside, dest); err != nil {
				t.Skipf("symlink: %v", err)
			}
			hits := 0
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hits++
				return okResponse(r, io.NopCloser(strings.NewReader(string(payload)))), nil
			})}
			req := Request{URL: "https://github.com/o/r/a.apk", SHA256: sha256Hex(payload), MaxBytes: int64(len(payload)), Dest: dest}
			if err := Fetch(context.Background(), client, req); err != nil {
				t.Fatalf("Fetch: %v", err)
			}
			if hits != 1 {
				t.Fatalf("network hits = %d, want 1 (a symlink is never a cache hit)", hits)
			}
			if b, _ := os.ReadFile(outside); string(b) != string(tc.outside) {
				t.Fatalf("outside file changed: %q", b)
			}
			assertRegularWith(t, dest, payload)
		})
	}
}

// Findings 1 and 3: a symlinked directory between Root and Dest is refused and nothing is written through it.
func TestFetchRefusesParentSymlinkUnderRoot(t *testing.T) {
	payload := []byte("verified payload")
	tmp := t.TempDir()
	outsideDir := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(outsideDir, 0o700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(tmp, "cache")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "uia2")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	dest := filepath.Join(root, "uia2", "v1", "a.apk")
	req := Request{URL: "https://github.com/o/r/a.apk", SHA256: sha256Hex(payload), MaxBytes: int64(len(payload)), Dest: dest, Root: root}
	err := Fetch(context.Background(), fakeClient(payload), req)
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
	}
	entries, _ := os.ReadDir(outsideDir)
	if len(entries) != 0 {
		t.Fatalf("wrote %d entries through the parent symlink", len(entries))
	}
}

// Finding 3: a Dest that escapes Root is refused before any network call.
func TestFetchRefusesDestOutsideRoot(t *testing.T) {
	payload := []byte("p")
	tmp := t.TempDir()
	root := filepath.Join(tmp, "cache")
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("network must not be used")
	})}
	req := Request{URL: "https://github.com/o/r/a.apk", SHA256: sha256Hex(payload), MaxBytes: 1, Dest: filepath.Join(root, "..", "outside", "a.apk"), Root: root}
	if err := Fetch(context.Background(), client, req); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "outside")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside directory was created: %v", err)
	}
}

func assertRegularWith(t *testing.T, path string, want []byte) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("Lstat: %v", err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("%s mode = %v, want a regular file", path, info.Mode())
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("content = %q, want %q", got, want)
	}
}
