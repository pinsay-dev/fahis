//go:build e2e && !windows

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	gomcp "github.com/mark3labs/mcp-go/mcp"

	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/mcp"
)

// startDemoChrome starts headless Chrome showing examples/demo-web with query and returns its DevTools port.
func startDemoChrome(t *testing.T, query string) string {
	t.Helper()
	page := url.URL{Scheme: "file", Path: filepath.Join(repoRoot(t), "examples", "demo-web", "index.html"), RawQuery: query}
	// The demo has loaded when its card-1 is focused.
	return startPageChrome(t, page, `document.readyState === "complete" && document.activeElement && document.activeElement.id`, "card-1")
}

// startPageChrome starts headless Chrome on page, waits until the expression ready gives want in it (so the page has
// loaded before any fahis process looks at it) and returns the DevTools port.
func startPageChrome(t *testing.T, page url.URL, ready, want string) string {
	t.Helper()
	chrome := os.Getenv("FAHIS_CHROME")
	if chrome == "" {
		t.Skip("FAHIS_CHROME not set")
	}
	dir, err := os.MkdirTemp("", "fahis-tizen-e2e-")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(chrome, "--headless=new", "--remote-debugging-port=0", "--user-data-dir="+dir,
		"--window-size=1920,1080", "--force-device-scale-factor=1", "--no-first-run", "--no-default-browser-check",
		"--disable-gpu", page.String())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Chrome's helper processes keep writing to the profile for a moment: stop the group (SIGTERM, up to 5 s to
	// exit, then SIGKILL), then retry the removal.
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
		for i := 0; i < 50; i++ {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	var port string
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		b, err := os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
		if err == nil {
			if lines := strings.Split(string(b), "\n"); len(lines) > 0 && lines[0] != "" {
				port = strings.TrimSpace(lines[0])
				break
			}
		}
	}
	if port == "" {
		t.Fatal("DevToolsActivePort not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var last string
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		last = evalInPage(ctx, port, ready)
		if last == want {
			return port
		}
	}
	t.Fatalf("the page did not load: %s gave %q, want %q", ready, last, want)
	return port
}

// evalInPage runs expr in the first file:// page and returns the value as text ("" on any failure).
func evalInPage(ctx context.Context, port, expr string) string {
	ws, err := webtv.PageWebSocketURL(ctx, "http://127.0.0.1:"+port, "file://")
	if err != nil {
		return ""
	}
	c, err := webtv.Dial(ctx, ws)
	if err != nil {
		return ""
	}
	defer c.Close()
	var res struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
	}
	if err := c.Call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true}, &res); err != nil {
		return ""
	}
	return fmt.Sprint(res.Result.Value)
}

// openSecondTab opens another tab on rawURL (Chrome's PUT /json/new).
func openSecondTab(t *testing.T, port, rawURL string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, "http://127.0.0.1:"+port+"/json/new?"+rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /json/new: %s", resp.Status)
	}
}

// buildFahis builds the fahis binary from the repository root.
func buildFahis(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fahis")
	build := exec.Command("go", "build", "-o", bin, "./cmd/fahis")
	build.Dir = repoRoot(t)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build fahis: %v\n%s", err, out)
	}
	return bin
}

