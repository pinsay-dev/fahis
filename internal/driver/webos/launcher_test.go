package webos

import (
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// fakeInfo is a minimal os.FileInfo whose mode the launcher tests choose.
type fakeInfo struct {
	os.FileInfo
	mode os.FileMode
}

func (f fakeInfo) Mode() os.FileMode { return f.mode }

func TestResolveLauncher(t *testing.T) {
	lookNode = func(string) (string, error) { return `C:\Program Files\nodejs\node.exe`, nil }
	t.Cleanup(func() { lookNode = exec.LookPath })
	have := map[string]bool{}
	stat := func(p string) (os.FileInfo, error) {
		if have[p] {
			return fakeInfo{mode: 0o644}, nil
		}
		return nil, os.ErrNotExist
	}
	for _, dir := range []string{`C:\Users\a b\AppData\Roaming\npm`, `D:\x & y\npm`, `D:\50%\^caret\npm`, `C:/forward/npm`} {
		js := dir + `\node_modules\@webos-tools\cli\bin\ares-inspect.js`
		have[js] = true
		prog, prefix, err := resolveLauncher(dir+`\ares-inspect.cmd`, "windows", stat)
		if err != nil || prog != `C:\Program Files\nodejs\node.exe` || !reflect.DeepEqual(prefix, []string{js}) {
			t.Errorf("%s: %q %q %v", dir, prog, prefix, err)
		}
		// the same folder without the entry point
		delete(have, js)
		_, _, err = resolveLauncher(dir+`\ares-inspect.CMD`, "windows", stat)
		if errcode.CodeOf(err) != errcode.UnsupportedCapability {
			t.Errorf("%s without js: %v", dir, err)
		}
	}
	exe := `C:\50% & ^x\ares-inspect.exe`
	if p, pre, err := resolveLauncher(exe, "windows", stat); err != nil || p != exe || pre != nil {
		t.Errorf("exe: %q %q %v", p, pre, err)
	}
	for _, path := range []string{`C:\x\ares.bat`, `C:\x\ares`, `ares-inspect.ps1`, `ares-inspect.cmd`, `ares-inspect.exe`} {
		if _, _, err := resolveLauncher(path, "windows", stat); errcode.CodeOf(err) != errcode.UnsupportedCapability {
			t.Errorf("%s: %v", path, err)
		}
	}
	for _, goos := range []string{"linux", "darwin"} {
		if p, pre, err := resolveLauncher("/opt/a b/ares-inspect.cmd", goos, stat); err != nil || p != "/opt/a b/ares-inspect.cmd" || pre != nil {
			t.Errorf("%s: %q %q %v", goos, p, pre, err)
		}
	}
}

func TestResolveLauncherNeedsNode(t *testing.T) {
	lookNode = func(string) (string, error) { return "", errors.New("no node") }
	t.Cleanup(func() { lookNode = exec.LookPath })
	stat := func(string) (os.FileInfo, error) { return fakeInfo{mode: 0o644}, nil }
	_, _, err := resolveLauncher(`C:\npm\ares-launch.cmd`, "windows", stat)
	if errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("%v", err)
	}
}

func TestResolveLauncherJSMustBeRegularFile(t *testing.T) {
	lookNode = func(string) (string, error) { return `C:\node.exe`, nil }
	t.Cleanup(func() { lookNode = exec.LookPath })
	stat := func(string) (os.FileInfo, error) { return fakeInfo{mode: os.ModeDir | 0o755}, nil }
	_, _, err := resolveLauncher(`C:\npm\ares-inspect.cmd`, "windows", stat)
	if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), ".cmd shim") {
		t.Fatalf("directory entry: %v", err)
	}
}
