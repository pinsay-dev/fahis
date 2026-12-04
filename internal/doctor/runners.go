package doctor

import (
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/driver/tizen"
	"github.com/pinsay-dev/fahis/internal/driver/webos"
)

// isDefaultRunner reports whether r is the production Android runner (what normalizeEnv and the CLI pass). The
// Apple and TV probes then use their own runners, which cap output while the tool runs and bound pipe waits.
func isDefaultRunner(r android.Runner) bool {
	switch r.(type) {
	case android.ExecRunner, *android.ExecRunner:
		return true
	}
	return false
}

func appleRunner(env Env) apple.Runner {
	if isDefaultRunner(env.Run) {
		return apple.ExecRunner{}
	}
	return env.Run
}

func tizenRunner(env Env) tizen.Runner {
	if isDefaultRunner(env.Run) {
		return tizen.ExecRunner{}
	}
	return env.Run
}

func webosRunner(env Env) webos.Runner {
	if isDefaultRunner(env.Run) {
		return webos.ExecRunner{}
	}
	return env.Run
}