// fakeTizenTools writes sdb and tizen scripts that record their call and fail; record is the calls.log they append to.
func fakeTizenTools(t *testing.T) (dir, record string) {
	t.Helper()
	dir = t.TempDir()
	record = filepath.Join(dir, "calls.log")
	script := "#!/bin/sh\necho \"$0 $*\" >> '" + record + "'\nexit 1\n"
	for _, name := range []string{"sdb", "tizen"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir, record
}

// project writes a project folder with one Tizen browser target "tv" (extra is JSON fields added to the target).
func project(t *testing.T, port, extra string) string {
	t.Helper()
	return projectFor(t, "http://127.0.0.1:"+port, "demo-web", extra)
}

func projectFor(t *testing.T, devtools, page, extra string) string {
	t.Helper()
	dir := t.TempDir()
	cfg := `{"schemaVersion":1,"language":"en","allowedApps":["FahisDemo0.demoweb"],` +
		`"privacy":{"failureScreenshots":"masked","screenshots":"masked"},` +
		`"targets":{"tv":{"platform":"tizen","app":"FahisDemo0.demoweb","devtools":` + jsonQ(devtools) + `,"page":` + jsonQ(page) + extra + `}}}`
	if err := os.WriteFile(filepath.Join(dir, "fahis.config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// tbRig is the built binary plus the environment every fahis process of a test runs with.
type tbRig struct {
	t      *testing.T
	bin    string
	env    []string
	record string
}

func newTBRig(t *testing.T) *tbRig {
	t.Helper()
	tools, record := fakeTizenTools(t)
	// An inherited FAHIS_CONFIG would point every fahis process at another config file: drop it.
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "FAHIS_CONFIG=") {
			env = append(env, kv)
		}
	}
	env = append(env, "PATH="+tools+string(os.PathListSeparator)+os.Getenv("PATH"), "FAHIS_HOME="+t.TempDir())
	return &tbRig{t: t, bin: buildFahis(t), env: env, record: record}
}

type tbResult struct {
	stdout, stderr string
	code           int
}

func (r *tbRig) run(dir string, args ...string) tbResult {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.bin, args...)
	cmd.Dir = dir
	cmd.Env = r.env
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	res := tbResult{stdout: so.String(), stderr: se.String()}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		res.code = ee.ExitCode()
	default:
		r.t.Fatalf("fahis %v: %v", args, err)
	}
	return res
}

func (r *tbRig) noToolCalls() {
	r.t.Helper()
	if _, err := os.Stat(r.record); !errors.Is(err, fs.ErrNotExist) {
		b, _ := os.ReadFile(r.record)
		r.t.Fatalf("sdb or tizen was called (stat err %v):\n%s", err, b)
	}
}

// tbSteps builds the steps of a YAML test.
type tbSteps struct {
	b strings.Builder
	n int
}

func (s *tbSteps) add(body string) {
	s.n++
	fmt.Fprintf(&s.b, "  - id: s%d\n    %s\n", s.n, body)
}

func jsonQ(v string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func sel(id string) string { return "{resourceId: " + id + "}" }

func (s *tbSteps) wait(pred string)   { s.add("wait: {predicate: " + pred + "}") }
func (s *tbSteps) assert(pred string) { s.add("assert: {predicate: " + pred + "}") }
func (s *tbSteps) dpad(key string)    { s.add("press_dpad: {key: " + key + "}") }
func (s *tbSteps) dpadN(key string, n int) {
	s.add(fmt.Sprintf("press_dpad: {key: %s, repeat: %d}", key, n))
}
func (s *tbSteps) pressKey(key string) { s.add("press_key: {key: " + key + "}") }
func (s *tbSteps) fill(id, text string) {
	s.add("fill: {target: {selector: " + sel(id) + "}, text: " + jsonQ(text) + "}")
}
func (s *tbSteps) erase(id string, chars int) {
	if chars == 0 {
		s.add("erase_text: {target: {selector: " + sel(id) + "}}")
		return
	}
	s.add(fmt.Sprintf("erase_text: {target: {selector: %s}, chars: %d}", sel(id), chars))
}

func predFocused(id string) string { return "{kind: focused, selector: " + sel(id) + "}" }
func predExists(id string) string  { return "{kind: exists, selector: " + sel(id) + "}" }
func predText(id, expected string) string {
	return "{kind: text, selector: " + sel(id) + ", expected: " + jsonQ(expected) + ", match: exact}"
}

// predTextAR compares under the default ar profile, which folds whitespace: observed element text is collapsed
// (the fill step itself verifies the verbatim DOM value).
func predTextAR(id, expected string) string {
	return "{kind: text, selector: " + sel(id) + ", expected: " + jsonQ(expected) + "}"
}
func predDirection(id, dir string) string {
	return "{kind: layout_direction, selector: " + sel(id) + ", expected: " + dir + "}"
}

// writeTBTest writes a validated Tizen test file into dir.
func writeTBTest(t *testing.T, dir, file, name string, s *tbSteps) {
	t.Helper()
	doc := "schemaVersion: 1\nstatus: validated\nname: " + jsonQ(name) + "\nplatforms: [tizen]\napp:\n  tizen: FahisDemo0.demoweb\n" +
		"setup:\n  reset: none\n  launch: true\nsteps:\n" + s.b.String()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readRun returns the text and the decoded JSON of the first run.json under out.
func readRun(t *testing.T, out string) (string, any) {
	t.Helper()
	var raw []byte
	if err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == "run.json" && raw == nil {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			raw = b
		}
		return nil
	}); err != nil {
		t.Fatalf("walk %s: %v", out, err)
	}
	if raw == nil {
		t.Fatalf("no run.json under %s", out)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("run.json: %v", err)
	}
	return string(raw), v
}

