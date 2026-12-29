package testingbot

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/android"
)

func logHub(t *testing.T, wait time.Duration) *android.UIA2 {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/session/s/se/log" {
			select {
			case <-time.After(wait):
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write([]byte(`{"value":[{"timestamp":1,"level":"ALL","message":"a"},{"timestamp":2,"level":"ALL","message":"b"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"value":"12-29 07:03:11.000"}`))
	}))
	t.Cleanup(srv.Close)
	return &android.UIA2{BaseURL: srv.URL, SessionID: "s", Remote: &android.RemoteHub{Authorization: "x"}}
}

func TestDeviceLogEndsWithTheDevicesTime(t *testing.T) {
	if got, ok := DeviceLog(logHub(t, 0))(t.Context()); !ok || got != "a\nb\n12-29 07:03:11.000" {
		t.Fatalf("%v %q", ok, got)
	}
}

// The read is part of a step: over a slow connection it gives up, so a slow app's wait keeps its time.
func TestDeviceLogGivesUp(t *testing.T) {
	old := deviceLogTimeout
	deviceLogTimeout = 50 * time.Millisecond
	t.Cleanup(func() { deviceLogTimeout = old })
	start := time.Now()
	if got, ok := DeviceLog(logHub(t, time.Second))(t.Context()); ok || got != "" || time.Since(start) >= time.Second {
		t.Fatalf("%v %q after %s", ok, got, time.Since(start))
	}
}

func TestCapsFilterTheDeviceLog(t *testing.T) {
	for _, tc := range []struct {
		platform, logs string
		want           bool
	}{{"android", "", true}, {"android", "off", true}, {"android", "full", false}, {"android", "strip-parameters", false}, {"ios", "", false}} {
		got, has := Caps(CapsInput{Platform: tc.platform, TB: config.TestingBot{CloudLogs: tc.logs}})["appium:logcatFilterSpecs"]
		if has != tc.want || has && !reflect.DeepEqual(got, []string{"ActivityManager:I", "AndroidRuntime:E", "DEBUG:F", "*:S"}) {
			t.Errorf("%s, cloudLogs %q: %v", tc.platform, tc.logs, got)
		}
	}
}
