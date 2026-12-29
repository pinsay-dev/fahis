package android

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"maps"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

var _ driver.Driver = (*Driver)(nil)

// Config configures an Android or Android TV driver.
type Config struct {
	ADB      *ADB
	Serial   string
	Platform driver.Platform // android or android-tv
	UIA2     *UIA2           // started session (UIA2Server.Start)
	StopUIA2 func(context.Context) error
	IME      *IME // may be nil: unicode IME fallback then unsupported
	AppID    driver.AppID
	// Focus, when set, reads the foreground app and window instead of dumpsys (remote devices). nil = dumpsys.
	Focus func(ctx context.Context) (appID, window string, err error)
	// AppState, when set, reads the state of an app's process on a device where pidof is refused (a phone behind an
	// Appium hub): Appium's mobile: queryAppState (1 = not running, 3 = in the background, 4 = in front). nil = not asked.
	AppState func(ctx context.Context, pkg string) (state int, err error)
	// DeviceLog, when set, reads the device's log (logcat's threadtime lines, oldest first; false = it cannot be read)
	// on a device without adb (a phone behind an Appium hub). nil = read over adb.
	DeviceLog func(ctx context.Context) (log string, ok bool)
	// ReadOnly is a session that may only observe: an app that ends again and again is reported, not stopped.
	ReadOnly bool
	// CapOverrides replaces entries of the computed capability table (remote devices that cannot do everything).
	CapOverrides driver.Capabilities
}

// Driver implements driver.Driver on top of adb, UIA2 and the Fahis Unicode IME.
type Driver struct {
	cfg  Config
	caps driver.Capabilities

	mu       sync.Mutex
	locale   string // cached device locale; cleared when the app under test is relaunched, stopped or cleared
	localeOK bool

	sdkMu sync.Mutex
	sdk   int // ro.build.version.sdk, read once; 0 until then

	idleMu  sync.Mutex
	idleMs  int  // the waitForIdleTimeout the UIA2 server runs at, -1 = unknown (a set failed, it may or may not have been applied); meaningful only when idleSet
	idleSet bool // false in a fresh Driver: the server is assumed to run at UIA2DefaultIdleTimeoutMs

	pidMu     sync.Mutex
	pidBase   string // pid(s) of the app under test as last seen in front; "" = not learned yet
	crash     string // latched crash detail; "" = none. Cleared by resetPID with pidBase and crashChanged.
	seenFront bool   // hub path (Config.AppState): the app under test was seen in front since resetPID
	// pidGen counts resetPID: what was read from the device before a reset is not latched after it.
	pidGen int
	// launchBegan is when the setup launch that saw the app in front began (NoteLaunched), while the hub's device log is
	// still to be read for a crash since then (launchCrashInLog); zero = not.
	launchBegan time.Time
	// launchedAt is the device's time before the setup launch that saw the app in front (NoteLaunched); "" = none, or
	// the app was seen in front since.
	launchedAt string
	// keepsEnding is the latched error of a restart loop (endedWhileStarting); nil = none.
	keepsEnding error
	// crashChanged is latched with crash: the crash log was read and records no crash of the ended process.
	crashChanged bool
	// pidOf reads the pid(s) of pkg on the device ("" = no process). ok=false: cannot tell (no adb wire, or the
	// read failed); no crash is reported then. Tests replace it.
	pidOf func(ctx context.Context, pkg string) (pid string, ok bool)
	// crashLog reads the device's crash log (ok=false: it cannot be read). Tests replace it.
	crashLog func(ctx context.Context) (out string, ok bool)
}

// New constructs a Driver with cached capabilities derived from cfg.
func New(cfg Config) *Driver {
	if cfg.Platform == "" {
		cfg.Platform = driver.Android
	}
	unicodeCap := driver.Limited("set_text only; IME helper not installed")
	if cfg.IME != nil {
		unicodeCap = driver.Supported()
	}
	caps := driver.Capabilities{
		driver.CapTree:              driver.Supported(),
		driver.CapTap:               driver.Supported(),
		driver.CapLongPress:         driver.Supported(),
		driver.CapFill:              driver.Supported(),
		driver.CapUnicodeInput:      unicodeCap,
		driver.CapPhysicalSwipe:     driver.Supported(),
		driver.CapLogicalNavigation: driver.Supported(),
		driver.CapDPad:              driver.Supported(),
		driver.CapFocus:             driver.Limited("focus from accessibility tree"),
		driver.CapScreenshot:        driver.Supported(),
		driver.CapVideo:             driver.Supported(),
		driver.CapLayoutDirection:   driver.Unsupported("UIA2 source has no direction"),
		driver.CapDOM:               driver.Unsupported("WebView DOM not inspected in schema 1"),
		driver.CapAppInstall:        driver.Supported(),
		driver.CapAppReset:          driver.Supported(),
		driver.CapDeepLink:          driver.Supported(),
		driver.CapKeyPress:          driver.Supported(),
		driver.CapMediaPush:         driver.Supported(),
		driver.CapPermissions:       driver.Supported(),
	}
	if cfg.Platform == driver.AndroidTV {
		applyTVCapabilities(caps)
	}
	for k, v := range cfg.CapOverrides {
		caps[k] = v
	}
	d := &Driver{
		cfg:  cfg,
		caps: caps,
	}
	d.pidOf = d.devicePID
	d.crashLog = d.deviceCrashLog
	return d
}

// Capabilities returns the driver's capability table.
func (d *Driver) Capabilities(_ context.Context) (driver.Capabilities, error) {
	out := make(driver.Capabilities, len(d.caps))
	maps.Copy(out, d.caps)
	return out, nil
}

// Observe captures the current UI hierarchy and device metadata.
// Viewport insets are [0,0,0,0] (UIA2 source does not report system insets).
func (d *Driver) Observe(ctx context.Context, opts driver.ObserveOptions) (driver.RawObservation, error) {
	if d.cfg.UIA2 == nil {
		return driver.RawObservation{}, errcode.New(errcode.DriverError, "UIA2 client is not configured")
	}
	if d.cfg.ADB == nil {
		return driver.RawObservation{}, errcode.New(errcode.DriverError, "ADB client is not configured")
	}

	d.pidMu.Lock()
	ending := d.keepsEnding
	d.pidMu.Unlock()
	if ending != nil {
		return driver.RawObservation{}, ending
	}
	if err := d.ensureIdleTimeout(ctx, opts.NoIdleWait); err != nil {
		return driver.RawObservation{}, err
	}
	rc, err := d.cfg.UIA2.Source(ctx)
	if err != nil {
		return driver.RawObservation{}, d.endedWhileStarting(ctx, err)
	}
	rc = benchTee(rc)
	root, meta, nodeCount, parseErr := ParseSource(rc, SourceLimits{})
	_ = rc.Close()
	if parseErr != nil {
		return driver.RawObservation{}, parseErr
	}

	appID, window, err := d.currentFocus(ctx)
	if err != nil {
		return driver.RawObservation{}, err
	}

	crash, changed, unread := d.checkCrash(ctx, appID)

	locale, err := d.deviceLocale(ctx)
	if err != nil {
		return driver.RawObservation{}, err
	}

	// The declared size leaves out the system bars; an edge-to-edge window draws under them (F9).
	vw, vh := meta.Width, meta.Height
	if root != nil && root.Class == "hierarchy" {
		vw, vh = max(vw, root.Bounds[2]), max(vh, root.Bounds[3])
	}

	return driver.RawObservation{
		Platform:          d.cfg.Platform,
		AppID:             appID,
		Context:           driver.ContextNative,
		Window:            window,
		FrontWindow:       meta.WindowID,
		AppCrash:          crash,
		AppProcessChanged: changed,
		AppCrashUnread:    unread,
		Viewport: driver.Viewport{
			Width:    vw,
			Height:   vh,
			Unit:     "px",
			Rotation: meta.Rotation,
			Insets:   [4]int{0, 0, 0, 0},
		},
		Locale:          locale,
		LayoutDirection: "",
		Root:            root,
		NodeCount:       nodeCount,
		CapturedAt:      time.Now().UTC(),
	}, nil
}

// ensureIdleTimeout sets UIA2's waitForIdleTimeout to 0 when noIdle and to UIA2DefaultIdleTimeoutMs otherwise,
// calling the server only when the wanted value differs from the last one set successfully (a fresh Driver
// assumes the server default, so a session that never asks for NoIdleWait makes no extra call). A failed call
// may still have been applied (only the reply lost), so the value becomes unknown (-1) and the next Observe,
// whatever it wants, must set its value successfully before reading.
func (d *Driver) ensureIdleTimeout(ctx context.Context, noIdle bool) error {
	want := UIA2DefaultIdleTimeoutMs
	if noIdle {
		want = 0
	}
	d.idleMu.Lock()
	defer d.idleMu.Unlock()
	cur := UIA2DefaultIdleTimeoutMs
	if d.idleSet {
		cur = d.idleMs
	}
	if cur == want {
		return nil
	}
	if err := d.cfg.UIA2.SetWaitForIdleTimeout(ctx, want); err != nil {
		d.idleMs, d.idleSet = -1, true
		return errcode.Wrap(errcode.DriverError, "UIA2 idle-wait setting failed", err)
	}
	d.idleMs, d.idleSet = want, true
	return nil
}

func (d *Driver) currentFocus(ctx context.Context) (appID, window string, err error) {
	if d.cfg.Focus != nil {
		return d.cfg.Focus(ctx)
	}
	return CurrentFocus(ctx, d.cfg.ADB, d.cfg.Serial)
}

// CurrentFocus reads the focused window of serial: its package and "<pkg>/<activity>" (both empty when none).
//
// A focused child window has no "<pkg>/" in its title (e.g. "PopupWindow:761eba4": the spell-check suggestions
// popup a tap on a focused text field opens). Its package is then the app it provably belongs to (childWindowOwner),
// else its title as before (which no allowedApps entry matches). window stays the popup's own title either way, so a
// popup opening or closing between observe and act is still a window change.
func CurrentFocus(ctx context.Context, adb *ADB, serial string) (appID, window string, err error) {
	if !adb.hasWire() { // fake or custom runner: exactly the calls it always saw
		return currentFocusLegacy(ctx, adb, serial)
	}
	read := func(cmd string) func() (string, error) {
		return func() (string, error) {
			out, err := adb.FastShell(ctx, serial, cmd)
			return string(out), err
		}
	}
	// grep exits 1 on no match; "; true" turns that into empty output. The window list keeps only the entry headers,
	// owners and parents (the rest of it is large and unused).
	return resolveFocus(
		read("dumpsys window windows | grep -F mCurrentFocus=; true"),
		read("dumpsys window displays | grep -F mCurrentFocus=; true"),
		read("dumpsys window windows | grep -F -e 'Window #' -e mOwnerUid= -e mParentWindow=; true"),
	)
}

func currentFocusLegacy(ctx context.Context, adb *ADB, serial string) (appID, window string, err error) {
	windows := ""
	return resolveFocus(
		func() (string, error) {
			out, err := adb.Shell(ctx, serial, "dumpsys", "window", "windows")
			windows = string(out)
			return windows, err
		},
		func() (string, error) {
			out, err := adb.Shell(ctx, serial, "dumpsys", "window", "displays")
			return string(out), err
		},
		func() (string, error) { return windows, nil },
	)
}

// resolveFocus reads the focus line from the windows section, else from the displays section (API 34 and 37 print
// it only there). A child-window focus (strict reference, no "/") is attributed only when every focus line of both
// sections names that same window: titles are printed unescaped, so a title can carry a line that looks like a focus
// line; when the sections disagree the displays section's focus is reported, unattributed.
func resolveFocus(focusWindows, focusDisplays, windowList func() (string, error)) (appID, window string, err error) {
	w, err := focusWindows()
	if err != nil {
		return "", "", err
	}
	line := focusLine(w)
	d, haveD := "", false
	if _, t := parseFocusRef(line); t == "" {
		if d, err = focusDisplays(); err != nil {
			return "", "", err
		}
		haveD = true
		line = focusLine(d)
	}
	_, title := parseFocusRef(line)
	token, strictTitle, ok := strictFocusRef(line)
	if !ok || strictTitle != title || strings.Contains(title, "/") {
		appID, window = focusApp(title)
		return appID, window, nil
	}
	if !haveD {
		if d, err = focusDisplays(); err != nil {
			return "", "", err
		}
	}
	if !focusLinesAgree(w, d, token, title) {
		// Report what the displays section's first focus line says ("mCurrentFocus=null": no focus).
		for _, raw := range strings.Split(d, "\n") {
			if line := strings.TrimSpace(raw); strings.Contains(line, "mCurrentFocus=") {
				_, title = parseFocusRef(line)
				break
			}
		}
		appID, window = focusApp(title)
		return appID, window, nil
	}
	list, err := windowList()
	if err != nil {
		return "", "", err
	}
	if pkg := childWindowOwner(list, token, title); pkg != "" {
		return pkg, title, nil
	}
	return title, title, nil
}

