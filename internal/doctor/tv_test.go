package doctor

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

// fakeLookPath returns a host-appropriate executable path: the TV CLIs require an .exe on Windows.
func fakeLookPath(name string) (string, error) {
	if runtime.GOOS == "windows" {
		return "/usr/bin/" + name + ".exe", nil
	}
	return "/usr/bin/" + name, nil
}

var webosTools = []string{"ares-install", "ares-launch", "ares-inspect", "ares-setup-device", "ares-device"}

func tvEnv(r *fakeRunner, p ...driver.Platform) Env {
	l, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		panic(err)
	}
	return Env{
		Lang: i18n.EN, Platforms: p, Lock: l, Run: r, GOOS: "linux",
		lookPath: fakeLookPath,
	}
}

func fakeWebOSRunner(t *testing.T, versions map[string]string) *fakeRunner {
	t.Helper()
	r := newFakeRunner()
	for _, tool := range webosTools {
		b, err := os.ReadFile(filepath.Join("..", "driver", "webos", "testdata", tool+"-version.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if v, ok := versions[tool]; ok {
			b = []byte("Version: " + v + "\n")
		}
		r.on(tool+" --version", b, nil, nil)
	}
	return r
}

func fakeTizenRunner() *fakeRunner {
	r := newFakeRunner()
	r.on("sdb version", []byte("Smart Development Bridge version 4.2.19\n"), nil, nil)
	r.on("tizen version", []byte("Tizen CLI 2.5.25\n"), nil, nil)
	return r
}

func TestTVNotRequested(t *testing.T) {
	r := newFakeRunner()
	env := normalizeEnv(tvEnv(r))
	tz := checkTizen(context.Background(), env)
	if len(tz) != 1 || tz[0].ID != "tizen.tools" || tz[0].Status != NotApplicable || tz[0].Evidence != "tizen not requested" {
		t.Errorf("tizen: %+v", tz)
	}
	wo := checkWebOS(context.Background(), env)
	if len(wo) != 2 || wo[0].ID != "webos.tools" || wo[1].ID != "webos.inspector_transport" {
		t.Fatalf("webos: %+v", wo)
	}
	for _, x := range wo {
		if x.Status != NotApplicable || x.Evidence != "webos not requested" {
			t.Errorf("%s: %+v", x.ID, x)
		}
	}
	if len(r.calls) != 0 {
		t.Errorf("runner calls = %v, want none", r.calls)
	}
}

func TestTizenToolsMissingFailsArabic(t *testing.T) {
	env := tvEnv(newFakeRunner(), driver.Tizen)
	env.Lang = i18n.AR
	env.lookPath = func(string) (string, error) { return "", errors.New("not found") }
	res := checkTizen(context.Background(), normalizeEnv(env))
	if res[0].Status != Fail || !strings.Contains(res[0].Evidence, "sdb") {
		t.Fatalf("got %+v", res[0])
	}
	if want := i18n.T(i18n.AR, "doctor.tizen.tools.install"); res[0].Fix != want || !strings.Contains(want, "Tizen Studio") {
		t.Errorf("fix = %q", res[0].Fix)
	}
}

func TestTizenOKWarns(t *testing.T) {
	res := checkTizen(context.Background(), normalizeEnv(tvEnv(fakeTizenRunner(), driver.Tizen)))
	if res[0].Status != Warn {
		t.Fatalf("got %+v", res[0])
	}
	if !strings.Contains(res[0].Evidence, "sdb 4.2.19") || !strings.Contains(res[0].Evidence, "tizen 2.5.25") {
		t.Errorf("evidence = %q", res[0].Evidence)
	}
}

func TestTizenLockEntryMissing(t *testing.T) {
	env := tvEnv(fakeTizenRunner(), driver.Tizen)
	env.Lock.Components = nil
	res := checkTizen(context.Background(), normalizeEnv(env))
	if res[0].Status != Fail || res[0].Evidence != "drivers lock has no tizen-studio-cli entry" {
		t.Errorf("got %+v", res[0])
	}
}

func TestCheckTizenDevTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Browser":"Chrome/63.0.3239.0","Protocol-Version":"1.2"}`))
	}))
	defer srv.Close()

	env := tvEnv(newFakeRunner(), driver.Tizen)
	env.TizenDevTools = map[string]string{"tv": srv.URL, "down": "http://127.0.0.1:1"}
	env.lookPath = func(string) (string, error) { return "", errors.New("not found") }
	res := checkTizen(context.Background(), normalizeEnv(env))
	if len(res) != 3 || res[0].ID != "tizen.devtools.down" || res[1].ID != "tizen.devtools.tv" || res[2].ID != "tizen.tools" {
		t.Fatalf("got %+v", res)
	}
	if res[0].Status != Fail || !strings.Contains(res[0].Evidence, "--remote-debugging-port=1") {
		t.Errorf("down: %+v", res[0])
	}
	if res[1].Status != Pass || !strings.Contains(res[1].Evidence, "Chrome/63.0.3239.0") {
		t.Errorf("tv: %+v", res[1])
	}
	if res[2].Status != NotApplicable {
		t.Errorf("tools: %+v, want not applicable", res[2])
	}

	env.TizenTV = true
	res = checkTizen(context.Background(), normalizeEnv(env))
	if len(res) != 3 || res[2].ID != "tizen.tools" || res[2].Status != Fail {
		t.Fatalf("with a TV target: %+v", res)
	}
}

