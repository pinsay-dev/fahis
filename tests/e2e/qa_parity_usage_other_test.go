//go:build e2e && !(darwin || linux)

package e2e

import "os"

func qaUsageOf(ps *os.ProcessState) *qaUsage {
	if ps == nil {
		return nil
	}
	return &qaUsage{CPU: ps.UserTime() + ps.SystemTime()}
}