// allRunText is every non-PNG file under out, joined.
func allRunText(t *testing.T, out string) string {
	t.Helper()
	var sb strings.Builder
	if err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !strings.HasSuffix(p, ".png") {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sb.Write(b)
			sb.WriteByte('\n')
		}
		return nil
	}); err != nil {
		t.Fatalf("walk %s: %v", out, err)
	}
	return sb.String()
}

// valuesOf collects every value stored under key anywhere in v.
func valuesOf(v any, key string) []any {
	var out []any
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if k == key {
				out = append(out, e)
			}
			out = append(out, valuesOf(e, key)...)
		}
	case []any:
		for _, e := range x {
			out = append(out, valuesOf(e, key)...)
		}
	}
	return out
}

func hasValue(vals []any, pred func(string) bool) bool {
	for _, v := range vals {
		if s, ok := v.(string); ok && pred(s) {
			return true
		}
	}
	return false
}

func findFiles(t *testing.T, out, suffix string) []string {
	t.Helper()
	var found []string
	if err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, suffix) {
			found = append(found, p)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk %s: %v", out, err)
	}
	return found
}

func TestTizenBrowserRunRTL(t *testing.T) {
	port := startDemoChrome(t, "")
	rig := newTBRig(t)
	dir := project(t, port, "")

	s := &tbSteps{}
	s.wait(predFocused("card-1"))
	s.assert(predDirection("cards", "rtl"))
	s.dpad("LEFT")
	s.assert(predFocused("card-2"))
	s.dpad("SELECT")
	s.assert(predText("selected", "card-2"))
	s.dpad("BACK")
	s.assert(predText("back-status", "back:10009:1"))
	s.dpad("RIGHT")
	s.assert(predFocused("card-1"))
	s.dpadN("LEFT", 2) // card-1 → card-2 → card-3 along the RTL row
	s.assert(predFocused("card-3"))
	s.pressKey("enter")
	s.assert(predText("last-key", "13"))
	s.pressKey("tab")
	s.assert(predText("last-key", "9"))
	s.fill("name-input", "مرحبا Fahis ١٢٣  x")
	s.assert(predTextAR("echo", "مرحبا Fahis ١٢٣  x"))
	s.erase("name-input", 2)
	s.assert(predTextAR("echo", "مرحبا Fahis ١٢٣ "))
	s.erase("name-input", 0)
	s.assert("{kind: absent, selector: " + sel("echo") + "}") // an empty <output> has no text and is not observed
	s.fill("pin-input", "4321")
	s.assert(predExists("pin-input"))
	writeTBTest(t, dir, "tv-rtl.fahis.yaml", "TV RTL browser", s)

	if v := rig.run(dir, "validate", "tv-rtl.fahis.yaml"); v.code != 0 {
		t.Fatalf("validate exit %d\n%s\n%s", v.code, v.stdout, v.stderr)
	}
	out := t.TempDir()
	res := rig.run(dir, "run", "tv-rtl.fahis.yaml", "--target", "tv", "--report", "json", "--output", out)
	if res.code != 0 {
		t.Fatalf("run exit %d\n%s\n%s\n%s", res.code, res.stdout, res.stderr, allRunText(t, out))
	}
	raw, v := readRun(t, out)
	if !hasValue(valuesOf(v, "result"), func(s string) bool { return s == "passed" }) {
		t.Errorf("no result passed in run.json:\n%s", raw)
	}
	if !hasValue(valuesOf(v, "mode"), func(s string) bool { return s == "devtools" }) {
		t.Errorf("device.mode devtools missing:\n%s", raw)
	}
	if !hasValue(valuesOf(v, "engine"), func(s string) bool {
		return strings.HasPrefix(s, "HeadlessChrome/") || strings.HasPrefix(s, "Chrome/")
	}) {
		t.Errorf("device.engine Chrome missing:\n%s", raw)
	}
	if !hasValue(valuesOf(v, "serial"), func(s string) bool { return s == "http://127.0.0.1:"+port }) {
		t.Errorf("device.serial missing:\n%s", raw)
	}
	if !strings.Contains(raw, "do not launch a .wgt") {
		t.Errorf("the attempt warning `do not launch a .wgt` is missing:\n%s", raw)
	}
	all := allRunText(t, out)
	for _, leak := range []string{"4321", "secret"} {
		if strings.Contains(all, leak) || strings.Contains(res.stdout, leak) || strings.Contains(res.stderr, leak) {
			t.Errorf("%q leaked into the report, an artifact or the output", leak)
		}
	}
	rig.noToolCalls()
}

