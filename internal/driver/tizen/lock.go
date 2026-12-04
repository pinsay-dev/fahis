package tizen

// Qualified records what the Tizen path was qualified against. No tool or TV was available: the
// lifecycle is covered by fake-CLI tests only (D49).
var Qualified = struct{ SDB, TizenCLI, TVVersion, Status, Evidence string }{
	TVVersion: "7.0",
	Status:    "unqualified on hardware",
	Evidence:  "fake-CLI tests only (D49)",
}
