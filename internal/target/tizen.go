package target

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

// Tizen is the production Opener for tizen targets. A browser target (targets.NAME.devtools) attaches to one open
// page of a local browser's DevTools endpoint over loopback CDP and never runs sdb or tizen. A TV target (a device
// served by sdb) is refused until that path is wired.
type Tizen struct{}

var _ Opener = Tizen{}

// Tizen target modes, as Opened.TargetMode reports them.
const (
	TizenModeDevTools = "devtools"
	TizenModeSDB      = "sdb"
)

// tizenAppID is a Tizen application id: a 10-character package, a dot and a name (internal/driver/tizen appIDRE).
var tizenAppID = regexp.MustCompile(`^[A-Za-z0-9]{10}\.[A-Za-z0-9_]{1,52}$`)

// TizenPageMatcher returns how the page of target name is chosen (SPEC §6): its page setting (an http(s) URL prefix
// or a path segment); else the package of a Tizen app id (/<package>/); else the app value itself as a path
// segment. An app value that cannot be a path segment, with no page setting, is INVALID_INPUT.
func TizenPageMatcher(name string, t config.Target) (webtv.PageMatcher, error) {
	switch {
	case t.Page != "" && config.IsPagePrefix(t.Page):
		return webtv.PageMatcher{Prefix: t.Page}, nil
	case t.Page != "":
		return webtv.PageMatcher{Segment: t.Page}, nil
	case tizenAppID.MatchString(t.App):
		pkg, _, _ := strings.Cut(t.App, ".")
		return webtv.PageMatcher{Segment: pkg}, nil
	case t.App == "" || t.App == "." || t.App == ".." || strings.ContainsAny(t.App, "/?#"):
		return webtv.PageMatcher{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.app cannot be matched as a URL path segment; set targets.%s.page", name, name))
	}
	return webtv.PageMatcher{Segment: t.App}, nil
}

// tizenLeaseName is the lease key of one browser page: the canonical port of the WebSocket the session connects
// to (the DevTools endpoint's port when the page names none) and the page's target id (its WebSocket path when the id
// is empty), hashed so the name fits the lease file rules on every OS. The host is left out on purpose: every allowed
// host is loopback, so 127.0.0.1, localhost and ::1 (in any case) reach the same browser; the port is compared as a
// number, so 9222 and 09222 are one port.
func tizenLeaseName(endpoint string, page webtv.Target) string {
	port := canonicalPort(page.WebSocketDebuggerURL)
	if port == "" {
		port = canonicalPort(endpoint)
	}
	if port == "" {
		port = endpoint
	}
	key := page.ID
	if key == "" {
		key = page.WebSocketDebuggerURL
		if u, err := url.Parse(page.WebSocketDebuggerURL); err == nil {
			key = u.Path
		}
	}
	sum := sha256.Sum256([]byte(port + "\n" + key))
	return "tizen-devtools-" + hex.EncodeToString(sum[:8])
}

// canonicalPort returns the decimal port of raw (an http or ws URL), or "" when it has none.
func canonicalPort(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Port() == "" {
		return ""
	}
	n, err := strconv.Atoi(u.Port())
	if err != nil || n < 1 || n > 65535 {
		return ""
	}
	return strconv.Itoa(n)
}

// maxInitScript bounds a target's initScript file.
const maxInitScript = 1 << 20

// readInitScript reads a target's initScript (field names it in messages): a regular, non-empty UTF-8 file of at most
// 1 MiB. Every problem is INVALID_INPUT. A file-system error is kept as the cause.
func readInitScript(field, path string) (s string, err error) {
	bad := func(why string, cause error) (string, error) {
		msg := fmt.Sprintf("%s: %s %s", field, path, why)
		if cause != nil {
			return "", errcode.Wrap(errcode.InvalidInput, msg, cause)
		}
		return "", errcode.New(errcode.InvalidInput, msg)
	}
	st, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return bad("does not exist", err)
	case err != nil:
		return bad("cannot be read", err)
	case !st.Mode().IsRegular():
		return bad("is not a file", nil)
	}
	f, err := os.Open(path)
	if err != nil {
		return bad("cannot be read", err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			s, err = bad("cannot be closed", cerr)
		}
	}()
	b, err := io.ReadAll(io.LimitReader(f, maxInitScript+1))
	switch {
	case err != nil:
		return bad("cannot be read", err)
	case len(b) > maxInitScript:
		return bad("is larger than 1 MiB", nil)
	case len(bytes.TrimSpace(b)) == 0:
		return bad("is empty", nil)
	case !utf8.Valid(b):
		return bad("is not UTF-8 text", nil)
	}
	return string(b), nil
}

// joinCleanup adds a failed cleanup step to the error an open already returns.
func joinCleanup(err error, what string, cerr error) error {
	if cerr == nil {
		return err
	}
	return errors.Join(err, fmt.Errorf("%s: %w", what, cerr))
}

