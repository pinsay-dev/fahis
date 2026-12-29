package testingbot

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver/android"
)

// logcatFilter keeps the hub's copy of the phone's log to the lines DeviceLog's callers look for: processes that start and
// end, and crashes. Without it a busy phone's log is 2 MB for a few seconds, which takes 20 s and more over a slow
// connection (measured), and the hub drops all but the last 10000 lines.
var logcatFilter = []string{"ActivityManager:I", "AndroidRuntime:E", "DEBUG:F", "*:S"}

// deviceLogTimeout bounds DeviceLog: it runs inside a test's step, whose time belongs to the app (a variable so a test can
// shorten it).
var deviceLogTimeout = 5 * time.Second

// deviceLogLines is how many of the newest lines DeviceLog remembers.
const deviceLogLines = 10000

// DeviceLog reads what the hub has of the phone's log, with the phone's time as a last line (a
// filtered log can be silent for seconds). The hub gives each line once, so the lines of earlier reads are remembered, in
// memory only: a slow restart loop can spread over two reads. false: it could not be read in time. It can name other apps:
// the caller only searches it and never stores or shows it.
func DeviceLog(hub *android.UIA2) func(ctx context.Context) (string, bool) {
	var mu sync.Mutex
	var seen []string
	return func(ctx context.Context) (string, bool) {
		mu.Lock()
		defer mu.Unlock()
		ctx, cancel := context.WithTimeout(ctx, deviceLogTimeout)
		defer cancel()
		lines, err := hub.Logcat(ctx)
		if err != nil {
			return "", false
		}
		seen = append(seen, lines...)
		if n := len(seen) - deviceLogLines; n > 0 {
			seen = append([]string(nil), seen[n:]...)
		}
		var now string
		if err := hub.Execute(ctx, "mobile: getDeviceTime", map[string]any{"format": "MM-DD HH:mm:ss.SSS"}, &now, false); err != nil || now == "" {
			return "", false
		}
		return strings.Join(seen, "\n") + "\n" + now, true
	}
}
