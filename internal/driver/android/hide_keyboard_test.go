package android

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// hideKbDriver answers each `dumpsys window InputMethod` with the next dump (the last one repeats) and records the
// keycodes sent.
func hideKbDriver(t *testing.T, dumps ...string) (*Driver, *[]int) {
	t.Helper()
	var mu sync.Mutex
	var codes []int
	reads := 0
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			if strings.Contains(strings.Join(args, " "), "dumpsys window InputMethod") {
				mu.Lock()
				defer mu.Unlock()
				i := min(reads, len(dumps)-1)
				reads++
				return []byte(dumps[i]), nil, nil
			}
			return nil, nil, nil
		},
	}
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wd/hub/session/sess-1/appium/device/press_keycode" {
			var body struct {
				Keycode int `json:"keycode"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			codes = append(codes, body.Keycode)
			mu.Unlock()
			writeUIA2JSON(w, nil)
			return
		}
		http.NotFound(w, r)
	})
	return New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2}), &codes
}

func TestExecHideKeyboard(t *testing.T) {
	shown := readADBFixture(t, gboardFixture)
	none := readADBFixture(t, "dumpsys_window_windows_suggestions_api34.txt")
	act := driver.ResolvedAction{Kind: driver.KindHideKeyboard}

	t.Run("no keyboard dispatches nothing", func(t *testing.T) {
		d, codes := hideKbDriver(t, none)
		res, err := d.Execute(context.Background(), act)
		if err != nil || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		if len(*codes) != 0 {
			t.Fatalf("keycodes = %v, want none", *codes)
		}
	})
	t.Run("shown then hidden presses Back once", func(t *testing.T) {
		d, codes := hideKbDriver(t, shown, none)
		res, err := d.Execute(context.Background(), act)
		if err != nil || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		if !reflect.DeepEqual(*codes, []int{4}) {
			t.Fatalf("keycodes = %v, want [4]", *codes)
		}
	})
	t.Run("keyboard stays is DRIVER_ERROR", func(t *testing.T) {
		d, codes := hideKbDriver(t, shown, shown)
		_, err := d.Execute(context.Background(), act)
		if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "still shown after Back") {
			t.Fatalf("err = %v", err)
		}
		if !reflect.DeepEqual(*codes, []int{4}) {
			t.Fatalf("keycodes = %v, want [4]", *codes)
		}
	})
}