// focusLinesAgree reports whether the displays output has a focus line and every line of both outputs that holds
// "mCurrentFocus=" (a "mCurrentFocus=null" too, of any display) is exactly the reference (token, title). The real
// focus line of each display is among them, so the real focus is that window. On a device with a second display that
// has another focus (or none) this is false and the popup is not attributed (refused as before T340): telling which
// display's line is the real one would again rest on text that window titles can imitate (display headers, the top
// focused display id), so the rule stays the single, strict one.
func focusLinesAgree(windows, displays, token, title string) bool {
	inDisplays := 0
	for i, out := range []string{windows, displays} {
		for _, raw := range strings.Split(out, "\n") {
			line := strings.TrimSpace(raw)
			if !strings.Contains(line, "mCurrentFocus=") {
				continue
			}
			tok, t, ok := strictFocusRef(line)
			if !ok || tok != token || t != title {
				return false
			}
			if i == 1 {
				inDisplays++
			}
		}
	}
	return inDisplays > 0
}

// focusApp splits a focused window title "<pkg>/<activity>" into its package and the title; a title without "/"
// is its own app id (which no allowedApps entry matches).
func focusApp(title string) (appID, window string) {
	if pkg, _, ok := strings.Cut(title, "/"); ok {
		return pkg, title
	}
	return title, title
}

// childWindowOwner returns the package of the app the focused child window (token, title) belongs to, or "" when
// that is not proven. windows is "dumpsys window windows" output (whole, or only its "Window #", mOwnerUid= and
// mParentWindow= lines). The window manager prints mParentWindow only for a child window (a PopupWindow, a panel), and
// a child can be attached only by the client that holds its parent window. So the child is app P's when its parent
// is a "P/<activity>" window in the list, and the child declares package=P and runs under the parent's uid. An
// overlay, a system window, a dialog of another app, or a child naming another package or uid gets "": the
// foreground policy keeps refusing it.
//
// Window titles are chosen by apps and printed as they are, so a title may hold line breaks and text that looks like
// dumpsys lines. The window manager numbers its entries "Window #0", "Window #1", … in order, so a line that only looks
// like an entry breaks that sequence: then nothing is attributed. The focused, child and parent references must be
// exactly "Window{<hex> u<n> <title>}" with a plain title (plainWindowTitle; the parent "P/<class>"), a token listed
// twice proves nothing, the child entry needs exactly one owner line and one mParentWindow line, the parent exactly
// one owner line, and an owner line exactly one mOwnerUid and one package field.
func childWindowOwner(windows, token, title string) string {
	if !plainWindowTitle(title) {
		return ""
	}
	type win struct {
		title, uid, pkg          string
		parentToken, parentTitle string
		owners, parents, seen    int
		bad                      bool
	}
	list := map[string]*win{}
	var cur *win
	next := 0 // the number the next "Window #" entry must have
	for _, raw := range strings.Split(windows, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "Window #"):
			num, ref, _ := strings.Cut(strings.TrimPrefix(line, "Window #"), " ")
			if num != strconv.Itoa(next) {
				return "" // not the window manager's numbering: some title holds entry-like lines
			}
			next++
			cur = nil
			tok, t, rest, ok := parseStrictWindowRef(ref)
			if !ok || rest != ":" {
				continue // a title with spaces or odd characters: never a child or parent here
			}
			if w := list[tok]; w != nil {
				w.seen++ // listed twice: neither entry counts
				continue
			}
			cur = &win{title: t, seen: 1}
			list[tok] = cur
		case cur == nil:
		case strings.HasPrefix(line, "mOwnerUid="):
			cur.owners++
			uids, pkgs := 0, 0
			for i, f := range strings.Fields(line) {
				if v, ok := strings.CutPrefix(f, "mOwnerUid="); ok {
					uids++
					if i != 0 {
						cur.bad = true
					}
					cur.uid = v
				} else if v, ok := strings.CutPrefix(f, "package="); ok {
					pkgs++
					cur.pkg = v
				}
			}
			if uids != 1 || pkgs != 1 {
				cur.bad = true
			}
		case strings.HasPrefix(line, "mParentWindow="):
			cur.parents++
			tok, t, rest, ok := parseStrictWindowRef(strings.TrimPrefix(line, "mParentWindow="))
			if !ok || (rest != "" && !strings.HasPrefix(rest, " ")) {
				cur.bad = true
				continue
			}
			cur.parentToken, cur.parentTitle = tok, t
		}
	}
	child := list[token]
	if child == nil || child.bad || child.seen != 1 || child.title != title || child.owners != 1 || child.parents != 1 ||
		child.parentToken == "" {
		return ""
	}
	parent := list[child.parentToken]
	if parent == nil || parent.bad || parent.seen != 1 || parent.title != child.parentTitle || parent.owners != 1 {
		return ""
	}
	pkg, class, ok := strings.Cut(parent.title, "/")
	if !ok || !packageNameRE.MatchString(pkg) || !plainWindowTitle(class) || child.pkg != pkg || parent.pkg != pkg ||
		child.uid == "" || child.uid != parent.uid {
		return ""
	}
	return pkg
}

// parseStrictWindowRef reads "Window{<hex token> u<digits> <title>}" at the start of s, exactly three fields, and
// returns what follows the closing brace.
func parseStrictWindowRef(s string) (token, title, rest string, ok bool) {
	body, found := strings.CutPrefix(s, "Window{")
	if !found {
		return "", "", "", false
	}
	end := strings.IndexByte(body, '}')
	if end < 0 {
		return "", "", "", false
	}
	f := strings.Split(body[:end], " ")
	if len(f) != 3 || !hexTokenRE.MatchString(f[0]) || !userRE.MatchString(f[1]) || f[2] == "" {
		return "", "", "", false
	}
	return f[0], f[2], body[end+1:], true
}

var (
	hexTokenRE = regexp.MustCompile(`^[0-9a-f]+$`)
	userRE     = regexp.MustCompile(`^u[0-9]+$`)
)

// focusLine returns the first "mCurrentFocus=Window{" line of output, trimmed ("" when none; "mCurrentFocus=null"
// lines are skipped as parseCurrentFocus always did).
func focusLine(output string) string {
	for _, raw := range strings.Split(output, "\n") {
		if line := strings.TrimSpace(raw); strings.Contains(line, "mCurrentFocus=Window{") {
			return line
		}
	}
	return ""
}

// strictFocusRef parses a focus line that is exactly "mCurrentFocus=Window{<hex> u<n> <title>}".
func strictFocusRef(line string) (token, title string, ok bool) {
	ref, found := strings.CutPrefix(line, "mCurrentFocus=")
	if !found { // the line holds more than the focus reference
		return "", "", false
	}
	token, title, rest, ok := parseStrictWindowRef(ref)
	if !ok || rest != "" {
		return "", "", false
	}
	return token, title, true
}

// packageNameRE is an Android application id: two or more dot-separated segments, each a letter then letters,
// digits or underscores.
var packageNameRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)

// plainWindowTitle reports whether a focused window title is one token of letters, digits and "._:$-" (as
// "PopupWindow:761eba4"): no spaces, line breaks, braces or slashes.
func plainWindowTitle(t string) bool {
	if t == "" {
		return false
	}
	for _, r := range t {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:$-", r)) {
			return false
		}
	}
	return true
}

// deviceLocale reads persist.sys.locale, else ro.product.locale, once per Driver.
func (d *Driver) deviceLocale(ctx context.Context) (string, error) {
	if !d.cfg.ADB.hasWire() { // fake or custom runner: exactly the calls it always saw
		locale, err := d.cfg.ADB.GetProp(ctx, d.cfg.Serial, "persist.sys.locale")
		if err == nil && locale == "" {
			locale, err = d.cfg.ADB.GetProp(ctx, d.cfg.Serial, "ro.product.locale")
		}
		return locale, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.localeOK {
		return d.locale, nil
	}
	out, err := d.cfg.ADB.FastShell(ctx, d.cfg.Serial, "getprop persist.sys.locale; getprop ro.product.locale")
	if err != nil {
		return "", err
	}
	locale := ""
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			locale = line
			break
		}
	}
	d.locale, d.localeOK = locale, true
	return locale, nil
}

func (d *Driver) clearLocale() {
	d.mu.Lock()
	d.locale, d.localeOK = "", false
	d.mu.Unlock()
}

// devicePID runs "pidof <pkg>" over the adb wire (no host process). Without the wire it cannot tell.
func (d *Driver) devicePID(ctx context.Context, pkg string) (string, bool) {
	out, ok, err := d.cfg.ADB.WireShell(ctx, d.cfg.Serial, "pidof "+QuoteRemote(pkg)+"; true")
	if !ok || err != nil {
		return "", false
	}
	return parsePIDs(string(out))
}

// parsePIDs turns pidof output into a canonical pid set: the numeric tokens sorted ascending (as numbers),
// joined by one space. Empty output = no process (ok). Any non-numeric token (a shell diagnostic such as
// "pidof: /proc: Permission denied") = cannot tell (ok=false).
func parsePIDs(out string) (pids string, ok bool) {
	type pid struct {
		n int
		s string
	}
	var list []pid
	for _, tok := range strings.Fields(out) {
		if len(tok) > 10 {
			return "", false
		}
		for i := 0; i < len(tok); i++ {
			if tok[i] < '0' || tok[i] > '9' {
				return "", false
			}
		}
		n, err := strconv.Atoi(tok)
		if err != nil {
			return "", false
		}
		list = append(list, pid{n, tok})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n < list[j].n })
	toks := make([]string, len(list))
	for i, p := range list {
		toks[i] = p.s
	}
	return strings.Join(toks, " "), true
}

// HubEndedDetail is the crash detail of a process end seen only through Config.AppState: the crash log cannot be read
// there, so a crash and an app that ended itself are not told apart (reported as crashed, like any unreadable log).
const HubEndedDetail = "its process ended; this device does not let Fahis read its crash log, so a crash and an app that ended itself look the same"

// resetPID forgets the app's pid and any latched crash: the driver itself started, stopped or cleared the app.
func (d *Driver) resetPID() {
	d.pidMu.Lock()
	d.resetPIDLocked()
	d.pidMu.Unlock()
}

func (d *Driver) resetPIDLocked() {
	d.pidGen++
	d.pidBase, d.crash, d.crashChanged, d.seenFront = "", "", false, false
	d.launchedAt, d.launchBegan, d.keepsEnding = "", time.Time{}, nil
}

// latchCrash latches detail, found with what was read since pidGen was gen; false when resetPID ran meanwhile.
func (d *Driver) latchCrash(gen int, detail string) bool {
	d.pidMu.Lock()
	defer d.pidMu.Unlock()
	if d.pidGen != gen {
		return false
	}
	d.crash, d.launchedAt, d.seenFront = detail, "", false
	return true
}

// checkCrash compares the app's pids now with the ones learned while it was in front (focusApp is this
// observation's foreground package). A change stays reported until resetPID. changed is true when the crash log
// was read and records no crash of the ended process (the app or Android ended it, e.g. an app that restarts
// itself); false with a detail: a crash, or the log could not be read. unread is true only when the app's state had to be
// asked (checkCrashByState) and Config.AppState returned an error: an empty detail then says nothing.
// Only pids that are gone count as ended; a set that only grew becomes the one watched. Before any pid was learned, an app
// that left the front after a setup launch saw it there (NoteLaunched) crashed only when the crash log says so.
func (d *Driver) checkCrash(ctx context.Context, focusApp string) (detail string, changed, unread bool) {
	pkg := string(d.cfg.AppID)
	if pkg == "" || d.pidOf == nil {
		return "", false, false
	}
	pid, ok := d.pidOf(ctx, pkg)
	if !ok {
		return d.checkCrashByState(ctx, pkg, focusApp)
	}
	d.pidMu.Lock()
	if d.crash != "" {
		c, ch := d.crash, d.crashChanged
		d.pidMu.Unlock()
		return c, ch, false
	}
	if d.pidBase == "" {
		if pid != "" && focusApp == pkg {
			d.pidBase, d.launchedAt = pid, ""
		}
		since, gen := d.launchedAt, d.pidGen
		d.pidMu.Unlock()
		if since == "" || focusApp == pkg {
			return "", false, false
		}
		// The setup launch saw the app in front and it has left since, before its pid was learned: only the crash log
		// tells a crash from an app that was sent to the background.
		detail = CrashSince(ctx, d.cfg.ADB, d.cfg.Serial, pkg, since)
		if detail == "" || !d.latchCrash(gen, detail) {
			return "", false, false
		}
		return detail, false, false
	}
	base := d.pidBase
	d.pidMu.Unlock()
	if pid == base {
		return "", false, false
	}
	gone, started := pidDiff(base, pid)
	if len(gone) == 0 { // Android only added a process: none of the app's processes ended
		d.pidMu.Lock()
		if d.pidBase == base {
			d.pidBase = pid
		}
		d.pidMu.Unlock()
		return "", false, false
	}
	detail = "process " + strings.Join(gone, " ") + " ended"
	if len(started) > 0 {
		detail += "; Android restarted the app as process " + strings.Join(started, " ")
	}
	cls, logged, read := d.crashRecord(ctx, pkg, gone)
	switch {
	case cls != "":
		detail += "; " + cls
	case read && !logged:
		detail += "; no crash in the device's crash log"
		changed = true
	}
	if len(detail) > 512 {
		detail = detail[:512]
		for len(detail) > 0 && !utf8.ValidString(detail) {
			detail = detail[:len(detail)-1]
		}
	}
	d.pidMu.Lock()
	d.crash, d.crashChanged, d.pidBase = detail, changed, ""
	d.pidMu.Unlock()
	return detail, changed, false
}

