package android

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// An app that ends its own process while it starts (System.exit in onCreate, a crash handler that kills the process) is
// started again by Android, several times a second, without end and without a crash record. No window of it can be read
// meanwhile, and launching an app again does not help: only stopping it does. The device's log is the proof.
const (
	restartLoopWindow = 15 * time.Second // only ends this close to the log's last line count
	restartLoopEnds   = 3                // at least so many ends, each followed by a new start
	// restartLoopAlive is how long the app's last process may be running at the log's end: one that lives longer is
	// an app that is slow to show its window, whatever happened before.
	restartLoopAlive = 5 * time.Second
)

// restartLoop returns how often the log (logcat's threadtime lines, oldest first) shows that pkg's main process ended
// and Android started it again for its activity, 0 when that is no loop that still runs at the log's end.
func restartLoop(log, pkg string) int {
	type end struct {
		at        time.Time
		pid       string
		restarted bool
	}
	var ends []end
	var last, started time.Time
	for _, line := range strings.Split(log, "\n") {
		at, ok := logLineTime(line)
		if !ok {
			continue
		}
		last = at
		f := strings.Fields(line) // date, time, pid, tid, level, tag, text
		if len(f) < 6 || f[5] != "ActivityManager:" {
			continue
		}
		_, text, _ := strings.Cut(line, "ActivityManager: ")
		if rest, ok := strings.CutPrefix(text, "Process "+pkg+" (pid "); ok {
			if pid, _, ok := strings.Cut(rest, ") has died"); ok && decimal(pid) {
				ends = append(ends, end{at: at, pid: pid})
			}
			continue
		}
		if rest, ok := strings.CutPrefix(text, "Start proc "); ok {
			pid, name, _ := strings.Cut(rest, ":")
			forActivity := strings.Contains(name, "top-activity ") || strings.Contains(name, " for activity ")
			if !decimal(pid) || !strings.HasPrefix(name, pkg+"/") || !forActivity {
				continue
			}
			started = at
			if n := len(ends); n > 0 && ends[n-1].pid != pid {
				ends[n-1].restarted = true
			}
			continue
		}
		if strings.HasPrefix(text, "Force stopping "+pkg+" ") {
			ends, started = nil, time.Time{} // somebody stopped it: what came before is over
		}
	}
	if started.IsZero() || last.Sub(started) > restartLoopAlive {
		return 0
	}
	n := 0
	for _, e := range ends {
		if ago := last.Sub(e.at); e.restarted && ago >= 0 && ago <= restartLoopWindow {
			n++
		}
	}
	if n < restartLoopEnds {
		return 0
	}
	return n
}

// restartLoopError is the error of a proven restart loop. It carries driver.ErrAppCrashed: a failed test, not a failed tool.
func restartLoopError(ends int, after string) error {
	return errcode.Wrap(errcode.PreconditionFailed, fmt.Sprintf("%s (its process ended %d times within seconds and Android started it again each time: "+
		"the app ends itself, or it crashes); %s", driver.AppKeepsEndingMessage, ends, after), driver.ErrAppCrashed)
}

// restartLoopStop bounds the stop of a looping app, which gets its own time: the step's may be used up by the reads
// before it, and a loop that is left running takes the next tests with it.
const restartLoopStop = 10 * time.Second

// StopRestartLoop reads the device's log over adb; when it proves that pkg is in a restart loop, pkg is stopped (so the
// next test finds a usable device) and the loop's error is returned. nil: no loop is proven and nothing was done.
func StopRestartLoop(ctx context.Context, adb *ADB, serial, pkg string) error {
	return stopRestartLoop(ctx, adb, serial, pkg, false, func(ctx context.Context) (string, bool) { return systemLog(ctx, adb, serial) })
}

