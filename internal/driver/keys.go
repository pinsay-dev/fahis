package driver

import (
	"fmt"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// CheckKeyPlatform refuses a key that platform p cannot have: IME_DONE and IME_CANCEL are keys of the Samsung TV keyboard.
func CheckKeyPlatform(key string, p Platform) error {
	if (key != "IME_DONE" && key != "IME_CANCEL") || p == Tizen {
		return nil
	}
	return errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("key %s is a key of the Samsung TV keyboard; it is not supported on %s", key, p))
}
