package android

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

type recordedReq struct {
	Method string
	Path   string
	Body   []byte
}

func newTestUIA2Server(t *testing.T, handler http.HandlerFunc) (*UIA2, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client := &UIA2{
		BaseURL:   srv.URL + "/wd/hub",
		Transport: srv.Client().Transport,
	}
	return client, srv
}

func TestUIA2ContractAllRoutes(t *testing.T) {
	var (
		mu   sync.Mutex
		reqs []recordedReq
	)

	pngPayload := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01, 0x02, 0x03}
	xmlPayload := `<hierarchy rotation="0"><node text="مرحبا"/></hierarchy>`

	client, _ := newTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		mu.Lock()
		reqs = append(reqs, recordedReq{Method: r.Method, Path: r.URL.Path, Body: body})
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/wd/hub/status":
			_, _ = w.Write([]byte(`{"value":{"ready":true,"message":"UiAutomator2 Server is ready"}}`))

		case r.Method == http.MethodPost && r.URL.Path == "/wd/hub/session":
			var got map[string]any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Errorf("CreateSession bad json: %v", err)
			}
			caps, ok := got["capabilities"].(map[string]any)
			if !ok {
				t.Errorf("CreateSession missing capabilities: %v", got)
			}
			if _, ok := caps["firstMatch"]; !ok {
				t.Errorf("CreateSession missing firstMatch: %v", caps)
			}
			if _, ok := caps["alwaysMatch"]; !ok {
				t.Errorf("CreateSession missing alwaysMatch: %v", caps)
			}
			_, _ = w.Write([]byte(`{"value":{"sessionId":"sid-123","capabilities":{"platformName":"Android"}}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/wd/hub/session/sid-123/source":
			resp, _ := json.Marshal(map[string]any{"value": xmlPayload})
			_, _ = w.Write(resp)

		case r.Method == http.MethodPost && r.URL.Path == "/wd/hub/session/sid-123/elements":
			var got map[string]any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Errorf("FindElements bad json: %v", err)
			}
			want := map[string]any{"strategy": "id", "selector": "com.app:id/btn", "context": ""}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("FindElements body = %#v, want %#v", got, want)
			}
			_, _ = w.Write([]byte(`{"value":[{"element-6066-11e4-a52e-4f735466cecf":"el-1"},{"ELEMENT":"el-2"}]}`))

		case r.Method == http.MethodPost && r.URL.Path == "/wd/hub/session/sid-123/element/el-1/click":
			_, _ = w.Write([]byte(`{"value":null}`))

		case r.Method == http.MethodPost && r.URL.Path == "/wd/hub/session/sid-123/element/el-1/clear":
			_, _ = w.Write([]byte(`{"value":null}`))

		case r.Method == http.MethodPost && r.URL.Path == "/wd/hub/session/sid-123/element/el-1/value":
			var got map[string]any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Errorf("SetText bad json: %v", err)
			}
			want := map[string]any{"text": "hello", "replace": true}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("SetText body = %#v, want %#v", got, want)
			}
			_, _ = w.Write([]byte(`{"value":null}`))

		case r.Method == http.MethodGet && r.URL.Path == "/wd/hub/session/sid-123/element/el-1/text":
			_, _ = w.Write([]byte(`{"value":"Sign in"}`))

		case r.Method == http.MethodGet && r.URL.Path == "/wd/hub/session/sid-123/element/el-1/rect":
			_, _ = w.Write([]byte(`{"value":{"x":10,"y":20,"width":300,"height":48}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/wd/hub/session/sid-123/element/el-1/attribute/content-desc":
			_, _ = w.Write([]byte(`{"value":"Submit button"}`))

		case r.Method == http.MethodPost && r.URL.Path == "/wd/hub/session/sid-123/actions":
			var got map[string]any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Errorf("Actions bad json: %v", err)
			}
			if _, ok := got["actions"]; !ok {
				t.Errorf("Actions body missing actions key: %v", got)
			}
			_, _ = w.Write([]byte(`{"value":null}`))

		case r.Method == http.MethodPost && r.URL.Path == "/wd/hub/session/sid-123/appium/device/press_keycode":
			var got map[string]any
			if err := json.Unmarshal(body, &got); err != nil {
				t.Errorf("PressKeyCode bad json: %v", err)
			}
			want := map[string]any{"keycode": float64(4)}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("PressKeyCode body = %#v, want %#v", got, want)
			}
			_, _ = w.Write([]byte(`{"value":null}`))

		case r.Method == http.MethodGet && r.URL.Path == "/wd/hub/session/sid-123/screenshot":
			resp, _ := json.Marshal(map[string]any{"value": base64.StdEncoding.EncodeToString(pngPayload)})
			_, _ = w.Write(resp)

		case r.Method == http.MethodGet && r.URL.Path == "/wd/hub/session/sid-123/appium/device/info":
			_, _ = w.Write([]byte(`{"value":{"manufacturer":"Google","model":"Pixel 8","apiVersion":"34"}}`))

		case r.Method == http.MethodGet && r.URL.Path == "/wd/hub/session/sid-123/window/current/size":
			_, _ = w.Write([]byte(`{"value":{"width":1080,"height":2400}}`))

		case r.Method == http.MethodDelete && r.URL.Path == "/wd/hub/session/sid-123":
			_, _ = w.Write([]byte(`{"value":null}`))

		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	ctx := context.Background()

	if err := client.Status(ctx); err != nil {
		t.Fatalf("Status: %v", err)
	}
	if err := client.CreateSession(ctx, map[string]any{"platformName": "Android"}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if client.SessionID != "sid-123" {
		t.Fatalf("SessionID = %q, want %q", client.SessionID, "sid-123")
	}

	rc, err := client.Source(ctx)
	if err != nil {
		t.Fatalf("Source: %v", err)
	}
	gotXML, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("read Source: %v", err)
	}
	if string(gotXML) != xmlPayload {
		t.Fatalf("Source = %q, want %q", string(gotXML), xmlPayload)
	}

	ids, err := client.FindElements(ctx, "id", "com.app:id/btn")
	if err != nil {
		t.Fatalf("FindElements: %v", err)
	}
	if !reflect.DeepEqual(ids, []string{"el-1", "el-2"}) {
		t.Fatalf("FindElements = %#v, want [el-1 el-2]", ids)
	}

	if err := client.Click(ctx, "el-1"); err != nil {
		t.Fatalf("Click: %v", err)
	}
	if err := client.Clear(ctx, "el-1"); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	if err := client.SetText(ctx, "el-1", "hello", true); err != nil {
		t.Fatalf("SetText: %v", err)
	}

	text, err := client.Text(ctx, "el-1")
	if err != nil {
		t.Fatalf("Text: %v", err)
	}
	if text != "Sign in" {
		t.Fatalf("Text = %q, want %q", text, "Sign in")
	}

	rect, err := client.Rect(ctx, "el-1")
	if err != nil {
		t.Fatalf("Rect: %v", err)
	}
	wantRect := Rect{X: 10, Y: 20, Width: 300, Height: 48}
	if rect != wantRect {
		t.Fatalf("Rect = %+v, want %+v", rect, wantRect)
	}

	attr, err := client.Attribute(ctx, "el-1", "content-desc")
	if err != nil {
		t.Fatalf("Attribute: %v", err)
	}
	if attr != "Submit button" {
		t.Fatalf("Attribute = %q, want %q", attr, "Submit button")
	}

	if err := client.Actions(ctx, TapAction(120, 340)); err != nil {
		t.Fatalf("Actions: %v", err)
	}
	if err := client.PressKeyCode(ctx, 4); err != nil {
		t.Fatalf("PressKeyCode: %v", err)
	}

	shot, err := client.Screenshot(ctx)
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	if !bytes.Equal(shot, pngPayload) {
		t.Fatalf("Screenshot bytes = %x, want %x", shot, pngPayload)
	}

	info, err := client.DeviceInfo(ctx)
	if err != nil {
		t.Fatalf("DeviceInfo: %v", err)
	}
	if info["model"] != "Pixel 8" {
		t.Fatalf("DeviceInfo model = %v, want Pixel 8", info["model"])
	}

	w, h, err := client.WindowSize(ctx)
	if err != nil {
		t.Fatalf("WindowSize: %v", err)
	}
	if w != 1080 || h != 2400 {
		t.Fatalf("WindowSize = (%d, %d), want (1080, 2400)", w, h)
	}

	if err := client.DeleteSession(ctx); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if client.SessionID != "" {
		t.Fatalf("SessionID after DeleteSession = %q, want empty", client.SessionID)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(reqs) != 16 {
		t.Fatalf("recorded %d requests, want 16", len(reqs))
	}
}

func TestUIA2ErrorMapping(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		wantCode   errcode.Code
	}{
		{
			name:       "no such element",
			statusCode: http.StatusNotFound,
			body:       `{"value":{"error":"no such element","message":"An element could not be located"}}`,
			wantCode:   errcode.ElementNotFound,
		},
		{
			name:       "stale element reference",
			statusCode: http.StatusNotFound,
			body:       `{"value":{"error":"stale element reference","message":"element is no longer attached"}}`,
			wantCode:   errcode.StaleReference,
		},
		{
			name:       "invalid argument",
			statusCode: http.StatusBadRequest,
			body:       `{"value":{"error":"invalid argument","message":"bad selector"}}`,
			wantCode:   errcode.InvalidInput,
		},
		{
			name:       "unknown w3c error",
			statusCode: http.StatusInternalServerError,
			body:       `{"value":{"error":"unknown error","message":"uiautomator crashed"}}`,
			wantCode:   errcode.DriverError,
		},
		{
			name:       "non-JSON 200",
			statusCode: http.StatusOK,
			body:       `<html>not json</html>`,
			wantCode:   errcode.DriverError,
		},
		{
			name:       "HTTP 502 plain text",
			statusCode: http.StatusBadGateway,
			body:       `bad gateway`,
			wantCode:   errcode.DriverError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := newTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			})
			client.SessionID = "sid-err"

			_, err := client.Text(context.Background(), "el-1")
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			if got := errcode.CodeOf(err); got != tc.wantCode {
				t.Fatalf("CodeOf(err) = %s, want %s (err=%v)", got, tc.wantCode, err)
			}
		})
	}
}

