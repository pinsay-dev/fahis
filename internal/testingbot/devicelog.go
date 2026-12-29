package testingbot

import (
	"context"
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver/android"
)

// DeviceLog reads what the hub has of the phone's log. It holds other apps' lines too: the caller only searches it and
// never stores or shows it.
func DeviceLog(hub *android.UIA2) func(ctx context.Context) (string, bool) {
	return func(ctx context.Context) (string, bool) {
		lines, err := hub.Logcat(ctx)
		return strings.Join(lines, "\n"), err == nil
	}
}
