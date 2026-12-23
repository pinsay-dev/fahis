package android

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

type driverFakeRunner struct {
	mu      sync.Mutex
	calls   [][]string
	handler func(ctx context.Context, args []string) ([]byte, []byte, error)
}

func (r *driverFakeRunner) Run(ctx context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	r.mu.Lock()
	cp := append([]string(nil), args...)
	r.calls = append(r.calls, cp)
	h := r.handler
	r.mu.Unlock()
	if h != nil {
		return h(ctx, cp)
	}
	return nil, nil, nil
}

func (r *driverFakeRunner) allCalls() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([][]string, len(r.calls))
	copy(out, r.calls)
	return out
}

func readDumpsysFixture(t testing.TB) []byte {
	t.Helper()
	p := filepath.Join("..", "..", "..", "testdata", "android", "adb", "dumpsys_window.txt")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read dumpsys_window.txt: %v", err)
	}
	return b
}

func makeTestPNG(t testing.TB, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func newDriverTestUIA2Server(t *testing.T, handler http.HandlerFunc) (*UIA2, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	u := &UIA2{
		BaseURL:   srv.URL + "/wd/hub",
		SessionID: "sess-1",
	}
	return u, srv
}

func writeUIA2JSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"sessionId": "sess-1",
		"value":     value,
	})
}

func newConnectedTestIME(t *testing.T) (*IME, *imeFakeDevice, *imeFakeServer) {
	t.Helper()
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000}
	ime := NewIME(dev, "emulator-5580", 0, t.TempDir())
	ime.freePort = func() (int, error) { return 43210, nil }
	ime.dial = func(context.Context, string) (net.Conn, error) {
		c, s := net.Pipe()
		go srv.serve(s)
		return c, nil
	}
	if err := ime.Connect(context.Background()); err != nil {
		t.Fatalf("ime.Connect: %v", err)
	}
	t.Cleanup(func() { _ = ime.Close(context.Background()) })
	return ime, dev, srv
}

func TestDriver_Capabilities(t *testing.T) {
	t.Run("without IME", func(t *testing.T) {
		d := New(Config{Platform: driver.Android})
		caps, err := d.Capabilities(context.Background())
		if err != nil {
			t.Fatalf("Capabilities: %v", err)
		}
		if err := caps.Validate(); err != nil {
			t.Fatalf("caps.Validate: %v", err)
		}
		for _, name := range driver.AllCapabilities() {
			if _, ok := caps[name]; !ok {
				t.Errorf("missing capability %s", name)
			}
		}
		supported := []driver.CapabilityName{
			driver.CapTree, driver.CapTap, driver.CapLongPress, driver.CapFill,
			driver.CapPhysicalSwipe, driver.CapLogicalNavigation, driver.CapDPad,
			driver.CapScreenshot, driver.CapAppInstall, driver.CapAppReset,
		}
		for _, n := range supported {
			if got := caps.Get(n); got.Status != driver.StatusSupported {
				t.Errorf("cap %s = %+v, want supported", n, got)
			}
		}
		if got := caps.Get(driver.CapUnicodeInput); got.Status != driver.StatusLimited || got.Reason != "set_text only; IME helper not installed" {
			t.Errorf("unicode_input = %+v", got)
		}
		if got := caps.Get(driver.CapFocus); got.Status != driver.StatusLimited || got.Reason != "focus from accessibility tree" {
			t.Errorf("focus = %+v", got)
		}
		if got := caps.Get(driver.CapLayoutDirection); got.Status != driver.StatusUnsupported || got.Reason != "UIA2 source has no direction" {
			t.Errorf("layout_direction = %+v", got)
		}
		if got := caps.Get(driver.CapDOM); got.Status != driver.StatusUnsupported || got.Reason != "WebView DOM not inspected in schema 1" {
			t.Errorf("dom = %+v", got)
		}
		if got := caps.Get(driver.CapVideo); got.Status != driver.StatusSupported {
			t.Errorf("video = %+v", got)
		}
	})

	t.Run("with IME", func(t *testing.T) {
		ime := NewIME(newIMEFakeDevice(), "emulator-5580", 0, t.TempDir())
		d := New(Config{Platform: driver.AndroidTV, IME: ime})
		caps, err := d.Capabilities(context.Background())
		if err != nil {
			t.Fatalf("Capabilities: %v", err)
		}
		if err := caps.Validate(); err != nil {
			t.Fatalf("caps.Validate: %v", err)
		}
		if got := caps.Get(driver.CapUnicodeInput); got.Status != driver.StatusSupported {
			t.Errorf("unicode_input with IME = %+v, want supported", got)
		}
	})
}

func TestDriver_Observe(t *testing.T) {
	xmlData := readSyntheticFixture(t, "login_ar.xml")
	dumpsys := readDumpsysFixture(t)

	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.Contains(joined, "dumpsys window windows"):
				return dumpsys, nil, nil
			case strings.Contains(joined, "getprop persist.sys.locale"):
				return []byte("\n"), nil, nil // empty -> fallback to ro.product.locale
			case strings.Contains(joined, "getprop ro.product.locale"):
				return []byte("ar-SA\n"), nil, nil
			default:
				return nil, nil, errors.New("unexpected adb command: " + joined)
			}
		},
	}

	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wd/hub/session/sess-1/source" {
			writeUIA2JSON(w, string(xmlData))
			return
		}
		http.NotFound(w, r)
	})

	d := New(Config{
		ADB:      NewADB("adb", runner),
		Serial:   "emulator-5580",
		Platform: driver.Android,
		UIA2:     uia2,
	})

	obs, err := d.Observe(context.Background(), driver.ObserveOptions{})
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if obs.Platform != driver.Android {
		t.Errorf("Platform = %q, want android", obs.Platform)
	}
	if obs.AppID != "dev.pinsay.fahis.demo.nativeapp" {
		t.Errorf("AppID = %q", obs.AppID)
	}
	if obs.Window != "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity" {
		t.Errorf("Window = %q", obs.Window)
	}
	if obs.Context != driver.ContextNative {
		t.Errorf("Context = %q, want native", obs.Context)
	}
	wantVP := driver.Viewport{Width: 1080, Height: 2400, Unit: "px", Rotation: 0, Insets: [4]int{0, 0, 0, 0}}
	if obs.Viewport != wantVP {
		t.Errorf("Viewport = %+v, want %+v", obs.Viewport, wantVP)
	}
	if obs.Locale != "ar-SA" {
		t.Errorf("Locale = %q, want ar-SA", obs.Locale)
	}
	if obs.LayoutDirection != "" {
		t.Errorf("LayoutDirection = %q, want empty", obs.LayoutDirection)
	}
	if obs.NodeCount != 7 {
		t.Errorf("NodeCount = %d, want 7", obs.NodeCount)
	}
	if obs.Root == nil {
		t.Fatal("Root = nil")
	}
	if obs.CapturedAt.IsZero() || obs.CapturedAt.Location() != time.UTC {
		t.Errorf("CapturedAt = %v, want non-zero UTC", obs.CapturedAt)
	}
}

