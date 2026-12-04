package android

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// Captured on emulator-5580 (AVD fahis-api-34, 2026-12-04): a tap on the focused parity field opened the spell-check
// suggestions popup, a focusable child window "PopupWindow:761eba4" of ParityActivity. The windows capture keeps the
// popup, the IME and the activity windows (other apps' windows dropped).
const (
	popupDemoPkg   = "dev.pinsay.fahis.demo.nativeapp"
	popupTitle     = "PopupWindow:761eba4"
	popupToken     = "d42e3dc"
	popupOwnerLine = "mOwnerUid=10387 showForAllUsers=false package=dev.pinsay.fahis.demo.nativeapp appop=NONE"
)

func readADBFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "android", "adb", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func popupWindows(t *testing.T) string {
	return readADBFixture(t, "dumpsys_window_windows_suggestions_api34.txt")
}

func popupDisplays(t *testing.T) string {
	return readADBFixture(t, "dumpsys_window_displays_suggestions_api34.txt")
}

// grepLines keeps the lines of s holding any of pats (grep -F -e …).
func grepLines(s string, pats ...string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		for _, p := range pats {
			if strings.Contains(l, p) {
				out = append(out, l)
				break
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

// popupWireServer answers the focus commands from the captures as the device shell would.
func popupWireServer(windows, displays string) *fakeADBServer {
	return &fakeADBServer{answer: func(cmd string) []byte {
		switch cmd {
		case "dumpsys window windows | grep -F mCurrentFocus=; true":
			return []byte(grepLines(windows, "mCurrentFocus="))
		case "dumpsys window displays | grep -F mCurrentFocus=; true":
			return []byte(grepLines(displays, "mCurrentFocus="))
		case "dumpsys window windows | grep -F -e 'Window #' -e mOwnerUid= -e mParentWindow=; true":
			return []byte(grepLines(windows, "Window #", "mOwnerUid=", "mParentWindow="))
		}
		return nil
	}}
}

func popupLegacyRunner(windows, displays string) *driverFakeRunner {
	return &driverFakeRunner{handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
		switch args[len(args)-1] {
		case "dumpsys window windows":
			return []byte(windows), nil, nil
		case "dumpsys window displays":
			return []byte(displays), nil, nil
		}
		return nil, nil, nil
	}}
}

func TestCurrentFocusChildWindowOfAppIsTheApp(t *testing.T) {
	windows, displays := popupWindows(t), popupDisplays(t)

	t.Run("wire", func(t *testing.T) {
		srv := popupWireServer(windows, displays)
		runner := &fakeRunner{}
		app, win, err := CurrentFocus(context.Background(), NewADB("adb", runner, WithWireDialer(srv.dial)), "S")
		if err != nil || app != popupDemoPkg || win != popupTitle {
			t.Fatalf("got %q %q %v, want %q %q", app, win, err, popupDemoPkg, popupTitle)
		}
		if len(runner.calls) != 0 {
			t.Fatalf("runner calls: %v", runner.calls)
		}
	})

	t.Run("legacy", func(t *testing.T) {
		app, win, err := CurrentFocus(context.Background(), NewADB("adb", popupLegacyRunner(windows, displays)), "S")
		if err != nil || app != popupDemoPkg || win != popupTitle {
			t.Fatalf("got %q %q %v, want %q %q", app, win, err, popupDemoPkg, popupTitle)
		}
	})

	t.Run("observe", func(t *testing.T) {
		srv := popupWireServer(windows, displays)
		d := newWireDriver(t, srv, &fakeRunner{})
		d.cfg.UIA2 = observeUIA2(t, string(readSyntheticFixture(t, "login_ar.xml")))
		obs, err := d.Observe(context.Background(), driver.ObserveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if obs.AppID != popupDemoPkg || obs.Window != popupTitle {
			t.Fatalf("observe app %q window %q, want %q %q", obs.AppID, obs.Window, popupDemoPkg, popupTitle)
		}
	})
}

// A focused window is never attributed to the app unless it is the app's own child window: each case breaks one
// link of that proof and must leave the focus a foreign app (its title), as before.
func TestCurrentFocusChildWindowNotProvenStaysForeign(t *testing.T) {
	windows, displays := popupWindows(t), popupDisplays(t)
	const parentRef = "Window{edd26d0 u0 dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.ParityActivity}"
	const otherRef = "Window{edd26d0 u0 com.other.app/com.other.app.MainActivity}"
	cases := []struct {
		name, windows, displays, wantApp, wantWin string
	}{
		{"child of another package", strings.Replace(windows, popupOwnerLine,
			"mOwnerUid=10387 showForAllUsers=false package=com.other.app appop=NONE", 1), displays, popupTitle, popupTitle},
		{"child under another uid", strings.Replace(windows, popupOwnerLine,
			"mOwnerUid=10999 showForAllUsers=false package=dev.pinsay.fahis.demo.nativeapp appop=NONE", 1), displays, popupTitle, popupTitle},
		{"no parent (an overlay)", strings.Replace(windows, "mParentWindow="+parentRef, "", 1), displays, popupTitle, popupTitle},
		{"parent is another app's window", strings.ReplaceAll(windows, parentRef, otherRef), displays, popupTitle, popupTitle},
		{"parent not in the list", strings.Replace(windows, "  Window #10 "+parentRef+":", "  Window #10 Window{0000001 u0 x}:", 1), displays, popupTitle, popupTitle},
		{"another window has the focus", windows, strings.Replace(displays, "Window{"+popupToken+" u0 "+popupTitle+"}",
			"Window{c092ac0 u0 InputMethod}", 1), "InputMethod", "InputMethod"},
		{"focus token is not the popup", windows, strings.Replace(displays, popupToken, "1234567", 1), popupTitle, popupTitle},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.windows == windows && c.displays == displays {
				t.Fatal("case changes nothing")
			}
			srv := popupWireServer(c.windows, c.displays)
			app, win, err := CurrentFocus(context.Background(), NewADB("adb", &fakeRunner{}, WithWireDialer(srv.dial)), "S")
			if err != nil || app != c.wantApp || win != c.wantWin {
				t.Fatalf("wire: got %q %q %v, want %q %q", app, win, err, c.wantApp, c.wantWin)
			}
			app, win, err = CurrentFocus(context.Background(), NewADB("adb", popupLegacyRunner(c.windows, c.displays)), "S")
			if err != nil || app != c.wantApp || win != c.wantWin {
				t.Fatalf("legacy: got %q %q %v, want %q %q", app, win, err, c.wantApp, c.wantWin)
			}
		})
	}
}

// An activity focus never costs the extra window-list read.
func TestCurrentFocusActivityReadsNoWindowList(t *testing.T) {
	srv := &fakeADBServer{answer: func(cmd string) []byte {
		if strings.HasPrefix(cmd, "dumpsys window displays") {
			return []byte(focusFixture)
		}
		return nil
	}}
	app, win, err := CurrentFocus(context.Background(), NewADB("adb", &fakeRunner{}, WithWireDialer(srv.dial)), "S")
	if err != nil || app != "com.example" || win != "com.example/com.example.Main" {
		t.Fatalf("got %q %q %v", app, win, err)
	}
	for _, c := range srv.commands() {
		if strings.Contains(c, "mParentWindow") {
			t.Fatalf("window list read for an activity focus: %q", c)
		}
	}
}

// Window titles are chosen by apps and printed unescaped: a foreign window can put dumpsys-looking lines in its title,
// or list a token twice. None of that may lend it the app's package (review of T340).
func TestCurrentFocusChildWindowTitleTextProvesNothing(t *testing.T) {
	windows, displays := popupWindows(t), popupDisplays(t)
	const parent = "Window{edd26d0 u0 dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.ParityActivity}"
	fake := "\n    mOwnerUid=10387 showForAllUsers=false package=dev.pinsay.fahis.demo.nativeapp appop=NONE\n    mParentWindow=" + parent
	foreign := func(title string) string { // a foreign window entry whose title is title, repeated as dumpsys does
		return "  Window #0 Window{badcafe u0 " + title + "}:\n" +
			"    mOwnerUid=10999 showForAllUsers=false package=com.other.app appop=NONE\n" +
			"    WindowStateAnimator{123 " + title + "}:\n"
	}
	multiline := "ForeignPopup}:" + fake + "\n  Window #77 Window{abc999 u0 Decoy}:" // the reviewer's title T
	poison := "Poison\n    mCurrentFocus=Window{" + popupToken + " u0 " + popupTitle + "}\nTail"
	const fg = "ForeignPopup"
	cases := []struct{ name, windows, displays, want string }{
		{"duplicate of the focused token", "  Window #0 Window{" + popupToken + " u0 " + popupTitle + "}:\n" +
			"    mOwnerUid=10999 showForAllUsers=false package=com.other.app appop=NONE\n" + renumber(windows, 1), displays, popupTitle},
		{"duplicate of the parent token", windows + "\n  Window #16 " + parent + ":\n" +
			"    mOwnerUid=10999 showForAllUsers=false package=dev.pinsay.fahis.demo.nativeapp appop=NONE\n", displays, popupTitle},
		{"lines in a title", foreign("ForeignPopup}"+fake) + renumber(windows, 1), "  mCurrentFocus=Window{badcafe u0 ForeignPopup}" + fake + "}\n", fg},
		{"lines in a title ending like a header", foreign("ForeignPopup}:"+fake) + renumber(windows, 1), "  mCurrentFocus=Window{badcafe u0 ForeignPopup}:" + fake + "}\n", fg},
		{"second mParentWindow in the child", strings.Replace(windows, "    mParentWindow="+parent,
			"    mParentWindow="+parent+"\n    mParentWindow="+parent, 1), displays, popupTitle},
		{"second mOwnerUid in the child", strings.Replace(windows, popupOwnerLine, popupOwnerLine+"\n    "+popupOwnerLine, 1), displays, popupTitle},
		// Second review (REVIEW-feature-gpt.md): titles cut at a space or a brace, two uids on one owner line, and a
		// multi-line title that ends its own entry with a made-up one.
		{"title with a space", strings.ReplaceAll(windows, popupTitle, "Odd "+popupTitle), strings.ReplaceAll(displays, popupTitle, "Odd "+popupTitle), "Odd " + popupTitle},
		{"title with a brace", strings.ReplaceAll(windows, popupTitle, popupTitle+"}suffix"), strings.ReplaceAll(displays, popupTitle, popupTitle+"}suffix"), popupTitle + "}suffix"},
		{"focus and entry titles differ", strings.ReplaceAll(windows, popupTitle, "Entry "+popupTitle), strings.ReplaceAll(displays, popupTitle, "Focus "+popupTitle), "Focus " + popupTitle},
		{"two uids on the owner line", strings.Replace(windows, popupOwnerLine,
			"mOwnerUid=10999 showForAllUsers=false package=com.other.app mOwnerUid=10387 package=dev.pinsay.fahis.demo.nativeapp appop=NONE", 1), displays, popupTitle},
		{"lines in a title with a made-up entry", foreign(multiline) + renumber(windows, 1), "  mCurrentFocus=Window{badcafe u0 " + multiline + "}\n", fg},
		{"made-up entry numbered in sequence", foreign("ForeignPopup}:"+fake+"\n  Window #1 Window{abc999 u0 Decoy}:") + renumber(windows, 1),
			"  mCurrentFocus=Window{badcafe u0 ForeignPopup}:" + fake + "\n  Window #1 Window{abc999 u0 Decoy}:}\n", fg},
		{"text after the focus reference", windows, strings.Replace(displays, popupTitle+"}", popupTitle+"}x", 1), popupTitle},
		// Fix pass (REVIEW-fix1-gpt.md): another window's title carries a focus line naming the app's real popup while
		// a foreign overlay has the focus.
		{"focus line in another window's title", "  Window #0 Window{badcafe u0 ForeignOverlay}:\n" +
			"    mOwnerUid=10999 showForAllUsers=false package=com.other.app appop=SYSTEM_ALERT_WINDOW\n" +
			"    WindowStateAnimator{123 ForeignOverlay}:\n" +
			"  Window #1 Window{f00d u0 " + poison + "}:\n" +
			"    mOwnerUid=10999 showForAllUsers=false package=com.other.app appop=SYSTEM_ALERT_WINDOW\n" +
			"    WindowStateAnimator{456 " + poison + "}:\n" + renumber(windows, 2),
			"  mCurrentFocus=Window{badcafe u0 ForeignOverlay}\n", "ForeignOverlay"},
		// Fix pass 2 (REVIEW-fix2-gpt.md): no window has the focus, while title text in both sections names the
		// app's real (unfocused) popup; and whitespace inside a title is kept exactly.
		{"no focus, a focus line in titles", "  Window #0 Window{f00d u0 " + poison + "}:\n" +
			"    mOwnerUid=10999 showForAllUsers=false package=com.other.app appop=SYSTEM_ALERT_WINDOW\n" + renumber(windows, 1),
			"  mCurrentFocus=null\n  mLastWakeLockHoldingWindow=Window{f00d u0 " + poison + "}\n", ""},
		{"title with two spaces", strings.ReplaceAll(windows, popupTitle, "Odd  "+popupTitle), strings.ReplaceAll(displays, popupTitle, "Odd  "+popupTitle), "Odd  " + popupTitle},
		{"title with a tab", strings.ReplaceAll(windows, popupTitle, "Odd\t"+popupTitle), strings.ReplaceAll(displays, popupTitle, "Odd\t"+popupTitle), "Odd\t" + popupTitle},
		// Fix pass 3 (REVIEW-fix3-gpt.md): a second display without a focus. Kept refused on purpose (see
		// focusLinesAgree): the popup is not attributed, as before T340, never wrongly attributed.
		{"second display without a focus", windows, displays + "  Display: mDisplayId=1\n  mCurrentFocus=null\n", popupTitle},
		{"title with outer spaces", strings.ReplaceAll(windows, popupTitle, " "+popupTitle+" "), strings.ReplaceAll(displays, popupTitle, " "+popupTitle+" "), " " + popupTitle + " "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, wire := range []bool{true, false} {
				adb := NewADB("adb", popupLegacyRunner(c.windows, c.displays))
				if wire {
					adb = NewADB("adb", &fakeRunner{}, WithWireDialer(popupWireServer(c.windows, c.displays).dial))
				}
				app, win, err := CurrentFocus(context.Background(), adb, "S")
				if err != nil || app != c.want || win != c.want {
					t.Fatalf("wire=%v: got %q %q %v, want %q as app and window", wire, app, win, err, c.want)
				}
			}
		})
	}
}