func stopRestartLoop(ctx context.Context, adb *ADB, serial, pkg string, readOnly bool, read func(context.Context) (string, bool)) error {
	log, ok := read(ctx)
	if !ok {
		return nil
	}
	n := restartLoop(log, pkg)
	if n == 0 {
		return nil
	}
	if readOnly {
		return restartLoopError(n, "this read-only session leaves the app as it is")
	}
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restartLoopStop)
	defer cancel()
	if _, err := adb.Shell(stopCtx, serial, "am", "force-stop", pkg); err != nil {
		return restartLoopError(n, "Fahis could not stop the app, so the next test may find the device unusable")
	}
	return restartLoopError(n, "Fahis stopped the app")
}

// systemLog reads the last lines of the log Android's activity manager writes to, and the device's time as a last line (a
// quiet device logs nothing for seconds, and restartLoop measures from the end; .999 so that no line of the same second is later); false when it cannot be read.
func systemLog(ctx context.Context, adb *ADB, serial string) (string, bool) {
	out, err := adb.FastShell(ctx, serial, "logcat -b system -v threadtime -d -t 3000 && date '+%m-%d %H:%M:%S.999' && echo "+crashLogDone+"; true")
	if err != nil {
		return "", false
	}
	return parseCrashLogOutput(string(out))
}

// noWindowToRead reports the UIA2 server's answer when the app in front shows no window it can read: an app that is slow
// to start, or one that ends again and again.
func noWindowToRead(err error) bool {
	return errcode.CodeOf(err) == errcode.DriverError && strings.Contains(err.Error(), "waiting for the root AccessibilityNodeInfo")
}

// endedWhileStarting turns a failed screen read into the restart loop's error when the device's log proves one. The error
// is latched until resetPID: the home screen that is left after the stop is not the app's. Any other failure is returned
// as it is.
func (d *Driver) endedWhileStarting(ctx context.Context, err error) error {
	pkg := string(d.cfg.AppID)
	if pkg == "" || !noWindowToRead(err) {
		return err
	}
	read := d.cfg.DeviceLog
	if read == nil {
		read = func(ctx context.Context) (string, bool) { return systemLog(ctx, d.cfg.ADB, d.cfg.Serial) }
	}
	d.pidMu.Lock()
	gen := d.pidGen
	d.pidMu.Unlock()
	loop := stopRestartLoop(ctx, d.cfg.ADB, d.cfg.Serial, pkg, d.cfg.ReadOnly, read)
	if loop == nil {
		return err
	}
	d.pidMu.Lock()
	if d.pidGen == gen && !d.cfg.ReadOnly { // a read-only session stopped nothing: its next read shows what is there
		d.keepsEnding = loop
	}
	d.pidMu.Unlock()
	return loop
}

// NoteLaunched tells the driver that a setup launch, begun at began, has just seen the app under test in front: when
// another app is in front at the first observation, the app has left, and checkCrash can say whether it crashed. since is
// the device's time before the launch (LogTime), from which the crash log counts; "" where there is no adb (a hub).
func (d *Driver) NoteLaunched(began time.Time, since string) {
	d.pidMu.Lock()
	defer d.pidMu.Unlock()
	d.resetPIDLocked()
	d.seenFront, d.launchedAt = true, since
	if d.cfg.DeviceLog != nil {
		d.launchBegan = began
	}
}

// launchCrashInLog reads the hub's device log once after a setup launch, when another app is in front at the first
// observation though the app's process is still there: a phone that shows a message about a crash keeps the process for as
// long. The crash is in the log by then, since it is what ended the app's time in front. A crash found is latched; "" =
// none found.
func (d *Driver) launchCrashInLog(ctx context.Context, pkg string) string {
	d.pidMu.Lock()
	began, gen := d.launchBegan, d.pidGen
	d.launchBegan = time.Time{}
	d.pidMu.Unlock()
	if began.IsZero() {
		return ""
	}
	log, ok := d.cfg.DeviceLog(ctx)
	if !ok {
		return ""
	}
	detail := CrashWithin(log, pkg, time.Since(began))
	if detail == "" || !d.latchCrash(gen, detail) {
		return ""
	}
	return detail
}