func TestDriver_Observe_EdgeToEdgeViewportCoversWindow(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.Contains(joined, "dumpsys window windows"):
				return dumpsys, nil, nil
			case strings.Contains(joined, "getprop persist.sys.locale"):
				return []byte("en-US\n"), nil, nil
			default:
				return nil, nil, errors.New("unexpected adb command: " + joined)
			}
		},
	}
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wd/hub/session/sess-1/source" {
			writeUIA2JSON(w, edgeToEdgeSource)
			return
		}
		http.NotFound(w, r)
	})
	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", Platform: driver.Android, UIA2: uia2})

	obs, err := d.Observe(context.Background(), driver.ObserveOptions{})
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if obs.Viewport.Width != 1080 || obs.Viewport.Height != 2400 {
		t.Errorf("Viewport = %dx%d, want 1080x2400", obs.Viewport.Width, obs.Viewport.Height)
	}
}

func TestDriver_Execute_TapHandleVsCoordinateFallback(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			if strings.Contains(strings.Join(args, " "), "dumpsys window windows") {
				return dumpsys, nil, nil
			}
			return nil, nil, nil
		},
	}

	const win = "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity"

	t.Run("matching handle uses Click", func(t *testing.T) {
		var clicked, actionsCalled bool
		var gotStrategy, gotSelector string
		uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/wd/hub/session/sess-1/elements":
				var body map[string]string
				_ = json.NewDecoder(r.Body).Decode(&body)
				gotStrategy = body["strategy"]
				gotSelector = body["selector"]
				writeUIA2JSON(w, []map[string]string{{w3cElementKey: "el-1"}})
			case "/wd/hub/session/sess-1/element/el-1/rect":
				writeUIA2JSON(w, map[string]int{"x": 96, "y": 780, "width": 888, "height": 140})
			case "/wd/hub/session/sess-1/element/el-1/click":
				clicked = true
				writeUIA2JSON(w, nil)
			case "/wd/hub/session/sess-1/actions":
				actionsCalled = true
				writeUIA2JSON(w, nil)
			default:
				http.NotFound(w, r)
			}
		})

		d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2})
		res, err := d.Execute(context.Background(), driver.ResolvedAction{
			Kind:   driver.KindTap,
			Window: win,
			Bounds: driver.Bounds{96, 780, 984, 920},
			Point:  [2]int{540, 850},
			Locator: driver.Locator{
				ResourceID: "dev.pinsay.fahis.demo.nativeapp:id/login",
				Text:       "دخول",
				Class:      "android.widget.Button",
			},
		})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if gotStrategy != "-android uiautomator" {
			t.Errorf("strategy = %q", gotStrategy)
		}
		wantSel := `new UiSelector().resourceId("dev.pinsay.fahis.demo.nativeapp:id/login").className("android.widget.Button")`
		if gotSelector != wantSel {
			t.Errorf("selector = %q, want %q", gotSelector, wantSel)
		}
		if !clicked || actionsCalled {
			t.Errorf("clicked=%v actionsCalled=%v, want true/false", clicked, actionsCalled)
		}
		if res.UsedCoordinates || res.Outcome != driver.OutcomeConfirmed {
			t.Errorf("res = %+v", res)
		}
		if res.DispatchedAt.IsZero() {
			t.Errorf("DispatchedAt is zero")
		}
	})

	t.Run("rect mismatch falls back to coordinates", func(t *testing.T) {
		var clicked, actionsCalled bool
		uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/wd/hub/session/sess-1/elements":
				writeUIA2JSON(w, []map[string]string{{w3cElementKey: "el-1"}})
			case "/wd/hub/session/sess-1/element/el-1/rect":
				// Different bounds than action.Bounds
				writeUIA2JSON(w, map[string]int{"x": 0, "y": 0, "width": 100, "height": 100})
			case "/wd/hub/session/sess-1/element/el-1/click":
				clicked = true
				writeUIA2JSON(w, nil)
			case "/wd/hub/session/sess-1/actions":
				actionsCalled = true
				writeUIA2JSON(w, nil)
			default:
				http.NotFound(w, r)
			}
		})

		d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2})
		res, err := d.Execute(context.Background(), driver.ResolvedAction{
			Kind:    driver.KindTap,
			Window:  win,
			Bounds:  driver.Bounds{96, 780, 984, 920},
			Point:   [2]int{540, 850},
			Locator: driver.Locator{ResourceID: "dev.pinsay.fahis.demo.nativeapp:id/login"},
		})
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if clicked || !actionsCalled {
			t.Errorf("clicked=%v actionsCalled=%v, want false/true", clicked, actionsCalled)
		}
		if !res.UsedCoordinates || res.Outcome != driver.OutcomeConfirmed {
			t.Errorf("res = %+v, want UsedCoordinates=true Outcome=confirmed", res)
		}
	})
}

func TestDriver_ResolveHandle_SeveralMatchesPickedByBounds(t *testing.T) {
	rects := map[string]map[string]int{
		"el-1": {"x": 0, "y": 0, "width": 100, "height": 100},
		"el-2": {"x": 96, "y": 780, "width": 888, "height": 140},
		"el-3": {"x": 0, "y": 200, "width": 100, "height": 100},
	}
	newServer := func(ids []string, rects map[string]map[string]int) *UIA2 {
		uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/wd/hub/session/sess-1/elements" {
				out := make([]map[string]string, 0, len(ids))
				for _, id := range ids {
					out = append(out, map[string]string{w3cElementKey: id})
				}
				writeUIA2JSON(w, out)
				return
			}
			for id, rc := range rects {
				if r.URL.Path == "/wd/hub/session/sess-1/element/"+id+"/rect" {
					writeUIA2JSON(w, rc)
					return
				}
			}
			http.NotFound(w, r)
		})
		return uia2
	}
	a := driver.ResolvedAction{
		Bounds:  driver.Bounds{96, 780, 984, 920},
		Locator: driver.Locator{Class: "android.widget.EditText"},
	}

	d := New(Config{Serial: "emulator-5580", UIA2: newServer([]string{"el-1", "el-2", "el-3"}, rects)})
	id, _, ok, err := d.resolveHandle(context.Background(), a)
	if err != nil || !ok || id != "el-2" {
		t.Fatalf("resolveHandle = %q, ok=%v, err=%v; want el-2, true, nil", id, ok, err)
	}

	dup := map[string]map[string]int{"el-1": rects["el-2"], "el-2": rects["el-2"]}
	d = New(Config{Serial: "emulator-5580", UIA2: newServer([]string{"el-1", "el-2"}, dup)})
	if id, _, ok, err := d.resolveHandle(context.Background(), a); err != nil || ok {
		t.Fatalf("two nodes with the same bounds: resolveHandle = %q, ok=%v, err=%v; want ok=false", id, ok, err)
	}

	many := make([]string, maxHandleCandidates+1)
	for i := range many {
		many[i] = fmt.Sprintf("el-%d", i+10)
	}
	d = New(Config{Serial: "emulator-5580", UIA2: newServer(many, rects)})
	if _, _, ok, err := d.resolveHandle(context.Background(), a); err != nil || ok {
		t.Fatalf("too many candidates: ok=%v err=%v; want ok=false, nil", ok, err)
	}
}

