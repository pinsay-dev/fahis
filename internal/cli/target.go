package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

func (a *app) newTargetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "target",
		Short: "Manage the targets in fahis.config.json",
	}
	cmd.AddCommand(a.newTargetAddCmd())
	return cmd
}

func (a *app) newTargetAddCmd() *cobra.Command {
	var (
		platform, apk, appID, device, avd, devtools, page string
		focusClass, initScript                            string
		force                                             bool
	)
	cmd := &cobra.Command{
		Use:   "add NAME",
		Short: "Add the app under test as a target in fahis.config.json",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.runTargetAdd(args[0], platform, apk, appID, device, avd, devtools, page, focusClass, initScript, force)
		},
	}
	f := cmd.Flags()
	f.StringVar(&platform, "platform", "android", "Target platform: android, android-tv, ios, tvos or tizen")
	f.StringVar(&apk, "apk", "", "APK file; its package becomes the app id (android platforms)")
	f.StringVar(&appID, "app", "", "Application id (instead of --apk)")
	f.StringVar(&device, "device", "", "Device serial (or simulator name)")
	f.StringVar(&avd, "avd", "", "AVD name, resolved to the running emulator at session start (android platforms)")
	f.StringVar(&devtools, "devtools", "", "Browser DevTools endpoint, e.g. http://127.0.0.1:9222 (tizen browser targets)")
	f.StringVar(&page, "page", "", "Page matcher: a URL path segment or an http(s) URL prefix (tizen)")
	f.StringVar(&focusClass, "focus-class", "", "CSS class of the focused element (tizen browser targets)")
	f.StringVar(&initScript, "init-script", "", "JavaScript file run before the app loads, relative to fahis.config.json (tizen browser targets)")
	f.BoolVar(&force, "force", false, "Replace an existing target of this name")
	return cmd
}

func (a *app) runTargetAdd(name, platform, apk, appID, device, avd, devtools, page, focusClass, initScript string, force bool) error {
	if (apk == "") == (appID == "") {
		return errcode.New(errcode.InvalidInput, "set exactly one of --apk <file> or --app <id>")
	}
	isAndroid := platform == "android" || platform == "android-tv"
	if apk != "" && !isAndroid {
		return errcode.New(errcode.InvalidInput, "--apk is only for android and android-tv targets; use --app <id>")
	}
	if platform != "tizen" && (devtools != "" || page != "") {
		return errcode.New(errcode.InvalidInput, "--devtools and --page are only for --platform tizen")
	}
	if (focusClass != "" || initScript != "") && (platform != "tizen" || devtools == "") {
		return errcode.New(errcode.InvalidInput, "--focus-class and --init-script are only for --platform tizen with --devtools")
	}
	if platform == "tizen" {
		if avd != "" {
			return errcode.New(errcode.InvalidInput, "--avd is for android targets")
		}
		if device != "" && devtools != "" {
			return errcode.New(errcode.InvalidInput, "set --device <serial> (a TV through sdb) or --devtools <url> (a browser), not both")
		}
		if device == "" && devtools == "" {
			return errcode.New(errcode.InvalidInput, "set --device <serial> (a TV through sdb) or --devtools <url> (a browser)")
		}
	} else {
		if device == "" && avd == "" {
			return errcode.New(errcode.InvalidInput, "set --device <serial> or --avd <name>")
		}
		if device != "" && avd != "" {
			return errcode.New(errcode.InvalidInput, "set --device or --avd, not both")
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "resolve working directory", err)
	}
	path := filepath.Join(cwd, "fahis.config.json")
	if a.loaded.ProjectPath != "" {
		path = a.loaded.ProjectPath
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return errcode.New(errcode.InvalidInput, "no fahis.config.json here; run `fahis init` first")
	}

	if apk != "" {
		info, err := android.ReadAPKInfo(apk)
		if err != nil {
			return err
		}
		appID = info.Package
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "read fahis.config.json", err)
	}
	doc := map[string]any{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return errcode.Wrap(errcode.InvalidInput, "parse fahis.config.json", err)
	}

	targets, _ := doc["targets"].(map[string]any)
	if targets == nil {
		targets = map[string]any{}
	}
	if _, exists := targets[name]; exists && !force {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("target %q exists; use --force to replace it", name))
	}
	entry := map[string]any{"platform": platform, "app": appID}
	switch {
	case device != "":
		entry["device"] = device
	case devtools != "":
		entry["devtools"] = devtools
	default:
		entry["avd"] = avd
	}
	if page != "" {
		entry["page"] = page
	}
	if focusClass != "" {
		entry["focusClass"] = focusClass
	}
	if initScript != "" {
		entry["initScript"] = initScript
	}
	targets[name] = entry
	doc["targets"] = targets

	var apps []any
	if cur, ok := doc["allowedApps"].([]any); ok {
		apps = cur
	}
	if !slices.ContainsFunc(apps, func(v any) bool { s, _ := v.(string); return s == appID }) {
		apps = append(apps, appID)
	}
	doc["allowedApps"] = apps

	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return errcode.Wrap(errcode.InvalidInput, "encode fahis.config.json", err)
	}

	if err := a.writeValidatedConfig(path, st.Mode().Perm(), out.Bytes()); err != nil {
		return err
	}

	_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "target.added", name, platform, appID))
	if apk != "" {
		_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "target.next_install", apk))
	}
	return nil
}

// writeValidatedConfig writes data to a temp file beside path, loads it with the normal config loader and only then
// renames it over path, so a config that would not validate never replaces the file.
func (a *app) writeValidatedConfig(path string, mode os.FileMode, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".fahis.config.json.*")
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "write fahis.config.json", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmpPath, mode)); err != nil {
		return errcode.Wrap(errcode.InvalidInput, "write fahis.config.json", err)
	}
	if _, err := config.Load(config.Options{ExplicitPath: tmpPath, Env: a.deps.getenv}); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return errcode.Wrap(errcode.InvalidInput, "write fahis.config.json", err)
	}
	return nil
}