func TestUIA2Timeouts(t *testing.T) {
	release := make(chan struct{})
	client, srv := newTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer func() {
		close(release)
		srv.Close()
	}()
	client.SessionID = "sid-timeout"

	mutatingCalls := []struct {
		name string
		call func(context.Context) error
	}{
		{"Click", func(ctx context.Context) error { return client.Click(ctx, "el-1") }},
		{"Clear", func(ctx context.Context) error { return client.Clear(ctx, "el-1") }},
		{"SetText", func(ctx context.Context) error { return client.SetText(ctx, "el-1", "hi", false) }},
		{"Actions", func(ctx context.Context) error { return client.Actions(ctx, TapAction(1, 2)) }},
		{"PressKeyCode", func(ctx context.Context) error { return client.PressKeyCode(ctx, 4) }},
	}

	for _, tc := range mutatingCalls {
		t.Run("mutating_"+tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()

			err := tc.call(ctx)
			if err == nil {
				t.Fatalf("expected timeout error, got nil")
			}
			e, ok := errcode.As(err)
			if !ok {
				t.Fatalf("expected *errcode.Error, got %T: %v", err, err)
			}
			if e.Code != errcode.UncertainOutcome {
				t.Fatalf("code = %s, want %s", e.Code, errcode.UncertainOutcome)
			}
			if e.Outcome != errcode.Unknown {
				t.Fatalf("outcome = %s, want %s", e.Outcome, errcode.Unknown)
			}
		})
	}

	readCalls := []struct {
		name string
		call func(context.Context) error
	}{
		{"Status", func(ctx context.Context) error { return client.Status(ctx) }},
		{"Text", func(ctx context.Context) error { _, err := client.Text(ctx, "el-1"); return err }},
		{"Source", func(ctx context.Context) error { _, err := client.Source(ctx); return err }},
	}

	for _, tc := range readCalls {
		t.Run("read_"+tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()

			err := tc.call(ctx)
			if err == nil {
				t.Fatalf("expected timeout error, got nil")
			}
			e, ok := errcode.As(err)
			if !ok {
				t.Fatalf("expected *errcode.Error, got %T: %v", err, err)
			}
			if e.Code != errcode.ActionTimeout {
				t.Fatalf("code = %s, want %s", e.Code, errcode.ActionTimeout)
			}
			if e.Outcome != errcode.NotStarted {
				t.Fatalf("outcome = %s, want %s", e.Outcome, errcode.NotStarted)
			}
		})
	}
}