func TestDriver_Execute_FillFlutterWrapperWritesInnerEditText(t *testing.T) {
	settle := fillSettleWait
	fillSettleWait = -time.Minute // one base read, so one refresh
	t.Cleanup(func() { fillSettleWait = settle })
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
	}
	rect := map[string]int{"x": 42, "y": 252, "width": 996, "height": 147}
	var selectors []string
	var setOn, clickedOn string
	sets := 0
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wd/hub/session/sess-1/elements":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			selectors = append(selectors, body["selector"])
			if strings.Contains(body["selector"], "childSelector") {
				writeUIA2JSON(w, []map[string]string{{w3cElementKey: "el-inner"}})
				return
			}
			writeUIA2JSON(w, []map[string]string{{w3cElementKey: "el-wrap"}})
		case "/wd/hub/session/sess-1/element/el-wrap/rect", "/wd/hub/session/sess-1/element/el-inner/rect":
			writeUIA2JSON(w, rect)
		case "/wd/hub/session/sess-1/element/el-wrap/attribute/clickable":
			writeUIA2JSON(w, "false")
		case "/wd/hub/session/sess-1/element/el-inner/attribute/class":
			writeUIA2JSON(w, "android.widget.EditText")
		case "/wd/hub/session/sess-1/element/el-inner/attribute/password":
			writeUIA2JSON(w, "false")
		case "/wd/hub/session/sess-1/element/el-inner/attribute/showing-hint":
			writeUIA2JSON(w, "true")
		case "/wd/hub/session/sess-1/element/el-inner/attribute/focused":
			writeUIA2JSON(w, strconv.FormatBool(clickedOn != ""))
		case "/wd/hub/session/sess-1/element/el-inner/click":
			clickedOn = "el-inner"
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/element/el-inner/value":
			setOn = "el-inner"
			sets++
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/element/el-inner/text":
			// Like Flutter: setText applies only after the field was tapped (focused).
			if sets < 1 || clickedOn == "" {
				writeUIA2JSON(w, "")
				return
			}
			writeUIA2JSON(w, "مرحبا")
		default:
			http.NotFound(w, r)
		}
	})
	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2})
	res, err := d.Execute(context.Background(), driver.ResolvedAction{
		Kind:      driver.KindFill,
		Window:    "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
		Bounds:    driver.Bounds{42, 252, 1038, 399},
		Locator:   driver.Locator{ResourceID: "unicode-input", Class: "android.widget.EditText"},
		Text:      "مرحبا",
		InputMode: "set_text",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if setOn != "el-inner" || clickedOn != "el-inner" {
		t.Errorf("setText on %q, click on %q; want both on el-inner", setOn, clickedOn)
	}
	if res.Verification != driver.VerificationVerified || sets != 1 {
		t.Errorf("verification = %q, setText calls = %d; want verified, 1", res.Verification, sets)
	}
	wantChild := `new UiSelector().resourceId("unicode-input").className("android.widget.EditText").childSelector(new UiSelector().className("android.widget.EditText").clickable(true))`
	if len(selectors) != 3 || selectors[1] != wantChild || selectors[2] != refreshSelector {
		t.Errorf("selectors = %q, want second %q and third %q", selectors, wantChild, refreshSelector)
	}
}

func TestDriver_Execute_WindowDrift(t *testing.T) {
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			return []byte("  mCurrentFocus=Window{123 u0 com.other.app/com.other.app.OtherActivity}\n"), nil, nil
		},
	}

	var uia2Calls atomic.Int32
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		uia2Calls.Add(1)
		writeUIA2JSON(w, nil)
	})

	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2})
	_, err := d.Execute(context.Background(), driver.ResolvedAction{
		Kind:   driver.KindTap,
		Window: "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
		Handle: "el-1",
	})
	if err == nil {
		t.Fatal("expected STALE_REFERENCE error")
	}
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.StaleReference || e.Outcome != errcode.NotStarted {
		t.Fatalf("err = %v, want STALE_REFERENCE/not_started", err)
	}
	if uia2Calls.Load() != 0 {
		t.Fatalf("UIA2 was called %d times on window drift, want 0", uia2Calls.Load())
	}
}

