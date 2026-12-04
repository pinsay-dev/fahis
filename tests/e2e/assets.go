// Package e2e holds the live Android acceptance tests (build tag e2e) and the runtime asset lookup they use.
package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AssetsEnv names the directory that holds the runtime assets (fahis-ime.apk) on the machine running the test
// binary. When set, no compiled-in source path is used.
const AssetsEnv = "FAHIS_E2E_ASSETS"

const imeAPKName = "fahis-ime.apk"

// IMEAPKPath returns the Fahis IME APK and checks that it exists, before any device is contacted. getenv reads
// the environment; sourceRoot returns the checkout root compiled into the binary (used only when AssetsEnv is
// unset).
func IMEAPKPath(getenv func(string) string, sourceRoot func() (string, bool)) (string, error) {
	var apk string
	if dir := strings.TrimSpace(getenv(AssetsEnv)); dir != "" {
		apk = filepath.Join(dir, imeAPKName)
	} else {
		root, ok := sourceRoot()
		if !ok {
			return "", fmt.Errorf("e2e: cannot locate the source tree; set %s to a directory holding %s", AssetsEnv, imeAPKName)
		}
		apk = filepath.Join(root, "android", "unicode-ime", "build", imeAPKName)
	}
	if st, err := os.Stat(apk); err != nil || st.IsDir() {
		return "", fmt.Errorf("e2e: %s not found at %s (build it with android/unicode-ime/build.sh, or set %s)", imeAPKName, apk, AssetsEnv)
	}
	return apk, nil
}
