//go:build !windows

package qatizen

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// requireChrome returns FAHIS_CHROME (a Chrome or Chromium executable) or skips the test. These tests never start
// any other browser.
func requireChrome(t *testing.T) string {
	t.Helper()
	chrome := os.Getenv("FAHIS_CHROME")
	if chrome == "" {
		t.Skip("FAHIS_CHROME not set: headless Chrome tests skipped")
	}
	return chrome
}

// appServer serves, on loopback:
//   - examples/demo-web under /FahisDemo0/ (the default matcher of tizenApp), /FahisDemo0x/ (a near-miss segment
//     that must never match /FahisDemo0/) and /demo-web/;
//   - qa's fixture pages (testdata/pages/<name>/index.html) under /qa/<name>/.
//
// Pages are opened by their directory URL (…/FahisDemo0/, /qa/form/): http.FileServer redirects …/index.html there.
//
// It returns the base URL http://127.0.0.1:PORT.
func appServer(t *testing.T) string {
	t.Helper()
	demo := http.FileServer(http.Dir(filepath.Join(repoRoot(), "examples", "demo-web")))
	pages := http.FileServer(http.Dir(filepath.Join(repoRoot(), "tests", "qa", "tizen", "testdata", "pages")))
	mux := http.NewServeMux()
	for _, seg := range []string{"FahisDemo0", "FahisDemo0x", "demo-web"} {
		mux.Handle("/"+seg+"/", http.StripPrefix("/"+seg, demo))
	}
	mux.Handle("/qa/", http.StripPrefix("/qa", pages))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

// demoURL is the demo page under segment, with lang "en" (LTR) or "" (Arabic RTL, the default) and extra query.
func demoURL(app, segment, lang, extra string) string {
	q := url.Values{}
	if lang != "" {
		q.Set("lang", lang)
	}
	u := app + "/" + segment + "/" // the directory: the file server redirects …/index.html here
	if s := q.Encode(); s != "" {
		u += "?" + s
	}
	if extra != "" {
		if strings.Contains(u, "?") {
			u += "&" + extra
		} else {
			u += "?" + extra
		}
	}
	return u
}

// chrome is one headless Chrome on a loopback DevTools port.
type chrome struct {
	t    *testing.T
	cmd  *exec.Cmd
	Base string // http://127.0.0.1:PORT
}

// startChrome starts headless Chrome (FAHIS_CHROME) at 1920×1080, scale 1 (the size the docs tell TV users to use),
// opens every URL in its own tab, and waits until each one is listed as a loaded page. It is stopped at cleanup.
func startChrome(t *testing.T, urls ...string) *chrome {
	t.Helper()
	bin := requireChrome(t)
	profile := t.TempDir()
	args := []string{"--headless=new", "--remote-debugging-port=0", "--user-data-dir=" + profile,
		"--window-size=1920,1080", "--force-device-scale-factor=1", "--no-first-run", "--no-default-browser-check",
		"--disable-gpu", "--disable-extensions", "--disable-background-networking", "--disable-sync",
		"--disable-component-update", "--metrics-recording-only", "--no-proxy-server", urls[0]}
	cmd := exec.Command(bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &chrome{t: t, cmd: cmd}
	t.Cleanup(c.stop)
	var port string
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline) && port == ""; time.Sleep(100 * time.Millisecond) {
		if b, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort")); err == nil {
			port = strings.TrimSpace(strings.Split(string(b), "\n")[0])
		}
	}
	if port == "" {
		t.Fatal("headless Chrome wrote no DevToolsActivePort")
	}
	c.Base = "http://127.0.0.1:" + port
	for _, u := range urls[1:] {
		c.openTab(u)
	}
	c.waitLoaded(urls...)
	return c
}

func (c *chrome) stop() {
	if c.cmd.Process != nil {
		_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
		_ = c.cmd.Wait()
		c.cmd.Process = nil
	}
}

// openTab opens u in a new tab (PUT /json/new, which current Chrome requires).
func (c *chrome) openTab(u string) {
	c.t.Helper()
	req, _ := http.NewRequest(http.MethodPut, c.Base+"/json/new?"+u, nil)
	resp, err := (&http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil}}).Do(req)
	if err != nil {
		c.t.Fatalf("open tab %s: %v", u, err)
	}
	_ = resp.Body.Close()
}

// pages returns Chrome's page targets (type "page").
func (c *chrome) pages() []map[string]any {
	body, err := getBody(c.Base + "/json/list")
	if err != nil {
		return nil
	}
	var list []map[string]any
	_ = json.Unmarshal(body, &list)
	var out []map[string]any
	for _, p := range list {
		if p["type"] == "page" {
			out = append(out, p)
		}
	}
	return out
}

// waitLoaded waits until every URL is listed as a page target, then gives the pages a moment to run their scripts.
func (c *chrome) waitLoaded(urls ...string) {
	c.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		listed := map[string]bool{}
		for _, p := range c.pages() {
			listed[p["url"].(string)] = true
		}
		missing := ""
		for _, u := range urls {
			if !listed[u] {
				missing = u
				break
			}
		}
		if missing == "" {
			time.Sleep(300 * time.Millisecond)
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("Chrome does not list %s; pages: %s", missing, asJSON(c.pages()))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// browserProject starts the app server and Chrome showing the demo (lang "en" or Arabic), and writes a project
// whose target tv points at Chrome. It returns the project folder, the Chrome and the app base URL.
func browserProject(t *testing.T, lang string, top map[string]any, files map[string]string) (string, *chrome, string) {
	t.Helper()
	requireChrome(t)
	app := appServer(t)
	c := startChrome(t, demoURL(app, "FahisDemo0", lang, ""))
	dir := project(t, map[string]any{"tv": tvTarget(c.Base, nil)}, top, files)
	return dir, c, app
}

// waitDemoReady is the first step of every demo test: the app focuses card-1 when it has loaded.
var waitDemoReady = stepWaitFocused("ready", "card-1")