func TestDriver_Execute_FillVerified(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
	}
	var currentText string
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wd/hub/session/sess-1/element/el-user/attribute/focused":
			writeUIA2JSON(w, "true")
		case "/wd/hub/session/sess-1/element/el-user/attribute/class":
			writeUIA2JSON(w, "android.widget.EditText")
		case "/wd/hub/session/sess-1/element/el-user/attribute/password":
			writeUIA2JSON(w, "false")
		case "/wd/hub/session/sess-1/element/el-user/value":
			var body struct {
				Text string `json:"text"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			currentText = body.Text
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/element/el-user/text":
			writeUIA2JSON(w, currentText)
		default:
			http.NotFound(w, r)
		}
	})

	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2})
	res, err := d.Execute(context.Background(), driver.ResolvedAction{
		Kind:      driver.KindFill,
		Window:    "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
		Handle:    "el-user",
		Text:      "hello",
		Replace:   true,
		InputMode: "auto",
	})
	if err != nil {
		t.Fatalf("Execute fill: %v", err)
	}
	if res.Outcome != driver.OutcomeConfirmed || res.Verification != driver.VerificationVerified || res.InputMode != "set_text" {
		t.Errorf("res = %+v", res)
	}
}

func TestDriver_Execute_FillMismatch_IMEFallbackAfterVerifiedClear(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
	}
	ime, _, imeSrv := newConnectedTestIME(t)

	var (
		mu          sync.Mutex
		fieldText   string
		clicked     bool
		cleared     bool
		setTextSeen bool
	)
	const arabic = "مرحبا بالعالم"

	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/wd/hub/session/sess-1/element/el-user/attribute/focused":
			writeUIA2JSON(w, "true")
		case "/wd/hub/session/sess-1/element/el-user/attribute/class":
			writeUIA2JSON(w, "android.widget.EditText")
		case "/wd/hub/session/sess-1/element/el-user/attribute/password":
			writeUIA2JSON(w, "false")
		case "/wd/hub/session/sess-1/element/el-user/value":
			setTextSeen = true
			fieldText = "garbled???" // simulate set_text mangling Unicode
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/element/el-user/clear":
			cleared = true
			fieldText = ""
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/element/el-user/click":
			clicked = true
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/element/el-user/text":
			// After IME commits, read back the committed text from imeFakeServer.
			imeSrv.mu.Lock()
			if len(imeSrv.cmds) > 0 {
				fieldText = imeSrv.cmds[len(imeSrv.cmds)-1].Text
			}
			imeSrv.mu.Unlock()
			writeUIA2JSON(w, fieldText)
		default:
			http.NotFound(w, r)
		}
	})

	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2, IME: ime})
	res, err := d.Execute(context.Background(), driver.ResolvedAction{
		Kind:      driver.KindFill,
		Window:    "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
		Handle:    "el-user",
		Text:      arabic,
		Replace:   true,
		InputMode: "auto",
	})
	if err != nil {
		t.Fatalf("Execute fill fallback: %v", err)
	}
	// T23b D2: the field already reports input focus, so the IME commit needs no click.
	if !setTextSeen || !cleared || clicked {
		t.Errorf("setTextSeen=%v cleared=%v clicked=%v, want set_text and clear, no click", setTextSeen, cleared, clicked)
	}
	if res.Outcome != driver.OutcomeConfirmed || res.Verification != driver.VerificationVerified || res.InputMode != "ime" {
		t.Errorf("res = %+v", res)
	}
	imeSrv.mu.Lock()
	commits := append([]imeCommand(nil), imeSrv.cmds...)
	imeSrv.mu.Unlock()
	if len(commits) != 1 || commits[0].Text != arabic || commits[0].Replace != false {
		t.Errorf("IME commits = %+v, want 1 commit with text=%q replace=false", commits, arabic)
	}
	if !strings.HasPrefix(commits[0].ID, "fahis-") || len(commits[0].ID) != len("fahis-")+16 {
		t.Errorf("IME request ID = %q, want fahis-<16 hex>", commits[0].ID)
	}
}

// Input focus is read after the wait for a keyboard that starts late: when the app moves focus meanwhile, the secret is not
// typed into the other field.
func TestDriver_Execute_FillIME_FocusLostDuringLateConnect(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
	}
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000, dropBefore: 1 << 30}
	ime, _ := newTestIME(t, dev, srv)
	if err := ime.Connect(context.Background()); err == nil || !ime.Pending() {
		t.Fatalf("Connect = %v, want a pending IME", err)
	}
	srv.mu.Lock()
	srv.dropBefore = 0
	srv.mu.Unlock()
	var moved atomic.Bool
	dial := ime.dial
	ime.dial = func(ctx context.Context, addr string) (net.Conn, error) { moved.Store(true); return dial(ctx, addr) }
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wd/hub/session/sess-1/element/el-user/attribute/focused":
			writeUIA2JSON(w, strconv.FormatBool(!moved.Load()))
		case "/wd/hub/session/sess-1/element/el-user/attribute/class":
			writeUIA2JSON(w, "android.widget.EditText")
		case "/wd/hub/session/sess-1/element/el-user/attribute/password":
			writeUIA2JSON(w, "true")
		case "/wd/hub/session/sess-1/element/el-user/click":
			writeUIA2JSON(w, nil)
		default:
			http.NotFound(w, r)
		}
	})
	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2, IME: ime})
	_, err := d.Execute(context.Background(), driver.ResolvedAction{
		Kind:      driver.KindFill,
		Window:    "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
		Handle:    "el-user",
		Text:      "demo-only",
		Secret:    true,
		InputMode: "auto",
	})
	if err == nil {
		t.Fatal("the fill passed although the field lost focus")
	}
	if got := srv.commands(); len(got) != 0 {
		t.Fatalf("typed into another field: %d commits", len(got))
	}
}

// A keyboard that does not answer is no fallback: the field keeps what set_text left in it and is not cleared.
func TestDriver_Execute_FillMismatch_PendingIMEDoesNotClear(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
	}
	dev := newIMEFakeDevice()
	ime, _ := newTestIME(t, dev, &imeFakeServer{dev: dev, peerUID: 2000, dropBefore: 1 << 30})
	if err := ime.Connect(context.Background()); err == nil || !ime.Pending() {
		t.Fatalf("Connect = %v, want a pending IME", err)
	}
	var cleared atomic.Bool
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wd/hub/session/sess-1/element/el-user/attribute/focused":
			writeUIA2JSON(w, "true")
		case "/wd/hub/session/sess-1/element/el-user/attribute/class":
			writeUIA2JSON(w, "android.widget.EditText")
		case "/wd/hub/session/sess-1/element/el-user/attribute/password":
			writeUIA2JSON(w, "false")
		case "/wd/hub/session/sess-1/element/el-user/value":
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/element/el-user/clear":
			cleared.Store(true)
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/element/el-user/text":
			writeUIA2JSON(w, "garbled???")
		default:
			http.NotFound(w, r)
		}
	})
	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2, IME: ime})
	res, err := d.Execute(context.Background(), driver.ResolvedAction{
		Kind:      driver.KindFill,
		Window:    "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
		Handle:    "el-user",
		Text:      "مرحبا",
		Replace:   true,
		InputMode: "auto",
	})
	if err == nil || res.Verification != driver.VerificationMismatch || res.InputMode != "set_text" {
		t.Fatalf("res = %+v, err = %v, want a set_text mismatch", res, err)
	}
	if cleared.Load() {
		t.Fatal("the field was cleared for a keyboard that does not answer")
	}
}

// Some devices start a keyboard only for a focused text field: the field is focused before set_text (gap audit L1/L5), so
// the pending keyboard starts on that focus before the auto fallback waits for it, and the field is cleared only after.
func TestDriver_Execute_FillMismatch_PendingIMEStartsOnFocus(t *testing.T) {
	for _, tc := range []struct {
		name      string
		replace   bool
		pre, text string
	}{
		{name: "replace", replace: true, pre: "old", text: "مرحبا"},
		{name: "append", pre: "old", text: "مرحبا"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dumpsys := readDumpsysFixture(t)
			runner := &driverFakeRunner{
				handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
			}
			dev := newIMEFakeDevice()
			srv := &imeFakeServer{dev: dev, peerUID: 2000, dropBefore: 1 << 30}
			ime, _ := newTestIME(t, dev, srv)
			if err := ime.Connect(context.Background()); err == nil || !ime.Pending() {
				t.Fatalf("Connect = %v, want a pending IME", err)
			}
			var (
				mu      sync.Mutex
				focused bool
				field   = tc.pre
				events  []string
			)
			dial := ime.dial
			ime.dial = func(ctx context.Context, addr string) (net.Conn, error) {
				mu.Lock()
				if n := len(events); n == 0 || events[n-1] != "connect" {
					events = append(events, "connect")
				}
				mu.Unlock()
				return dial(ctx, addr)
			}
			uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				cursor := strconv.Itoa(len(tc.pre))
				switch r.URL.Path {
				case "/wd/hub/session/sess-1/element/el-user/attribute/focused":
					writeUIA2JSON(w, strconv.FormatBool(focused))
				case "/wd/hub/session/sess-1/element/el-user/attribute/focusable":
					writeUIA2JSON(w, "true")
				case "/wd/hub/session/sess-1/element/el-user/attribute/class":
					writeUIA2JSON(w, "android.widget.EditText")
				case "/wd/hub/session/sess-1/element/el-user/attribute/password":
					writeUIA2JSON(w, "false")
				case "/wd/hub/session/sess-1/element/el-user/attribute/selection-start",
					"/wd/hub/session/sess-1/element/el-user/attribute/selection-end":
					writeUIA2JSON(w, cursor)
				case "/wd/hub/session/sess-1/element/el-user/attribute/showing-hint":
					writeUIA2JSON(w, "false")
				case "/wd/hub/session/sess-1/element/el-user/value": // set_text changes nothing
					writeUIA2JSON(w, nil)
				case "/wd/hub/session/sess-1/element/el-user/click":
					focused = true
					events = append(events, "focus")
					srv.mu.Lock()
					srv.dropBefore = 0
					srv.mu.Unlock()
					writeUIA2JSON(w, nil)
				case "/wd/hub/session/sess-1/element/el-user/clear":
					events = append(events, "clear")
					field = ""
					writeUIA2JSON(w, nil)
				case "/wd/hub/session/sess-1/element/el-user/text":
					got := field
					if c := srv.commands(); len(c) > 0 {
						got += c[len(c)-1].Text
					}
					writeUIA2JSON(w, got)
				default:
					http.NotFound(w, r)
				}
			})
			d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2, IME: ime})
			res, err := d.Execute(context.Background(), driver.ResolvedAction{
				Kind:      driver.KindFill,
				Window:    "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
				Handle:    "el-user",
				Text:      tc.text,
				Replace:   tc.replace,
				InputMode: "auto",
			})
			if err != nil || res.InputMode != "ime" || res.Verification != driver.VerificationVerified {
				t.Fatalf("res = %+v, err = %v, want a verified ime fill", res, err)
			}
			want := "focus connect"
			if tc.replace {
				want += " clear"
			}
			mu.Lock()
			defer mu.Unlock()
			if got := strings.Join(events, " "); got != want {
				t.Errorf("order = %q, want %q", got, want)
			}
		})
	}
}

// A field that takes focus only by a tap, and a keyboard that never answers: nothing is cleared and the tap is reported.
func TestFillAuto_SilentIMEAfterTap_NotClearedReportsTap(t *testing.T) {
	shortFillWaits(t)
	for _, replace := range []bool{true, false} {
		f := &webFieldFake{focusOn: "tap", mangle: replace, setTextNoop: !replace}
		d, srv := newWebFillDriver(t, f, true)
		dev := newIMEFakeDevice()
		ime, _ := newTestIME(t, dev, &imeFakeServer{dev: dev, peerUID: 2000, dropBefore: 1 << 30})
		if err := ime.Connect(context.Background()); err == nil || !ime.Pending() {
			t.Fatalf("Connect = %v, want a pending IME", err)
		}
		d.cfg.IME = ime
		res, err := d.Execute(context.Background(), webFill("مرحبا", "auto", replace))
		if errcode.CodeOf(err) != errcode.InputVerificationUnavailable {
			t.Errorf("replace=%v: err = %v, want INPUT_VERIFICATION_UNAVAILABLE", replace, err)
		}
		if !errors.Is(err, errIMENotReady) {
			t.Errorf("replace=%v: err = %v, want the keyboard's error as its cause", replace, err)
		}
		if f.clears != 0 || len(imeCmds(srv)) != 0 || len(f.taps) != 1 || !res.UsedCoordinates {
			t.Errorf("replace=%v: clears=%d commits=%d taps=%d usedCoords=%v, want one reported tap and nothing cleared",
				replace, f.clears, len(imeCmds(srv)), len(f.taps), res.UsedCoordinates)
		}
	}
}

// pendingIMEFill runs an auto fill whose set_text did not take, on a keyboard that starts late; onConnect runs when Fahis
// connects to it. Without answers the keyboard never starts.
func pendingIMEFill(t *testing.T, f *webFieldFake, replace, answers bool, onConnect func(dev *imeFakeDevice)) (driver.ActionResult, []imeCommand, error) {
	t.Helper()
	shortFillWaits(t)
	d, _ := newWebFillDriver(t, f, true)
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000, dropBefore: 1 << 30}
	ime, _ := newTestIME(t, dev, srv)
	if err := ime.Connect(context.Background()); err == nil || !ime.Pending() {
		t.Fatalf("Connect = %v, want a pending IME", err)
	}
	if answers {
		srv.mu.Lock()
		srv.dropBefore = 0
		srv.mu.Unlock()
	}
	dial := ime.dial
	ime.dial = func(ctx context.Context, addr string) (net.Conn, error) { onConnect(dev); return dial(ctx, addr) }
	d.cfg.IME = ime
	res, err := d.Execute(context.Background(), webFill("new", "auto", replace))
	return res, srv.commands(), err
}

// The app can change the field while Fahis waits for a keyboard that starts late, so the field is read again before the
// fallback edits it.
func TestFillAuto_FieldChangedDuringLateConnect(t *testing.T) {
	for _, tc := range []struct {
		name     string
		replace  bool
		silent   bool
		now      string
		verified bool
	}{
		{name: "replace: the text arrived", replace: true, now: "new", verified: true},
		{name: "append: the text arrived", now: "oldnew", verified: true},
		{name: "replace: the text arrived, no keyboard", replace: true, silent: true, now: "new", verified: true},
		{name: "append: the text arrived, no keyboard", silent: true, now: "oldnew", verified: true},
		{name: "append: other content of the same length", now: "was"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &webFieldFake{setTextNoop: true, text: "old", shown: "old"}
			res, cmds, err := pendingIMEFill(t, f, tc.replace, !tc.silent, func(*imeFakeDevice) {
				f.mu.Lock()
				f.text, f.shown = tc.now, tc.now
				f.mu.Unlock()
			})
			if tc.verified {
				if err != nil || res.Verification != driver.VerificationVerified || res.InputMode != "set_text" {
					t.Errorf("res = %+v, err = %v, want a verified set_text", res, err)
				}
			} else if errcode.CodeOf(err) != errcode.InputVerificationUnavailable {
				t.Errorf("err = %v, want INPUT_VERIFICATION_UNAVAILABLE", err)
			}
			if f.clears != 0 || len(cmds) != 0 || f.text != tc.now {
				t.Errorf("clears=%d commits=%d text=%q, want the field left as it is", f.clears, len(cmds), f.text)
			}
		})
	}
}

// A keyboard that refuses the session token is reported as that, not as a text that did not match.
func TestFillAuto_LateConnectRefused_KeepsPolicyDenied(t *testing.T) {
	for _, replace := range []bool{true, false} {
		f := &webFieldFake{setTextNoop: true, text: "old", shown: "old"}
		res, cmds, err := pendingIMEFill(t, f, replace, true, func(dev *imeFakeDevice) {
			dev.mu.Lock()
			dev.token = nil
			dev.mu.Unlock()
		})
		if errcode.CodeOf(err) != errcode.PolicyDenied || res.Outcome != driver.OutcomeFailed {
			t.Errorf("replace=%v: res = %+v, err = %v, want POLICY_DENIED, failed", replace, res, err)
		}
		if f.clears != 0 || len(cmds) != 0 {
			t.Errorf("replace=%v: clears=%d commits=%d, want none", replace, f.clears, len(cmds))
		}
	}
}

func TestDriver_Execute_FillClearNotVerifiable_NoIMECommit(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
	}
	ime, _, imeSrv := newConnectedTestIME(t)

	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/wd/hub/session/sess-1/element/el-user/attribute/focused":
			writeUIA2JSON(w, "true")
		case "/wd/hub/session/sess-1/element/el-user/attribute/class":
			writeUIA2JSON(w, "android.widget.EditText")
		case "/wd/hub/session/sess-1/element/el-user/attribute/password":
			writeUIA2JSON(w, "false")
		case "/wd/hub/session/sess-1/element/el-user/value":
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/element/el-user/clear":
			writeUIA2JSON(w, nil)
		case "/wd/hub/session/sess-1/element/el-user/text":
			// Never clears!
			writeUIA2JSON(w, "stubborn-text")
		default:
			http.NotFound(w, r)
		}
	})

	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2, IME: ime})
	_, err := d.Execute(context.Background(), driver.ResolvedAction{
		Kind:      driver.KindFill,
		Window:    "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
		Handle:    "el-user",
		Text:      "مرحبا",
		Replace:   true,
		InputMode: "auto",
	})
	if errcode.CodeOf(err) != errcode.InputVerificationUnavailable {
		t.Fatalf("err = %v, want INPUT_VERIFICATION_UNAVAILABLE", err)
	}
	imeSrv.mu.Lock()
	nCommits := len(imeSrv.cmds)
	imeSrv.mu.Unlock()
	if nCommits != 0 {
		t.Fatalf("IME received %d commits when clear was not verifiable, want 0", nCommits)
	}
}

func TestDriver_Execute_FillPassword_UnavailableVerification(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
	}

	for _, tc := range []struct {
		name     string
		secret   bool
		pwAttr   string
		wantAttr bool
	}{
		{name: "password attribute true", secret: false, pwAttr: "true", wantAttr: true},
		{name: "secret flag true", secret: true, pwAttr: "false", wantAttr: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var textCalled, attrCalled, clicked bool
			uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/wd/hub/session/sess-1/element/el-pw/attribute/class":
					writeUIA2JSON(w, "android.widget.EditText")
				case "/wd/hub/session/sess-1/element/el-pw/attribute/password":
					attrCalled = true
					writeUIA2JSON(w, tc.pwAttr)
				case "/wd/hub/session/sess-1/element/el-pw/attribute/focused":
					writeUIA2JSON(w, strconv.FormatBool(clicked))
				case "/wd/hub/session/sess-1/element/el-pw/attribute/focusable":
					writeUIA2JSON(w, "true")
				case "/wd/hub/session/sess-1/element/el-pw/click":
					clicked = true
					writeUIA2JSON(w, nil)
				case "/wd/hub/session/sess-1/element/el-pw/value":
					writeUIA2JSON(w, nil)
				case "/wd/hub/session/sess-1/element/el-pw/text":
					textCalled = true
					writeUIA2JSON(w, "••••")
				default:
					http.NotFound(w, r)
				}
			})

			d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2})
			res, err := d.Execute(context.Background(), driver.ResolvedAction{
				Kind:      driver.KindFill,
				Window:    "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
				Handle:    "el-pw",
				Text:      "s3cr3t",
				Secret:    tc.secret,
				Replace:   true,
				InputMode: "auto",
			})
			if err != nil {
				t.Fatalf("Execute password fill: %v", err)
			}
			if res.Outcome != driver.OutcomeConfirmed || res.Verification != driver.VerificationUnavailable {
				t.Errorf("res = %+v, want confirmed/unavailable", res)
			}
			if textCalled {
				t.Errorf("Text(handle) was called on a password/secret field")
			}
			if attrCalled != tc.wantAttr {
				t.Errorf("attrCalled = %v, want %v", attrCalled, tc.wantAttr)
			}
			// Gap audit L5: an unfocused protected field is focused before set_text, like any other field.
			if !clicked {
				t.Errorf("the unfocused protected field was not clicked before set_text")
			}
		})
	}
}

func TestDriver_Execute_TimeoutAfterDispatch_UncertainOutcome(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, _ []string) ([]byte, []byte, error) { return dumpsys, nil, nil },
	}

	var reqCount atomic.Int32
	unblock := make(chan struct{})
	defer close(unblock)

	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wd/hub/session/sess-1/element/el-1/click" {
			reqCount.Add(1)
			<-unblock
			writeUIA2JSON(w, nil)
			return
		}
		http.NotFound(w, r)
	})

	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	res, err := d.Execute(ctx, driver.ResolvedAction{
		Kind:   driver.KindTap,
		Window: "dev.pinsay.fahis.demo.nativeapp/dev.pinsay.fahis.demo.nativeapp.MainActivity",
		Handle: "el-1",
	})
	if err == nil {
		t.Fatal("expected UNCERTAIN_OUTCOME")
	}
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.UncertainOutcome || e.Outcome != errcode.Unknown {
		t.Fatalf("err = %v, want UNCERTAIN_OUTCOME/unknown", err)
	}
	if res.Outcome != driver.OutcomeUnknown {
		t.Errorf("res.Outcome = %q, want unknown", res.Outcome)
	}
	if got := reqCount.Load(); got != 1 {
		t.Fatalf("request count = %d, want exactly 1 (never re-sent)", got)
	}
}

func TestDriver_Execute_PressKey_Launch_Terminate(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			if strings.Contains(strings.Join(args, " "), "dumpsys window windows") {
				return dumpsys, nil, nil
			}
			return nil, nil, nil
		},
	}

	var keycodes []int
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wd/hub/session/sess-1/appium/device/press_keycode" {
			var body struct {
				Keycode int `json:"keycode"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			keycodes = append(keycodes, body.Keycode)
			writeUIA2JSON(w, nil)
			return
		}
		http.NotFound(w, r)
	})

	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2, AppID: "dev.pinsay.fahis.demo.nativeapp"})

	if _, err := d.Execute(context.Background(), driver.ResolvedAction{
		Kind:   driver.KindPressKey,
		Key:    "SELECT",
		Repeat: 2,
	}); err != nil {
		t.Fatalf("PressKey: %v", err)
	}
	if len(keycodes) != 2 || keycodes[0] != 23 || keycodes[1] != 23 {
		t.Errorf("keycodes = %v, want [23 23]", keycodes)
	}

	if _, err := d.Execute(context.Background(), driver.ResolvedAction{
		Kind:      driver.KindLaunch,
		TargetApp: "dev.pinsay.fahis.demo.nativeapp",
	}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if _, err := d.Execute(context.Background(), driver.ResolvedAction{
		Kind:      driver.KindTerminate,
		TargetApp: "dev.pinsay.fahis.demo.nativeapp",
	}); err != nil {
		t.Fatalf("Terminate: %v", err)
	}

	calls := runner.allCalls()
	var sawLaunch, sawStop bool
	for _, c := range calls {
		joined := strings.Join(c, " ")
		if strings.Contains(joined, "monkey -p dev.pinsay.fahis.demo.nativeapp -c android.intent.category.LAUNCHER 1") {
			sawLaunch = true
		}
		if strings.Contains(joined, "am force-stop dev.pinsay.fahis.demo.nativeapp") {
			sawStop = true
		}
	}
	if !sawLaunch || !sawStop {
		t.Errorf("sawLaunch=%v sawStop=%v, calls=%v", sawLaunch, sawStop, calls)
	}
}

