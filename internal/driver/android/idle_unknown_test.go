package android

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// idleServer applies every waitForIdleTimeout POST, then loses the reply while failReply(value) says so. It logs
// each settings POST ("set N") and each /source read ("source at N", N the value the server then ran at).
func newIdleDriver(t *testing.T, failReply func(v int) bool, log *[]string) *Driver {
	t.Helper()
	applied := UIA2DefaultIdleTimeoutMs
	rt := apkRoundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/appium/settings") {
			var b struct {
				Settings map[string]int `json:"settings"`
			}
			if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
				return nil, err
			}
			v := b.Settings["waitForIdleTimeout"]
			*log = append(*log, "set "+itoa(v))
			applied = v
			if failReply(v) {
				return nil, errors.New("connection reset after applying settings")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"value":null}`)), Header: http.Header{}, Request: r}, nil
		}
		*log = append(*log, "source at "+itoa(applied))
		return sourceTransport{string(readSyntheticFixture(t, "login_ar.xml"))}.RoundTrip(r)
	})
	runner := &driverFakeRunner{handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
		if strings.Contains(strings.Join(args, " "), "dumpsys window windows") {
			return readDumpsysFixture(t), nil, nil
		}
		return []byte("en-US\n"), nil, nil
	}}
	return New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", Platform: driver.Android,
		UIA2: &UIA2{BaseURL: "http://127.0.0.1:1/wd/hub", SessionID: "sess-1", Transport: rt}})
}

func TestIdleLostReplyOnDisableThenNormalObserveRestores(t *testing.T) {
	var log []string
	lose := true
	d := newIdleDriver(t, func(v int) bool { return v == 0 && lose }, &log)
	if _, err := d.Observe(context.Background(), driver.ObserveOptions{NoIdleWait: true}); err == nil {
		t.Fatal("want the lost reply to fail the observe")
	}
	if _, err := d.Observe(context.Background(), driver.ObserveOptions{}); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(log, ","), "set 0,set 10000,source at 10000"; got != want {
		t.Fatalf("log %s, want %s", got, want)
	}
}

func TestIdleLostReplyOnRestoreThenNoIdleObserveSetsZero(t *testing.T) {
	var log []string
	lose := false
	d := newIdleDriver(t, func(v int) bool { return v == UIA2DefaultIdleTimeoutMs && lose }, &log)
	if _, err := d.Observe(context.Background(), driver.ObserveOptions{NoIdleWait: true}); err != nil {
		t.Fatal(err)
	}
	lose = true
	if _, err := d.Observe(context.Background(), driver.ObserveOptions{}); err == nil {
		t.Fatal("want the lost reply to fail the observe")
	}
	lose = false
	if _, err := d.Observe(context.Background(), driver.ObserveOptions{NoIdleWait: true}); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(log, ","), "set 0,source at 0,set 10000,set 0,source at 0"; got != want {
		t.Fatalf("log %s, want %s", got, want)
	}
}

func TestIdleFailingRestoreNeverReadsSource(t *testing.T) {
	var log []string
	d := newIdleDriver(t, func(int) bool { return true }, &log)
	for i := 0; i < 2; i++ {
		_, err := d.Observe(context.Background(), driver.ObserveOptions{NoIdleWait: true})
		if ee, ok := errcode.As(err); !ok || ee.Code != errcode.DriverError || !strings.Contains(ee.Message, "UIA2 idle-wait setting failed") {
			t.Fatalf("observe %d: %v", i, err)
		}
	}
	if _, err := d.Observe(context.Background(), driver.ObserveOptions{}); err == nil {
		t.Fatal("want the failing set to fail a normal observe too")
	}
	for _, l := range log {
		if strings.HasPrefix(l, "source") {
			t.Fatalf("/source was read: %v", log)
		}
	}
}
