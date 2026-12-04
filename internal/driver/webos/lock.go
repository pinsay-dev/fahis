package webos

// ExpectedCLIVersion is the @webos-tools/cli version the webOS path is qualified against.
const ExpectedCLIVersion = "3.2.6"

// Qualified records what the webOS path was qualified against. No TV was available: the lifecycle is
// covered by fake-CLI tests only (D49). The CLI version is the real recorded one (testdata/*-version.txt).
var Qualified = struct{ CLI, TVVersion, Status, Evidence string }{
	CLI:       ExpectedCLIVersion,
	TVVersion: "6.0", // SPEC §5.5 initial hardware target: webOS TV 6.0
	Status:    "unqualified on hardware",
	Evidence:  "fake-CLI tests only (D49)",
}