func TestDriver_Screenshot_PrimaryAndFallback(t *testing.T) {
	adbPNG := makeTestPNG(t, 108, 240)
	uiaPNG := makeTestPNG(t, 54, 120)

	t.Run("adb exec-out primary", func(t *testing.T) {
		runner := &driverFakeRunner{
			handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
				if strings.Contains(strings.Join(args, " "), "exec-out screencap -p") {
					return adbPNG, nil, nil
				}
				return nil, nil, errors.New("unexpected")
			},
		}
		d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580"})
		img, err := d.Screenshot(context.Background())
		if err != nil {
			t.Fatalf("Screenshot: %v", err)
		}
		if img.Width != 108 || img.Height != 240 || !bytes.Equal(img.PNG, adbPNG) {
			t.Errorf("img = %dx%d (%d bytes)", img.Width, img.Height, len(img.PNG))
		}
	})

	t.Run("UIA2 fallback on adb failure", func(t *testing.T) {
		runner := &driverFakeRunner{
			handler: func(_ context.Context, _ []string) ([]byte, []byte, error) {
				return nil, []byte("screencap failed"), errors.New("exit 1")
			},
		}
		uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/wd/hub/session/sess-1/screenshot" {
				writeUIA2JSON(w, base64.StdEncoding.EncodeToString(uiaPNG))
				return
			}
			http.NotFound(w, r)
		})
		d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", UIA2: uia2})
		img, err := d.Screenshot(context.Background())
		if err != nil {
			t.Fatalf("Screenshot fallback: %v", err)
		}
		if img.Width != 54 || img.Height != 120 || !bytes.Equal(img.PNG, uiaPNG) {
			t.Errorf("img = %dx%d (%d bytes)", img.Width, img.Height, len(img.PNG))
		}
	})
}

