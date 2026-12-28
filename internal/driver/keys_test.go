package driver

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestCheckKeyPlatform(t *testing.T) {
	for _, p := range AllPlatforms() {
		for _, k := range []string{"IME_DONE", "IME_CANCEL"} {
			err := CheckKeyPlatform(k, p)
			if p == Tizen {
				if err != nil {
					t.Errorf("%s on %s: %v", k, p, err)
				}
				continue
			}
			if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), k) || !strings.Contains(err.Error(), "Samsung TV keyboard") {
				t.Errorf("%s on %s: %v", k, p, err)
			}
		}
		for _, k := range []string{"UP", "MEDIA_PLAY"} {
			if err := CheckKeyPlatform(k, p); err != nil {
				t.Errorf("%s on %s: %v", k, p, err)
			}
		}
	}
}
