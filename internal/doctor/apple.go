package doctor

import (
	"context"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

const wdaComponentName = "appium-webdriveragent"

// checkApple runs the read-only Apple host checks (SPEC §16.1) when ios or tvos is requested.
func checkApple(ctx context.Context, env Env) []Result {
	var hcs []apple.HostCheck
	if !env.hasPlatform(driver.IOS, driver.TVOS) {
		for _, id := range []string{"apple.xcode_select", "apple.xcodebuild", "apple.simctl_runtimes", "apple.wda_source", "apple.physical_signing"} {
			hcs = append(hcs, apple.HostCheck{ID: id, Status: string(NotApplicable), Evidence: "ios/tvos not requested"})
		}
	} else {
		hcs = apple.ProbeHost(ctx, appleRunner(env), env.GOOS)
	}
	requested := env.hasPlatform(driver.IOS, driver.TVOS)
	results := make([]Result, 0, len(hcs))
	for _, hc := range hcs {
		if requested && env.GOOS == "darwin" && hc.ID == "apple.wda_source" {
			hc = wdaSourceCheck(env, hc)
		}
		status := Status(hc.Status)
		res := Result{
			ID:       hc.ID,
			Status:   status,
			Summary:  i18n.T(env.Lang, "doctor.apple.status."+string(status), hc.ID),
			Evidence: hc.Evidence,
		}
		if status == Warn || status == Fail {
			res.Fix = i18n.T(env.Lang, "doctor."+hc.ID+".fix")
		}
		results = append(results, res)
	}
	return results
}

// wdaSourceCheck decides apple.wda_source from the drivers lock instead of ProbeHost's constant.
func wdaSourceCheck(env Env, hc apple.HostCheck) apple.HostCheck {
	c, ok := env.Lock.Component(wdaComponentName)
	if ok && c.Version == apple.WDASource.Version && c.SHA256 == apple.WDASource.SHA256 && c.Size == apple.WDASource.Size {
		hc.Status = string(Pass)
		hc.Evidence = wdaComponentName + " " + c.Version + " locked, sha256 " + c.SHA256[:12]
		return hc
	}
	hc.Status = string(Fail)
	hc.Evidence = "drivers lock has no appium-webdriveragent entry matching this build"
	return hc
}
