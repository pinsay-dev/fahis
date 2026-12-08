package testingbot_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testingbot"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

func newAPI(s *tbtest.Server) *testingbot.API {
	return &testingbot.API{BaseURL: s.APIURL(), Creds: testingbot.Credentials{Key: s.Key, Secret: s.Secret}}
}

func wantCode(t *testing.T, err error, code errcode.Code) *errcode.Error {
	t.Helper()
	e, ok := errcode.As(err)
	if !ok || e.Code != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
	return e
}

func TestUser(t *testing.T) {
	s := tbtest.New(t)
	u, err := newAPI(s).User(context.Background())
	if err != nil || u.Plan != "Free Trial" || u.MaxConcurrentMobile != 1 || u.Seconds != 3600 {
		t.Fatalf("User = %+v, %v", u, err)
	}
	for _, r := range s.Requests {
		if !r.Auth {
			t.Fatalf("request %s %s had no accepted auth", r.Method, r.Path)
		}
	}
}

func TestDevices(t *testing.T) {
	s := tbtest.New(t)
	s.Devices = append(s.Devices, testingbot.Device{ID: 99, Name: "iPhone 15", PlatformName: "iOS", Version: "17", Available: true})
	a := newAPI(s)
	ctx := context.Background()
	all, err := a.Devices(ctx, "", false)
	if err != nil || len(all) != 3 {
		t.Fatalf("all = %v, %v", all, err)
	}
	and, err := a.Devices(ctx, "ANDROID", false)
	if err != nil || len(and) != 2 {
		t.Fatalf("android = %v, %v", and, err)
	}
	ios, err := a.Devices(ctx, "ios", true)
	if err != nil || len(ios) != 1 || ios[0].ID != 99 {
		t.Fatalf("ios available = %v, %v", ios, err)
	}
	av, err := a.Devices(ctx, "android", true)
	if err != nil || len(av) != 1 || av[0].Name != "Galaxy S23" {
		t.Fatalf("android available = %v, %v", av, err)
	}
}

func TestDevice(t *testing.T) {
	s := tbtest.New(t)
	d, err := newAPI(s).Device(context.Background(), 46)
	if err != nil || d.Name != "Pixel 8" || d.ModelNumber != "GKWS6" || d.Available {
		t.Fatalf("Device = %+v, %v", d, err)
	}
	_, err = newAPI(s).Device(context.Background(), 1)
	wantCode(t, err, errcode.InvalidInput)
}

func TestUploadSendsExactBytes(t *testing.T) {
	s := tbtest.New(t)
	data := []byte("PK\x03\x04 not really an apk \x00\xff\r\n--boundary-ish")
	p := filepath.Join(t.TempDir(), "app.apk")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	u, err := newAPI(s).Upload(context.Background(), p)
	if err != nil || u != "tb://tbtest1" {
		t.Fatalf("Upload = %q, %v", u, err)
	}
	if len(s.Uploads) != 1 || string(s.Uploads[0]) != string(data) {
		t.Fatalf("uploads = %q", s.Uploads)
	}
	_, err = newAPI(s).Upload(context.Background(), filepath.Join(t.TempDir(), "missing.apk"))
	wantCode(t, err, errcode.InvalidInput)
}

