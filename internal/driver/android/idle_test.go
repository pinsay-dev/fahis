package android

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// idleTestDriver is a Driver on a fake UIA2 server that records the waitForIdleTimeout values it is sent.
func idleTestDriver(t *testing.T, failSettings bool) (*Driver, func() []int) {
	t.Helper()
	xmlData := readSyntheticFixture(t, "login_ar.xml")
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.Contains(joined, "dumpsys window windows"):
				return dumpsys, nil, nil
			case strings.Contains(joined, "getprop persist.sys.locale"):
				return []byte("en-US\n"), nil, nil
			default:
				return nil, nil, errors.New("unexpected adb command: " + joined)
			}
		},
	}
	var mu sync.Mutex
	var posted []int
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wd/hub/session/sess-1/source":
			writeUIA2JSON(w, string(xmlData))
		case "/wd/hub/session/sess-1/appium/settings":
			var body struct {
				Settings map[string]int `json:"settings"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if failSettings {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			mu.Lock()
			posted = append(posted, body.Settings["waitForIdleTimeout"])
			mu.Unlock()
			writeUIA2JSON(w, nil)
		default:
			http.NotFound(w, r)
		}
	})
	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", Platform: driver.Android, UIA2: uia2})
	return d, func() []int {
		mu.Lock()
		defer mu.Unlock()
		return append([]int(nil), posted...)
	}
}

func TestObserveNoIdleSetsSettingOnce(t *testing.T) {
	d, posted := idleTestDriver(t, false)
	ctx := context.Background()
	observe := func(noIdle bool) {
		t.Helper()
		if _, err := d.Observe(ctx, driver.ObserveOptions{NoIdleWait: noIdle}); err != nil {
			t.Fatalf("Observe(noIdle=%v): %v", noIdle, err)
		}
	}
	observe(false)
	if got := posted(); len(got) != 0 {
		t.Fatalf("a normal first observe posted %v, want no settings call", got)
	}
	observe(true)
	observe(true)
	if got := posted(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("two NoIdleWait observes posted %v, want [0]", got)
	}
	observe(false)
	if got := posted(); len(got) != 2 || got[1] != UIA2DefaultIdleTimeoutMs {
		t.Fatalf("the following normal observe posted %v, want [0 %d]", got, UIA2DefaultIdleTimeoutMs)
	}
	observe(false)
	if got := posted(); len(got) != 2 {
		t.Fatalf("another normal observe posted %v, want no further call", got)
	}
}

func TestObserveIdleSettingFailureIsDriverError(t *testing.T) {
	d, posted := idleTestDriver(t, true)
	_, err := d.Observe(context.Background(), driver.ObserveOptions{NoIdleWait: true})
	if err == nil || errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "UIA2 idle-wait setting failed") {
		t.Fatalf("err = %v (code %s), want DRIVER_ERROR 'UIA2 idle-wait setting failed'", err, errcode.CodeOf(err))
	}
	// The server's value is now unknown (the POST may have been applied): a normal observe must set it first, and
	// while that keeps failing it fails too (idleTestDriver's failing server never answers a settings call).
	if _, err := d.Observe(context.Background(), driver.ObserveOptions{}); err == nil || !strings.Contains(err.Error(), "UIA2 idle-wait setting failed") {
		t.Fatalf("normal Observe after a failed setting: %v, want the idle-wait setting error", err)
	}
	if got := posted(); len(got) != 0 {
		t.Fatalf("posted %v, want none", got)
	}
}