func TestDriver_Close_JoinsErrorsAndRunsAllSteps(t *testing.T) {
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.Contains(joined, "forward --no-rebind"):
				return nil, nil, nil
			case strings.Contains(joined, "forward --list"):
				return []byte("emulator-5580 tcp:18080 tcp:6790\n"), nil, nil
			case strings.Contains(joined, "forward --remove"):
				return nil, nil, nil
			}
			return nil, nil, nil
		},
	}
	adb := NewADB("adb", runner)
	if err := adb.Forward(context.Background(), "emulator-5580", "tcp:18080", "tcp:6790"); err != nil {
		t.Fatalf("Forward: %v", err)
	}
	ime, dev, _ := newConnectedTestIME(t)

	stopErr := errors.New("stop uia2 failed")
	var stopCalled bool
	d := New(Config{
		ADB:    adb,
		Serial: "emulator-5580",
		StopUIA2: func(context.Context) error {
			stopCalled = true
			return stopErr
		},
		IME: ime,
	})

	err := d.Close(context.Background())
	if !errors.Is(err, stopErr) {
		t.Fatalf("Close err = %v, want stopErr joined", err)
	}
	if !stopCalled {
		t.Error("StopUIA2 was not called")
	}
	if len(dev.forwards) != 0 {
		t.Errorf("IME forward not removed: %v", dev.forwards)
	}
	adb.mu.Lock()
	remaining := len(adb.owned)
	adb.mu.Unlock()
	if remaining != 0 {
		t.Errorf("owned adb forwards not removed: %d", remaining)
	}
}

