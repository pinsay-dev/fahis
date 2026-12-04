//go:build !unix

package doctor

import "os"

func dirRWX(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	_, err = os.ReadDir(path)
	return err == nil
}

func modeTooBroad(_ os.FileInfo) bool {
	return false
}
