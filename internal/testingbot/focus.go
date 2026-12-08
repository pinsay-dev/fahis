package testingbot

import (
	"context"

	"github.com/pinsay-dev/fahis/internal/driver/android"
)

// Focus reads the foreground package and activity side by side; window = "<pkg>/<activity>" ("" when no package).
func Focus(hub *android.UIA2) func(ctx context.Context) (appID, window string, err error) {
	type res struct {
		v   string
		err error
	}
	return func(ctx context.Context) (string, string, error) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		pc, ac := make(chan res, 1), make(chan res, 1)
		go func() { v, err := hub.CurrentPackage(ctx); pc <- res{v, err} }()
		go func() { v, err := hub.CurrentActivity(ctx); ac <- res{v, err} }()
		var pkg, act res
		var gotP, gotA bool
		for !gotP || !gotA {
			select {
			case pkg = <-pc:
				gotP = true
				if pkg.err != nil {
					return "", "", pkg.err
				}
			case act = <-ac:
				gotA = true
				if act.err != nil {
					return "", "", act.err
				}
			}
		}
		if pkg.v == "" {
			return "", "", nil
		}
		// An activity starting with "." is kept as is: the window string is only compared for change.
		return pkg.v, pkg.v + "/" + act.v, nil
	}
}