// checkCrashByState is checkCrash where pidof cannot tell (a hub phone). Once the app was seen in front, another app
// in front while Config.AppState says the app does not run is latched as HubEndedDetail (changed stays false). The
// state is asked only while another app is in front; any other state reports nothing, an error reports nothing and
// unread (the app's state is not known). After a setup launch the device's log is asked too (launchCrashInLog).
func (d *Driver) checkCrashByState(ctx context.Context, pkg, focusApp string) (string, bool, bool) {
	d.pidMu.Lock()
	if d.crash != "" || d.cfg.AppState == nil {
		c, ch := d.crash, d.crashChanged
		d.pidMu.Unlock()
		return c, ch, false
	}
	if focusApp == pkg {
		d.seenFront, d.launchBegan = true, time.Time{}
	}
	ask := d.seenFront && focusApp != "" && focusApp != pkg
	d.pidMu.Unlock()
	if !ask {
		return "", false, false
	}
	state, err := d.cfg.AppState(ctx, pkg)
	if err != nil {
		return "", false, true
	}
	if state != 1 {
		return d.launchCrashInLog(ctx, pkg), false, false
	}
	d.pidMu.Lock()
	defer d.pidMu.Unlock()
	if !d.seenFront { // resetPID ran meanwhile
		return d.crash, d.crashChanged, false
	}
	d.crash, d.crashChanged, d.seenFront = HubEndedDetail, false, false
	return d.crash, false, false
}

// pidDiff returns the pids of the canonical set base that are not in now (gone) and those of now that are not in base
// (started), each in its set's order.
func pidDiff(base, now string) (gone, started []string) {
	b, n := strings.Fields(base), strings.Fields(now)
	for _, p := range b {
		if !slices.Contains(n, p) {
			gone = append(gone, p)
		}
	}
	for _, p := range n {
		if !slices.Contains(b, p) {
			started = append(started, p)
		}
	}
	return gone, started
}

// crashRecord reads the crash log once. class is the exception class of pkg's Java crash in the first of pids that has one ("" when
// none is found; never the exception message: it can hold user data); logged reports whether the log records a crash
// of pkg in any of pids (crashLogged); read=false when the log cannot be read (then nothing is known).
func (d *Driver) crashRecord(ctx context.Context, pkg string, pids []string) (class string, logged, read bool) {
	if d.crashLog == nil {
		return "", false, false
	}
	out, ok := d.crashLog(ctx)
	if !ok {
		return "", false, false
	}
	for _, p := range pids {
		if class == "" {
			class = parseFatalClass(out, pkg, p)
		}
		logged = logged || crashLogged(out, pkg, p)
	}
	return class, logged, true
}

// crashLogDone is echoed after a successful logcat read, so a refused or failed read is never taken for an empty log.
const crashLogDone = "fahis-crash-log-read"

// deviceCrashLog reads the last 1000 lines of the crash log over the adb wire (no host process). Without the wire,
// or when logcat fails, it cannot be read.
func (d *Driver) deviceCrashLog(ctx context.Context) (string, bool) {
	out, ok, err := d.cfg.ADB.WireShell(ctx, d.cfg.Serial, "logcat -b crash -d -t 1000 && echo "+crashLogDone+"; true")
	if !ok || err != nil {
		return "", false
	}
	return parseCrashLogOutput(string(out))
}

// LogTime returns the device's own time as logcat -T takes it ("<seconds>.<milliseconds>", its granularity: a record of
// the same millisecond counts), "" when it cannot be read. On a device whose date has no fractions it waits for the next
// full second and returns that one.
func LogTime(ctx context.Context, adb *ADB, serial string) string {
	out, err := adb.FastShell(ctx, serial, "date +%s.%N")
	if err != nil {
		return ""
	}
	sec, frac, _ := strings.Cut(strings.TrimSpace(string(out)), ".")
	n, err := strconv.ParseInt(sec, 10, 64)
	if err != nil {
		return ""
	}
	if len(frac) != 9 || !decimal(frac) {
		if _, err := adb.FastShell(ctx, serial, "sleep 1"); err != nil {
			return ""
		}
		return fmt.Sprintf("%d.000", n+1)
	}
	return fmt.Sprintf("%d.%s", n, frac[:3])
}

// CrashSince returns the detail of the last crash of pkg's main process that the device's crash log records since the
// device time since (LogTime): "process <pid> ended; <exception class>", never text of the exception. "" when there is
// none, or the log cannot be read.
func CrashSince(ctx context.Context, adb *ADB, serial, pkg, since string) string {
	if since == "" {
		return ""
	}
	raw, err := adb.FastShell(ctx, serial, "logcat -b crash -d -T "+since+" && echo "+crashLogDone+"; true")
	if err != nil {
		return ""
	}
	out, ok := parseCrashLogOutput(string(raw))
	if !ok {
		return ""
	}
	return lastCrash(strings.Split(out, "\n"), pkg)
}

// CrashWithin returns the detail (as CrashSince) of the last crash of pkg's main process that log (logcat's threadtime
// lines, oldest first, the device's time last) records in its last span, "" when there is none or when the log shows
// that Android started the app again after it: that process is another one.
func CrashWithin(log, pkg string, span time.Duration) string {
	lines := strings.Split(log, "\n")
	now, ok := logLineTime(lines[len(lines)-1])
	if !ok {
		return ""
	}
	recent := lines[:0:0]
	for _, line := range lines {
		if at, ok := logLineTime(line); ok && !at.Before(now.Add(-span)) {
			recent = append(recent, line)
		}
	}
	return lastCrash(recent, pkg)
}

// logLineTime reads the time a threadtime line starts with; it has no year, so times across New Year do not compare.
func logLineTime(line string) (time.Time, bool) {
	f := strings.Fields(line)
	if len(f) < 2 {
		return time.Time{}, false
	}
	at, err := time.Parse("01-02 15:04:05.000", f[0]+" "+f[1])
	return at, err == nil
}

// lastCrash is the last crash in lines of the process Android started last, when lines name one.
func lastCrash(lines []string, pkg string) string {
	pid, started := "", ""
	for _, line := range lines {
		if p := crashRecordPID(line, pkg); p != "" {
			if started == "" || p == started { // a tombstone can be written after the next start
				pid = p
			}
		} else if f := strings.Fields(line); len(f) > 8 && f[5] == "ActivityManager:" && f[6] == "Start" && f[7] == "proc" {
			if p, name, _ := strings.Cut(f[8], ":"); strings.HasPrefix(name, pkg+"/") {
				pid, started = "", p
			}
		}
	}
	if pid == "" {
		return ""
	}
	detail := "process " + pid + " ended"
	if cls := parseFatalClass(strings.Join(lines, "\n"), pkg, pid); cls != "" {
		detail += "; " + cls
	}
	return detail
}

// crashRecordPID returns the process id when line is itself the record of a crash of pkg: the runtime's "Process: <pkg>,
// PID: <pid>" that the process logged, or a tombstone's "pid: <pid>, … >>> <pkg> <<<". Text of an exception that only
// contains such words is no record.
func crashRecordPID(line, pkg string) string {
	line = strings.TrimSpace(line)
	f := strings.Fields(line) // date, time, pid, tid, level, tag, text
	switch {
	case len(f) < 8:
	case f[5] == "AndroidRuntime:":
		_, text, _ := strings.Cut(line, "AndroidRuntime: ")
		if p, ok := strings.CutPrefix(text, "Process: "+pkg+", PID: "); ok && decimal(p) && isHeaderPID(line, p) {
			return p
		}
	case f[5] == "DEBUG" && f[6] == ":" && f[7] == "pid:" && strings.Contains(line, ">>> "+pkg+" <<<"):
		_, text, _ := strings.Cut(line, "pid: ")
		if p, _, _ := strings.Cut(text, ","); decimal(p) {
			return p
		}
	}
	return ""
}

// decimal reports whether s is one or more ASCII digits.
func decimal(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// parseCrashLogOutput strips the crashLogDone line that ends a successful read; without it the read failed.
func parseCrashLogOutput(s string) (string, bool) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	t := strings.TrimRight(s, "\n")
	if t != crashLogDone && !strings.HasSuffix(t, "\n"+crashLogDone) {
		return "", false
	}
	return strings.TrimSuffix(t, crashLogDone), true
}

// crashLogged reports whether the crash log out records a crash of pkg in process pid:
//   - a Java crash's "Process: <pkg>, PID: <pid>" at a line's end;
//   - an AndroidRuntime E or F line that process <pid> logged (logcat's threadtime header: date, time, pid, tid, level,
//     tag), so a stack long enough to push its "Process:" line out of the read still counts, unless the log names <pid>
//     as another package's process ("Process: <other>, PID: <pid>");
//   - a native "Fatal signal … pid <pid> (<name>)" line whose name is pkg or its first or last 15 bytes (Android
//     truncates process names to 15 bytes);
//   - a native tombstone's "pid: <pid>, … >>> <pkg> <<<" line.
func crashLogged(out, pkg, pid string) bool {
	java := "Process: " + pkg + ", PID: " + pid
	names := []string{pkg}
	if len(pkg) > 15 {
		names = append(names, pkg[:15], pkg[len(pkg)-15:])
	}
	runtime, other := false, false
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasSuffix(line, java):
			return true
		case strings.Contains(line, "pid: "+pid+",") && strings.Contains(line, ">>> "+pkg+" <<<"):
			return true
		case strings.Contains(line, "Fatal signal "):
			for _, n := range names {
				if strings.Contains(line, " pid "+pid+" ("+n+")") {
					return true
				}
			}
		case strings.Contains(line, "Process: ") && strings.HasSuffix(line, ", PID: "+pid):
			other = true
		}
		if f := strings.Fields(line); len(f) >= 6 && (f[4] == "E" || f[4] == "F") && f[5] == "AndroidRuntime:" && isHeaderPID(line, pid) {
			runtime = true
		}
	}
	return runtime && !other
}

// parseFatalClass finds "Process: <pkg>, PID: <pid>" in logcat crash output and returns the exception class on
// the first of the next 5 lines that has one: the text after "AndroidRuntime: " (or the whole trimmed line),
// up to the first ':' or space, accepted only when it contains a '.' and ends in "Exception" or "Error".
// A line logged by another process (threadtime header) is skipped.
func parseFatalClass(out, pkg, pid string) string {
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	want := "Process: " + pkg + ", PID: " + pid
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasSuffix(line, want) {
			continue
		}
		for j := i + 1; j < len(lines) && j <= i+5; j++ {
			t := strings.TrimSpace(lines[j])
			if p, ok := headerPID(t); ok && p != pid {
				continue // another process's line, interleaved
			}
			if k := strings.Index(t, "AndroidRuntime: "); k >= 0 {
				t = strings.TrimSpace(t[k+len("AndroidRuntime: "):])
			}
			if k := strings.IndexAny(t, ": "); k >= 0 {
				t = t[:k]
			}
			if strings.Contains(t, ".") && (strings.HasSuffix(t, "Exception") || strings.HasSuffix(t, "Error")) {
				return t
			}
		}
		return ""
	}
	return ""
}

// headerPID returns the pid of a logcat threadtime line ("MM-DD HH:MM:SS.mmm <pid> <tid> <level> <tag>: …"); ok=false
// when line has no such header.
func headerPID(line string) (string, bool) {
	f := strings.Fields(line)
	if len(f) < 5 || len(f[0]) != 5 || f[0][2] != '-' || !strings.Contains(f[1], ":") {
		return "", false
	}
	for i := 0; i < len(f[2]); i++ {
		if f[2][i] < '0' || f[2][i] > '9' {
			return "", false
		}
	}
	return f[2], true
}

// isHeaderPID reports whether line is a logcat threadtime line logged by process pid.
func isHeaderPID(line, pid string) bool {
	p, ok := headerPID(line)
	return ok && p == pid
}

// parseCurrentFocus extracts package and window ("<pkg>/<activity>") from
// "mCurrentFocus=Window{... u0 <pkg>/<activity>}" in dumpsys window output.
func parseCurrentFocus(output string) (appID, window string) {
	_, title := parseFocusRef(output)
	return focusApp(title)
}

// parseFocusRef returns the token and title of the first "mCurrentFocus=Window{<token> u0 <title>}" in output.
func parseFocusRef(output string) (token, title string) {
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		idx := strings.Index(line, "mCurrentFocus=Window{")
		if idx < 0 {
			continue
		}
		if tok, t, ok := parseWindowRef(line[idx+len("mCurrentFocus="):]); ok {
			return tok, t
		}
	}
	return "", ""
}

// parseWindowRef reads "Window{<token> u<n> <title>}" at the start of s (one line) as dumpsys prints a WindowState
// ("Window{" + token + " u" + user + " " + title + "}"): the title is the exact text after "<token> u<n> " up to the
// line's last closing brace, spaces and braces kept (titles are app-chosen). Without a user field the title is the
// text after the token; a lone field is both.
func parseWindowRef(s string) (token, title string, ok bool) {
	rest, found := strings.CutPrefix(s, "Window{")
	if !found {
		return "", "", false
	}
	end := strings.LastIndexByte(rest, '}')
	if end < 0 {
		return "", "", false
	}
	body := rest[:end]
	token, after, sep := strings.Cut(body, " ")
	if token == "" {
		return "", "", false
	}
	if !sep {
		return token, token, true
	}
	if user, t, ok := strings.Cut(after, " "); ok && userRE.MatchString(user) {
		after = t
	}
	if after == "" {
		return "", "", false
	}
	return token, after, true
}

