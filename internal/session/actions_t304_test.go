package session

import (
	"context"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
)

// A driver that does not report a capability refuses each new op with UNSUPPORTED_CAPABILITY before Execute.
func TestNewOpsNeedTheirCapability(t *testing.T) {
	yes := true
	input := rawButton("com.example:id/name", "", "h1", driver.Bounds{10, 10, 210, 90})
	input.Class = "android.widget.EditText"
	input.Editable = true
	obs := sampleObs(input)
	tests := []struct {
		name string
		a    action.Action
		cap  driver.CapabilityName
	}{
		{"open_link", action.Action{Op: action.OpOpenLink, URL: "https://e.com", AppID: "com.example.app"}, driver.CapDeepLink},
		{"press_key", action.Action{Op: action.OpPressKey, Key: "enter"}, driver.CapKeyPress},
		{"erase_text", action.Action{Op: action.OpEraseText}, driver.CapFill},
		{"clear_state", action.Action{Op: action.OpClearState, AppID: "com.example.app"}, driver.CapAppReset},
		{"add_media", action.Action{Op: action.OpAddMedia, MediaRoot: t.TempDir(), Files: []string{"a.png"}}, driver.CapMediaPush},
		{"launch clearState", action.Action{Op: action.OpLaunch, AppID: "com.example.app", ClearState: &yes}, driver.CapAppReset},
		{"launch permissions", action.Action{Op: action.OpLaunch, AppID: "com.example.app", Permissions: map[string]string{"camera": "allow"}}, driver.CapPermissions},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := newFakeDriver(obs)
			delete(d.caps, driver.CapFill) // the fake reports fill by default; erase_text needs it
			s := New("sess_t304", d, redact.Policy{}, time.Minute)
			defer s.Close(context.Background())
			snap, err := s.Observe(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			a := tc.a
			if a.Op == action.OpEraseText {
				a.Target = &action.Target{Ref: snap.Elements[0].Ref}
			}
			_, _, err = s.Do(context.Background(), a, allowExample)
			if errcode.CodeOf(err) != errcode.UnsupportedCapability {
				t.Fatalf("got %v, want UNSUPPORTED_CAPABILITY", err)
			}
			if n := d.executeCount(); n != 0 {
				t.Fatalf("Execute called %d times", n)
			}
			// With the capability reported, the same action reaches the driver.
			d.mu.Lock()
			d.caps[tc.cap] = driver.Supported()
			d.mu.Unlock()
			snap, _ = s.Observe(context.Background())
			if a.Op == action.OpEraseText {
				a.Target = &action.Target{Ref: snap.Elements[0].Ref}
			}
			if _, _, err := s.Do(context.Background(), a, allowExample); err != nil {
				t.Fatalf("supported: %v", err)
			}
			if n := d.executeCount(); n != 1 {
				t.Fatalf("Execute called %d times, want 1", n)
			}
		})
	}
}
