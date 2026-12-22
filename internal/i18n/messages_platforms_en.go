package i18n

var enPlatforms = map[string]string{
	"doctor.apple.status.pass":             "%s: OK.",
	"doctor.apple.status.warn":             "%s: works with a warning.",
	"doctor.apple.status.fail":             "%s: failed.",
	"doctor.apple.status.not_applicable":   "%s: not applicable.",
	"doctor.apple.xcode_select.fix":        "Install Xcode yourself and select it with `sudo xcode-select -s /Applications/Xcode.app`; Fahis never installs Xcode or accepts Apple agreements.",
	"doctor.apple.xcodebuild.fix":          "Xcode 27.2 (27B52) is the qualified version; other versions may work but are unqualified.",
	"doctor.apple.simctl_runtimes.fix":     "Install the iOS 27.2 or tvOS 27.2 simulator runtime from Xcode (Settings, Components).",
	"doctor.apple.wda_source.fix":          "This Fahis build is inconsistent: reinstall Fahis from an official release.",
	"doctor.apple.physical_signing.fix":    "Physical iPhone and Apple TV devices are unqualified; use simulators named fahis-*.",
	"doctor.tv.status.pass":                "%s: OK.",
	"doctor.tv.status.warn":                "%s: works with a warning.",
	"doctor.tv.status.fail":                "%s: failed.",
	"doctor.tv.status.not_applicable":      "%s: not applicable.",
	"doctor.tizen.tools.install":           "To test the web app in a browser you need neither: add a browser target (fahis target add NAME --platform tizen --app ID --devtools http://127.0.0.1:9222) and run doctor again. For a TV: install Tizen Studio with the TV extension yourself and put sdb and tizen on PATH; Fahis never installs or bundles it.",
	"doctor.tizen.devtools.start":          "Start the browser with --remote-debugging-port=<port> (the port in targets.NAME.devtools) and open the app's page in it.",
	"doctor.tizen.tools.unqualified":       "Tizen TV automation is unqualified on real hardware; results may differ on your TV.",
	"doctor.webos.tools.install":           "Install @webos-tools/cli 3.2.6 yourself (npm install -g @webos-tools/cli@3.2.6); Fahis never installs Node.js or global npm packages.",
	"doctor.webos.tools.version":           "Install @webos-tools/cli 3.2.6, the qualified version.",
	"doctor.webos.inspector_transport.fix": "webOS automation is not available in this release: the vendor inspector tunnel is not loopback-only.",
}

func init() {
	for k, v := range enPlatforms {
		if _, dup := en[k]; dup {
			panic("i18n: duplicate key " + k)
		}
		en[k] = v
	}
}