func TestTizenBrowserMediaKeys(t *testing.T) {
	port := startDemoChrome(t, "")
	rig := newTBRig(t)
	dir := project(t, port, "")

	keys := []struct {
		key  string
		code string
		name string
	}{
		{"MEDIA_PLAY", "415", "MediaPlay"},
		{"MEDIA_PAUSE", "19", "MediaPause"},
		{"MEDIA_PLAY_PAUSE", "10252", "MediaPlayPause"},
		{"MEDIA_STOP", "413", "MediaStop"},
		{"MEDIA_FAST_FORWARD", "417", "MediaFastForward"},
		{"MEDIA_REWIND", "412", "MediaRewind"},
		{"MEDIA_NEXT", "10233", "MediaTrackNext"},
		{"MEDIA_PREVIOUS", "10232", "MediaTrackPrevious"},
	}
	s := &tbSteps{}
	s.wait(predFocused("card-1"))
	for _, k := range keys {
		s.dpad(k.key)
		s.assert(predText("last-key", k.code))
		s.assert(predText("last-key-name", k.name))
	}
	writeTBTest(t, dir, "tv-media.fahis.yaml", "TV media keys", s)

	out := t.TempDir()
	res := rig.run(dir, "run", "tv-media.fahis.yaml", "--target", "tv", "--report", "json", "--output", out)
	if res.code != 0 {
		t.Fatalf("run exit %d\n%s\n%s\n%s", res.code, res.stdout, res.stderr, allRunText(t, out))
	}
	rig.noToolCalls()
}

func freeLoopbackPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, p, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// trivialTest is a one-step test that passes against the demo (for target and config refusals).
func trivialTest(t *testing.T, dir, file string) {
	t.Helper()
	s := &tbSteps{}
	s.assert(predExists("card-1"))
	writeTBTest(t, dir, file, "trivial", s)
}

