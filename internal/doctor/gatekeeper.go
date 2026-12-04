package doctor

import (
	"context"

	"github.com/pinsay-dev/fahis/internal/i18n"
)

// checkHostGatekeeper reports whether the running fahis binary carries the macOS download quarantine flag.
func checkHostGatekeeper(_ context.Context, env Env) Result {
	const id = "host.gatekeeper"
	if env.GOOS != "darwin" {
		return Result{ID: id, Status: NotApplicable, Summary: i18n.T(env.Lang, "doctor.host.gatekeeper.summary.na")}
	}
	exe, err := env.executable()
	if err != nil {
		return Result{ID: id, Status: Warn, Summary: i18n.T(env.Lang, "doctor.host.gatekeeper.summary.unknown"),
			Evidence: err.Error(), Fix: i18n.T(env.Lang, "doctor.host.gatekeeper.fix", "<path to fahis>")}
	}
	q, err := env.quarantined(exe)
	switch {
	case err != nil:
		return Result{ID: id, Status: Warn, Summary: i18n.T(env.Lang, "doctor.host.gatekeeper.summary.unknown"),
			Evidence: exe + ": " + err.Error(), Fix: i18n.T(env.Lang, "doctor.host.gatekeeper.fix", exe)}
	case q:
		return Result{ID: id, Status: Warn, Summary: i18n.T(env.Lang, "doctor.host.gatekeeper.summary.warn"),
			Evidence: exe + ": com.apple.quarantine set", Fix: i18n.T(env.Lang, "doctor.host.gatekeeper.fix", exe)}
	default:
		return Result{ID: id, Status: Pass, Summary: i18n.T(env.Lang, "doctor.host.gatekeeper.summary"),
			Evidence: exe + ": no com.apple.quarantine"}
	}
}
