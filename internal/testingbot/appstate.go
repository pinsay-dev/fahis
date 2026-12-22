package testingbot

import (
	"context"

	"github.com/pinsay-dev/fahis/internal/driver/android"
)

// AppState reads the run state of pkg on the hub phone (Appium's queryAppState: 1 not running, 3 background, 4 foreground).
func AppState(hub *android.UIA2) func(ctx context.Context, pkg string) (int, error) {
	return func(ctx context.Context, pkg string) (int, error) {
		var state int
		err := hub.Execute(ctx, "mobile: queryAppState", map[string]any{"appId": pkg}, &state, false)
		return state, err
	}
}