func TestTizenBrowserRefusals(t *testing.T) {
	port := startDemoChrome(t, "")
	rig := newTBRig(t)

	// a failing step: the run exits 1 and the report holds the step's error code.
	stepRefusal := func(t *testing.T, dir, name, code string, s *tbSteps) {
		t.Helper()
		s.assert(predExists("card-1"))
		writeTBTest(t, dir, name+".fahis.yaml", name, s)
		out := t.TempDir()
		res := rig.run(dir, "run", name+".fahis.yaml", "--target", "tv", "--report", "json", "--output", out)
		if res.code != 3 { // UNSUPPORTED_CAPABILITY is a prerequisite failure (exit 3), not a test failure
			t.Errorf("exit %d, want 3\n%s\n%s", res.code, res.stdout, res.stderr)
		}
		if all := res.stdout + res.stderr + allRunText(t, out); !strings.Contains(all, code) {
			t.Errorf("%s missing from the output and report:\n%s", code, all)
		}
	}
	dir := project(t, port, "")
	t.Run("press_dpad HOME", func(t *testing.T) {
		s := &tbSteps{}
		s.dpad("HOME")
		stepRefusal(t, dir, "home", "UNSUPPORTED_CAPABILITY", s)
	})
	t.Run("press_key search", func(t *testing.T) {
		s := &tbSteps{}
		s.pressKey("search")
		stepRefusal(t, dir, "search", "UNSUPPORTED_CAPABILITY", s)
	})
	t.Run("fill ime", func(t *testing.T) {
		s := &tbSteps{}
		s.add("fill: {target: {selector: " + sel("name-input") + "}, text: x, inputMode: ime}")
		stepRefusal(t, dir, "ime", "UNSUPPORTED_CAPABILITY", s)
	})
	t.Run("tap", func(t *testing.T) {
		s := &tbSteps{}
		s.add("tap: {target: {selector: " + sel("card-1") + "}}")
		stepRefusal(t, dir, "tap", "UNSUPPORTED_CAPABILITY", s)
	})

	t.Run("dead DevTools port", func(t *testing.T) {
		d := project(t, freeLoopbackPort(t), "")
		trivialTest(t, d, "t.fahis.yaml")
		out := t.TempDir()
		res := rig.run(d, "run", "t.fahis.yaml", "--target", "tv", "--report", "json", "--output", out)
		all := res.stdout + res.stderr + allRunText(t, out)
		if res.code != 3 || !strings.Contains(all, "PREREQUISITE_MISSING") || !strings.Contains(all, "--remote-debugging-port=") {
			t.Errorf("exit %d, want 3 with PREREQUISITE_MISSING and --remote-debugging-port=\n%s", res.code, all)
		}
	})
	t.Run("remote DevTools host", func(t *testing.T) {
		d := projectFor(t, "http://192.168.1.10:9222", "demo-web", "")
		trivialTest(t, d, "t.fahis.yaml")
		res := rig.run(d, "validate", "t.fahis.yaml", "--json")
		if all := res.stdout + res.stderr; res.code != 5 || !strings.Contains(all, "POLICY_DENIED") {
			t.Errorf("exit %d, want 5 with POLICY_DENIED\n%s", res.code, all)
		}
	})
	t.Run("device and devtools", func(t *testing.T) {
		d := project(t, port, `,"device":"R3CN30XXXX"`)
		trivialTest(t, d, "t.fahis.yaml")
		res := rig.run(d, "validate", "t.fahis.yaml", "--json")
		if all := res.stdout + res.stderr; res.code != 2 || !strings.Contains(all, "INVALID_INPUT") {
			t.Errorf("exit %d, want 2 with INVALID_INPUT\n%s", res.code, all)
		}
	})
	rig.noToolCalls()
}

func TestTizenBrowserNoSuchPage(t *testing.T) {
	port := startDemoChrome(t, "token=secret")
	rig := newTBRig(t)
	d := projectFor(t, "http://127.0.0.1:"+port, "no-such-page", "")
	trivialTest(t, d, "t.fahis.yaml")
	out := t.TempDir()
	res := rig.run(d, "run", "t.fahis.yaml", "--target", "tv", "--report", "json", "--output", out)
	all := res.stdout + res.stderr + allRunText(t, out)
	if res.code != 3 {
		t.Errorf("exit %d, want 3\n%s", res.code, all)
	}
	for _, want := range []string{"PREREQUISITE_MISSING", "no open page matches", "index.html"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q missing:\n%s", want, all)
		}
	}
	if strings.Contains(all, "secret") {
		t.Errorf("the page query leaked:\n%s", all)
	}
	rig.noToolCalls()
}

func TestTizenBrowserAmbiguousPage(t *testing.T) {
	port := startDemoChrome(t, "")
	pageURL := url.URL{Scheme: "file", Path: filepath.Join(repoRoot(t), "examples", "demo-web", "index.html")}
	openSecondTab(t, port, pageURL.String())
	rig := newTBRig(t)
	d := project(t, port, "")
	trivialTest(t, d, "t.fahis.yaml")
	out := t.TempDir()
	res := rig.run(d, "run", "t.fahis.yaml", "--target", "tv", "--report", "json", "--output", out)
	all := res.stdout + res.stderr + allRunText(t, out)
	if res.code == 0 || !strings.Contains(all, "AMBIGUOUS_SELECTOR") {
		t.Errorf("exit %d, want a failure with AMBIGUOUS_SELECTOR\n%s", res.code, all)
	}
	rig.noToolCalls()
}

