package android

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("connection reset by peer")
}

func TestUIA2TransportErrorNamesAGoneDevice(t *testing.T) {
	for _, tc := range []struct {
		state    string
		wantGone bool
	}{{"gone", true}, {"offline", true}, {"", false}, {"timeout", false}} {
		t.Run("state="+tc.state, func(t *testing.T) {
			dev := newFakeDevice()
			dev.state = tc.state
			c := &UIA2{BaseURL: "http://127.0.0.1:1/wd/hub", Transport: failingTransport{}, SessionID: "s"}
			c.DeviceGone = deviceGoneCheck(NewADB("adb", dev), "emulator-5556")
			_, err := c.Text(context.Background(), "el-1")
			if err == nil {
				t.Fatal("want an error")
			}
			if got := errors.Is(err, driver.ErrDeviceGone); got != tc.wantGone {
				t.Fatalf("ErrDeviceGone = %v, want %v (%v)", got, tc.wantGone, err)
			}
			e, ok := errcode.As(err)
			if !ok {
				t.Fatalf("not an errcode error: %v", err)
			}
			if tc.wantGone {
				if e.Code != errcode.PrerequisiteMissing || !strings.Contains(e.Message, "device emulator-5556 is no longer connected") || !strings.Contains(e.Message, "fahis device start <avd>") {
					t.Fatalf("got %s %q", e.Code, e.Message)
				}
			} else if e.Code != errcode.DriverError || e.Message != "UIA2 transport error" {
				t.Fatalf("got %s %q", e.Code, e.Message)
			}
		})
	}
}
