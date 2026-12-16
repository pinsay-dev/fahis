// Command sourcehash prints the hash of the Fahis Unicode IME's source (see internal/imeapk). Run it from the
// repository root: go run ./android/unicode-ime/sourcehash
package main

import (
	"fmt"
	"os"

	"github.com/pinsay-dev/fahis/internal/imeapk"
)

func main() {
	h, err := imeapk.SourceHash(os.DirFS("android/unicode-ime"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "sourcehash:", err)
		os.Exit(1)
	}
	fmt.Println(h)
}
