package download

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func withAllowedHost(t *testing.T, rawURL string) {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	orig := append([]string(nil), AllowedHosts...)
	AllowedHosts = append(orig, u.Host)
	t.Cleanup(func() {
		AllowedHosts = orig
	})
}

func TestFetchSuccessAndCacheHit(t *testing.T) {
	payload := []byte("verified artifact payload")
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	withAllowedHost(t, srv.URL)

	dest := filepath.Join(t.TempDir(), "nested", "artifact.apk")
	req := Request{
		URL:      srv.URL + "/artifact.apk",
		SHA256:   sha256Hex(payload),
		MaxBytes: int64(len(payload)),
		Dest:     dest,
	}

	if err := Fetch(context.Background(), srv.Client(), req); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d, want 1", hits.Load())
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("got %q, want %q", got, payload)
	}

	// Second call must hit cache without network.
	if err := Fetch(context.Background(), srv.Client(), req); err != nil {
		t.Fatalf("cached Fetch: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits after cache hit = %d, want 1", hits.Load())
	}
}

func TestFetchRejectsHTTPAndDisallowedHost(t *testing.T) {
	payload := []byte("hello")
	dest := filepath.Join(t.TempDir(), "a.bin")

	err := Fetch(context.Background(), http.DefaultClient, Request{
		URL:      "http://github.com/org/repo/releases/download/v1/a.bin",
		SHA256:   sha256Hex(payload),
		MaxBytes: 1024,
		Dest:     dest,
	})
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("http code = %v, want %v (err=%v)", errcode.CodeOf(err), errcode.PolicyDenied, err)
	}

	err = Fetch(context.Background(), http.DefaultClient, Request{
		URL:      "https://evil.example.com/a.bin",
		SHA256:   sha256Hex(payload),
		MaxBytes: 1024,
		Dest:     dest,
	})
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("disallowed host code = %v, want %v (err=%v)", errcode.CodeOf(err), errcode.PolicyDenied, err)
	}
}

func TestFetchRedirects(t *testing.T) {
	payload := []byte("redirected payload")

	t.Run("allowed redirects up to 5 succeed", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/r0":
				http.Redirect(w, r, "/r1", http.StatusFound)
			case "/r1":
				http.Redirect(w, r, "/r2", http.StatusFound)
			case "/r2":
				http.Redirect(w, r, "/r3", http.StatusFound)
			case "/r3":
				http.Redirect(w, r, "/r4", http.StatusFound)
			case "/r4":
				http.Redirect(w, r, "/final", http.StatusFound)
			default:
				_, _ = w.Write(payload)
			}
		}))
		defer srv.Close()
		withAllowedHost(t, srv.URL)

		dest := filepath.Join(t.TempDir(), "ok.bin")
		err := Fetch(context.Background(), srv.Client(), Request{
			URL:      srv.URL + "/r0",
			SHA256:   sha256Hex(payload),
			MaxBytes: 1024,
			Dest:     dest,
		})
		if err != nil {
			t.Fatalf("Fetch 5 redirects: %v", err)
		}
	})

	t.Run("more than 5 redirects rejected", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/r0":
				http.Redirect(w, r, "/r1", http.StatusFound)
			case "/r1":
				http.Redirect(w, r, "/r2", http.StatusFound)
			case "/r2":
				http.Redirect(w, r, "/r3", http.StatusFound)
			case "/r3":
				http.Redirect(w, r, "/r4", http.StatusFound)
			case "/r4":
				http.Redirect(w, r, "/r5", http.StatusFound)
			case "/r5":
				http.Redirect(w, r, "/final", http.StatusFound)
			default:
				_, _ = w.Write(payload)
			}
		}))
		defer srv.Close()
		withAllowedHost(t, srv.URL)

		dest := filepath.Join(t.TempDir(), "too-many.bin")
		err := Fetch(context.Background(), srv.Client(), Request{
			URL:      srv.URL + "/r0",
			SHA256:   sha256Hex(payload),
			MaxBytes: 1024,
			Dest:     dest,
		})
		if errcode.CodeOf(err) != errcode.PolicyDenied {
			t.Fatalf("code = %v, want %v (err=%v)", errcode.CodeOf(err), errcode.PolicyDenied, err)
		}
	})

	t.Run("redirect to disallowed host rejected", func(t *testing.T) {
		disallowed := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(payload)
		}))
		defer disallowed.Close()

		allowed := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, disallowed.URL+"/evil.bin", http.StatusFound)
		}))
		defer allowed.Close()
		withAllowedHost(t, allowed.URL)

		dest := filepath.Join(t.TempDir(), "disallowed.bin")
		err := Fetch(context.Background(), allowed.Client(), Request{
			URL:      allowed.URL + "/start",
			SHA256:   sha256Hex(payload),
			MaxBytes: 1024,
			Dest:     dest,
		})
		if errcode.CodeOf(err) != errcode.PolicyDenied {
			t.Fatalf("code = %v, want %v (err=%v)", errcode.CodeOf(err), errcode.PolicyDenied, err)
		}
	})
}

func TestFetchOversizeAndMismatchCleanUpPartial(t *testing.T) {
	payload := []byte("0123456789abcdef")
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	withAllowedHost(t, srv.URL)

	t.Run("oversize", func(t *testing.T) {
		dest := filepath.Join(t.TempDir(), "big.bin")
		err := Fetch(context.Background(), srv.Client(), Request{
			URL:      srv.URL + "/big.bin",
			SHA256:   sha256Hex(payload),
			MaxBytes: int64(len(payload) - 1),
			Dest:     dest,
		})
		if err == nil {
			t.Fatal("expected oversize error, got nil")
		}
		if _, statErr := os.Stat(dest + ".partial"); !os.IsNotExist(statErr) {
			t.Fatalf("expected partial file to be removed, stat err = %v", statErr)
		}
		if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
			t.Fatalf("expected dest file not to exist, stat err = %v", statErr)
		}
	})

	t.Run("checksum mismatch", func(t *testing.T) {
		dest := filepath.Join(t.TempDir(), "bad.bin")
		err := Fetch(context.Background(), srv.Client(), Request{
			URL:      srv.URL + "/bad.bin",
			SHA256:   strings.Repeat("0", 64),
			MaxBytes: 1024,
			Dest:     dest,
		})
		if errcode.CodeOf(err) != errcode.PolicyDenied {
			t.Fatalf("code = %v, want %v (err=%v)", errcode.CodeOf(err), errcode.PolicyDenied, err)
		}
		if !strings.Contains(err.Error(), "checksum mismatch") {
			t.Fatalf("error %q does not contain 'checksum mismatch'", err.Error())
		}
		if _, statErr := os.Stat(dest + ".partial"); !os.IsNotExist(statErr) {
			t.Fatalf("expected partial file to be removed, stat err = %v", statErr)
		}
		if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
			t.Fatalf("expected dest file not to exist, stat err = %v", statErr)
		}
	})
}