// Execute dispatches a resolved action after checking for foreground window drift.
func (d *Driver) Execute(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	if a.Window != "" {
		if d.cfg.ADB == nil {
			return driver.ActionResult{}, errcode.New(errcode.DriverError, "ADB client is not configured")
		}
		_, curWin, err := d.currentFocus(ctx)
		if err != nil {
			return driver.ActionResult{}, err
		}
		if curWin != a.Window {
			return driver.ActionResult{}, errcode.New(
				errcode.StaleReference,
				fmt.Sprintf("foreground window changed from %q to %q", a.Window, curWin),
			)
		}
	}

	switch a.Kind {
	case driver.KindTap:
		return d.execTap(ctx, a)
	case driver.KindLongPress:
		return d.execLongPress(ctx, a)
	case driver.KindSwipe:
		return d.execSwipe(ctx, a)
	case driver.KindPressKey:
		return d.execPressKey(ctx, a)
	case driver.KindHideKeyboard:
		return d.execHideKeyboard(ctx)
	case driver.KindLaunch:
		return d.execLaunch(ctx, a)
	case driver.KindTerminate:
		return d.execTerminate(ctx, a)
	case driver.KindFill:
		return d.execFill(ctx, a)
	case driver.KindOpenLink:
		return d.execOpenLink(ctx, a)
	case driver.KindEraseText:
		return d.execEraseText(ctx, a)
	case driver.KindClearState:
		return d.execClearState(ctx, a)
	case driver.KindAddMedia:
		return d.execAddMedia(ctx, a)
	default:
		return driver.ActionResult{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported action kind %q", a.Kind))
	}
}

func (d *Driver) execTap(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	handle, _, ok, err := d.resolveHandle(ctx, a)
	if err != nil {
		return driver.ActionResult{}, err
	}
	if err := d.requireKeyboardClear(ctx, "tap", a.Point); err != nil {
		return driver.ActionResult{}, err
	}
	dispatchedAt := time.Now().UTC()
	var usedCoords bool
	if ok {
		err = d.cfg.UIA2.Click(ctx, handle)
	} else {
		usedCoords = true
		err = d.cfg.UIA2.Actions(ctx, w3cTapAction(a.Point[0], a.Point[1]))
	}
	dur := time.Since(dispatchedAt)
	if err != nil {
		return driver.ActionResult{
			Outcome:         firstWriteOutcome(err),
			UsedCoordinates: usedCoords,
			DispatchedAt:    dispatchedAt,
			Duration:        dur,
		}, err
	}
	return driver.ActionResult{
		Outcome:         driver.OutcomeConfirmed,
		UsedCoordinates: usedCoords,
		DispatchedAt:    dispatchedAt,
		Duration:        dur,
	}, nil
}

func (d *Driver) execLongPress(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	handle, rect, ok, err := d.resolveHandle(ctx, a)
	if err != nil {
		return driver.ActionResult{}, err
	}
	var (
		x, y       int
		usedCoords bool
	)
	if ok {
		if a.Handle != "" {
			rect, err = d.cfg.UIA2.Rect(ctx, handle)
			if err != nil {
				return driver.ActionResult{}, err
			}
		}
		x, y = rectToBounds(rect).Center()
	} else {
		x, y = a.Point[0], a.Point[1]
		usedCoords = true
	}
	if err := d.requireKeyboardClear(ctx, "long-press", [2]int{x, y}); err != nil {
		return driver.ActionResult{}, err
	}
	durMs := a.DurationMs
	if durMs <= 0 {
		durMs = 500
	}
	dispatchedAt := time.Now().UTC()
	err = d.cfg.UIA2.Actions(ctx, w3cLongPressAction(x, y, durMs))
	dur := time.Since(dispatchedAt)
	if err != nil {
		return driver.ActionResult{
			Outcome:         firstWriteOutcome(err),
			UsedCoordinates: usedCoords,
			DispatchedAt:    dispatchedAt,
			Duration:        dur,
		}, err
	}
	return driver.ActionResult{
		Outcome:         driver.OutcomeConfirmed,
		UsedCoordinates: usedCoords,
		DispatchedAt:    dispatchedAt,
		Duration:        dur,
	}, nil
}

func (d *Driver) execSwipe(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	durMs := a.DurationMs
	if durMs <= 0 {
		durMs = 300
	}
	dispatchedAt := time.Now().UTC()
	err := d.cfg.UIA2.Actions(ctx, w3cSwipeAction(a.From, a.To, durMs))
	dur := time.Since(dispatchedAt)
	if err != nil {
		return driver.ActionResult{
			Outcome:      firstWriteOutcome(err),
			DispatchedAt: dispatchedAt,
			Duration:     dur,
		}, err
	}
	return driver.ActionResult{
		Outcome:      driver.OutcomeConfirmed,
		DispatchedAt: dispatchedAt,
		Duration:     dur,
	}, nil
}

var dpadKeyCodes = map[string]int{
	"UP":     19,  // KEYCODE_DPAD_UP
	"DOWN":   20,  // KEYCODE_DPAD_DOWN
	"LEFT":   21,  // KEYCODE_DPAD_LEFT
	"RIGHT":  22,  // KEYCODE_DPAD_RIGHT
	"SELECT": 23,  // KEYCODE_DPAD_CENTER
	"BACK":   4,   // KEYCODE_BACK
	"HOME":   3,   // KEYCODE_HOME
	"ENTER":  66,  // KEYCODE_ENTER
	"DEL":    67,  // KEYCODE_DEL (backspace)
	"TAB":    61,  // KEYCODE_TAB
	"SEARCH": 84,  // KEYCODE_SEARCH
	"RED":    183, // KEYCODE_PROG_RED
	"GREEN":  184, // KEYCODE_PROG_GREEN
	"YELLOW": 185, // KEYCODE_PROG_YELLOW
	"BLUE":   186, // KEYCODE_PROG_BLUE
}

const (
	keyCodeMoveEnd = 123    // KEYCODE_MOVE_END
	metaCtrlOn     = 0x1000 // META_CTRL_ON
)

func (d *Driver) execPressKey(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	if strings.HasPrefix(a.Key, "MEDIA_") {
		return driver.ActionResult{}, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("key %s is not supported on %s", a.Key, d.cfg.Platform))
	}
	code, ok := dpadKeyCodes[a.Key]
	if !ok {
		return driver.ActionResult{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown key %q", a.Key))
	}
	repeat := a.Repeat
	if repeat <= 0 {
		repeat = 1
	}
	dispatchedAt := time.Now().UTC()
	for i := range repeat {
		if err := d.cfg.UIA2.PressKeyCode(ctx, code); err != nil {
			outcome := actionOutcomeFromErr(err)
			if i == 0 {
				// No key press of this Execute has gone through yet.
				outcome = firstWriteOutcome(err)
			}
			return driver.ActionResult{
				Outcome:      outcome,
				DispatchedAt: dispatchedAt,
				Duration:     time.Since(dispatchedAt),
			}, err
		}
	}
	return driver.ActionResult{
		Outcome:      driver.OutcomeConfirmed,
		DispatchedAt: dispatchedAt,
		Duration:     time.Since(dispatchedAt),
	}, nil
}

func (d *Driver) execLaunch(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	d.resetPID()
	d.clearLocale()
	pkg := string(a.TargetApp)
	if pkg == "" {
		pkg = string(d.cfg.AppID)
	}
	if pkg == "" {
		return driver.ActionResult{}, errcode.New(errcode.InvalidInput, "target app package is required for launch")
	}
	dispatchedAt := time.Now().UTC()
	var warnings []string
	if a.ClearState {
		if err := d.clearAppData(ctx, pkg); err != nil {
			return d.adbFailure(err, dispatchedAt, warnings)
		}
	}
	if len(a.Permissions) > 0 {
		var err error
		if warnings, err = d.applyPermissions(ctx, pkg, a.Permissions); err != nil {
			return d.adbFailure(err, dispatchedAt, warnings)
		}
	}
	if len(a.Arguments) > 0 {
		if err := d.startWithArguments(ctx, pkg, a.Arguments); err != nil {
			return d.adbFailure(err, dispatchedAt, warnings)
		}
	} else if _, err := d.cfg.ADB.Shell(ctx, d.cfg.Serial, "monkey", "-p", pkg, "-c", "android.intent.category.LAUNCHER", "1"); err != nil {
		return d.adbFailure(err, dispatchedAt, warnings)
	}
	return driver.ActionResult{
		Outcome:      driver.OutcomeConfirmed,
		DispatchedAt: dispatchedAt,
		Duration:     time.Since(dispatchedAt),
		Warnings:     warnings,
	}, nil
}

// startWithArguments cold-starts pkg's launcher activity with the arguments as intent extras: "am start -S"
// force-stops a running app first, so the extras always reach a fresh activity. Extras go in sorted key order:
// string --es, integer --ei (int32 range) or --el, boolean --ez. No message repeats an argument value.
func (d *Driver) startWithArguments(ctx context.Context, pkg string, args map[string]driver.LaunchArg) error {
	out, err := d.cfg.ADB.Shell(ctx, d.cfg.Serial, "cmd", "package", "resolve-activity", "--brief",
		"-a", "android.intent.action.MAIN", "-c", "android.intent.category.LAUNCHER", pkg)
	if err != nil {
		return err
	}
	component := ""
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			component = l
		}
	}
	if !strings.HasPrefix(component, pkg+"/") || len(component) == len(pkg)+1 || strings.ContainsAny(component, " \t") {
		return refused("the app has no launcher activity")
	}
	cmd := []string{"am", "start", "-W", "-S", "-n", component,
		"-a", "android.intent.action.MAIN", "-c", "android.intent.category.LAUNCHER"}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := args[k]
		switch v.Kind {
		case driver.LaunchArgString:
			cmd = append(cmd, "--es", k, v.Str)
		case driver.LaunchArgInt:
			flag := "--el"
			if v.Int >= math.MinInt32 && v.Int <= math.MaxInt32 {
				flag = "--ei"
			}
			cmd = append(cmd, flag, k, strconv.FormatInt(v.Int, 10))
		case driver.LaunchArgBool:
			cmd = append(cmd, "--ez", k, strconv.FormatBool(v.Bool))
		default:
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("launch argument %q has no value", k))
		}
	}
	out, err = d.cfg.ADB.Shell(ctx, d.cfg.Serial, cmd...)
	if err != nil {
		return err
	}
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		if strings.Contains(l, "Error:") || strings.Contains(l, "Exception") || strings.Contains(l, "Warning: Activity not started") {
			var values []string
			for _, k := range keys {
				if v := args[k]; v.Kind == driver.LaunchArgString && v.Str != "" {
					values = append(values, v.Str)
				}
			}
			return refused("am start: " + clipLine(maskValues(l, values), 300))
		}
	}
	return nil
}

func clipLine(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// maskValues replaces every byte range of s covered by any occurrence of any value (overlaps included, all
// matched against the original s) with one "<argument>" per maximal covered run.
func maskValues(s string, values []string) string {
	covered := make([]bool, len(s))
	for _, v := range values {
		for i := 0; ; {
			j := strings.Index(s[i:], v)
			if j < 0 {
				break
			}
			for k := i + j; k < i+j+len(v); k++ {
				covered[k] = true
			}
			i += j + 1
			if i >= len(s) {
				break
			}
		}
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if !covered[i] {
			b.WriteByte(s[i])
			i++
			continue
		}
		b.WriteString("<argument>")
		for i < len(s) && covered[i] {
			i++
		}
	}
	return b.String()
}

// adbFailure is the result and error of an adb mutation that failed: a coded failure the driver raised itself keeps
// its code; any other error is classified like every adb mutation (outcome unknown once adb may have run).
func (d *Driver) adbFailure(err error, dispatchedAt time.Time, warnings []string) (driver.ActionResult, error) {
	if errcode.CodeOf(err) != errcode.DriverError || !errors.Is(err, errDriverRefused) {
		err = classifyADBDispatchErr(context.Background(), err)
	}
	return driver.ActionResult{
		Outcome:      firstWriteOutcome(err),
		DispatchedAt: dispatchedAt,
		Duration:     time.Since(dispatchedAt),
		Warnings:     warnings,
	}, err
}

// errDriverRefused marks a DRIVER_ERROR built from the device's own refusal (am said Error:, pm clear failed): the
// device answered, so the outcome is a known failure.
var errDriverRefused = errors.New("device refused the command")

func refused(msg string) error {
	return errcode.Wrap(errcode.DriverError, msg, errDriverRefused).WithOutcome(errcode.Failed)
}

// clearAppData is the app-data reset of setup.reset clear_data: "pm clear <pkg>" must report Success.
func (d *Driver) clearAppData(ctx context.Context, pkg string) error {
	d.clearLocale()
	out, err := d.cfg.ADB.Shell(ctx, d.cfg.Serial, "pm", "clear", pkg)
	if err != nil {
		return err
	}
	if !strings.Contains(string(out), "Success") {
		return refused("pm clear did not report success")
	}
	return nil
}

func (d *Driver) execClearState(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	d.resetPID()
	pkg := string(a.TargetApp)
	if pkg == "" {
		pkg = string(d.cfg.AppID)
	}
	if pkg == "" {
		return driver.ActionResult{}, errcode.New(errcode.InvalidInput, "target app package is required for clear_state")
	}
	dispatchedAt := time.Now().UTC()
	if err := d.clearAppData(ctx, pkg); err != nil {
		return d.adbFailure(err, dispatchedAt, nil)
	}
	return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: dispatchedAt, Duration: time.Since(dispatchedAt)}, nil
}

