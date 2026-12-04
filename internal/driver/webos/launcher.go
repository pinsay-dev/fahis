package webos

import (
	"os"
	"os/exec"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// lookNode resolves node.exe for the Windows npm shim path. Tests replace it.
var lookNode = exec.LookPath

// resolveLauncher turns the path LookPath found into the program and leading arguments to start. Off Windows
// the path runs as is. On Windows an .exe runs as is; an npm .cmd shim is never run (CreateProcess cannot
// start it without a shell): its folder holds node_modules/@webos-tools/cli/bin/<tool>.js, which runs under
// node.exe. Anything else is UnsupportedCapability.
func resolveLauncher(path, goos string, stat func(string) (os.FileInfo, error)) (string, []string, error) {
	if goos != "windows" {
		return path, nil, nil
	}
	cut := strings.LastIndexAny(path, `\/`)
	if cut < 0 {
		return "", nil, errcode.New(errcode.UnsupportedCapability, "ares launcher path must be absolute")
	}
	dir, file := path[:cut], path[cut+1:]
	dot := strings.LastIndex(file, ".")
	if dot < 0 {
		return "", nil, errcode.New(errcode.UnsupportedCapability, "cannot run the ares launcher "+file+" directly: it is not an .exe or an npm .cmd shim")
	}
	tool, ext := file[:dot], strings.ToLower(file[dot:])
	switch ext {
	case ".exe":
		return path, nil, nil
	case ".cmd":
		js := dir + `\node_modules\@webos-tools\cli\bin\` + tool + ".js"
		if fi, err := stat(js); err == nil && fi != nil && fi.Mode().IsRegular() {
			if node, err := lookNode("node.exe"); err == nil {
				return node, []string{js}, nil
			}
		}
		return "", nil, errcode.New(errcode.UnsupportedCapability, "cannot run the ares .cmd shim directly: node.exe or the shim's "+tool+".js entry point was not found")
	}
	return "", nil, errcode.New(errcode.UnsupportedCapability, "cannot run the ares launcher "+file+" directly: it is not an .exe or an npm .cmd shim")
}
