//go:build !windows

package doctor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/driver/tizen"
	"github.com/pinsay-dev/fahis/internal/driver/webos"
)

func TestIsDefaultRunner(t *testing.T) {
	if !isDefaultRunner(android.ExecRunner{}) || !isDefaultRunner(&android.ExecRunner{}) {
		t.Error("android.ExecRunner must be the default runner")
	}
	if isDefaultRunner(newFakeRunner()) {
		t.Error("a fake must not be the default runner")
	}
}

func TestPlatformRunnerSelection(t *testing.T) {
	def := normalizeEnv(Env{})
	if _, ok := appleRunner(def).(apple.ExecRunner); !ok {
		t.Errorf("apple default = %T", appleRunner(def))
	}
	if _, ok := tizenRunner(def).(tizen.ExecRunner); !ok {
		t.Errorf("tizen default = %T", tizenRunner(def))
	}
	if _, ok := webosRunner(def).(webos.ExecRunner); !ok {
		t.Errorf("webos default = %T", webosRunner(def))
	}
	f := newFakeRunner()
	env := normalizeEnv(Env{Run: f})
	if appleRunner(env) != apple.Runner(f) || tizenRunner(env) != tizen.Runner(f) || webosRunner(env) != webos.Runner(f) {
		t.Error("a fake runner must be used as is")
	}
}

func fakeTVScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func tizenScriptEnv(t *testing.T, sdbBody string) Env {
	t.Helper()
	dir := t.TempDir()
	paths := map[string]string{
		"sdb":   fakeTVScript(t, dir, "sdb", sdbBody),
		"tizen": fakeTVScript(t, dir, "tizen", "printf 'Tizen CLI 6.1.2\\n'\n"),
	}
	l, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	env := normalizeEnv(Env{Platforms: []driver.Platform{driver.Tizen}, Lock: l})
	env.lookPath = func(n string) (string, error) { return paths[n], nil }
	return env
}

func TestTizenProbeBoundedByDeadline(t *testing.T) {
	env := tizenScriptEnv(t, "(sleep 6) &\nprintf 'Smart Development Bridge version 4.2.19\\n'\n")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	checkTizen(ctx, env)
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("checkTizen took %v, want under 4s", d)
	}
}

func TestTizenProbeOutputCapped(t *testing.T) {
	env := tizenScriptEnv(t, "head -c 2097152 /dev/zero | tr '\\0' a\n")
	start := time.Now()
	res := checkTizen(context.Background(), env)
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("checkTizen took %v, want under 5s", d)
	}
	if len(res) != 1 || res[0].ID != "tizen.tools" || res[0].Status != Fail {
		t.Fatalf("got %+v", res)
	}
	if !strings.Contains(res[0].Evidence, "output") {
		t.Errorf("evidence = %q, want a mention of the output limit", res[0].Evidence)
	}
}

// An endless writer is stopped by the platform runner while it runs; a runner that only checks the size after
// the tool returns would buffer until the deadline.
func TestTizenProbeOutputCappedWhileRunning(t *testing.T) {
	env := tizenScriptEnv(t, "exec yes aaaaaaaaaaaaaaaa\n")
	// Hang guard only: yes is endless, so the output cap must stop it long before this.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res := checkTizen(ctx, env)
	if len(res) != 1 || res[0].Status != Fail || !strings.Contains(res[0].Evidence, "output exceeds") {
		t.Fatalf("got %+v", res)
	}
}
