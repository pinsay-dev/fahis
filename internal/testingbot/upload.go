package testingbot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Apps resolves target apps to TestingBot URLs, uploading each local APK at most once per process (by path + SHA-256).
type Apps struct {
	API   *API
	mu    sync.Mutex
	byKey map[string]string // "<abs path>\x00<sha256 hex>" -> tb:// URL
}

// Resolve returns tb.AppURL as is, or checks and uploads tb.AppFile. wantPkg is the target's app id (allowedApps-checked).
func (a *Apps) Resolve(ctx context.Context, tb config.TestingBot, wantPkg string) (appURL string, err error) {
	if tb.AppURL != "" {
		return tb.AppURL, nil
	}
	path := tb.AppFile
	if st, serr := os.Stat(path); serr != nil || !st.Mode().IsRegular() {
		return "", errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf("testingbot.appFile %s not found", path))
	}
	if strings.EqualFold(filepath.Ext(path), ".ipa") {
		id, known, err := ReadIPABundleID(path)
		if err != nil {
			return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("testingbot.appFile %s is not a readable .ipa: %v", path, err))
		}
		if known && id != wantPkg {
			return "", errcode.New(errcode.PolicyDenied,
				fmt.Sprintf("testingbot.appFile %s is bundle %s, not the target app %s", path, id, wantPkg))
		}
	} else {
		info, err := android.ReadAPKInfo(path)
		if err != nil {
			return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("testingbot.appFile %s is not a readable APK: %v", path, err))
		}
		if info.Package != wantPkg {
			return "", errcode.New(errcode.PolicyDenied,
				fmt.Sprintf("testingbot.appFile %s is package %s, not the target app %s", path, info.Package, wantPkg))
		}
	}
	sum, err := fileSHA256(path)
	if err != nil {
		return "", errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf("testingbot.appFile %s not found", path))
	}
	abs, aerr := filepath.Abs(path)
	if aerr != nil {
		abs = path
	}
	key := abs + "\x00" + sum

	a.mu.Lock()
	defer a.mu.Unlock()
	if u, ok := a.byKey[key]; ok {
		return u, nil
	}
	u, err := a.API.Upload(ctx, path)
	if err != nil {
		return "", err
	}
	if a.byKey == nil {
		a.byKey = map[string]string{}
	}
	a.byKey[key] = u
	return u, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