// Open resolves the target like ByPlatform, checks allowedApps, then for a browser target: validates the loopback
// endpoint again (MCP re-reads the config), reads /json/version and /json/list, selects the one app page, takes the
// page's lease, dials its loopback WebSocket and probes the CDP features. launch:true attaches with a warning (a
// browser target never launches a .wgt), after a reload with initScript when the target has one; the session has no ClearData, SetLocale or Launch.
func (Tizen) Open(ctx context.Context, o Options) (_ *Opened, err error) {
	name := o.TargetName
	if name == "" {
		n, err := DefaultTarget(o.Config, "name one")
		if err != nil {
			return nil, err
		}
		name = n
	}
	t, ok := o.Config.Targets[name]
	if !ok {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown target %q", name))
	}
	if driver.Platform(t.Platform) != driver.Tizen {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("target %s is not a tizen target", name))
	}
	if !slices.Contains(o.Config.AllowedApps, t.App) {
		return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("app %q is not in allowedApps", t.App))
	}
	if t.Worker != "" {
		return nil, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("target %s runs on worker %s: use the routed opener", name, t.Worker))
	}
	if t.DevTools == "" {
		return nil, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("tizen TV targets (a device through sdb) are not supported yet; to test the web app in a browser, set targets.%s.devtools to the browser's loopback DevTools endpoint", name))
	}
	if o.ReadOnly && o.Launch {
		return nil, errcode.New(errcode.InvalidInput, "read-only sessions require launch:false")
	}
	if strings.TrimSpace(o.Home) == "" {
		return nil, errcode.New(errcode.InvalidInput, "FAHIS_HOME is required")
	}
	if err := config.CheckDevTools("targets."+name+".devtools", t.DevTools); err != nil {
		return nil, err
	}
	matcher, err := TizenPageMatcher(name, t)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(t.DevTools, "/")
	initField, initSource := "targets."+name+".initScript", ""
	if t.InitScript != "" && o.Launch {
		if initSource, err = readInitScript(initField, t.InitScript); err != nil {
			return nil, err
		}
	}

	ver, err := webtv.ReadVersion(ctx, base)
	if err != nil {
		return nil, err
	}
	pages, err := webtv.PageTargets(ctx, base)
	if err != nil {
		return nil, err
	}
	page, err := webtv.SelectPage(pages, matcher, "set targets."+name+".page")
	if err != nil {
		return nil, err
	}

	// The page lease comes before the WebSocket: two sessions never drive one page. Until session.Open takes it
	// over, every error path releases it.
	lease, err := session.LeaseStore{Dir: session.LeaseDir(o.Home)}.Acquire(tizenLeaseName(base, page), o.SessionID)
	if err != nil {
		return nil, err
	}
	owned := false
	defer func() {
		if !owned {
			err = joinCleanup(err, "release the page lease", lease.Release())
		}
	}()

	client, err := webtv.Dial(ctx, page.WebSocketDebuggerURL)
	if err != nil {
		return nil, err
	}
	if initSource != "" {
		if err := webtv.ReloadWithInitScript(ctx, client, initField, initSource, matcher); err != nil {
			return nil, joinCleanup(err, "close the DevTools connection", client.Close())
		}
	}
	drv, err := webtv.New(ctx, client, webtv.Options{Platform: driver.Tizen, AppID: t.App, Back: webtv.TizenBack, Page: matcher, FocusClass: t.FocusClass, PageWS: page.WebSocketDebuggerURL})
	if err != nil {
		return nil, joinCleanup(err, "close the DevTools connection", client.Close())
	}
	sess, err := session.Open(o.SessionID, lease, drv, sessionPolicy(o.Config), session.DefaultIdleTimeout)
	if err != nil {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return nil, joinCleanup(err, "close the driver", drv.Close(closeCtx))
	}
	owned = true // the session releases the lease when it closes
	caps, err := drv.Capabilities(ctx)
	if err != nil {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return nil, joinCleanup(err, "close the session", sess.Close(closeCtx))
	}
	var warnings []string
	switch {
	case initSource != "":
		warnings = append(warnings, "browser DevTools targets do not launch a .wgt: Fahis reloaded the open page with "+initField)
	case o.Launch:
		warnings = append(warnings, "browser DevTools targets do not launch a .wgt: Fahis attached to the open page")
	case t.InitScript != "":
		warnings = append(warnings, initField+" did not run: it needs launch: true, which reloads the page")
	}
	return &Opened{
		Session:      sess,
		Stepper:      sess,
		Capabilities: caps,
		Platform:     driver.Tizen,
		AppID:        driver.AppID(t.App),
		Serial:       base,
		Warnings:     warnings,
		TargetMode:   TizenModeDevTools,
		Engine:       ver.Browser,
	}, nil
}