func TestUIA2SetTextArabicByteExact(t *testing.T) {
	const arabic = "مرحبا بالعالم — اختبار النص العربي ١٢٣٤٥"
	var gotText string
	var gotReplace bool
	var rawBody []byte

	client, _ := newTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		var err error
		rawBody, err = io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		var payload struct {
			Text    string `json:"text"`
			Replace bool   `json:"replace"`
		}
		if err := json.Unmarshal(rawBody, &payload); err != nil {
			t.Errorf("unmarshal body: %v", err)
		}
		gotText = payload.Text
		gotReplace = payload.Replace
		_, _ = w.Write([]byte(`{"value":null}`))
	})
	client.SessionID = "sid-ar"

	if err := client.SetText(context.Background(), "el-ar", arabic, false); err != nil {
		t.Fatalf("SetText: %v", err)
	}
	if !bytes.Equal([]byte(gotText), []byte(arabic)) {
		t.Fatalf("received text bytes = %x, want %x", []byte(gotText), []byte(arabic))
	}
	if !bytes.Contains(rawBody, []byte(arabic)) {
		t.Fatalf("raw JSON body did not contain exact UTF-8 Arabic bytes: %s", string(rawBody))
	}
	if gotReplace {
		t.Fatalf("replace = true, want false")
	}
}