// renumber shifts every "  Window #N " entry of windows by d, as the list reads with d more entries before it.
func renumber(windows string, d int) string {
	lines := strings.Split(windows, "\n")
	for i, l := range lines {
		if rest, ok := strings.CutPrefix(l, "  Window #"); ok {
			num, tail, _ := strings.Cut(rest, " ")
			n, err := strconv.Atoi(num)
			if err == nil {
				lines[i] = "  Window #" + strconv.Itoa(n+d) + " " + tail
			}
		}
	}
	return strings.Join(lines, "\n")
}

func TestChildWindowOwnerRules(t *testing.T) {
	windows := popupWindows(t)
	if got := childWindowOwner(windows, popupToken, popupTitle); got != popupDemoPkg {
		t.Fatalf("captured popup: %q", got)
	}
	for _, title := range []string{"", "Popup Window", "a/b", "x{y}", "PopupWindow:761eba4\n"} {
		if plainWindowTitle(title) {
			t.Errorf("plainWindowTitle(%q) = true", title)
		}
	}
	bad := strings.ReplaceAll(windows, "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.ParityActivity", "nodot/x.ParityActivity")
	bad = strings.ReplaceAll(bad, "package=dev.pinsay.fahis.demo.nativeapp", "package=nodot")
	if got := childWindowOwner(bad, popupToken, popupTitle); got != "" {
		t.Fatalf("parent package without a dot: %q", got)
	}
}