func TestCheckTizenBrowserOnlyRunsNoTVTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"Browser":"Chrome/63.0.3239.0","Protocol-Version":"1.2"}`))
	}))
	defer srv.Close()

	r := newFakeRunner()
	env := tvEnv(r, driver.Tizen)
	env.TizenDevTools = map[string]string{"tv": srv.URL}
	env.lookPath = fakeLookPath
	res := checkTizen(context.Background(), normalizeEnv(env))
	if len(res) != 2 || res[0].ID != "tizen.devtools.tv" || res[1].ID != "tizen.tools" {
		t.Fatalf("got %+v", res)
	}
	if res[0].Status != Pass || !strings.Contains(res[0].Evidence, "Chrome/63.0.3239.0") {
		t.Errorf("devtools: %+v", res[0])
	}
	if res[1].Status != NotApplicable || !strings.Contains(res[1].Evidence, "only needed for TV targets") {
		t.Errorf("tools: %+v, want not applicable", res[1])
	}
	if len(r.calls) != 0 {
		t.Fatalf("browser-only config ran TV tools: %v", r.calls)
	}
}

func TestWebOSAllQualified(t *testing.T) {
	res := checkWebOS(context.Background(), normalizeEnv(tvEnv(fakeWebOSRunner(t, nil), driver.WebOS)))
	if len(res) != 2 {
		t.Fatalf("got %+v", res)
	}
	if res[0].Status != Pass || res[0].Evidence != "ares-* 3.2.6" {
		t.Errorf("tools: %+v", res[0])
	}
	if res[1].ID != "webos.inspector_transport" || res[1].Status != Fail || res[1].Fix == "" {
		t.Errorf("transport: %+v", res[1])
	}
}

func TestWebOSOldVersionWarns(t *testing.T) {
	r := fakeWebOSRunner(t, map[string]string{"ares-launch": "3.2.5"})
	res := checkWebOS(context.Background(), normalizeEnv(tvEnv(r, driver.WebOS)))
	if res[0].Status != Warn || !strings.Contains(res[0].Evidence, "ares-launch 3.2.5") || !strings.Contains(res[0].Evidence, "qualified: 3.2.6") {
		t.Errorf("got %+v", res[0])
	}
	if res[0].Fix != i18n.T(i18n.EN, "doctor.webos.tools.version") {
		t.Errorf("fix = %q", res[0].Fix)
	}
}

func TestWebOSMissingFails(t *testing.T) {
	env := tvEnv(newFakeRunner(), driver.WebOS)
	env.lookPath = func(string) (string, error) { return "", errors.New("not found") }
	res := checkWebOS(context.Background(), normalizeEnv(env))
	if res[0].Status != Fail || res[0].Fix != i18n.T(i18n.EN, "doctor.webos.tools.install") {
		t.Errorf("got %+v", res[0])
	}
	if res[1].Status != Fail {
		t.Errorf("transport: %+v", res[1])
	}
}

func TestRunWebOSExitCode(t *testing.T) {
	r := newFakeRunner()
	wireHealthyRunner(t, r)
	env := baseHealthyEnv(t, r)
	env.Platforms = []driver.Platform{driver.WebOS}
	env.lookPath = fakeLookPath
	for _, tool := range webosTools {
		r.on(tool+" --version", []byte("Version: 3.2.6\n"), nil, nil)
	}
	results := Run(context.Background(), env)
	if ExitCode(results) != 3 {
		t.Errorf("ExitCode = %d, want 3", ExitCode(results))
	}
	var ids []string
	for _, x := range results {
		ids = append(ids, x.ID)
	}
	i := indexOf(ids, "webos.tools")
	if i < 0 || ids[i+1] != "webos.inspector_transport" || ids[i-1] != "tizen.tools" || ids[i+2] != "worker.tls" {
		t.Errorf("ids = %v", ids)
	}
	if res := findResult(t, results, "webos.tools"); res.Status != Pass {
		t.Errorf("tools: %+v", res)
	}
	if res := findResult(t, results, "webos.inspector_transport"); res.Status != Fail {
		t.Errorf("transport: %+v", res)
	}
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

func TestTizenToolsMissingFixNamesBrowserTarget(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
		env := tvEnv(newFakeRunner(), driver.Tizen)
		env.Lang = lang
		env.lookPath = func(string) (string, error) { return "", errors.New("not found") }
		res := checkTizen(context.Background(), normalizeEnv(env))
		if res[0].Status != Fail || !strings.Contains(res[0].Evidence, "sdb") {
			t.Fatalf("%s: got %+v", lang, res[0])
		}
		if !strings.Contains(res[0].Fix, "--devtools") {
			t.Errorf("%s: fix = %q, want it to name --devtools", lang, res[0].Fix)
		}
	}
}