func TestUIA2SourceSizeLimit(t *testing.T) {
	client, _ := newTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":"`))
		chunk := bytes.Repeat([]byte("a"), 64<<10)
		// Write > 8 MiB of content.
		for i := 0; i < (8<<20)/(64<<10)+2; i++ {
			_, _ = w.Write(chunk)
		}
		_, _ = w.Write([]byte(`"}`))
	})
	client.SessionID = "sid-big"

	_, err := client.Source(context.Background())
	if err == nil {
		t.Fatalf("expected error for >8 MiB source, got nil")
	}
	if got := errcode.CodeOf(err); got != errcode.DriverError {
		t.Fatalf("CodeOf(err) = %s, want %s (err=%v)", got, errcode.DriverError, err)
	}
}

func TestUIA2GesturesGolden(t *testing.T) {
	cases := []struct {
		name    string
		golden  string
		actions []map[string]any
	}{
		{
			name:    "tap",
			golden:  "actions_tap.json",
			actions: TapAction(120, 340),
		},
		{
			name:    "long_press",
			golden:  "actions_long_press.json",
			actions: LongPressAction(200, 400, 800),
		},
		{
			name:    "swipe",
			golden:  "actions_swipe.json",
			actions: SwipeAction(540, 1800, 540, 400, 350),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotBytes, err := json.MarshalIndent(tc.actions, "", "  ")
			if err != nil {
				t.Fatalf("marshal actions: %v", err)
			}
			got := strings.TrimSpace(string(gotBytes))

			goldenPath := filepath.Join("..", "..", "..", "testdata", "android", "uia2", tc.golden)
			wantBytes, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden %s: %v", goldenPath, err)
			}
			want := strings.TrimSpace(string(wantBytes))

			if got != want {
				t.Fatalf("gesture JSON mismatch for %s:\ngot:\n%s\nwant:\n%s", tc.name, got, want)
			}
		})
	}
}
