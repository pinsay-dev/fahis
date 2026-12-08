package testingbot

import "github.com/pinsay-dev/fahis/internal/driver"

// CapOverrides is the TestingBot real-device capability table on top of android.New (PLAN D5).
func CapOverrides() driver.Capabilities {
	return driver.Capabilities{
		driver.CapUnicodeInput: driver.Limited("set_text with read-back verification; the Fahis IME cannot be installed on TestingBot real devices"),
		driver.CapVideo:        driver.Unsupported("local screen recording is not available on TestingBot; testingbot.cloudVideo records in TestingBot's cloud"),
		driver.CapAppInstall:   driver.Unsupported("TestingBot installs the app at session start; no installs during a session"),
		driver.CapMediaPush:    driver.Unsupported("adb push is not available on TestingBot real devices"),
		driver.CapPermissions:  driver.Unsupported("pm grant/revoke is not allowed on TestingBot real devices; TestingBot grants requested permissions at install"),
	}
}
