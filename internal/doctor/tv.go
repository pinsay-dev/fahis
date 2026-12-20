package doctor

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/tizen"
	"github.com/pinsay-dev/fahis/internal/driver/webos"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

const (
	tizenComponentName = "tizen-studio-cli"
	webosComponentName = "webos-tools-cli"
	tvEvidenceCap      = 300
)

func tvResult(env Env, id string, status Status, evidence, fixKey string) Result {
	r := Result{
		ID:       id,
		Status:   status,
		Summary:  i18n.T(env.Lang, "doctor.tv.status."+string(status), id),
		Evidence: evidence,
	}
	if fixKey != "" && (status == Warn || status == Fail) {
		r.Fix = i18n.T(env.Lang, fixKey)
	}
	return r
}

func clipEvidence(s string) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) > tvEvidenceCap {
		s = strings.ToValidUTF8(s[:tvEvidenceCap], "")
	}
	return s
}

// checkTizen runs the Tizen checks (SPEC §16.1) when tizen is requested: one tizen.devtools.<target> result per
// browser target (does its DevTools endpoint answer, and with which engine), then the TV tools check. When every
// tizen target is a browser target, missing TV tools are not applicable instead of a failure.
func checkTizen(ctx context.Context, env Env) []Result {
	const id = "tizen.tools"
	if !env.hasPlatform(driver.Tizen) {
		return []Result{tvResult(env, id, NotApplicable, "tizen not requested", "")}
	}
	var out []Result
	for _, name := range slices.Sorted(maps.Keys(env.TizenDevTools)) {
		endpoint := env.TizenDevTools[name]
		v, err := webtv.ReadVersion(ctx, strings.TrimRight(endpoint, "/"))
		if err != nil {
			out = append(out, tvResult(env, "tizen.devtools."+name, Fail, clipEvidence(err.Error()), "doctor.tizen.devtools.start"))
			continue
		}
		out = append(out, tvResult(env, "tizen.devtools."+name, Pass, clipEvidence(endpoint+" answers: "+v.Browser), ""))
	}
	browserOnly := len(env.TizenDevTools) > 0 && !env.TizenTV
	if _, ok := env.Lock.Component(tizenComponentName); !ok {
		return append(out, tvResult(env, id, Fail, "drivers lock has no tizen-studio-cli entry", ""))
	}
	v, err := tizen.CLI{Run: tizenRunner(env), LookPath: env.lookPath}.Versions(ctx)
	if err != nil {
		if browserOnly {
			return append(out, tvResult(env, id, NotApplicable, "sdb and tizen are only needed for TV targets; every tizen target here is a browser target", ""))
		}
		return append(out, tvResult(env, id, Fail, clipEvidence(err.Error()), "doctor.tizen.tools.install"))
	}
	return append(out, tvResult(env, id, Warn, "sdb "+v.SDB+", tizen "+v.TizenCLI+"; Tizen TV 7.0 unqualified on hardware (D49)", "doctor.tizen.tools.unqualified"))
}

// checkWebOS runs the webOS TV tools and inspector transport checks (SPEC §16.1) when webos is requested.
func checkWebOS(ctx context.Context, env Env) []Result {
	const toolsID, transportID = "webos.tools", "webos.inspector_transport"
	if !env.hasPlatform(driver.WebOS) {
		return []Result{
			tvResult(env, toolsID, NotApplicable, "webos not requested", ""),
			tvResult(env, transportID, NotApplicable, "webos not requested", ""),
		}
	}
	transport := tvResult(env, transportID, Fail,
		"stock ares-inspect forwards the inspector on all interfaces; Fahis refuses it until a loopback-bound transport is qualified",
		"doctor.webos.inspector_transport.fix")
	if _, ok := env.Lock.Component(webosComponentName); !ok {
		return []Result{tvResult(env, toolsID, Fail, "drivers lock has no webos-tools-cli entry", ""), transport}
	}
	v, err := webos.CLI{Run: webosRunner(env), LookPath: env.lookPath}.Versions(ctx)
	if err != nil {
		return []Result{tvResult(env, toolsID, Fail, clipEvidence(err.Error()), "doctor.webos.tools.install"), transport}
	}
	if v.Qualified() {
		return []Result{tvResult(env, toolsID, Pass, "ares-* "+webos.ExpectedCLIVersion, ""), transport}
	}
	ev := "ares-install " + v.Install + ", ares-launch " + v.Launch + ", ares-inspect " + v.Inspect +
		", ares-setup-device " + v.SetupDevice + ", ares-device " + v.Device + "; qualified: " + webos.ExpectedCLIVersion
	return []Result{tvResult(env, toolsID, Warn, ev, "doctor.webos.tools.version"), transport}
}
