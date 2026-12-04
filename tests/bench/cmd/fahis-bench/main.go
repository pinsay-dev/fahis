// Command fahis-bench drives a real `fahis mcp` (stdio) like an agent does and records, per screen, the raw UIA2
// XML bytes, the distilled get_screen bytes, latencies and the core process RSS as JSONL.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/tests/bench/benchdata"
)

type screenSpec struct {
	Screen string            `json:"screen"`
	Steps  []json.RawMessage `json:"steps"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "fahis-bench:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("fahis-bench", flag.ContinueOnError)
	fahisBin := fs.String("fahis", "", "path to a fahis binary built with -tags bench (required)")
	config := fs.String("config", "", "fahis.json (required)")
	app := fs.String("app", "", "target key in the config (required)")
	screensFile := fs.String("screens", "", "JSON list of {screen, steps} (required)")
	iterations := fs.Int("iterations", 20, "get_screen calls per screen")
	out := fs.String("out", "", "output directory (required)")
	firstInstall := fs.Bool("first-install", false, "the caller uninstalled UIA2 first")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *fahisBin == "" || *config == "" || *app == "" || *screensFile == "" || *out == "" {
		return fmt.Errorf("--fahis, --config, --app, --screens and --out are required")
	}
	raw, err := os.ReadFile(*screensFile)
	if err != nil {
		return err
	}
	var screens []screenSpec
	if err := json.Unmarshal(raw, &screens); err != nil {
		return fmt.Errorf("--screens: %w", err)
	}
	rawDir, err := filepath.Abs(filepath.Join(*out, "raw", *app))
	if err != nil {
		return err
	}
	distDir := filepath.Join(*out, "distilled", *app)
	for _, d := range []string{rawDir, distDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	jsonl, err := os.Create(filepath.Join(*out, *app+".jsonl"))
	if err != nil {
		return err
	}
	defer jsonl.Close()
	enc := json.NewEncoder(jsonl)
	emit := func(r benchdata.Record) error { return enc.Encode(r) }

	if err := emit(benchdata.Record{Kind: "env", Env: collectEnv(*fahisBin, *config, *app)}); err != nil {
		return err
	}

	stderrLog, err := os.Create(filepath.Join(*out, *app+".stderr.log"))
	if err != nil {
		return err
	}
	defer stderrLog.Close()
	cmd := exec.Command(*fahisBin, "mcp", "--config", *config)
	cmd.Env = append(os.Environ(), "FAHIS_BENCH_RAW_DIR="+rawDir)
	cmd.Stderr = stderrLog
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	t0 := time.Now()
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	waitStarted := false
	reaped := false // the success path already received from exited
	finish := func() {
		_ = stdin.Close()
		if waitStarted {
			return
		}
		waitStarted = true
		go func() { exited <- cmd.Wait() }()
	}
	defer func() {
		finish()
		if reaped {
			return
		}
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			<-exited
		}
	}()
	sampler, err := startRSS(int32(cmd.Process.Pid))
	if err != nil {
		return fmt.Errorf("rss sampler: %w", err)
	}
	var sampled bool
	defer func() {
		if !sampled {
			sampler.finish()
		}
	}()

	c := newMCPClient(stdin, stdout)
	if err := c.initialize(); err != nil {
		return err
	}
	start, err := c.call("start_session", map[string]any{"requestId": "bench-start", "target": *app, "launch": true})
	if err != nil {
		return err
	}
	coldMs := ms(time.Since(t0))
	if !start.OK {
		return fmt.Errorf("start_session failed: %s", start.ErrCode)
	}
	var sd struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(start.Data, &sd); err != nil || sd.SessionID == "" {
		return fmt.Errorf("start_session: no sessionId")
	}

	n := 0
	for _, sc := range screens {
		if len(sc.Steps) > 0 {
			ok, err := runBatch(c, emit, *app, sc, sd.SessionID)
			if err != nil {
				return err
			}
			if !ok {
				fmt.Fprintf(os.Stderr, "fahis-bench: navigation to %q failed; screen skipped\n", sc.Screen)
				continue
			}
		}
		for it := 1; it <= *iterations; it++ {
			before := listRaw(rawDir)
			res, err := c.call("get_screen", map[string]any{"sessionId": sd.SessionID})
			if err != nil {
				return err
			}
			if !res.OK {
				return fmt.Errorf("get_screen %s #%d failed: %s", sc.Screen, it, res.ErrCode)
			}
			n++
			if err := os.WriteFile(filepath.Join(distDir, fmt.Sprintf("%d.json", n)), res.Raw, 0o600); err != nil {
				return err
			}
			rec := &benchdata.Screen{App: *app, Screen: sc.Screen, Iteration: it, DistilledBytes: len(res.Raw),
				GetScreenMs: ms(res.Elapsed), Elements: countElements(res.Data)}
			if name := newestNew(rawDir, before); name != "" {
				rec.RawFile = name
				if fi, err := os.Stat(filepath.Join(rawDir, name)); err == nil {
					rec.RawBytes = int(fi.Size())
				}
			}
			if err := emit(benchdata.Record{Kind: "screen", Screen: rec}); err != nil {
				return err
			}
		}
	}

	if _, err := c.call("end_session", map[string]any{"sessionId": sd.SessionID}); err != nil {
		return err
	}
	finish()
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
		<-exited
	}
	reaped = true
	sampled = true
	med, max := sampler.finish()
	return emit(benchdata.Record{Kind: "process", Process: &benchdata.Process{App: *app, ColdStartMs: coldMs,
		FirstInstall: *firstInstall, RSSMedianMiB: med, RSSMaxMiB: max}})
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// runBatch sends a screen's navigation batch and records one Action per step. It reports whether the batch ran.
func runBatch(c *mcpClient, emit func(benchdata.Record) error, app string, sc screenSpec, session string) (bool, error) {
	res, err := c.call("execute_batch", map[string]any{"requestId": "bench-nav-" + sc.Screen, "sessionId": session, "actions": sc.Steps})
	if err != nil {
		return false, err
	}
	if !res.OK {
		var e struct {
			Error struct {
				FailedIndex    *int `json:"failedIndex"`
				CompletedCount *int `json:"completedCount"`
			} `json:"error"`
		}
		var env struct {
			StructuredContent json.RawMessage `json:"structuredContent"`
		}
		_ = json.Unmarshal(res.Raw, &env)
		_ = json.Unmarshal(env.StructuredContent, &e)
		idx := 0
		if e.Error.FailedIndex != nil {
			idx = *e.Error.FailedIndex
		}
		return false, emit(benchdata.Record{Kind: "action", Action: &benchdata.Action{App: app,
			Step: fmt.Sprintf("%s/%d", sc.Screen, idx), Ms: ms(res.Elapsed), OK: false, ErrorCode: res.ErrCode}})
	}
	var bd struct {
		Results []struct {
			Index      int    `json:"index"`
			Op         string `json:"op"`
			DurationMs int64  `json:"durationMs"`
		} `json:"results"`
	}
	if err := json.Unmarshal(res.Data, &bd); err != nil {
		return false, fmt.Errorf("execute_batch: bad data: %w", err)
	}
	for _, r := range bd.Results {
		if err := emit(benchdata.Record{Kind: "action", Action: &benchdata.Action{App: app,
			Step: fmt.Sprintf("%s/%d:%s", sc.Screen, r.Index, r.Op), Ms: float64(r.DurationMs), OK: true}}); err != nil {
			return false, err
		}
	}
	return true, nil
}

func countElements(data json.RawMessage) int {
	var d struct {
		Elements []json.RawMessage `json:"elements"`
		Snapshot *struct {
			Elements []json.RawMessage `json:"elements"`
		} `json:"snapshot"`
	}
	if json.Unmarshal(data, &d) != nil {
		return 0
	}
	if d.Snapshot != nil {
		return len(d.Snapshot.Elements)
	}
	return len(d.Elements)
}

func listRaw(dir string) map[string]bool {
	m := map[string]bool{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		m[e.Name()] = true
	}
	return m
}

// newestNew returns the newest raw file not in before (names embed a zero-padded timestamp), or "".
func newestNew(dir string, before map[string]bool) string {
	var fresh []string
	for name := range listRaw(dir) {
		if !before[name] && strings.HasSuffix(name, ".xml") {
			fresh = append(fresh, name)
		}
	}
	if len(fresh) == 0 {
		return ""
	}
	sort.Strings(fresh)
	return fresh[len(fresh)-1]
}

func sh(name string, args ...string) string {
	var b bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stdout = &b
	if cmd.Run() != nil {
		return ""
	}
	return strings.TrimSpace(b.String())
}

func adbPath() string {
	if p, err := exec.LookPath("adb"); err == nil {
		return p
	}
	return filepath.Join(os.Getenv("HOME"), "Library", "Android", "sdk", "platform-tools", "adb")
}

func collectEnv(fahisBin, config, app string) *benchdata.Env {
	env := &benchdata.Env{Apps: map[string]string{}}
	env.Host = sh("uname", "-sm")
	env.GoVersion = sh("go", "version")
	env.FahisVersion = strings.SplitN(sh(fahisBin, "version"), "\n", 2)[0]
	adb := adbPath()
	if serial := os.Getenv("FAHIS_BENCH_SERIAL"); serial != "" {
		env.Device = sh(adb, "-s", serial, "shell", "getprop", "ro.product.model")
		env.AndroidRelease = sh(adb, "-s", serial, "shell", "getprop", "ro.build.version.release")
		var cfg struct {
			Targets map[string]struct {
				App string `json:"app"`
			} `json:"targets"`
		}
		if b, err := os.ReadFile(config); err == nil && json.Unmarshal(b, &cfg) == nil {
			if pkg := cfg.Targets[app].App; pkg != "" {
				dump := sh(adb, "-s", serial, "shell", "dumpsys", "package", pkg)
				var name, code string
				for _, line := range strings.Split(dump, "\n") {
					line = strings.TrimSpace(line)
					if v, ok := strings.CutPrefix(line, "versionName="); ok && name == "" {
						name = v
					}
					if strings.HasPrefix(line, "versionCode=") && code == "" {
						code = strings.Fields(strings.TrimPrefix(line, "versionCode="))[0]
					}
				}
				env.Apps[app] = fmt.Sprintf("%s (%s)", name, code)
			}
		}
	}
	env.UIA2Version = uia2Version()
	return env
}

func uia2Version() string {
	b, err := os.ReadFile("drivers.lock.json")
	if err != nil {
		return ""
	}
	var lock struct {
		Components []struct{ Name, Version string } `json:"components"`
	}
	if json.Unmarshal(b, &lock) != nil {
		return ""
	}
	for _, c := range lock.Components {
		if c.Name == "appium-uiautomator2-server" {
			return c.Version
		}
	}
	return ""
}
