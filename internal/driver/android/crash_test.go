package android

import (
	"context"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func crashDriverWith(pid *string, ok *bool) *Driver {
	d := New(Config{Platform: driver.Android, AppID: "com.x"})
	d.pidOf = func(context.Context, string) (string, bool) { return *pid, *ok }
	return d
}

func TestCheckCrash(t *testing.T) {
	ctx := context.Background()
	pid, ok := "100", true
	d := crashDriverWith(&pid, &ok)

	// (a) not learned while another app is in front
	if got := d.checkCrash(ctx, "com.launcher"); got != "" {
		t.Fatalf("a: %q", got)
	}
	pid = "200"
	if got := d.checkCrash(ctx, "com.launcher"); got != "" {
		t.Fatalf("a2: %q", got)
	}
	d.resetPID()

	// (b) learned at 100, same pid next
	pid = "100"
	if got := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("b: %q", got)
	}
	if got := d.checkCrash(ctx, "com.launcher"); got != "" {
		t.Fatalf("b2: %q", got)
	}
	// (e) cannot tell: no crash
	ok = false
	pid = "999"
	if got := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("e: %q", got)
	}
	ok = true

	// (c) replaced by 200, latched
	pid = "200"
	got := d.checkCrash(ctx, "com.x")
	if !strings.Contains(got, "process 100 ended") || !strings.Contains(got, "restarted the app as process 200") {
		t.Fatalf("c: %q", got)
	}
	if again := d.checkCrash(ctx, "com.x"); again != got {
		t.Fatalf("c latched: %q vs %q", again, got)
	}
	ok = false
	if again := d.checkCrash(ctx, "com.x"); again != got {
		t.Fatalf("c latched without wire: %q", again)
	}
	ok = true
	d.resetPID()
	if got := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("c reset: %q", got)
	}

	// (d) process gone after learned (200)
	pid = ""
	got = d.checkCrash(ctx, "com.x")
	if !strings.Contains(got, "process 200 ended") || strings.Contains(got, "restarted") {
		t.Fatalf("d: %q", got)
	}
}

func TestParseFatalClass(t *testing.T) {
	log := strings.Join([]string{
		"--------- beginning of crash",
		"12-05 02:00:00.000  100  100 E AndroidRuntime: FATAL EXCEPTION: main",
		"12-05 02:00:00.000  100  100 E AndroidRuntime: Process: com.x, PID: 100",
		"12-05 02:00:00.000  100  100 E AndroidRuntime: java.lang.IllegalStateException: secret token 42",
		"12-05 02:00:00.000  100  100 E AndroidRuntime: \tat com.x.Main.onCreate(Main.java:10)",
		"",
	}, "\r\n")
	got := parseFatalClass(log, "com.x", "100")
	if got != "java.lang.IllegalStateException" || strings.Contains(got, "secret") {
		t.Fatalf("got %q", got)
	}
	if got := parseFatalClass(log, "com.x", "101"); got != "" {
		t.Fatalf("wrong pid: %q", got)
	}
	if got := parseFatalClass(log, "com.y", "100"); got != "" {
		t.Fatalf("other package: %q", got)
	}
}