func TestUISelector_EscapingAndEmpty(t *testing.T) {
	if _, ok := uiSelector(driver.Locator{}); ok {
		t.Fatal("empty locator should return ok=false")
	}
	if _, ok := uiSelector(driver.Locator{AccessibilityID: "foo", Text: "bar"}); ok {
		t.Fatal("AccessibilityID and Text alone should return ok=false (neither goes into the selector)")
	}
	sel, ok := uiSelector(driver.Locator{
		ResourceID:      `com.app:id/foo`,
		AccessibilityID: `say "hi"`,
		Text:            `a\b`,
		Class:           `android.widget.Button`,
	})
	if !ok {
		t.Fatal("expected ok=true")
	}
	want := `new UiSelector().resourceId("com.app:id/foo").className("android.widget.Button")`
	if sel != want {
		t.Errorf("sel = %q, want %q", sel, want)
	}
}

func TestIMERestore_MismatchedRecordLeavesForwardUntouched(t *testing.T) {
	ime, dev, _ := newConnectedTestIME(t)
	recPath, err := imeRecordPath(ime.recoveryDir, ime.serial, ime.userID)
	if err != nil {
		t.Fatal(err)
	}
	// Write a record belonging to another device at this device's path.
	if err := writeIMERecord(recPath, imeRecord{
		V:               1,
		Serial:          "other-serial",
		UserID:          0,
		PreviousDefault: "com.android.inputmethod.latin/.LatinIME",
	}); err != nil {
		t.Fatal(err)
	}

	err = ime.Restore(context.Background())
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("Restore err = %v, want POLICY_DENIED", err)
	}
	if len(dev.forwards) != 1 {
		t.Fatalf("mismatched Restore removed forward: forwards=%v", dev.forwards)
	}
	if ime.conn == nil {
		t.Fatal("mismatched Restore closed connection")
	}
}

