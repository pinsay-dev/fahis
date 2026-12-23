package android

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// T28c: WebView fill. A WebView's accessibility node shows an edit late, and an accessibility click on it does
// not give the page input focus; these tests cover the read-back wait and the IME focus tap.

func shortFillWaits(t *testing.T) {
	t.Helper()
	rb, fw, pi, sw := fillReadBackWait, imeFocusWait, fillPollInterval, fillSettleWait
	fillReadBackWait, imeFocusWait, fillPollInterval, fillSettleWait = 300*time.Millisecond, 300*time.Millisecond, 10*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { fillReadBackWait, imeFocusWait, fillPollInterval, fillSettleWait = rb, fw, pi, sw })
}

// webFieldFake is a UIA2 fake for one field "el-web" at rect (42,300) 996x102 whose text reads lag behind edits
// by lagReads reads.
type webFieldFake struct {
	mu        sync.Mutex
	text      string // what the page holds
	shown     string // what the accessibility node reports
	pending   int    // reads left before shown catches up with text
	lagReads  int
	setTexts  int
	clears    int
	clicks    int
	rectCalls int
	taps      []map[string]any
	rect      map[string]int
	mangle    bool // set_text stores a garbled value

	// T23b: the node's class, focus, selection and hint.
	class          string // "" reads as android.widget.EditText
	focused        bool
	focusOn        string // what gives the node focus: "both" (default: click or tap), "click", "tap" or "never"
	focusReads     int    // focused attribute reads so far
	loseFocusAt    int    // when > 0, the focused attribute reads false from this read on
	noSelection    bool   // selection-start/-end are unreadable
	selection      *[2]int
	showingHint    bool
	noShowingHint  bool   // showing-hint is unreadable
	hint           string // the hint attribute
	setTextNoop    bool   // set_text is acknowledged but changes nothing
	setTextApply   func(old, text string, replace bool) string
	setTextReplace []bool  // the replace flag of every set_text
	tapSelection   *[2]int // when set, a centre tap moves the cursor here (a tap on a filled field)

	// Gap audit L1/L5: a Flutter text field ignores set_text while it is not focused, but its accessibility bridge
	// reports the requested text at once (a prediction), so a read-back shows it although the app holds nothing.
	flutter         bool
	echo            *string // the predicted text a read shows, set by an ignored set_text
	password        bool    // the password attribute
	notFocusable    bool    // the focusable attribute reads false
	focusText       *string // PR #20 review: when set, the app writes this into the field when it gains focus
	staleAfterClick bool    // PR #20 review: after the first click every text read answers stale element reference
	textReads       int     // text attribute reads so far

	// B2: UIA2 answers text reads of a UiSelector handle from its accessibility cache, which only a find refreshes (the app sends no
	// event when only the text changes). When set, text reads answer the text as of the last POST .../elements.
	staleUntilFind bool
	cached         string // the text the cache holds (staleUntilFind)
	finds          int    // POST .../elements calls

	// B2: when non-zero, POST .../elements answers this HTTP status with a W3C error body and does not refresh.
	refreshStatus int
	refreshDelay  time.Duration // PR #35: POST .../elements answers only after this delay (set before the test starts; read without the lock)
	hintDelay     time.Duration // 4b: the hint attribute answers only after this delay (set before the test starts; read without the lock)
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// cursor returns the field's selection in UTF-16 units (collapsed at the end unless set).
func (f *webFieldFake) cursor() (int, int) {
	if f.selection != nil {
		return f.selection[0], f.selection[1]
	}
	n := utf16Len(f.text)
	return n, n
}

// insert applies an IME commitText: the selection is replaced by text.
func (f *webFieldFake) insert(text string) {
	s, e := f.cursor()
	u := utf16.Encode([]rune(f.text))
	f.edit(string(utf16.Decode(u[:s])) + text + string(utf16.Decode(u[e:])))
	f.selection = nil
}

func (f *webFieldFake) gainFocus(by string) {
	if f.focusOn == "" || f.focusOn == "both" || f.focusOn == by {
		if !f.focused && f.focusText != nil {
			f.edit(*f.focusText)
		}
		f.focused = true
	}
}

func (f *webFieldFake) edit(v string) {
	f.text = v
	f.pending = f.lagReads
}

func (f *webFieldFake) handler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/wd/hub/session/sess-1/elements" && f.refreshDelay > 0 {
		_, _ = io.Copy(io.Discard, r.Body) // lets the server notice a client that gives up
		select {
		case <-time.After(f.refreshDelay):
		case <-r.Context().Done():
			return
		}
	}
	if strings.HasSuffix(r.URL.Path, "/attribute/hint") && f.hintDelay > 0 {
		select {
		case <-time.After(f.hintDelay):
		case <-r.Context().Done():
			return
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	const el = "/wd/hub/session/sess-1/element/el-web/"
	switch r.URL.Path {
	case el + "attribute/password":
		writeUIA2JSON(w, strconv.FormatBool(f.password))
	case el + "attribute/focusable":
		writeUIA2JSON(w, strconv.FormatBool(!f.notFocusable))
	case el + "attribute/class":
		if f.class == "" {
			writeUIA2JSON(w, "android.widget.EditText")
		} else {
			writeUIA2JSON(w, f.class)
		}
	case el + "attribute/focused":
		f.focusReads++
		if f.loseFocusAt > 0 && f.focusReads >= f.loseFocusAt {
			f.focused = false
		}
		writeUIA2JSON(w, strconv.FormatBool(f.focused))
	case el + "attribute/showing-hint":
		if f.noShowingHint { // like the UIA2 server on API 37
			http.NotFound(w, r)
			return
		}
		writeUIA2JSON(w, strconv.FormatBool(f.showingHint))
	case el + "attribute/hint":
		writeUIA2JSON(w, f.hint)
	case el + "attribute/selection-start", el + "attribute/selection-end":
		if f.noSelection {
			http.NotFound(w, r)
			return
		}
		s, e := f.cursor()
		if strings.HasSuffix(r.URL.Path, "start") {
			writeUIA2JSON(w, strconv.Itoa(s))
		} else {
			writeUIA2JSON(w, strconv.Itoa(e))
		}
	case el + "value":
		var body struct {
			Text    string `json:"text"`
			Replace bool   `json:"replace"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.setTexts++
		if f.flutter && !f.focused {
			echo := body.Text
			f.echo = &echo
			f.setTextReplace = append(f.setTextReplace, body.Replace)
			writeUIA2JSON(w, nil)
			return
		}
		f.echo = nil
		switch {
		case f.setTextNoop:
		case f.mangle:
			f.edit("garbled???")
		case f.setTextApply != nil:
			f.edit(f.setTextApply(f.text, body.Text, body.Replace))
		default:
			// UIA2 replaces the content even with replace:false (live on API 37, T23b).
			f.edit(body.Text)
		}
		f.setTextReplace = append(f.setTextReplace, body.Replace)
		writeUIA2JSON(w, nil)
	case el + "clear":
		f.clears++
		f.edit("")
		writeUIA2JSON(w, nil)
	case el + "click":
		f.clicks++
		f.gainFocus("click")
		writeUIA2JSON(w, nil)
	case el + "rect":
		f.rectCalls++
		rect := f.rect
		if rect == nil {
			rect = map[string]int{"x": 42, "y": 300, "width": 996, "height": 102}
		}
		writeUIA2JSON(w, rect)
	case "/wd/hub/session/sess-1/actions":
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		f.taps = append(f.taps, body)
		if f.tapSelection != nil {
			sel := *f.tapSelection
			f.selection = &sel
		}
		f.gainFocus("tap")
		writeUIA2JSON(w, nil)
	case el + "text":
		f.textReads++
		if f.staleAfterClick && f.clicks > 0 {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"value":{"error":"stale element reference","message":"element is no longer attached"}}`))
			return
		}
		if f.echo != nil {
			writeUIA2JSON(w, *f.echo)
			return
		}
		if f.staleUntilFind {
			writeUIA2JSON(w, f.cached)
			return
		}
		if f.pending > 0 {
			f.pending--
		} else {
			f.shown = f.text
		}
		writeUIA2JSON(w, f.shown)
	case "/wd/hub/session/sess-1/elements":
		if f.refreshStatus != 0 {
			f.finds++
			w.WriteHeader(f.refreshStatus)
			_, _ = w.Write([]byte(`{"value":{"error":"unknown error","message":"refresh refused"}}`))
			return
		}
		f.finds++
		f.cached = f.text
		writeUIA2JSON(w, []any{})
	case "/wd/hub/session/sess-1/appium/device/press_keycode":
		var body struct {
			Keycode int `json:"keycode"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Keycode == 67 && f.text != "" { // DEL
			u := []rune(f.text)
			f.edit(string(u[:len(u)-1]))
		}
		writeUIA2JSON(w, nil)
	default:
		http.NotFound(w, r)
	}
}

// imeWithEditorAfter makes the fake IME answer no_editor until ready() is true, then apply commits to the field.
func imeWithEditorAfter(srv *imeFakeServer, field *webFieldFake, ready func() bool, after func(c imeCommand) string) {
	srv.behave = func(c imeCommand) (*imeResponse, bool) {
		if !ready() {
			return &imeResponse{ID: c.ID, Status: imeStatusNoEditor}, false
		}
		status := imeStatusOK
		if after != nil {
			status = after(c)
		}
		if status == imeStatusOK {
			field.mu.Lock()
			if c.Replace {
				field.edit(c.Text)
			} else {
				field.insert(c.Text)
			}
			field.mu.Unlock()
		}
		return &imeResponse{ID: c.ID, Status: status, CodePoints: len([]rune(c.Text))}, false
	}
}

func (f *webFieldFake) tapped() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.taps) > 0
}

func newWebFillDriver(t *testing.T, f *webFieldFake, withIME bool) (*Driver, *imeFakeServer) {
	t.Helper()
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
	}
	uia2, _ := newDriverTestUIA2Server(t, f.handler)
	cfg := Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2}
	var srv *imeFakeServer
	if withIME {
		var ime *IME
		ime, _, srv = newConnectedTestIME(t)
		cfg.IME = ime
	}
	return New(cfg), srv
}

func webFill(text, mode string, replace bool) driver.ResolvedAction {
	return driver.ResolvedAction{
		Kind:      driver.KindFill,
		Window:    "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
		Handle:    "el-web",
		Text:      text,
		Replace:   replace,
		InputMode: mode,
	}
}

func imeCmds(srv *imeFakeServer) []imeCommand {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	return append([]imeCommand(nil), srv.cmds...)
}

func TestFill_SetTextReadBackLags_VerifiedWithoutIME(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{lagReads: 3}
	d, srv := newWebFillDriver(t, f, true)
	res, err := d.Execute(context.Background(), webFill("مرحبا", "auto", false))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.Verification != driver.VerificationVerified || res.InputMode != "set_text" || res.UsedCoordinates {
		t.Errorf("res = %+v, want verified set_text without coordinates", res)
	}
	if f.clears != 0 || len(imeCmds(srv)) != 0 {
		t.Errorf("clears=%d IME commits=%d, want 0 and 0", f.clears, len(imeCmds(srv)))
	}
}

func TestFill_SetTextNeverShows_MismatchAfterBoundedWait(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{mangle: true}
	d, _ := newWebFillDriver(t, f, false)
	start := time.Now()
	res, err := d.Execute(context.Background(), webFill("مرحبا", "set_text", false))
	if errcode.CodeOf(err) != errcode.InputVerificationUnavailable || res.Verification != driver.VerificationMismatch {
		t.Fatalf("err = %v res = %+v, want INPUT_VERIFICATION_UNAVAILABLE mismatch", err, res)
	}
	if el := time.Since(start); el < fillReadBackWait || el > fillReadBackWait+2*time.Second {
		t.Errorf("took %v, want about fillReadBackWait (%v)", el, fillReadBackWait)
	}
}

func TestFill_ClearReadBackLags_IMEFallbackCommits(t *testing.T) {
	shortFillWaits(t)
	// set_text mangles; the cleared field reads stale for 3 reads; the IME has an editor after the click.
	f := &webFieldFake{mangle: true, lagReads: 3}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("مرحبا", "auto", true))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.Verification != driver.VerificationVerified || res.InputMode != "ime" || res.UsedCoordinates {
		t.Errorf("res = %+v, want verified ime without coordinates", res)
	}
	cmds := imeCmds(srv)
	if len(cmds) != 1 || cmds[0].Replace || cmds[0].Text != "مرحبا" {
		t.Errorf("IME commits = %+v, want one insert of the text", cmds)
	}
	if f.tapped() {
		t.Error("tapped although the click gave the IME an editor")
	}
}

func TestFill_ClearNeverVerified_NoIMECommit(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{mangle: true, lagReads: 1 << 30} // the cleared field never reads empty
	f.text, f.shown = "old", "old"
	d, srv := newWebFillDriver(t, f, true)
	_, err := d.Execute(context.Background(), webFill("مرحبا", "auto", true))
	if errcode.CodeOf(err) != errcode.InputVerificationUnavailable {
		t.Fatalf("err = %v, want INPUT_VERIFICATION_UNAVAILABLE", err)
	}
	// The one click gives the field focus before the clear.
	if n := len(imeCmds(srv)); n != 0 || f.clicks != 1 || f.tapped() {
		t.Errorf("IME commits=%d clicks=%d tapped=%v, want one click and nothing after an unverified clear", n, f.clicks, f.tapped())
	}
}

func TestFillIME_NoEditorAfterClick_TapsCentreThenCommits(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{lagReads: 2}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, f.tapped, nil)
	res, err := d.Execute(context.Background(), webFill("مرحبا", "ime", false))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.Verification != driver.VerificationVerified || res.InputMode != "ime" || !res.UsedCoordinates {
		t.Errorf("res = %+v, want verified ime with coordinates", res)
	}
	if f.clicks != 1 || len(f.taps) != 1 {
		t.Fatalf("clicks=%d taps=%d, want 1 and 1", f.clicks, len(f.taps))
	}
	// Centre of (42,300) 996x102 is (540,351).
	acts := f.taps[0]["actions"].([]any)[0].(map[string]any)["actions"].([]any)
	move := acts[0].(map[string]any)
	if move["x"].(float64) != 540 || move["y"].(float64) != 351 {
		t.Errorf("tap at (%v,%v), want (540,351)", move["x"], move["y"])
	}
	cmds := imeCmds(srv)
	if len(cmds) != 2 || cmds[0].ID == cmds[1].ID {
		t.Fatalf("IME commits = %+v, want a no_editor try then one commit with a fresh request ID", cmds)
	}
}

func TestFillIME_EditorWaitAfterTap_RetriesUntilReady(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{}
	d, srv := newWebFillDriver(t, f, true)
	var mu sync.Mutex
	triesAfterTap := 0
	imeWithEditorAfter(srv, f, func() bool {
		if !f.tapped() {
			return false
		}
		mu.Lock()
		defer mu.Unlock()
		triesAfterTap++
		return triesAfterTap > 3 // the page takes focus a little after the tap
	}, nil)
	res, err := d.Execute(context.Background(), webFill("abc", "ime", false))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if !res.UsedCoordinates || res.Verification != driver.VerificationVerified {
		t.Errorf("res = %+v", res)
	}
	if n := len(imeCmds(srv)); n != 5 || len(f.taps) != 1 {
		t.Errorf("IME commits=%d taps=%d, want 5 (1 + 3 no_editor + ok) and 1 tap", n, len(f.taps))
	}
}

func TestFillIME_NoEditorPersists_PreconditionFailedBounded(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return false }, nil)
	start := time.Now()
	res, err := d.Execute(context.Background(), webFill("abc", "ime", false))
	if errcode.CodeOf(err) != errcode.PreconditionFailed {
		t.Fatalf("err = %v, want PRECONDITION_FAILED", err)
	}
	if el := time.Since(start); el > imeFocusWait+2*time.Second {
		t.Errorf("took %v, want bounded by imeFocusWait (%v)", el, imeFocusWait)
	}
	if !res.UsedCoordinates || len(f.taps) != 1 || f.text != "" {
		t.Errorf("res=%+v taps=%d text=%q, want one tap and nothing committed", res, len(f.taps), f.text)
	}
}

func TestFillIME_UnsupportedReplaceAfterTap_NotRetried(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{}
	f.text, f.shown = "keep", "keep"
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, f.tapped, func(imeCommand) string { return imeStatusUnsupported })
	_, err := d.Execute(context.Background(), webFill("X", "ime", true))
	if errcode.CodeOf(err) != errcode.InputVerificationUnavailable {
		t.Fatalf("err = %v, want INPUT_VERIFICATION_UNAVAILABLE", err)
	}
	if n := len(imeCmds(srv)); n != 2 || f.text != "keep" {
		t.Errorf("IME commits=%d text=%q, want 2 (no_editor, unsupported) and the field unchanged", n, f.text)
	}
}

func TestFillIME_UncertainAfterTap_NeverResent(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, f.tapped, func(imeCommand) string { return imeStatusError })
	_, err := d.Execute(context.Background(), webFill("abc", "ime", false))
	if errcode.CodeOf(err) != errcode.UncertainOutcome {
		t.Fatalf("err = %v, want UNCERTAIN_OUTCOME", err)
	}
	if n := len(imeCmds(srv)); n != 2 {
		t.Errorf("IME commits = %d, want 2 (no_editor, then the uncertain one, not re-sent)", n)
	}
}

func TestFillIME_EmptyRect_NoTap(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{rect: map[string]int{"x": 0, "y": 0, "width": 0, "height": 0}}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return false }, nil)
	res, err := d.Execute(context.Background(), webFill("abc", "ime", false))
	if errcode.CodeOf(err) != errcode.PreconditionFailed {
		t.Fatalf("err = %v, want PRECONDITION_FAILED", err)
	}
	// T23b: focus is proven by the click, so the no_editor answers are retried (bounded) without a tap.
	if res.UsedCoordinates || len(f.taps) != 0 || len(imeCmds(srv)) < 1 || f.text != "" {
		t.Errorf("res=%+v taps=%d commits=%d text=%q, want no tap, bounded retries and nothing committed", res, len(f.taps), len(imeCmds(srv)), f.text)
	}
}

func TestFillIME_EditorAfterClick_NoRectNoTap(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, func() bool { return true }, nil)
	res, err := d.Execute(context.Background(), webFill("abc", "ime", false))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.UsedCoordinates || f.rectCalls != 0 || len(f.taps) != 0 || len(imeCmds(srv)) != 1 {
		t.Errorf("res=%+v rect=%d taps=%d commits=%d, want the click path only", res, f.rectCalls, len(f.taps), len(imeCmds(srv)))
	}
}

func TestFillAuto_IMEFallbackTapsWhenNoEditor(t *testing.T) {
	shortFillWaits(t)
	f := &webFieldFake{mangle: true, lagReads: 1}
	d, srv := newWebFillDriver(t, f, true)
	imeWithEditorAfter(srv, f, f.tapped, nil)
	res, err := d.Execute(context.Background(), webFill("مرحبا", "auto", true))
	if err != nil {
		t.Fatalf("fill: %v", err)
	}
	if res.InputMode != "ime" || !res.UsedCoordinates || res.Verification != driver.VerificationVerified {
		t.Errorf("res = %+v, want verified ime with coordinates", res)
	}
	for _, c := range imeCmds(srv) {
		if c.Replace {
			t.Errorf("auto fallback sent replace=true: %+v", c)
		}
	}
}

func TestReadBack_StopsOnCancelledContext(t *testing.T) {
	shortFillWaits(t)
	fillReadBackWait = time.Hour
	f := &webFieldFake{}
	f.text, f.shown = "x", "x"
	d, _ := newWebFillDriver(t, f, false)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	got, _ := d.readBack(ctx, "el-web", func(s string) bool { return s == "never" })
	if time.Since(start) > 5*time.Second || got != "x" {
		t.Errorf("readBack returned %q after %v, want the last read soon after the context ended", got, time.Since(start))
	}
}
