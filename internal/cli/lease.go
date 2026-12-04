package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

// withDeviceLease runs mutate while holding device's lease (SPEC 4.1), the same lease a session holds for its whole
// life. A device leased by a live session or another command fails with SESSION_BUSY before any device command.
func (a *app) withDeviceLease(device string, mutate func() error) (err error) {
	if strings.TrimSpace(device) == "" {
		return errcode.New(errcode.InvalidInput, "target has no device serial")
	}
	if strings.TrimSpace(a.loaded.Home) == "" {
		return errcode.New(errcode.InvalidInput, "FAHIS_HOME could not be resolved")
	}
	store := session.LeaseStore{Dir: session.LeaseDir(a.loaded.Home)}
	lease, err := store.Acquire(device, fmt.Sprintf("cli-%d", os.Getpid()))
	if err != nil {
		return err
	}
	defer func() {
		if relErr := lease.Release(); relErr != nil && err == nil {
			err = relErr
		}
	}()
	return mutate()
}
