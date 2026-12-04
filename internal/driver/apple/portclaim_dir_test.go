package apple

import (
	"os"
	"path/filepath"
)

// Tests claim WDA ports in their own folder, never in the user's cache; helper processes are this test binary
// too, so they share it.
func init() {
	portClaimDir = func() string { return filepath.Join(os.TempDir(), "fahis-test-wda-ports") }
}