// shellQuote single-quotes s for the device shell (every ' becomes '\”).
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func (d *Driver) execOpenLink(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	pkg := string(a.TargetApp)
	if pkg == "" {
		pkg = string(d.cfg.AppID)
	}
	if pkg == "" {
		return driver.ActionResult{}, errcode.New(errcode.InvalidInput, "target app package is required for open_link")
	}
	if a.URL == "" {
		return driver.ActionResult{}, errcode.New(errcode.InvalidInput, "open_link requires a url")
	}
	d.resetPID()
	d.clearLocale()
	dispatchedAt := time.Now().UTC()
	line := "am start -W -a android.intent.action.VIEW -d " + shellQuote(a.URL) + " " + QuoteRemote(pkg)
	out, err := d.cfg.ADB.ShellLine(ctx, d.cfg.Serial, line)
	if err != nil {
		return d.adbFailure(err, dispatchedAt, nil)
	}
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		if strings.Contains(l, "Error:") || strings.Contains(l, "Warning: Activity not started") {
			// The URL may carry a token: the message never repeats it.
			return d.adbFailure(refused(strings.ReplaceAll(l, a.URL, "<url>")), dispatchedAt, nil)
		}
	}
	return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: dispatchedAt, Duration: time.Since(dispatchedAt)}, nil
}

// sdkInt reads ro.build.version.sdk once per Driver.
func (d *Driver) sdkInt(ctx context.Context) (int, error) {
	d.sdkMu.Lock()
	defer d.sdkMu.Unlock()
	if d.sdk > 0 {
		return d.sdk, nil
	}
	v, err := d.cfg.ADB.GetProp(ctx, d.cfg.Serial, "ro.build.version.sdk")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return 0, errcode.New(errcode.DriverError, fmt.Sprintf("cannot read the Android API level (ro.build.version.sdk %q)", v))
	}
	d.sdk = n
	return n, nil
}

// androidPermissions maps a launch permission to the Android permissions it grants or revokes on API level sdk
// (none: the permission does not exist there).
func androidPermissions(name string, sdk int) []string {
	const p = "android.permission."
	switch name {
	case "location":
		return []string{p + "ACCESS_FINE_LOCATION", p + "ACCESS_COARSE_LOCATION"}
	case "camera":
		return []string{p + "CAMERA"}
	case "microphone":
		return []string{p + "RECORD_AUDIO"}
	case "photos":
		if sdk >= 33 {
			return []string{p + "READ_MEDIA_IMAGES", p + "READ_MEDIA_VIDEO"}
		}
		return []string{p + "READ_EXTERNAL_STORAGE"}
	case "notifications":
		if sdk >= 33 {
			return []string{p + "POST_NOTIFICATIONS"}
		}
		return nil
	case "contacts":
		return []string{p + "READ_CONTACTS"}
	case "calendar":
		return []string{p + "READ_CALENDAR"}
	}
	return nil
}

// applyPermissions runs "pm grant|revoke" for each permission in sorted name order; unset revokes and clears the
// user-set and user-fixed flags, so the app may ask again. A permission the app does not declare (or the device does
// not know) is a warning, not an error.
func (d *Driver) applyPermissions(ctx context.Context, pkg string, perms map[string]string) ([]string, error) {
	sdk, err := d.sdkInt(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(perms))
	for n := range perms {
		names = append(names, n)
	}
	sort.Strings(names)
	var warnings []string
	for _, name := range names {
		verb := "revoke"
		if perms[name] == "allow" {
			verb = "grant"
		}
		for _, perm := range androidPermissions(name, sdk) {
			cmds := [][]string{{"pm", verb, pkg, perm}}
			if perms[name] == "unset" {
				cmds = append(cmds, []string{"pm", "clear-permission-flags", pkg, perm, "user-set", "user-fixed"})
			}
			for _, c := range cmds {
				out, err := d.cfg.ADB.Shell(ctx, d.cfg.Serial, c...)
				text := string(out)
				if err != nil {
					text += " " + err.Error()
				}
				if strings.Contains(text, "has not requested permission") || strings.Contains(text, "Unknown permission") {
					warnings = append(warnings, fmt.Sprintf("permission %s: %s is not declared by %s; skipped", name, perm, pkg))
					break
				}
				if err != nil {
					return warnings, err
				}
			}
		}
	}
	return warnings, nil
}

func (d *Driver) execEraseText(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	handle, _, ok, err := d.resolveHandle(ctx, a)
	if err != nil {
		return driver.ActionResult{}, err
	}
	if !ok {
		return driver.ActionResult{}, errcode.New(errcode.ElementNotFound, "no unique element matching locator and bounds for erase_text")
	}
	handle, _, err = d.editableTarget(ctx, handle, a)
	if err != nil {
		return driver.ActionResult{}, err
	}
	if err := d.requireEditable(ctx, handle); err != nil {
		return driver.ActionResult{}, err
	}
	dispatchedAt := time.Now().UTC()
	finish := func(err error, first bool) (driver.ActionResult, error) {
		res := driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: dispatchedAt, Duration: time.Since(dispatchedAt)}
		if err != nil {
			res.Outcome = actionOutcomeFromErr(err)
			if first {
				res.Outcome = firstWriteOutcome(err)
			}
		}
		return res, err
	}
	if a.Chars <= 0 {
		return finish(d.cfg.UIA2.Clear(ctx, handle), true)
	}
	// T330: a plain MOVE_END moves to the visual right edge of the line, which in right-to-left text is the
	// logical start, so the DELs that followed deleted nothing (seen live: Arabic text, "confirmed", no effect).
	// Ctrl+MOVE_END goes to the end of the text in either direction (live: P2 of the T330 diagnosis).
	//
	// The field must hold input focus. A focused field is left alone (a tap on it opens the cursor handle's popup
	// window, which then fails the next action's foreground-app policy check); otherwise it is clicked and focus
	// is proven.
	focused, err := d.cfg.UIA2.Attribute(ctx, handle, "focused")
	if err != nil {
		return finish(err, true)
	}
	focusStep := focused != "true"
	if focusStep {
		if _, err := d.focusEditor(ctx, handle, false); err != nil {
			return finish(err, true)
		}
	}
	// A protected field is never read (SPEC 13.2), so its delete cannot be verified and keeps the earlier
	// behaviour: confirmed once the keys were sent.
	protected := a.Secret
	if !protected {
		if pw, err := d.cfg.UIA2.Attribute(ctx, handle, "password"); err != nil {
			return finish(err, true)
		} else if pw == "true" {
			protected = true
		}
	}
	var pre string
	if !protected {
		var err error
		if focusStep {
			// The app can change the content while the field takes focus, and a page can report that late (4b).
			if pre, err = d.readSettled(ctx, handle); err != nil {
				return finish(errcode.Wrap(errcode.InputVerificationUnavailable, "the field's content could not be read after the focus step (the field was clicked); nothing was deleted", err).WithOutcome(errcode.Failed), false)
			}
		} else if pre, err = d.readPre(ctx, handle); err != nil {
			return finish(err, true)
		}
	}
	if focusStep && !protected {
		// The keys go to whatever has focus, and the page had time to move it while the base settled (PR #38).
		if err := d.requireStillFocused(ctx, handle, "nothing was deleted"); err != nil {
			return finish(err, false)
		}
	}
	dispatchedAt = time.Now().UTC() // the first key; only questions to the device came before it (and a tap for the focus)
	if err := d.cfg.UIA2.PressKeyCodeMeta(ctx, keyCodeMoveEnd, metaCtrlOn); err != nil {
		return finish(err, true)
	}
	for range a.Chars {
		if err := d.cfg.UIA2.PressKeyCode(ctx, dpadKeyCodes["DEL"]); err != nil {
			return finish(err, false)
		}
	}
	if protected || pre == "" {
		return finish(nil, false)
	}
	// Never "confirmed" when nothing was deleted: the field must read shorter than before.
	n := len(utf16.Encode([]rune(pre)))
	got, readErr := d.readBackWith(ctx, func() (string, error) { return d.readValue(ctx, handle) }, func(s string) bool { return len(utf16.Encode([]rune(s))) < n })
	if readErr == nil && len(utf16.Encode([]rune(got))) < n {
		return finish(nil, false)
	}
	res, err := verifyFailed(readErr, "", false, dispatchedAt, "erase_text did not shorten the field")
	return res, err
}

const mediaDir = "/sdcard/Pictures/Fahis"

func (d *Driver) execAddMedia(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	if len(a.Files) == 0 {
		return driver.ActionResult{}, errcode.New(errcode.InvalidInput, "add_media requires files")
	}
	staged, cleanup, err := action.StageMedia(ctx, a.MediaRoot, a.Files)
	defer cleanup()
	if err != nil {
		return driver.ActionResult{}, err
	}
	dispatchedAt := time.Now().UTC()
	if _, err := d.cfg.ADB.Shell(ctx, d.cfg.Serial, "mkdir", "-p", mediaDir); err != nil {
		return d.adbFailure(err, dispatchedAt, nil)
	}
	for i, f := range a.Files {
		base := filepath.Base(f)
		if err := d.cfg.ADB.Push(ctx, d.cfg.Serial, staged[i], mediaDir+"/"+base); err != nil {
			return d.adbFailure(err, dispatchedAt, nil)
		}
		line := "am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE -d " + shellQuote("file://"+mediaDir+"/"+base)
		if _, err := d.cfg.ADB.ShellLine(ctx, d.cfg.Serial, line); err != nil {
			return d.adbFailure(err, dispatchedAt, nil)
		}
	}
	return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: dispatchedAt, Duration: time.Since(dispatchedAt)}, nil
}

func (d *Driver) execTerminate(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	d.resetPID()
	d.clearLocale()
	pkg := string(a.TargetApp)
	if pkg == "" {
		pkg = string(d.cfg.AppID)
	}
	if pkg == "" {
		return driver.ActionResult{}, errcode.New(errcode.InvalidInput, "target app package is required for terminate")
	}
	dispatchedAt := time.Now().UTC()
	_, err := d.cfg.ADB.Shell(ctx, d.cfg.Serial, "am", "force-stop", pkg)
	dur := time.Since(dispatchedAt)
	if err != nil {
		err = classifyADBDispatchErr(ctx, err)
		return driver.ActionResult{
			Outcome:      firstWriteOutcome(err),
			DispatchedAt: dispatchedAt,
			Duration:     dur,
		}, err
	}
	return driver.ActionResult{
		Outcome:      driver.OutcomeConfirmed,
		DispatchedAt: dispatchedAt,
		Duration:     dur,
	}, nil
}

