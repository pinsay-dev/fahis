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
	read := DeviceLog(logHub(t, 0))
	// The hub gives each line once: the lines of an earlier read stay, a loop can spread over two reads.
	for _, want := range []string{"a\nb\n12-29 07:03:11.000", "a\nb\na\nb\n12-29 07:03:11.000"} {
		if got, ok := read(t.Context()); !ok || got != want {
			t.Fatalf("%v %q, want %q", ok, got, want)
		}
	}
}

// The read is part of a step: over a slow connection it gives up, so a slow app's wait keeps its time.
func TestDeviceLogGivesUp(t *testing.T) {
	old := deviceLogTimeout
	deviceLogTimeout = 50 * time.Millisecond
	t.Cleanup(func() { deviceLogTimeout = old })
	if got, ok := DeviceLog(logHub(t, 2*time.Second))(t.Context()); ok || got != "" { // without the limit the answer comes
		t.Fatalf("%v %q", ok, got)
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