func TestCurrentFocus_FallsBackToDisplaysOnAPI37(t *testing.T) {
	displays, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "android", "adb", "dumpsys_window_displays_api37.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			joined := strings.Join(args, " ")
			calls = append(calls, joined)
			switch {
			case strings.Contains(joined, "dumpsys window windows"):
				return []byte("WINDOW MANAGER WINDOWS (dumpsys window windows)\n  Window #0 Window{abc u0 NavigationBar0}:\n"), nil, nil
			case strings.Contains(joined, "dumpsys window displays"):
				return displays, nil, nil
			}
			return nil, nil, nil
		},
	}
	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580"})
	app, win, err := d.currentFocus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if app != "dev.pinsay.fahis.demo" || win != "dev.pinsay.fahis.demo/dev.pinsay.fahis.demo.MainActivity" {
		t.Errorf("currentFocus = %q, %q; want the demo package and its MainActivity window", app, win)
	}
	if len(calls) != 2 {
		t.Errorf("adb calls = %q, want windows then displays", calls)
	}
}

func TestCurrentFocus_WindowsSectionWinsWithoutSecondCall(t *testing.T) {
	calls := 0
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			calls++
			return []byte("  mCurrentFocus=Window{123 u0 com.example/com.example.Main}\n"), nil, nil
		},
	}
	d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580"})
	app, _, err := d.currentFocus(context.Background())
	if err != nil || app != "com.example" || calls != 1 {
		t.Errorf("app=%q err=%v calls=%d; want com.example, nil, 1", app, err, calls)
	}
}

func adbMutationRunner(dumpsys []byte, mutate func(ctx context.Context) ([]byte, []byte, error), n *atomic.Int32) *driverFakeRunner {
	return &driverFakeRunner{
		handler: func(ctx context.Context, args []string) ([]byte, []byte, error) {
			joined := strings.Join(args, " ")
			if strings.Contains(joined, "monkey") || strings.Contains(joined, "force-stop") {
				n.Add(1)
				return mutate(ctx)
			}
			return dumpsys, nil, nil
		},
	}
}

func TestDriver_ADBMutation_OutcomeCertainty(t *testing.T) {
	dumpsys := readDumpsysFixture(t)
	cases := []struct {
		name        string
		mutate      func(cancel context.CancelFunc) func(ctx context.Context) ([]byte, []byte, error)
		wantUnknown bool
	}{
		{"cancel during command", func(cancel context.CancelFunc) func(context.Context) ([]byte, []byte, error) {
			return func(ctx context.Context) ([]byte, []byte, error) {
				cancel()
				<-ctx.Done()
				return nil, nil, ctx.Err()
			}
		}, true},
		{"transport error after start", func(context.CancelFunc) func(context.Context) ([]byte, []byte, error) {
			return func(context.Context) ([]byte, []byte, error) {
				return nil, []byte("error: closed"), errors.New("exit status 1")
			}
		}, true},
		{"start failure", func(context.CancelFunc) func(context.Context) ([]byte, []byte, error) {
			return func(context.Context) ([]byte, []byte, error) {
				return nil, nil, fmt.Errorf("%w: %w", ErrNotStarted, errors.New("exec: adb: not found"))
			}
		}, false},
	}
	for _, kind := range []driver.ActionKind{driver.KindLaunch, driver.KindTerminate} {
		for _, tc := range cases {
			t.Run(string(kind)+"/"+tc.name, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				var n atomic.Int32
				runner := adbMutationRunner(dumpsys, tc.mutate(cancel), &n)
				d := New(Config{ADB: NewADB("adb", runner), Serial: "emulator-5580", AppID: "dev.pinsay.fahis.demo.nativeapp"})
				res, err := d.Execute(ctx, driver.ResolvedAction{Kind: kind})
				if err == nil {
					t.Fatal("expected error")
				}
				e, ok := errcode.As(err)
				if !ok {
					t.Fatalf("err = %v, want errcode", err)
				}
				if tc.wantUnknown {
					if e.Code != errcode.UncertainOutcome || e.Outcome != errcode.Unknown || res.Outcome != driver.OutcomeUnknown {
						t.Errorf("code=%s outcome=%s res=%q, want UNCERTAIN_OUTCOME/unknown/unknown", e.Code, e.Outcome, res.Outcome)
					}
				} else {
					if e.Outcome != errcode.NotStarted || res.Outcome == driver.OutcomeUnknown {
						t.Errorf("outcome=%s res=%q, want not_started and not unknown", e.Outcome, res.Outcome)
					}
				}
				if got := n.Load(); got != 1 {
					t.Fatalf("dispatches = %d, want exactly 1", got)
				}
			})
		}
	}
}
