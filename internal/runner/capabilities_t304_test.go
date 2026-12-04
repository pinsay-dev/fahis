package runner

import (
	"slices"
	"testing"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

func TestCapabilitiesOfNewOps(t *testing.T) {
	yes := true
	no := false
	tests := []struct {
		name string
		a    action.Action
		want []driver.CapabilityName
	}{
		{"open_link", action.Action{Op: action.OpOpenLink}, []driver.CapabilityName{driver.CapDeepLink}},
		{"press_key", action.Action{Op: action.OpPressKey}, []driver.CapabilityName{driver.CapKeyPress}},
		{"erase_text", action.Action{Op: action.OpEraseText}, []driver.CapabilityName{driver.CapFill}},
		{"clear_state", action.Action{Op: action.OpClearState}, []driver.CapabilityName{driver.CapAppReset}},
		{"add_media", action.Action{Op: action.OpAddMedia}, []driver.CapabilityName{driver.CapMediaPush}},
		{"launch plain", action.Action{Op: action.OpLaunch}, nil},
		{"launch clearState false", action.Action{Op: action.OpLaunch, ClearState: &no}, nil},
		{"launch clearState", action.Action{Op: action.OpLaunch, ClearState: &yes}, []driver.CapabilityName{driver.CapAppReset}},
		{"launch permissions", action.Action{Op: action.OpLaunch, Permissions: map[string]string{"camera": "allow"}}, []driver.CapabilityName{driver.CapPermissions}},
		{"launch both", action.Action{Op: action.OpLaunch, ClearState: &yes, Permissions: map[string]string{"camera": "allow"}},
			[]driver.CapabilityName{driver.CapPermissions, driver.CapAppReset}},
	}
	for _, tc := range tests {
		got := capabilitiesOf(testspec.Step{Action: tc.a})
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
