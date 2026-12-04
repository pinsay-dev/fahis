// Package fahis embeds release metadata.
package fahis

import _ "embed"

// DriversLock is the embedded drivers.lock.json release manifest.
//
//go:embed drivers.lock.json
var DriversLock []byte