func TestTizenBrowserLTROverflowAndScreenshot(t *testing.T) {
	port := startDemoChrome(t, "lang=en&defects=overflow")
	rig := newTBRig(t)
	dir := project(t, port, "")

	s := &tbSteps{}
	s.wait(predFocused("card-1"))
	s.assert(predDirection("cards", "ltr"))
	s.dpad("RIGHT")
	s.assert(predFocused("card-2"))
	s.assert("{kind: no_overflow, selector: " + sel("overflow-box") + "}")
	writeTBTest(t, dir, "tv-ltr.fahis.yaml", "TV LTR overflow", s)

	out := t.TempDir()
	res := rig.run(dir, "run", "tv-ltr.fahis.yaml", "--target", "tv", "--report", "json", "--output", out)
	if res.code != 1 {
		t.Fatalf("exit %d, want 1\n%s\n%s\n%s", res.code, res.stdout, res.stderr, allRunText(t, out))
	}
	pngs := findFiles(t, out, ".png")
	if len(pngs) == 0 {
		t.Fatalf("no failure screenshot under %s", out)
	}
	for _, p := range pngs {
		b, err := os.ReadFile(p)
		if err != nil || !bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
			t.Errorf("%s is not a PNG", p)
		}
	}
	rig.noToolCalls()
}

// tbMCP is an MCP client on a built `fahis mcp` process.
type tbMCP struct {
	t   *testing.T
	c   *client.Client
	ctx context.Context
	n   int
}

type tbEnvelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func startTBMCP(t *testing.T, rig *tbRig, dir string, extraArgs ...string) *tbMCP {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(cancel)
	cmdFunc := func(ctx context.Context, command string, env []string, args []string) (*exec.Cmd, error) {
		cmd := exec.CommandContext(ctx, command, args...)
		cmd.Env = env
		cmd.Dir = dir
		return cmd, nil
	}
	c, err := client.NewStdioMCPClientWithOptions(rig.bin, rig.env, append([]string{"mcp"}, extraArgs...), transport.WithCommandFunc(cmdFunc))
	if err != nil {
		t.Fatalf("start fahis mcp: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(ctx, gomcp.InitializeRequest{Params: gomcp.InitializeParams{
		ProtocolVersion: mcp.ProtocolVersion, ClientInfo: gomcp.Implementation{Name: "tizen-browser-e2e", Version: "0"},
	}}); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	return &tbMCP{t: t, c: c, ctx: ctx}
}

// call adds a fresh requestId to the tools whose schema requires one.
func (m *tbMCP) call(name string, args map[string]any) tbEnvelope {
	m.t.Helper()
	switch name {
	case "start_session", "press_dpad", "execute_batch", "save_test":
		m.n++
		args["requestId"] = fmt.Sprintf("r%d", m.n)
	}
	res, err := m.c.CallTool(m.ctx, gomcp.CallToolRequest{Params: gomcp.CallToolParams{Name: name, Arguments: args}})
	if err != nil {
		m.t.Fatalf("%s: protocol error: %v", name, err)
	}
	if len(res.Content) != 1 {
		m.t.Fatalf("%s: %d content blocks", name, len(res.Content))
	}
	text, ok := res.Content[0].(gomcp.TextContent)
	if !ok {
		m.t.Fatalf("%s: content is %T", name, res.Content[0])
	}
	var env tbEnvelope
	if err := json.Unmarshal([]byte(text.Text), &env); err != nil {
		m.t.Fatalf("%s: %v: %s", name, err, text.Text)
	}
	return env
}

func (m *tbMCP) ok(name string, args map[string]any) json.RawMessage {
	m.t.Helper()
	env := m.call(name, args)
	if !env.OK {
		m.t.Fatalf("%s failed: %+v", name, env.Error)
	}
	return env.Data
}

func (m *tbMCP) fails(name string, args map[string]any, code string) {
	m.t.Helper()
	env := m.call(name, args)
	if env.OK || env.Error == nil || env.Error.Code != code {
		m.t.Fatalf("%s: want %s, got ok=%v error=%+v", name, code, env.OK, env.Error)
	}
}

