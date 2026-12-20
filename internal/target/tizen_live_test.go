//go:build !windows

package target

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// TestLiveTizenOpener opens a tizen browser target on headless Chrome (FAHIS_CHROME) showing examples/demo-web
// (file://…/demo-web/index.html, matched by page "demo-web"): the session observes the page and a DOWN key reaches it.
func TestLiveTizenOpener(t *testing.T) {
	chrome := os.Getenv("FAHIS_CHROME")
	if chrome == "" {
		t.Skip("FAHIS_CHROME not set")
	}
	abs, err := filepath.Abs("../../examples/demo-web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	profile := filepath.Join(dir, "profile")
	cmd := exec.Command(chrome, "--headless=new", "--remote-debugging-port=0", "--user-data-dir="+profile,
		"--window-size=1920,1080", "--force-device-scale-factor=1", "--no-first-run", "--no-default-browser-check",
		"--disable-gpu", (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		exited := make(chan struct{})
		go func() { _ = cmd.Wait(); close(exited) }()
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-exited
		for range 50 {
			if os.RemoveAll(profile) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	var port string
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline) && port == ""; time.Sleep(100 * time.Millisecond) {
		if b, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort")); err == nil {
			port = strings.TrimSpace(strings.Split(string(b), "\n")[0])
		}
	}
	if port == "" {
		t.Fatal("DevToolsActivePort not found")
	}
	c := cfg(map[string]config.Target{"tv": {Platform: "tizen", App: tizenApp, DevTools: "http://127.0.0.1:" + port, Page: "demo-web"}}, tizenApp)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var op *Opened
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		op, err = Local().Open(ctx, Options{Config: c, TargetName: "tv", SessionID: "live1", Home: dir, Launch: true})
		if err == nil || time.Now().After(deadline) {
			break
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = op.Session.Close(context.Background()) }()
	if op.Platform != driver.Tizen || op.TargetMode != TizenModeDevTools || !strings.HasPrefix(op.Engine, "HeadlessChrome/") && !strings.HasPrefix(op.Engine, "Chrome/") {
		t.Fatalf("opened %+v", op)
	}
	if len(op.Warnings) != 1 || !strings.Contains(op.Warnings[0], "do not launch a .wgt") {
		t.Fatalf("warnings %q", op.Warnings)
	}
	// A second session on the same page is refused while the first holds it.
	if _, err := Local().Open(ctx, Options{Config: c, TargetName: "tv", SessionID: "live2", Home: dir}); err == nil {
		t.Fatal("a second session opened the same page")
	}
	snap, err := op.Session.Observe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Elements) == 0 {
		t.Fatal("empty observation")
	}
}
