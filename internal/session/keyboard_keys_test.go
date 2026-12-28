package session

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
)

// IME_DONE and IME_CANCEL are keys of the Samsung TV keyboard: every other platform refuses them before the driver.
func TestKeyboardKeysRefusedOffTizen(t *testing.T) {
	for _, p := range []driver.Platform{driver.Android, driver.AndroidTV, driver.IOS, driver.TVOS, driver.WebOS} {
		for _, noDPad := range []bool{false, true} {
			for _, key := range []string{"IME_DONE", "IME_CANCEL"} {
				obs := sampleObs()
				obs.Platform = p
				d := newFakeDriver(obs)
				if noDPad {
					d.caps[driver.CapDPad] = driver.Unsupported("no d-pad")
				}
				s := New("sess_keys", d, redact.Policy{}, time.Minute)
				if _, err := s.Observe(context.Background()); err != nil {
					t.Fatal(err)
				}
				_, _, err := s.Do(context.Background(), action.Action{Op: action.OpPressDPad, Key: key}, allowExample)
				if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "Samsung TV keyboard") {
					t.Errorf("%s %s noDPad=%v: got %v", p, key, noDPad, err)
				}
				if n := d.executeCount(); n != 0 {
					t.Errorf("%s %s: Execute called %d times", p, key, n)
				}
				s.Close(context.Background())
			}
		}
	}
}

func TestKeyboardKeysExecuteOnTizen(t *testing.T) {
	for _, key := range []string{"IME_DONE", "IME_CANCEL"} {
		obs := sampleObs()
		obs.Platform = driver.Tizen
		d := newFakeDriver(obs)
		s := New("sess_keys", d, redact.Policy{}, time.Minute)
		if _, err := s.Observe(context.Background()); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Do(context.Background(), action.Action{Op: action.OpPressDPad, Key: key}, allowExample); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if n := d.executeCount(); n != 1 {
			t.Fatalf("%s: Execute called %d times", key, n)
		}
		s.Close(context.Background())
	}
}
