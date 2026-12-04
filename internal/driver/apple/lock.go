package apple

import "github.com/pinsay-dev/fahis/internal/driver"

// LockedSource is a downloadable source archive pinned by exact size and SHA-256.
type LockedSource struct {
	Name, Version, URL, SHA256 string
	Size                       int64
	License, Source            string
}

// WDASource is the locked WebDriverAgent source (SPEC §5.3, D44): the npm package published from appium/appium-ios.
// The package.json license field says Apache-2.0; the LICENSE file text is Facebook's "BSD License".
var WDASource = LockedSource{
	Name:    "appium-webdriveragent",
	Version: "16.16.0",
	URL:     "https://registry.npmjs.org/appium-webdriveragent/-/appium-webdriveragent-16.16.0.tgz",
	SHA256:  "20d874be0e2893c2dc1c5652575d755018c9edb7e074ee49b58c23f34d7f493b",
	Size:    599592,
	License: "Apache-2.0 (package.json); LICENSE file: BSD License, Copyright Facebook, Inc.",
	Source:  "https://github.com/appium/appium-ios",
}

// Qualification records one Xcode and simulator runtime tuple and whether it passed live tests (D49).
type Qualification struct {
	Xcode, XcodeBuild, Runtime, RuntimeBuild string
	Platform                                 driver.Platform
	Status, Evidence                         string
}

// Qualified lists the tuples this build knows.
var Qualified = []Qualification{
	{Xcode: "27.2", XcodeBuild: "27B52", Runtime: "27.2", RuntimeBuild: "24B8117", Platform: driver.IOS, Status: "qualified", Evidence: "T56/T57 live tests 2026-12-03"},
	{Xcode: "27.2", XcodeBuild: "27B52", Runtime: "27.2", RuntimeBuild: "24K150", Platform: driver.TVOS, Status: "qualified", Evidence: "focus/select/back live pass on fahis-tvos-27, 2026-12-03 (T61); Unicode input not qualified"},
}
