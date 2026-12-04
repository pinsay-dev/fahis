//go:build e2e

package e2e

import "time"

// qaUsage is a finished process's CPU and peak memory, its waited-for children included (what /usr/bin/time and
// the Labsni benchmark measure).
type qaUsage struct {
	CPU     time.Duration
	PeakRSS int64 // bytes; 0 where the OS does not report it
}