func (d *Driver) execFill(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	mode := a.InputMode
	if mode == "" {
		mode = "auto"
	}
	switch mode {
	case "auto", "set_text", "ime":
	default:
		return driver.ActionResult{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown input mode %q", mode))
	}
	if mode == "ime" && d.cfg.IME == nil {
		return driver.ActionResult{}, errcode.New(errcode.UnsupportedCapability, "IME helper not installed")
	}

	handle, _, ok, err := d.resolveHandle(ctx, a)
	if err != nil {
		return driver.ActionResult{}, err
	}
	if !ok {
		return driver.ActionResult{}, errcode.New(errcode.ElementNotFound, "no unique element matching locator and bounds for fill")
	}
	handle, inner, err := d.editableTarget(ctx, handle, a)
	if err != nil {
		return driver.ActionResult{}, err
	}
	// T23b D1: the node a fill writes to must be an editable field, proven before any click, set_text, clear or
	// IME commit.
	if err := d.requireEditable(ctx, handle); err != nil {
		return driver.ActionResult{}, err
	}

	protected := a.Secret
	if !protected {
		pw, err := d.cfg.UIA2.Attribute(ctx, handle, "password")
		if err != nil {
			return driver.ActionResult{}, err
		}
		if pw == "true" {
			protected = true
		}
	}

	// T23b D3: an append is verified against the field's content before the edit. Protected fields are never
	// read (SPEC 13.2).
	var pre string
	if !a.Replace && !protected {
		if pre, err = d.readPre(ctx, handle); err != nil {
			return driver.ActionResult{}, err
		}
	}

	// UIA2's set_text replaces the field's content even with replace:false (live on API 37, T23b), so an append
	// through set_text writes pre + text as a replacement. A protected field is never read, so its append can
	// only go through the IME, which inserts at the cursor.
	if !a.Replace && protected && mode != "ime" {
		if mode == "auto" && d.cfg.IME != nil {
			mode = "ime"
		} else {
			return driver.ActionResult{}, errcode.New(errcode.UnsupportedCapability,
				"set_text cannot append to a protected field (set_text replaces the content and a protected field is never read); use inputMode ime").WithOutcome(errcode.NotStarted)
		}
	}

	if mode == "ime" {
		return d.execFillIME(ctx, handle, a, protected, pre)
	}

	dispatchedAt := time.Now().UTC()
	// Flutter accepts setText only on the focused text field (its semantics node offers the action only with
	// focus) and ignores it otherwise, while its accessibility bridge still reports the requested text at once, so
	// neither the read-back nor a later text check can tell (gap audit L1/L5: plain fields typed nothing and
	// passed). Every focusable target that is not focused is therefore focused first, with the focus proven, before
	// set_text is sent; when focus cannot be proven nothing is written and the fill fails. A target that cannot
	// take focus (e.g. a native field that opens a picker) keeps the plain set_text.
	focusStep, focusCoords, err := d.focusForSetText(ctx, handle, inner)
	if err != nil {
		return fillResult(firstWriteOutcome(err), "", "set_text", focusCoords, dispatchedAt), err
	}
	if !a.Replace && !protected && focusStep {
		// The app can change the field's content while it takes focus (PR #20 review), so after a focus step the
		// append base is read again: set_text writes pre + text as a replacement. The field was already clicked,
		// so a failed read is a failed fill, not one that never started.
		// It must settle first (4b): a page can report late what it wrote on focus.
		if pre, err = d.readSettled(ctx, handle); err != nil {
			err = errcode.Wrap(errcode.InputVerificationUnavailable, "the field's content could not be read again after the focus step (the field was clicked); nothing was typed", err).WithOutcome(errcode.Failed)
			return fillResult(driver.OutcomeFailed, "", "set_text", focusCoords, dispatchedAt), err
		}
		// A Flutter field without focus ignores set_text and still reports the text.
		if err := d.requireStillFocused(ctx, handle, "nothing was typed"); err != nil {
			return fillResult(actionOutcomeFromErr(err), "", "set_text", focusCoords, dispatchedAt), err
		}
	}

	setText := a.Text
	if !a.Replace {
		setText = pre + a.Text
	}
	if err := d.cfg.UIA2.SetText(ctx, handle, setText, true); err != nil {
		return fillResult(firstWriteOutcome(err), "", "set_text", focusCoords, dispatchedAt), err
	}

	if protected {
		return fillResult(driver.OutcomeConfirmed, driver.VerificationUnavailable, "set_text", focusCoords, dispatchedAt), nil
	}

	want := setText
	got, readErr := d.readBack(ctx, handle, func(s string) bool { return s == want })
	if readErr == nil && got == want {
		return fillResult(driver.OutcomeConfirmed, driver.VerificationVerified, "set_text", focusCoords, dispatchedAt), nil
	}

	if mode == "set_text" || d.cfg.IME == nil {
		return verifyFailed(readErr, "set_text", focusCoords, dispatchedAt, "entered text did not match after set_text")
	}

	if !a.Replace {
		return d.appendFallbackIME(ctx, handle, a, pre, got, readErr, focusCoords, dispatchedAt)
	}
	// Only an observed mismatch enters the replace fallback: when the field could not be read back, set_text may
	// have taken effect, so nothing more is written and the outcome stays unknown (T103, REVIEW-p2-mcp-fix3-gpt 1).
	if readErr != nil {
		return verifyFailed(readErr, "set_text", focusCoords, dispatchedAt, "entered text could not be verified after set_text; no IME fallback, nothing cleared")
	}

	// Focus, then Ready, then clear: some devices start a keyboard only for a focused text field, and without a keyboard
	// that answers there is no fallback, so the field is not cleared for one.
	usedCoords, err := d.focusEditor(ctx, handle, false)
	usedCoords = usedCoords || focusCoords
	if err != nil {
		return fillResult(actionOutcomeFromErr(err), "", "ime", usedCoords, dispatchedAt), err
	}
	readyErr := d.cfg.IME.Ready(ctx)
	// Ready can take seconds: when the text arrived meanwhile, nothing is cleared.
	d.refreshCache(ctx, fillReadBackWait)
	now, err := d.cfg.UIA2.Text(ctx, handle)
	if err == nil && now == want {
		return fillResult(driver.OutcomeConfirmed, driver.VerificationVerified, "set_text", usedCoords, dispatchedAt), nil
	}
	if readyErr != nil {
		return noKeyboard(readyErr, usedCoords, dispatchedAt)
	}
	if err != nil {
		return verifyFailed(err, "set_text", usedCoords, dispatchedAt, "entered text could not be verified after set_text; no IME fallback, nothing cleared")
	}

	// auto fallback to IME for a replace: clear and verify empty first; never append on top.
	if err := d.cfg.UIA2.Clear(ctx, handle); err != nil {
		return fillResult(actionOutcomeFromErr(err), "", "set_text", usedCoords, dispatchedAt), err
	}
	cleared, clearReadErr := d.readBack(ctx, handle, func(s string) bool { return s == "" })
	if clearReadErr != nil || cleared != "" {
		return verifyFailed(clearReadErr, "set_text", usedCoords, dispatchedAt, "field could not be verified empty before IME fallback")
	}

	// The app can move focus while Ready waits or when the field is cleared.
	tapped, err := d.focusEditor(ctx, handle, false)
	usedCoords = usedCoords || tapped
	if err == nil {
		usedCoords, err = d.commitIME(ctx, handle, a.Text, false, usedCoords, nil)
	}
	if err != nil {
		return fillResult(actionOutcomeFromErr(err), "", "ime", usedCoords, dispatchedAt), err
	}

	got2, readErr2 := d.readBack(ctx, handle, func(s string) bool { return s == a.Text })
	if readErr2 == nil && got2 == a.Text {
		return fillResult(driver.OutcomeConfirmed, driver.VerificationVerified, "ime", usedCoords, dispatchedAt), nil
	}
	return verifyFailed(readErr2, "ime", usedCoords, dispatchedAt, "entered text did not match after IME fallback")
}

// appendFallbackIME is the auto fallback of an append (replace:false) whose set_text did not verify (T23b D4). It
// never clears: the IME inserts only when set_text changed nothing (the field still reads exactly pre) and, with
// input focus proven on the target, the cursor is collapsed at the end of pre. When the text shows after the wait for
// the keyboard, the result is a verified set_text. Every other case is a mismatch or an error with no clear and no IME
// commit, so the field keeps whatever it holds.
// focusCoords reports a centre tap made before set_text.
func (d *Driver) appendFallbackIME(ctx context.Context, handle string, a driver.ResolvedAction, pre, got string, readErr error, focusCoords bool, dispatchedAt time.Time) (driver.ActionResult, error) {
	refuse := func(usedCoords bool, why string) (driver.ActionResult, error) {
		return fillResult(driver.OutcomeFailed, driver.VerificationMismatch, "set_text", usedCoords, dispatchedAt),
			errcode.New(errcode.InputVerificationUnavailable, why).WithOutcome(errcode.Failed)
	}
	if readErr != nil {
		return verifyFailed(readErr, "set_text", focusCoords, dispatchedAt, "entered text did not match after set_text; no IME fallback, nothing cleared")
	}
	if got != pre {
		return refuse(focusCoords, "entered text did not match after set_text, and the field no longer holds only its earlier content; no IME fallback, nothing cleared")
	}
	usedCoords, err := d.focusEditor(ctx, handle, false)
	usedCoords = usedCoords || focusCoords
	if err != nil {
		return fillResult(actionOutcomeFromErr(err), "", "ime", usedCoords, dispatchedAt), err
	}
	// Ready after the focus and before the cursor is read, as in execFillIME.
	readyErr := d.cfg.IME.Ready(ctx)
	// Ready can take seconds: the text may have arrived, and otherwise the field must still hold only pre.
	d.refreshCache(ctx, fillReadBackWait)
	now, err := d.readValue(ctx, handle)
	switch {
	case err == nil && now == pre+a.Text:
		return fillResult(driver.OutcomeConfirmed, driver.VerificationVerified, "set_text", usedCoords, dispatchedAt), nil
	case readyErr != nil:
		return noKeyboard(readyErr, usedCoords, dispatchedAt)
	case err != nil:
		return verifyFailed(err, "set_text", usedCoords, dispatchedAt, "entered text could not be verified after set_text; no IME fallback, nothing cleared")
	case now != pre:
		return refuse(usedCoords, "entered text did not match after set_text, and the field no longer holds only its earlier content; no IME fallback, nothing cleared")
	}
	n := len(utf16.Encode([]rune(pre)))
	if s, e, ok := d.selection(ctx, handle); !ok || s != n || e != n {
		return refuse(usedCoords, "entered text did not match after set_text, and the cursor is not proven at the end of the field; no IME fallback, nothing cleared")
	}
	cursorAtEnd := func() error {
		if s, e, ok := d.selection(ctx, handle); !ok || s != n || e != n {
			return errcode.New(errcode.InputVerificationUnavailable, "the cursor left the end of the field after the focus tap; no IME fallback, nothing cleared").WithOutcome(errcode.Failed)
		}
		return nil
	}
	usedCoords, err = d.commitIME(ctx, handle, a.Text, false, usedCoords, cursorAtEnd)
	if err != nil {
		if errcode.CodeOf(err) == errcode.InputVerificationUnavailable {
			return fillResult(driver.OutcomeFailed, driver.VerificationMismatch, "ime", usedCoords, dispatchedAt), err
		}
		return fillResult(actionOutcomeFromErr(err), "", "ime", usedCoords, dispatchedAt), err
	}
	want := pre + a.Text
	got2, readErr2 := d.readBack(ctx, handle, func(s string) bool { return s == want })
	if readErr2 == nil && got2 == want {
		return fillResult(driver.OutcomeConfirmed, driver.VerificationVerified, "ime", usedCoords, dispatchedAt), nil
	}
	return verifyFailed(readErr2, "ime", usedCoords, dispatchedAt, "entered text did not match after IME fallback")
}

func (d *Driver) execFillIME(ctx context.Context, handle string, a driver.ResolvedAction, protected bool, pre string) (driver.ActionResult, error) {
	dispatchedAt := time.Now().UTC()
	usedCoords, err := d.focusEditor(ctx, handle, false)
	if err != nil {
		return fillResult(firstWriteOutcome(err), "", "ime", usedCoords, dispatchedAt), err
	}
	// Focus, then Ready, then the cursor: some devices start a keyboard only for a focused text field, and the app can move
	// the cursor while Ready waits. commitIME reads the focus again before it sends.
	if err := d.cfg.IME.Ready(ctx); err != nil {
		return fillResult(firstWriteOutcome(err), "", "ime", usedCoords, dispatchedAt), err
	}
	var match func(string) bool
	if !protected {
		match = d.expectedIME(ctx, handle, a, pre)
	}
	rederive := func() error {
		if !protected && !a.Replace {
			// commitText inserts at the cursor the tap left, so the expected splice is read again.
			match = d.expectedIME(ctx, handle, a, pre)
		}
		return nil
	}
	usedCoords, err = d.commitIME(ctx, handle, a.Text, a.Replace, usedCoords, rederive)
	if err != nil {
		// No text write precedes this commit and commitIME errors only when nothing was committed or the send was
		// uncertain, so an error proving nothing was sent leaves the action not_started (T103,
		// REVIEW-p2-mcp-fix3-gpt 2).
		return fillResult(firstWriteOutcome(err), "", "ime", usedCoords, dispatchedAt), err
	}
	if protected {
		return fillResult(driver.OutcomeConfirmed, driver.VerificationUnavailable, "ime", usedCoords, dispatchedAt), nil
	}
	got, readErr := d.readBack(ctx, handle, match)
	if readErr == nil && match(got) {
		return fillResult(driver.OutcomeConfirmed, driver.VerificationVerified, "ime", usedCoords, dispatchedAt), nil
	}
	return verifyFailed(readErr, "ime", usedCoords, dispatchedAt, "entered text did not match after IME commit")
}

// noKeyboard is the result of an auto fill whose set_text did not match and whose fallback keyboard is not ready: a refusal
// keeps its code, anything else is the set_text mismatch with its cause. Nothing was cleared.
func noKeyboard(err error, usedCoords bool, at time.Time) (driver.ActionResult, error) {
	if errcode.CodeOf(err) == errcode.PolicyDenied {
		return fillResult(actionOutcomeFromErr(err), "", "ime", usedCoords, at), err
	}
	return fillResult(driver.OutcomeFailed, driver.VerificationMismatch, "set_text", usedCoords, at),
		errcode.Wrap(errcode.InputVerificationUnavailable, "entered text did not match after set_text, and the keyboard does not answer; no IME fallback, nothing cleared", err).WithOutcome(errcode.Failed)
}

// verifyFailed is the result of a fill whose read-back did not show the wanted text: an observed mismatch is a
// known failure; a field that could not be read after a write leaves the outcome unknown (SPEC §12.3).
func verifyFailed(readErr error, mode string, usedCoords bool, at time.Time, msg string) (driver.ActionResult, error) {
	if readErr != nil {
		return fillResult(driver.OutcomeUnknown, driver.VerificationUnavailable, mode, usedCoords, at),
			errcode.Wrap(errcode.InputVerificationUnavailable, msg+" (the field could not be read back)", readErr).WithOutcome(errcode.Unknown)
	}
	return fillResult(driver.OutcomeFailed, driver.VerificationMismatch, mode, usedCoords, at),
		errcode.New(errcode.InputVerificationUnavailable, msg).WithOutcome(errcode.Failed)
}

// expectedIME returns the read-back test of an IME fill (T23b D3). A replace must read exactly the text. An append
// (commitText inserts at the selection) must read pre with the selection replaced by the text when the field
// reports a selection valid for pre (read after focus is proven, before the commit), and otherwise pre with the
// text inserted once at some position.
func (d *Driver) expectedIME(ctx context.Context, handle string, a driver.ResolvedAction, pre string) func(string) bool {
	if a.Replace {
		return func(s string) bool { return s == a.Text }
	}
	if s, e, ok := d.selection(ctx, handle); ok {
		if want, ok := spliceUTF16(pre, s, e, a.Text); ok {
			return func(got string) bool { return got == want }
		}
	}
	return func(got string) bool { return insertedOnce(pre, a.Text, got) }
}

func fillResult(outcome, verification, mode string, usedCoords bool, dispatchedAt time.Time) driver.ActionResult {
	return driver.ActionResult{
		Outcome:         outcome,
		Verification:    verification,
		InputMode:       mode,
		UsedCoordinates: usedCoords,
		DispatchedAt:    dispatchedAt,
		Duration:        time.Since(dispatchedAt),
	}
}

// requireEditable refuses a fill whose target node is not an editable field: its UIA2 class must end in EditText
// or AutoCompleteTextView (what UIA2 reports for native, Flutter and WebView inputs). An unreadable class is the
// same refusal (T23b D1).
func (d *Driver) requireEditable(ctx context.Context, handle string) error {
	cls, err := d.cfg.UIA2.Attribute(ctx, handle, "class")
	if err != nil {
		return errcode.Wrap(errcode.PreconditionFailed, "fill target class could not be read; nothing was changed", err).WithOutcome(errcode.NotStarted)
	}
	if !strings.HasSuffix(cls, "EditText") && !strings.HasSuffix(cls, "AutoCompleteTextView") {
		return errcode.New(errcode.PreconditionFailed, fmt.Sprintf("fill target is not an editable field (class %q); nothing was changed", cls)).WithOutcome(errcode.NotStarted)
	}
	return nil
}

// readPre reads a non-protected field's content before an append. A field showing its hint is empty. The
// showing-hint attribute decides when the server reports it; the UIA2 server on API 37 lists it but refuses to
// read it (live, T23b), and Android then reports an empty field's hint as its text, so a field whose text equals
// its non-empty hint attribute counts as showing the hint. An unreadable field refuses the fill before anything
// is changed.
func (d *Driver) readPre(ctx context.Context, handle string) (string, error) {
	v, err := d.readValue(ctx, handle)
	if err != nil {
		return "", errcode.Wrap(errcode.InputVerificationUnavailable, "the field's content could not be read before the append; nothing was changed", err).WithOutcome(errcode.NotStarted)
	}
	return v, nil
}

// readValue reads a non-protected field's content with a shown hint counted as empty (the rule readPre's comment
// describes). It returns the raw read error; callers wrap it.
func (d *Driver) readValue(ctx context.Context, handle string) (string, error) {
	showing, showErr := d.cfg.UIA2.Attribute(ctx, handle, "showing-hint")
	if showErr == nil && showing == "true" {
		return "", nil
	}
	text, err := d.cfg.UIA2.Text(ctx, handle)
	if err != nil {
		return "", err
	}
	if showErr != nil && text != "" {
		hint, err := d.cfg.UIA2.Attribute(ctx, handle, "hint")
		if err != nil {
			return "", err
		}
		if hint == text {
			return "", nil
		}
	}
	return text, nil
}

// readSettled reads the field's content (readValue) after a focus step until it has read the same for fillSettleWait and
// returns the last read. No read starts later than fillReadBackWait after the first, except the one that follows a slow read.
// The time counts from the end of one read to the start of a later one: the hint read inside readValue comes after the text
// and can take seconds. Each read is preceded by a cache refresh (B2: a click does not refresh UIA2's cache). It only reads.
// A read error ends it: nothing has been typed yet.
func (d *Driver) readSettled(ctx context.Context, handle string) (string, error) {
	deadline := settleNow().Add(fillReadBackWait)
	var last string
	var since time.Time
	for {
		// The read after the bound is refreshed too; a quarter of the bound is enough for a device hub's round trip.
		d.refreshCache(ctx, max(deadline.Sub(settleNow()), fillReadBackWait/4))
		start := settleNow()
		v, err := d.readValue(ctx, handle)
		if err != nil {
			return "", err
		}
		if since.IsZero() || v != last {
			last, since = v, settleNow()
		}
		if start.Sub(since) >= fillSettleWait || !start.Before(deadline) {
			return last, nil
		}
		if err := imeSleep(ctx, fillPollInterval); err != nil {
			return "", err
		}
	}
}

// requireStillFocused reads the field's focus again after readSettled: the app had time to move it (PR #38). nothing says what was not done.
func (d *Driver) requireStillFocused(ctx context.Context, handle, nothing string) error {
	focused, err := d.cfg.UIA2.Attribute(ctx, handle, "focused")
	if err != nil {
		return err
	}
	if focused != "true" {
		return errcode.New(errcode.PreconditionFailed, "the field lost input focus while its content settled; "+nothing).WithOutcome(errcode.Failed)
	}
	return nil
}

// selection reads the field's selection-start and selection-end (UTF-16 indices). ok is false when either is
// unreadable or not a number.
func (d *Driver) selection(ctx context.Context, handle string) (start, end int, ok bool) {
	read := func(name string) (int, bool) {
		v, err := d.cfg.UIA2.Attribute(ctx, handle, name)
		if err != nil {
			return 0, false
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		return n, err == nil
	}
	start, ok1 := read("selection-start")
	end, ok2 := read("selection-end")
	return start, end, ok1 && ok2
}

// spliceUTF16 returns pre with its UTF-16 range [start,end) replaced by text. ok is false when the range is not
// valid for pre (out of bounds, reversed, or splitting a surrogate pair).
func spliceUTF16(pre string, start, end int, text string) (string, bool) {
	u := utf16.Encode([]rune(pre))
	if start < 0 || end < start || end > len(u) {
		return "", false
	}
	for _, i := range []int{start, end} {
		if i > 0 && i < len(u) && u[i] >= 0xDC00 && u[i] <= 0xDFFF {
			return "", false
		}
	}
	return string(utf16.Decode(u[:start])) + text + string(utf16.Decode(u[end:])), true
}

// insertedOnce reports whether got is pre with text inserted once at some character boundary (pre kept whole).
func insertedOnce(pre, text, got string) bool {
	if len(got) != len(pre)+len(text) {
		return false
	}
	for i := 0; i <= len(pre); i++ {
		if i < len(pre) && !utf8.RuneStart(pre[i]) {
			continue
		}
		if got[:i] == pre[:i] && got[i:i+len(text)] == text && got[i+len(text):] == pre[i:] {
			return true
		}
	}
	return false
}

// Bounds of the fill read-back and IME focus waits. Variables so unit tests can shorten them.
var (
	// fillReadBackWait bounds how long a fill re-reads the field until it shows the expected text. A WebView's
	// accessibility node reports a set_text, clear or IME edit some 100-200 ms after the edit is applied
	// (measured on emulator-5580, T28c), so a single immediate read misses edits that did apply.
	fillReadBackWait = 2 * time.Second
	// fillSettleWait is how long a field must read the same after a focus step before its content is the base of an
	// append or an erase_text. UIA2's own wait after a click ends about 500 ms after the last accessibility event,
	// and a page whose main thread is busy sends none, so what it wrote on focus can show later (4b: a Galaxy S21
	// and an emulator). No read starts later than fillReadBackWait,
	// except one more after a slow read.
	fillSettleWait = time.Second
	// settleNow is readSettled's clock; tests replace it.
	settleNow = time.Now
	// imeFocusWait bounds each wait for the fill target to report input focus, and commitIME's retries while the
	// IME still has no editor.
	imeFocusWait = 2 * time.Second
	// fillPollInterval is the pause between reads in both waits.
	fillPollInterval = 100 * time.Millisecond
)

// refreshCache makes the next read of a field see its current text (B2: UIA2 answers a UiSelector handle's reads from a cache the app may
// never invalidate). Best effort: an error is ignored, and the read that follows decides as before. The find can wait on the device for
// the screen to go idle, so it gets at most limit (PR #35: the read-back keeps its own time); the read that follows keeps ctx.
func (d *Driver) refreshCache(ctx context.Context, limit time.Duration) {
	if limit <= 0 {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	_ = d.cfg.UIA2.RefreshCache(rctx)
}

// readBack reads the field's text until match accepts it or fillReadBackWait has passed, and returns the last
// read. It only reads: it never edits the field, so it is safe to repeat. Reads after the first are preceded by a
// cache refresh (B2).
func (d *Driver) readBack(ctx context.Context, handle string, match func(string) bool) (string, error) {
	return d.readBackWith(ctx, func() (string, error) { return d.cfg.UIA2.Text(ctx, handle) }, match)
}

// readBackWith is readBack over any read function.
func (d *Driver) readBackWith(ctx context.Context, read func() (string, error), match func(string) bool) (string, error) {
	deadline := time.Now().Add(fillReadBackWait)
	var last string
	var lastErr error
	haveRead := false
	first := true
	for {
		if !first {
			d.refreshCache(ctx, time.Until(deadline))
		}
		first = false
		got, err := read()
		if err == nil {
			if match(got) {
				return got, nil
			}
			last, lastErr, haveRead = got, nil, true
		} else if !haveRead || ctx.Err() == nil {
			// A read cut short by the caller's context keeps the last good read; any other error replaces it.
			last, lastErr, haveRead = got, err, false
		}
		if !time.Now().Before(deadline) || ctx.Err() != nil {
			return last, lastErr
		}
		if serr := imeSleep(ctx, fillPollInterval); serr != nil {
			return last, lastErr
		}
	}
}

// focusEditor proves, before any IME commit, that the fill target holds input focus (T23b D2): the IME commits
// to whatever editor is focused in the focused window, and Execute has already proven the target's window is
// that window. A focused target is left alone. Otherwise the target is clicked and its focused attribute polled
// (bounded by imeFocusWait); an accessibility click on a WebView's virtual node does not give the page input
// focus, so while it is still not focused the centre of its current rect is tapped once and focus polled again.
// When focus cannot be proven it returns PRECONDITION_FAILED and nothing is committed. usedCoords reports the tap.
//
// guardKeyboard (the set_text path) refuses the centre tap when the visible on-screen keyboard takes touches at that
// point: the tap would reach the keyboard, not the field (PR #20 review); the error wraps errTapUnderKeyboard.
func (d *Driver) focusEditor(ctx context.Context, handle string, guardKeyboard bool) (usedCoords bool, err error) {
	focused, err := d.cfg.UIA2.Attribute(ctx, handle, "focused")
	if err != nil {
		return false, err
	}
	if focused == "true" {
		return false, nil
	}
	if err := d.cfg.UIA2.Click(ctx, handle); err != nil {
		return false, err
	}
	if ok, err := d.waitFocused(ctx, handle); err != nil || ok {
		return false, err
	}
	tapped, err := d.tapCentre(ctx, handle, guardKeyboard)
	if err != nil {
		return tapped, err
	}
	if tapped {
		if ok, err := d.waitFocused(ctx, handle); err != nil || ok {
			return true, err
		}
	}
	return tapped, errNotProvenEditor()
}

// focusForSetText proves, before set_text, that a focusable fill target holds input focus (gap audit L1/L5): a
// focused target is left alone; a target whose focusable attribute is not "true" is left alone, except the
// clickable EditText found below a Flutter identifier wrapper (inner), which is always a Flutter field; any other
// target goes through focusEditor (click, then one centre tap, focus polled after each). When focus cannot be
// proven it returns PRECONDITION_FAILED and set_text must not be sent. focusStep reports that focusEditor ran (the
// field may have been clicked), usedCoords the tap.
func (d *Driver) focusForSetText(ctx context.Context, handle string, inner bool) (focusStep, usedCoords bool, err error) {
	focused, err := d.cfg.UIA2.Attribute(ctx, handle, "focused")
	if err != nil {
		return false, false, err
	}
	if focused == "true" {
		return false, false, nil
	}
	if !inner {
		focusable, err := d.cfg.UIA2.Attribute(ctx, handle, "focusable")
		if err != nil {
			return false, false, err
		}
		if focusable != "true" {
			return false, false, nil
		}
	}
	usedCoords, err = d.focusEditor(ctx, handle, true)
	if errcode.CodeOf(err) == errcode.PreconditionFailed && !errors.Is(err, errTapUnderKeyboard) {
		msg := "the fill target could not be focused, so set_text was not sent (a Flutter field ignores set_text while it is not focused); nothing was typed"
		if !usedCoords {
			// focusEditor taps the centre unless the rect is empty.
			msg += "; its rect is empty, so it was not tapped (the field may be off-screen: scroll it into view)"
		}
		return true, usedCoords, errcode.New(errcode.PreconditionFailed, msg).WithOutcome(errcode.Failed)
	}
	return true, usedCoords, err
}

// errTapUnderKeyboard marks a centre tap refused because the on-screen keyboard covers the point.
var errTapUnderKeyboard = errors.New("the on-screen keyboard covers the field's centre")

func errNotProvenEditor() error {
	return errcode.New(errcode.PreconditionFailed, "the IME editor could not be proven to be the fill target; nothing was committed").WithOutcome(errcode.Failed)
}

// waitFocused polls the target's focused attribute until it reads "true" or imeFocusWait has passed.
func (d *Driver) waitFocused(ctx context.Context, handle string) (bool, error) {
	deadline := time.Now().Add(imeFocusWait)
	for {
		focused, err := d.cfg.UIA2.Attribute(ctx, handle, "focused")
		if err != nil {
			return false, err
		}
		if focused == "true" {
			return true, nil
		}
		if !time.Now().Before(deadline) {
			return false, nil
		}
		if err := imeSleep(ctx, fillPollInterval); err != nil {
			return false, err
		}
	}
}

// tapCentre taps the centre of the target's current rect. tapped is false when the rect is empty (no tap).
func (d *Driver) tapCentre(ctx context.Context, handle string, guardKeyboard bool) (tapped bool, err error) {
	rect, err := d.cfg.UIA2.Rect(ctx, handle)
	if err != nil {
		return false, err
	}
	if rect.Width <= 0 || rect.Height <= 0 {
		return false, nil
	}
	pt := [2]int{rect.X + rect.Width/2, rect.Y + rect.Height/2}
	if guardKeyboard {
		if kerr := d.requireKeyboardClear(ctx, "fill", pt); kerr != nil {
			return false, errcode.Wrap(errcode.PreconditionFailed,
				"the fill target did not take focus from a click and its centre is under the on-screen keyboard, so it was not tapped and set_text was not sent; nothing was typed (hide the keyboard first, e.g. hide_keyboard, or scroll the field into view)",
				errTapUnderKeyboard).WithOutcome(errcode.Failed)
		}
	}
	if err := d.cfg.UIA2.Actions(ctx, w3cTapAction(pt[0], pt[1])); err != nil {
		return true, err
	}
	return true, nil
}

// commitIME commits text through the IME to the target, which focusEditor has proven focused. Before every
// attempt it re-reads the target's focused attribute and stops with PRECONDITION_FAILED (nothing more committed)
// when the target lost focus. Only the IME's "no editor" answer (nothing was committed) is retried, with a fresh
// request ID each time, until imeFocusWait has passed; when focus was proven without a tap, the first "no editor"
// also taps the centre of the target once (the accessibility node of a WebView input can report focus while the
// page has no input connection) and waits for focus again. Every other IME answer, including an uncertain
// outcome, is returned as is and never re-sent. usedCoords reports whether a tap was made in focusEditor or here.
// afterTap (may be nil) runs after that tap, before the next commit; its error stops the fill with nothing committed.
func (d *Driver) commitIME(ctx context.Context, handle, text string, replace, usedCoords bool, afterTap func() error) (bool, error) {
	deadline := time.Now().Add(imeFocusWait)
	for {
		focused, err := d.cfg.UIA2.Attribute(ctx, handle, "focused")
		if err != nil {
			return usedCoords, err
		}
		if focused != "true" {
			// Nothing is sent to the IME on this path, so the refusal itself is not_started; a caller that already
			// wrote text maps it to failed (actionOutcomeFromErr), explicit IME keeps it not_started (T104).
			return usedCoords, errcode.New(errcode.PreconditionFailed, "the fill target lost input focus before the IME commit; nothing more was committed").WithOutcome(errcode.NotStarted)
		}
		err = d.commitOnce(ctx, text, replace)
		if errcode.CodeOf(err) != errcode.PreconditionFailed {
			return usedCoords, err
		}
		if !usedCoords {
			tapped, terr := d.tapCentre(ctx, handle, false)
			if terr != nil {
				return tapped, terr
			}
			if tapped {
				usedCoords = true
				ok, werr := d.waitFocused(ctx, handle)
				if werr != nil {
					return true, werr
				}
				if !ok {
					return true, errNotProvenEditor()
				}
				if afterTap != nil {
					// The tap may have moved the cursor: the caller re-checks or re-derives what it relied on.
					if aerr := afterTap(); aerr != nil {
						return true, aerr
					}
				}
				continue
			}
		}
		if !time.Now().Before(deadline) {
			return usedCoords, err
		}
		if serr := imeSleep(ctx, fillPollInterval); serr != nil {
			return usedCoords, err
		}
	}
}
func (d *Driver) commitOnce(ctx context.Context, text string, replace bool) error {
	reqID, err := newRequestID()
	if err != nil {
		return err
	}
	_, err = d.cfg.IME.Commit(ctx, reqID, text, replace)
	return err
}

// editableTarget returns the node a fill must write to. Flutter exposes `Semantics(identifier: ..., textField:
// true, container: true)` as a non-clickable EditText that carries the resource-id and wraps the real, clickable
// EditText of the TextField (same bounds, no resource-id). Text set on the wrapper never reaches the TextField.
// When the resolved node is not clickable and the locator has a resource-id, the one clickable EditText below it
// with the action's bounds is used instead (inner=true); in every other case the resolved handle is returned
// unchanged.
func (d *Driver) editableTarget(ctx context.Context, handle string, a driver.ResolvedAction) (string, bool, error) {
	if a.Locator.ResourceID == "" {
		return handle, false, nil
	}
	clickable, err := d.cfg.UIA2.Attribute(ctx, handle, "clickable")
	if err != nil {
		return "", false, err
	}
	if clickable == "true" {
		return handle, false, nil
	}
	sel, ok := uiSelector(a.Locator)
	if !ok {
		return handle, false, nil
	}
	sel += `.childSelector(new UiSelector().className("android.widget.EditText").clickable(true))`
	ids, err := d.cfg.UIA2.FindElements(ctx, "-android uiautomator", sel)
	if err != nil {
		return "", false, err
	}
	if len(ids) != 1 || ids[0] == handle {
		return handle, false, nil
	}
	rect, err := d.cfg.UIA2.Rect(ctx, ids[0])
	if err != nil {
		return "", false, err
	}
	if rectToBounds(rect) != a.Bounds {
		return handle, false, nil
	}
	return ids[0], true, nil
}

// maxHandleCandidates bounds how many locator matches resolveHandle compares by Rect.
const maxHandleCandidates = 16

// resolveHandle returns a.Handle if non-empty, or looks up the single native handle that matches a.Locator
// and whose Rect equals a.Bounds. Several locator matches are allowed (e.g. a Flutter screen with several
// EditText nodes and no resource-id); exactly one of them must have a.Bounds. Returns ok=false (with nil
// error) when no unique matching handle is found or when more than maxHandleCandidates nodes match.
func (d *Driver) resolveHandle(ctx context.Context, a driver.ResolvedAction) (string, Rect, bool, error) {
	if a.Handle != "" {
		return a.Handle, Rect{}, true, nil
	}
	sel, ok := uiSelector(a.Locator)
	if !ok {
		return "", Rect{}, false, nil
	}
	ids, err := d.cfg.UIA2.FindElements(ctx, "-android uiautomator", sel)
	if err != nil {
		return "", Rect{}, false, err
	}
	if len(ids) == 0 || len(ids) > maxHandleCandidates {
		return "", Rect{}, false, nil
	}
	found := ""
	var foundRect Rect
	for _, id := range ids {
		rect, err := d.cfg.UIA2.Rect(ctx, id)
		if err != nil {
			return "", Rect{}, false, err
		}
		if rectToBounds(rect) != a.Bounds {
			continue
		}
		if found != "" {
			return "", Rect{}, false, nil
		}
		found, foundRect = id, rect
	}
	if found == "" {
		return "", Rect{}, false, nil
	}
	return found, foundRect, true, nil
}

func rectToBounds(r Rect) driver.Bounds {
	return driver.Bounds{r.X, r.Y, r.X + r.Width, r.Y + r.Height}
}

var javaStringEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// uiSelector builds an Android UiSelector expression from the non-empty ResourceID and Class of l, in that
// order; resolveHandle then picks the one match whose Rect equals the action's bounds.
// l.AccessibilityID is not used: on Android the distiller derives it from the resource-id (the entry name
// after ":id/"), so it is already covered by ResourceID and never equals content-desc.
// l.Text is not used: UIA2 re-locates a cached element by its selector, so a fill that changes the text
// would turn its own handle stale, and the text may be user content that must not reach the server's logs.
// Returns ("", false) when ResourceID and Class are both empty.
func uiSelector(l driver.Locator) (string, bool) {
	var b strings.Builder
	b.WriteString("new UiSelector()")
	any := false
	if l.ResourceID != "" {
		b.WriteString(`.resourceId("`)
		b.WriteString(javaStringEscaper.Replace(l.ResourceID))
		b.WriteString(`")`)
		any = true
	}
	if l.Class != "" {
		b.WriteString(`.className("`)
		b.WriteString(javaStringEscaper.Replace(l.Class))
		b.WriteString(`")`)
		any = true
	}
	if !any {
		return "", false
	}
	return b.String(), true
}

func newRequestID() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", errcode.Wrap(errcode.DriverError, "generate IME request ID", err)
	}
	return "fahis-" + hex.EncodeToString(raw[:]), nil
}

func w3cTouchPointer(steps []map[string]any) []map[string]any {
	return []map[string]any{
		{
			"type": "pointer",
			"id":   "finger1",
			"parameters": map[string]any{
				"pointerType": "touch",
			},
			"actions": steps,
		},
	}
}

func w3cTapAction(x, y int) []map[string]any {
	return w3cTouchPointer([]map[string]any{
		{"type": "pointerMove", "duration": 0, "origin": "viewport", "x": x, "y": y},
		{"type": "pointerDown", "button": 0},
		{"type": "pause", "duration": 50},
		{"type": "pointerUp", "button": 0},
	})
}

func w3cLongPressAction(x, y, durationMs int) []map[string]any {
	return w3cTouchPointer([]map[string]any{
		{"type": "pointerMove", "duration": 0, "origin": "viewport", "x": x, "y": y},
		{"type": "pointerDown", "button": 0},
		{"type": "pause", "duration": durationMs},
		{"type": "pointerUp", "button": 0},
	})
}

func w3cSwipeAction(from, to [2]int, durationMs int) []map[string]any {
	return w3cTouchPointer([]map[string]any{
		{"type": "pointerMove", "duration": 0, "origin": "viewport", "x": from[0], "y": from[1]},
		{"type": "pointerDown", "button": 0},
		{"type": "pointerMove", "duration": durationMs, "origin": "viewport", "x": to[0], "y": to[1]},
		{"type": "pointerUp", "button": 0},
	})
}

// classifyADBDispatchErr maps an error from an adb mutation. Once the adb process may have started (cancellation,
// deadline, transport failure, killed process) the device may have applied the command, so the outcome is unknown.
// Only a provable never-started error (ErrNotStarted, or arguments rejected before any exec) stays not_started.
func classifyADBDispatchErr(_ context.Context, err error) error {
	if errors.Is(err, ErrNotStarted) || errcode.CodeOf(err) == errcode.InvalidInput {
		return err
	}
	return errcode.Wrap(errcode.UncertainOutcome, "adb mutating command may have run before it failed", err).WithOutcome(errcode.Unknown)
}

// firstWriteOutcome is the result outcome of an Execute that failed at or before its first mutation: an error
// proving nothing was sent (outcome not_started) gives no outcome, so the action stays not_started; otherwise
// actionOutcomeFromErr.
func firstWriteOutcome(err error) string {
	if e, ok := errcode.As(err); ok && e.Outcome == errcode.NotStarted && e.Code != errcode.UncertainOutcome {
		return ""
	}
	return actionOutcomeFromErr(err)
}

func actionOutcomeFromErr(err error) string {
	if e, ok := errcode.As(err); ok {
		if e.Outcome == errcode.Unknown || e.Code == errcode.UncertainOutcome {
			return driver.OutcomeUnknown
		}
	}
	return driver.OutcomeFailed
}

// Screenshot captures a PNG via "adb exec-out screencap -p", falling back to UIA2 Screenshot on failure.
func (d *Driver) Screenshot(ctx context.Context) (driver.Image, error) {
	var adbErr error
	if d.cfg.ADB != nil {
		pngBytes, err := d.cfg.ADB.ExecOut(ctx, d.cfg.Serial, "screencap", "-p")
		if err == nil {
			cfg, _, decErr := image.DecodeConfig(bytes.NewReader(pngBytes))
			if decErr == nil {
				return driver.Image{PNG: pngBytes, Width: cfg.Width, Height: cfg.Height}, nil
			}
			adbErr = errcode.Wrap(errcode.DriverError, "decode screencap PNG", decErr)
		} else {
			adbErr = err
		}
	}

	if d.cfg.UIA2 == nil {
		if adbErr != nil {
			return driver.Image{}, adbErr
		}
		return driver.Image{}, errcode.New(errcode.DriverError, "neither ADB nor UIA2 is configured for screenshots")
	}

	pngBytes, err := d.cfg.UIA2.Screenshot(ctx)
	if err != nil {
		return driver.Image{}, err
	}
	cfg, _, decErr := image.DecodeConfig(bytes.NewReader(pngBytes))
	if decErr != nil {
		return driver.Image{}, errcode.Wrap(errcode.DriverError, "decode UIA2 screenshot PNG", decErr)
	}
	return driver.Image{PNG: pngBytes, Width: cfg.Width, Height: cfg.Height}, nil
}

// Close tears down UIA2, closes and restores the IME, and removes all owned adb forwards.
// All steps are attempted and their errors are joined.
func (d *Driver) Close(ctx context.Context) error {
	var errs []error
	if d.cfg.StopUIA2 != nil {
		if err := d.cfg.StopUIA2(ctx); err != nil {
			errs = append(errs, err)
		}
	} else if d.cfg.UIA2 != nil && d.cfg.UIA2.SessionID != "" {
		if err := d.cfg.UIA2.DeleteSession(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if d.cfg.IME != nil {
		if err := d.cfg.IME.Restore(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if d.cfg.ADB != nil {
		if err := d.cfg.ADB.RemoveOwnedForwards(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