func TestUpdateTest(t *testing.T) {
	s := tbtest.New(t)
	a := newAPI(s)
	no, yes := false, true
	err := a.UpdateTest(context.Background(), "sid-1", testingbot.TestUpdate{
		Name: "t", StatusMessage: "1 failed", Build: "b1", Success: &no, Groups: []string{"fahis", "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.UpdateTest(context.Background(), "sid-1", testingbot.TestUpdate{Name: "only name"}); err != nil {
		t.Fatal(err)
	}
	if err := a.UpdateTest(context.Background(), "sid-1", testingbot.TestUpdate{Success: &yes}); err != nil {
		t.Fatal(err)
	}
	if len(s.Updates) != 3 {
		t.Fatalf("updates = %v", s.Updates)
	}
	f := s.Updates[0]
	if f.Get("test[success]") != "0" || f.Get("test[name]") != "t" || f.Get("test[status_message]") != "1 failed" ||
		f.Get("test[build]") != "b1" || f.Get("groups") != "fahis,x" {
		t.Fatalf("form 0 = %v", f)
	}
	if _, has := s.Updates[1]["test[success]"]; has {
		t.Fatalf("nil Success must send no test[success]: %v", s.Updates[1])
	}
	if s.Updates[2].Get("test[success]") != "1" {
		t.Fatalf("form 2 = %v", s.Updates[2])
	}
}

func TestTestID(t *testing.T) {
	s := tbtest.New(t)
	id, err := newAPI(s).TestID(context.Background(), "sid-1")
	if err != nil || id != 56214036 {
		t.Fatalf("TestID = %d, %v", id, err)
	}
}

func TestUnauthorized(t *testing.T) {
	s := tbtest.New(t)
	a := &testingbot.API{BaseURL: s.APIURL(), Creds: testingbot.Credentials{Key: "bad", Secret: "creds"}}
	_, err := a.User(context.Background())
	e := wantCode(t, err, errcode.PrerequisiteMissing)
	if e.Message != "TestingBot rejected the credentials (HTTP 401)" {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestServerErrorRedactsSecret(t *testing.T) {
	const secret = "s3cr3t-value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"message":"boom for key mykey and ` + secret + `"}`))
	}))
	defer srv.Close()
	a := &testingbot.API{BaseURL: srv.URL, Creds: testingbot.Credentials{Key: "mykey", Secret: secret}}
	_, err := a.User(context.Background())
	e := wantCode(t, err, errcode.DriverError)
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "mykey") || !strings.Contains(e.Message, "<redacted>") {
		t.Fatalf("error leaks or is not redacted: %v", err)
	}
	if !strings.HasPrefix(e.Message, "testingbot user: HTTP 500: ") {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestOtherStatuses(t *testing.T) {
	long := strings.Repeat("x", 500)
	status := 404
	body := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	a := &testingbot.API{BaseURL: srv.URL, Creds: testingbot.Credentials{Key: "key-abc123", Secret: "secret-xyz789"}}
	_, err := a.User(context.Background())
	if e := wantCode(t, err, errcode.InvalidInput); e.Message != "testingbot user: not found (HTTP 404)" {
		t.Fatalf("message = %q", e.Message)
	}
	status, body = 502, "bad\x01gate\nway "+long
	_, err = a.User(context.Background())
	e := wantCode(t, err, errcode.DriverError)
	if !strings.HasPrefix(e.Message, "testingbot user: HTTP 502: bad gate way ") || len(e.Message) > len("testingbot user: HTTP 502: ")+200 {
		t.Fatalf("message = %q", e.Message)
	}
	status, body = 302, ""
	_, err = a.User(context.Background())
	wantCode(t, err, errcode.DriverError) // redirects are not followed
}

func TestTransportErrorHasNoURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	a := &testingbot.API{BaseURL: url, Creds: testingbot.Credentials{Key: "key-abc123", Secret: "secret-xyz789"}}
	_, err := a.User(context.Background())
	e := wantCode(t, err, errcode.DriverError)
	if strings.Contains(e.Message, url) || !strings.HasPrefix(e.Message, "testingbot user: ") {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestBadEndpointRefusedBeforeRequest(t *testing.T) {
	a := &testingbot.API{BaseURL: "http://example.com/v1", Creds: testingbot.Credentials{Key: "key-abc123", Secret: "secret-xyz789"}}
	_, err := a.User(context.Background())
	if e := wantCode(t, err, errcode.InvalidInput); e.Message != "testingbot.apiUrl: must be https:// (http only for loopback)" {
		t.Fatalf("message = %q", e.Message)
	}
}