func (m *tbMCP) session(launch bool) string {
	m.t.Helper()
	var d struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(m.ok("start_session", map[string]any{"target": "tv", "launch": launch}), &d); err != nil || d.SessionID == "" {
		m.t.Fatalf("start_session: %v %+v", err, d)
	}
	return d.SessionID
}

func mcpTextPred(id, expected string) map[string]any {
	return map[string]any{"kind": "text", "selector": map[string]any{"resourceId": id}, "expected": expected, "match": "exact"}
}

func TestTizenBrowserMCP(t *testing.T) {
	port := startDemoChrome(t, "")
	rig := newTBRig(t)
	dir := project(t, port, "")

	m := startTBMCP(t, rig, dir)
	sid := m.session(true)
	var screen struct {
		SnapshotID string `json:"snapshotId"`
	}
	if err := json.Unmarshal(m.ok("get_screen", map[string]any{"sessionId": sid}), &screen); err != nil || screen.SnapshotID == "" {
		t.Fatalf("get_screen: %v %+v", err, screen)
	}
	m.ok("press_dpad", map[string]any{"sessionId": sid, "key": "LEFT"})
	var foc struct {
		Element struct {
			ResourceID string `json:"resourceId"`
		} `json:"element"`
	}
	if err := json.Unmarshal(m.ok("get_focused_element", map[string]any{"sessionId": sid}), &foc); err != nil || foc.Element.ResourceID != "card-2" {
		t.Fatalf("get_focused_element: %v %+v", err, foc)
	}
	m.ok("get_screen_diff", map[string]any{"sessionId": sid, "baseSnapshotId": screen.SnapshotID})
	m.ok("execute_batch", map[string]any{"sessionId": sid, "actions": []any{
		map[string]any{"op": "press_dpad", "key": "SELECT"},
		map[string]any{"op": "press_dpad", "key": "MEDIA_PLAY"},
	}})
	m.ok("wait_for", map[string]any{"sessionId": sid, "predicate": mcpTextPred("last-key", "415")})
	m.ok("assert_state", map[string]any{"sessionId": sid, "predicate": mcpTextPred("selected", "card-2")})
	m.ok("capture_screenshot", map[string]any{"sessionId": sid})
	m.ok("save_test", map[string]any{"sessionId": sid, "path": "saved.fahis.yaml", "name": "Saved from MCP"})
	m.ok("end_session", map[string]any{"sessionId": sid})

	if v := rig.run(dir, "validate", "saved.fahis.yaml"); v.code != 0 {
		t.Fatalf("validate saved test: exit %d\n%s\n%s", v.code, v.stdout, v.stderr)
	}
	saved, err := os.ReadFile(filepath.Join(dir, "saved.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "platforms: [tizen]") {
		t.Errorf("the saved test lacks `platforms: [tizen]`:\n%s", saved)
	}

	// The saved test replays on a fresh Chrome.
	port2 := startDemoChrome(t, "")
	dir2 := project(t, port2, "")
	if err := os.WriteFile(filepath.Join(dir2, "saved.fahis.yaml"), saved, 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	res := rig.run(dir2, "run", "saved.fahis.yaml", "--target", "tv", "--report", "json", "--output", out)
	if res.code != 0 {
		t.Fatalf("run saved test: exit %d\n%s\n%s\n%s", res.code, res.stdout, res.stderr, allRunText(t, out))
	}

	// A read-only server observes but never presses.
	ro := startTBMCP(t, rig, dir, "--read-only")
	rsid := ro.session(false)
	ro.fails("press_dpad", map[string]any{"sessionId": rsid, "key": "LEFT"}, "POLICY_DENIED")

	// Nothing focused: get_focused_element finds no element.
	if got := evalInPage(context.Background(), port, `document.activeElement.blur(), String(document.activeElement === document.body)`); got != "true" {
		t.Fatalf("blur: document.activeElement is not the body (%q)", got)
	}
	ro.fails("get_focused_element", map[string]any{"sessionId": rsid}, "ELEMENT_NOT_FOUND")
	rig.noToolCalls()
}
