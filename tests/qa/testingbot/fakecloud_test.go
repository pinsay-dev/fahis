package qatestingbot

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCloud is qa's own fake TestingBot: the Appium hub (/wd/hub) and the REST API (/v1) on one loopback server.
// It behaves as the lead's live spike found TestingBot behaves (PLAN § Spike findings): HTTP Basic auth, W3C
// envelopes with extra members, a create request that queues with no answer when nothing is free, 404 with no
// value member for an ended session, and 403 "is not allowed" for mobile: shell commands outside dumpsys / input /
// pm clear. The app on the device is a small login screen whose state changes with the commands it gets.
type fakeCloud struct {
	*httptest.Server
	t testing.TB

	mu sync.Mutex
	// Key, Secret are the credentials the fake accepts.
	Key, Secret string
	User        map[string]any   // GET /v1/user
	Devices     []map[string]any // GET /v1/devices
	TestDBID    int              // GET /v1/tests/{sid} -> id (dashboard link)

	// CreateHang makes POST /wd/hub/session never answer (queue: no device free / concurrency limit in use).
	CreateHang bool
	// CreateError, when set, is the status and body of the answer to POST /wd/hub/session.
	CreateError     int
	CreateErrorBody string
	// GoneAfter > 0 ends the session after that many session commands: later ones get 404 with no value (spike #5).
	GoneAfter int
	// CorruptFill makes the field keep a different text than the one sent (readback mismatch, AC11).
	CorruptFill bool

	// Recorded.
	Requests   []rec
	Creates    []map[string]any // the firstMatch capability maps of POST /wd/hub/session
	Deletes    []string         // session ids deleted
	Uploads    [][]byte         // file bytes of POST /v1/storage
	Updates    []url.Values     // forms of PUT /v1/tests/{sid}
	UpdateSIDs []string
	Scripts    []map[string]any // execute/sync bodies {script, args}
	Values     []string         // texts sent to element/value
	focused    string           // the field a click focused, as on a device (attribute/focused, source)
	KeyCodes   []int
	Actions    int // POST /actions
	Live       int // sessions open now
	MaxLive    int // most sessions open at once

	nextSID int
	cmds    map[string]int // session commands per sid
	gone    map[string]bool
	app     appState
}

// rec is one request.
type rec struct {
	Method, Path string
	Body         string
	AuthOK       bool
}

// appState is the demo login screen.
type appState struct {
	User, Password, Echo string
	Foreground           bool
}

// newFakeCloud starts the fake with qa's credentials, a free trial account and two Android devices (one free).
func newFakeCloud(t testing.TB) *fakeCloud {
	c := &fakeCloud{
		t:      t,
		Key:    qaKey,
		Secret: qaSecret,
		User: map[string]any{
			"plan": "Free Trial", "max_concurrent_mobile": 1, "seconds": 3360, "unlimited": false,
			"out_of_minutes": false, "first_name": "qa",
		},
		Devices: []map[string]any{
			{"id": 23, "name": "Galaxy S23", "model_number": "SM-S911B", "platform_name": "Android", "version": "13.0", "resolution": "1080x2340", "available": true},
			{"id": 46, "name": "Pixel 8", "model_number": "GKWS6", "platform_name": "Android", "version": "17.0", "resolution": "1080x2400", "available": false},
			{"id": 71, "name": "iPhone 15", "model_number": "A3090", "platform_name": "iOS", "version": "18.2", "resolution": "1179x2556", "available": true},
		},
		TestDBID: 56214036,
		cmds:     map[string]int{},
		gone:     map[string]bool{},
		app:      appState{Foreground: true},
	}
	c.Server = httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(c.Close)
	cloudsMu.Lock()
	clouds = append(clouds, c)
	cloudsMu.Unlock()
	return c
}

// clouds are every fake started; settleClouds locks and unlocks each, so a test reading recorded fields after a
// fahis process has exited sees every write the handlers made (a happens-before edge for the race detector).
var (
	cloudsMu sync.Mutex
	clouds   []*fakeCloud
)

func settleClouds() {
	cloudsMu.Lock()
	defer cloudsMu.Unlock()
	for _, c := range clouds {
		c.mu.Lock()
		//lint:ignore SA2001 an empty critical section is the point: it orders the handler writes before the reads
		c.mu.Unlock()
	}
}

func (c *fakeCloud) HubURL() string { return c.URL + "/wd/hub" }
func (c *fakeCloud) APIURL() string { return c.URL + "/v1" }

// snapshot returns a copy of the recorded requests.
func (c *fakeCloud) reqs() []rec {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]rec(nil), c.Requests...)
}

// count returns how many recorded requests have this method and a path with this prefix.
func (c *fakeCloud) count(method, prefix string) int {
	n := 0
	for _, r := range c.reqs() {
		if r.Method == method && strings.HasPrefix(r.Path, prefix) {
			n++
		}
	}
	return n
}

// sessionCreates is the number of POST /wd/hub/session.
func (c *fakeCloud) sessionCreates() int {
	n := 0
	for _, r := range c.reqs() {
		if r.Method == http.MethodPost && r.Path == "/wd/hub/session" {
			n++
		}
	}
	return n
}

func (c *fakeCloud) lock() func() { c.mu.Lock(); return c.mu.Unlock }

func (c *fakeCloud) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	user, pass, ok := r.BasicAuth()
	authOK := ok && user == c.Key && pass == c.Secret
	rb := string(body)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		rb = "<multipart>"
	}
	c.mu.Lock()
	c.Requests = append(c.Requests, rec{Method: r.Method, Path: r.URL.Path, Body: rb, AuthOK: authOK})
	c.mu.Unlock()

	switch {
	case strings.HasPrefix(r.URL.Path, "/v1/"):
		if !authOK {
			writeJSON(w, 401, map[string]any{"error": "unauthorized"})
			return
		}
		c.serveAPI(w, r, body)
	case strings.HasPrefix(r.URL.Path, "/wd/hub"):
		if !authOK {
			writeJSON(w, 401, map[string]any{
				"message": "Please include your client_key and client_secret parameters in your capabilities.",
				"value":   map[string]any{"error": "session not created", "message": "Please include your client_key and client_secret"},
			})
			return
		}
		c.serveHub(w, r, body)
	default:
		http.NotFound(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// --- REST API ---

func (c *fakeCloud) serveAPI(w http.ResponseWriter, r *http.Request, body []byte) {
	p := strings.TrimPrefix(r.URL.Path, "/v1")
	switch {
	case r.Method == http.MethodGet && p == "/user":
		defer c.lock()()
		writeJSON(w, 200, c.User)
	case r.Method == http.MethodGet && (p == "/devices" || p == "/devices/available"):
		defer c.lock()()
		var out []map[string]any
		for _, d := range c.Devices {
			if p == "/devices/available" && d["available"] != true {
				continue
			}
			out = append(out, d)
		}
		writeJSON(w, 200, out)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/devices/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(p, "/devices/"))
		defer c.lock()()
		for _, d := range c.Devices {
			if d["id"] == id {
				writeJSON(w, 200, d)
				return
			}
		}
		writeJSON(w, 404, map[string]any{"error": "device not found"})
	case r.Method == http.MethodPost && p == "/storage":
		file := readMultipartFile(r, body)
		defer c.lock()()
		c.Uploads = append(c.Uploads, file)
		writeJSON(w, 201, map[string]any{"app_url": fmt.Sprintf("tb://qa-upload-%d", len(c.Uploads))})
	case r.Method == http.MethodPut && strings.HasPrefix(p, "/tests/"):
		form, _ := url.ParseQuery(string(body))
		defer c.lock()()
		c.Updates = append(c.Updates, form)
		c.UpdateSIDs = append(c.UpdateSIDs, strings.TrimPrefix(p, "/tests/"))
		writeJSON(w, 200, map[string]any{"success": true})
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/tests/"):
		defer c.lock()()
		writeJSON(w, 200, map[string]any{"id": c.TestDBID, "session_id": strings.TrimPrefix(p, "/tests/"), "success": true})
	default:
		writeJSON(w, 404, map[string]any{"error": "not found"})
	}
}

func readMultipartFile(r *http.Request, body []byte) []byte {
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return nil
	}
	mr := multipart.NewReader(strings.NewReader(string(body)), params["boundary"])
	for {
		part, err := mr.NextPart()
		if err != nil {
			return nil
		}
		if part.FormName() == "file" {
			b, _ := io.ReadAll(part)
			return b
		}
	}
}

// --- Appium hub ---

const elemKey = "element-6066-11e4-a52e-4f735466cecf"

// elements of the login screen: id -> resource id, class, bounds.
var screen = []struct {
	ID, Name, Class string
	X1, Y1, X2, Y2  int
	Clickable       bool
}{
	{"e-user", "user", "android.widget.EditText", 96, 400, 984, 540, true},
	{"e-password", "password", "android.widget.EditText", 96, 580, 984, 720, true},
	{"e-login", "login", "android.widget.Button", 96, 780, 984, 920, true},
	{"e-echo", "echo", "android.widget.TextView", 96, 980, 984, 1080, false},
}

func rid(name string) string { return appID + ":id/" + name }

// hubOK writes a W3C success envelope with the extra members TestingBot adds (spike #3).
func hubOK(w http.ResponseWriter, sid string, value any) {
	writeJSON(w, 200, map[string]any{"value": value, "sessionId": sid, "status": 0, "state": "success", "hCode": 1})
}

func hubErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"status": 13, "value": map[string]any{"error": code, "message": msg}})
}

var sessionPath = regexp.MustCompile(`^/wd/hub/session/([^/]+)(/.*)?$`)

func (c *fakeCloud) serveHub(w http.ResponseWriter, r *http.Request, body []byte) {
	p := r.URL.Path
	if p == "/wd/hub/status" {
		hubOK(w, "", map[string]any{"ready": true})
		return
	}
	if r.Method == http.MethodPost && p == "/wd/hub/session" {
		c.createSession(w, r, body)
		return
	}
	m := sessionPath.FindStringSubmatch(p)
	if m == nil {
		http.NotFound(w, r)
		return
	}
	sid, rest := m[1], m[2]
	c.mu.Lock()
	c.cmds[sid]++
	if c.GoneAfter > 0 && c.cmds[sid] > c.GoneAfter {
		c.gone[sid] = true
	}
	gone := c.gone[sid]
	c.mu.Unlock()
	if gone {
		// TestingBot's ended-session answer has no value member (spike #5).
		writeJSON(w, 404, map[string]any{"message": "Session " + sid + " ended because it was idle for too long (idleTimeout 120 s)."})
		return
	}
	if r.Method == http.MethodDelete && rest == "" {
		defer c.lock()()
		c.Deletes = append(c.Deletes, sid)
		c.Live--
		c.gone[sid] = true
		hubOK(w, sid, nil)
		return
	}
	c.sessionCommand(w, r.Method, sid, rest, body)
}

func (c *fakeCloud) createSession(w http.ResponseWriter, r *http.Request, body []byte) {
	var req struct {
		Capabilities struct {
			AlwaysMatch map[string]any   `json:"alwaysMatch"`
			FirstMatch  []map[string]any `json:"firstMatch"`
		} `json:"capabilities"`
	}
	_ = json.Unmarshal(body, &req)
	caps := map[string]any{}
	for k, v := range req.Capabilities.AlwaysMatch {
		caps[k] = v
	}
	if len(req.Capabilities.FirstMatch) > 0 {
		for k, v := range req.Capabilities.FirstMatch[0] {
			caps[k] = v
		}
	}
	c.mu.Lock()
	c.Creates = append(c.Creates, caps)
	hang, status, errBody := c.CreateHang, c.CreateError, c.CreateErrorBody
	c.mu.Unlock()
	if hang {
		// TestingBot queues the request and answers nothing (spike #4).
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Minute):
		}
		return
	}
	if status != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, errBody)
		return
	}
	c.mu.Lock()
	c.nextSID++
	sid := fmt.Sprintf("qa%04d-tbsession", c.nextSID)
	c.Live++
	if c.Live > c.MaxLive {
		c.MaxLive = c.Live
	}
	c.app = appState{Foreground: true}
	c.mu.Unlock()
	writeJSON(w, 200, map[string]any{
		"value": map[string]any{"sessionId": sid, "capabilities": map[string]any{
			"platformName": "Android", "deviceName": "RFCTC0W0B6L", "platformVersion": "13",
			"autoGrantPermissions": true, "noReset": true,
		}},
		"sessionId": sid, "state": "success", "hCode": 1, "class": "org.openqa.selenium.remote.Response",
	})
}

// pngPixel is a 1×1 PNG.
const pngPixel = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

var (
	elemPath  = regexp.MustCompile(`^/element/([^/]+)/(click|clear|value|text|rect|attribute/[a-z-]+)$`)
	selString = regexp.MustCompile(`(resourceId|className|text)\("((?:[^"\\]|\\.)*)"\)`)
)

func (c *fakeCloud) sessionCommand(w http.ResponseWriter, method, sid, rest string, body []byte) {
	var in map[string]any
	_ = json.Unmarshal(body, &in)
	switch {
	case method == http.MethodGet && rest == "/source":
		hubOK(w, sid, c.source())
	case method == http.MethodPost && rest == "/appium/settings":
		hubOK(w, sid, nil)
	case method == http.MethodGet && (rest == "/window/current/size" || rest == "/window/rect" || rest == "/window/size"):
		hubOK(w, sid, map[string]any{"width": 1080, "height": 2340, "x": 0, "y": 0})
	case method == http.MethodGet && rest == "/appium/device/info":
		hubOK(w, sid, map[string]any{"locale": "en_US", "apiVersion": "33", "model": "SM-S911B", "manufacturer": "samsung", "platformVersion": "13"})
	case method == http.MethodGet && rest == "/appium/device/current_package":
		defer c.lock()()
		if c.app.Foreground {
			hubOK(w, sid, appID)
		} else {
			hubOK(w, sid, "com.sec.android.app.launcher")
		}
	case method == http.MethodGet && rest == "/appium/device/current_activity":
		hubOK(w, sid, ".MainActivity")
	case method == http.MethodGet && rest == "/screenshot":
		hubOK(w, sid, pngPixel)
	case method == http.MethodPost && rest == "/elements":
		hubOK(w, sid, c.find(in))
	case method == http.MethodPost && rest == "/actions":
		c.mu.Lock()
		c.Actions++
		c.mu.Unlock()
		c.tapFromActions(in)
		hubOK(w, sid, nil)
	case method == http.MethodDelete && rest == "/actions":
		hubOK(w, sid, nil)
	case method == http.MethodPost && (rest == "/appium/device/press_keycode" || rest == "/appium/device/long_press_keycode"):
		code, _ := in["keycode"].(float64)
		c.mu.Lock()
		c.KeyCodes = append(c.KeyCodes, int(code))
		if int(code) == 3 { // HOME
			c.app.Foreground = false
		}
		if int(code) == 67 { // DEL: the focused field loses its last character, as on a device
			switch c.focused {
			case "user":
				if r := []rune(c.app.User); len(r) > 0 {
					c.app.User = string(r[:len(r)-1])
				}
			case "password":
				if r := []rune(c.app.Password); len(r) > 0 {
					c.app.Password = string(r[:len(r)-1])
				}
			}
		}
		c.mu.Unlock()
		hubOK(w, sid, nil)
	case method == http.MethodPost && rest == "/execute/sync":
		c.execute(w, sid, in)
	case elemPath.MatchString(rest):
		mm := elemPath.FindStringSubmatch(rest)
		c.element(w, method, sid, mm[1], mm[2], in)
	default:
		hubErr(w, 404, "unknown command", "qa fake: unknown command "+method+" "+rest)
	}
}

func (c *fakeCloud) source() string {
	defer c.lock()()
	var b strings.Builder
	b.WriteString(`<?xml version='1.0' encoding='UTF-8' standalone='yes' ?>` + "\n")
	b.WriteString(`<hierarchy index="0" class="hierarchy" rotation="0" width="1080" height="2340">`)
	if !c.app.Foreground {
		b.WriteString(`<android.widget.FrameLayout index="0" package="com.sec.android.app.launcher" class="android.widget.FrameLayout" text="" clickable="false" enabled="true" bounds="[0,0][1080,2340]" displayed="true" />`)
		b.WriteString(`</hierarchy>`)
		return b.String()
	}
	b.WriteString(`<android.widget.FrameLayout index="0" package="` + appID + `" class="android.widget.FrameLayout" text="" clickable="false" enabled="true" focusable="false" password="false" scrollable="false" bounds="[0,0][1080,2340]" displayed="true">`)
	b.WriteString(`<android.widget.LinearLayout index="0" package="` + appID + `" class="android.widget.LinearLayout" text="" clickable="false" enabled="true" scrollable="true" bounds="[48,200][1032,1200]" displayed="true">`)
	for i, e := range screen {
		text, pw, hint := "", "false", ""
		switch e.Name {
		case "user":
			text, hint = c.app.User, "اسم المستخدم"
		case "password":
			if c.app.Password != "" {
				text = strings.Repeat("•", len([]rune(c.app.Password)))
			}
			pw, hint = "true", "كلمة المرور"
		case "login":
			text = "دخول"
		case "echo":
			text = c.app.Echo
		}
		fmt.Fprintf(&b, `<%s index="%d" package="%s" class="%s" resource-id="%s" text="%s" hint="%s" checkable="false" checked="false" clickable="%t" enabled="true" focusable="%t" focused="%t" long-clickable="false" password="%s" scrollable="false" selected="false" bounds="[%d,%d][%d,%d]" displayed="true" />`,
			e.Class, i, appID, e.Class, rid(e.Name), html.EscapeString(text), html.EscapeString(hint), e.Clickable, e.Clickable, c.focused == e.Name, pw, e.X1, e.Y1, e.X2, e.Y2)
	}
	b.WriteString(`</android.widget.LinearLayout></android.widget.FrameLayout></hierarchy>`)
	return b.String()
}

// find answers POST /elements for the UiAutomator selector strategy (UIA2 "strategy/selector" or W3C
// "using/value") and the id strategy. A childSelector is never matched (no element has children).
func (c *fakeCloud) find(in map[string]any) []map[string]string {
	using, _ := in["strategy"].(string)
	value, _ := in["selector"].(string)
	if using == "" {
		using, _ = in["using"].(string)
		value, _ = in["value"].(string)
	}
	out := []map[string]string{}
	if strings.Contains(value, "childSelector") {
		return out
	}
	want := map[string]string{}
	switch using {
	case "-android uiautomator":
		for _, m := range selString.FindAllStringSubmatch(value, -1) {
			want[m[1]] = strings.ReplaceAll(m[2], `\"`, `"`)
		}
	case "id":
		want["resourceId"] = value
	default:
		return out
	}
	for _, e := range screen {
		if v, ok := want["resourceId"]; ok && v != rid(e.Name) && v != e.Name {
			continue
		}
		if v, ok := want["className"]; ok && v != e.Class {
			continue
		}
		out = append(out, map[string]string{elemKey: e.ID, "ELEMENT": e.ID})
	}
	return out
}

func (c *fakeCloud) element(w http.ResponseWriter, method, sid, id, what string, in map[string]any) {
	var el *struct {
		ID, Name, Class string
		X1, Y1, X2, Y2  int
		Clickable       bool
	}
	for i := range screen {
		if screen[i].ID == id {
			el = &screen[i]
		}
	}
	if el == nil {
		hubErr(w, 404, "no such element", "qa fake: no element "+id)
		return
	}
	switch {
	case what == "rect":
		hubOK(w, sid, map[string]any{"x": el.X1, "y": el.Y1, "width": el.X2 - el.X1, "height": el.Y2 - el.Y1})
	case strings.HasPrefix(what, "attribute/"):
		switch strings.TrimPrefix(what, "attribute/") {
		case "clickable", "enabled", "focusable", "displayed":
			hubOK(w, sid, strconv.FormatBool(el.Clickable || what != "attribute/clickable"))
		case "password":
			hubOK(w, sid, strconv.FormatBool(el.Name == "password"))
		case "focused":
			hubOK(w, sid, strconv.FormatBool(c.isFocused(el.Name)))
		case "resource-id", "resourceId":
			hubOK(w, sid, rid(el.Name))
		case "class", "className":
			hubOK(w, sid, el.Class)
		default:
			hubOK(w, sid, nil)
		}
	case what == "click":
		c.click(el.Name)
		hubOK(w, sid, nil)
	case what == "clear":
		c.setField(el.Name, "", true)
		hubOK(w, sid, nil)
	case what == "value":
		text, _ := in["text"].(string)
		if text == "" {
			if arr, ok := in["value"].([]any); ok {
				for _, a := range arr {
					text += fmt.Sprint(a)
				}
			}
		}
		replace, _ := in["replace"].(bool)
		c.mu.Lock()
		c.Values = append(c.Values, text)
		c.mu.Unlock()
		c.setField(el.Name, text, replace)
		hubOK(w, sid, nil)
	case what == "text":
		defer c.lock()()
		switch el.Name {
		case "user":
			hubOK(w, sid, c.app.User)
		case "password":
			// Android reports a password field's text as dots.
			hubOK(w, sid, strings.Repeat("•", len([]rune(c.app.Password))))
		case "login":
			hubOK(w, sid, "دخول")
		default:
			hubOK(w, sid, c.app.Echo)
		}
	}
}

func (c *fakeCloud) setField(name, text string, replace bool) {
	defer c.lock()()
	if c.CorruptFill && text != "" {
		// The field drops its last character: readback can never match.
		r := []rune(text)
		text = string(r[:len(r)-1])
	}
	switch name {
	case "user":
		if replace {
			c.app.User = text
		} else {
			c.app.User += text
		}
	case "password":
		if replace {
			c.app.Password = text
		} else {
			c.app.Password += text
		}
	}
}

func (c *fakeCloud) click(name string) {
	defer c.lock()()
	if name == "login" {
		c.app.Echo = "أهلا " + c.app.User
	}
	if name == "user" || name == "password" {
		c.focused = name
	}
}

func (c *fakeCloud) isFocused(name string) bool {
	defer c.lock()()
	return c.focused == name
}

// tapFromActions taps the element under a W3C pointer action's first pointerMove (a tap by coordinates).
func (c *fakeCloud) tapFromActions(in map[string]any) {
	acts, _ := in["actions"].([]any)
	for _, a := range acts {
		am, _ := a.(map[string]any)
		steps, _ := am["actions"].([]any)
		for _, s := range steps {
			sm, _ := s.(map[string]any)
			if sm["type"] != "pointerMove" {
				continue
			}
			x, _ := sm["x"].(float64)
			y, _ := sm["y"].(float64)
			for _, e := range screen {
				if int(x) >= e.X1 && int(x) < e.X2 && int(y) >= e.Y1 && int(y) < e.Y2 {
					c.click(e.Name)
				}
			}
			return
		}
	}
}

// execute answers mobile: commands the way the spike found TestingBot real devices do (#6, #7).
func (c *fakeCloud) execute(w http.ResponseWriter, sid string, in map[string]any) {
	script, _ := in["script"].(string)
	var arg map[string]any
	if args, ok := in["args"].([]any); ok && len(args) > 0 {
		arg, _ = args[0].(map[string]any)
	}
	c.mu.Lock()
	c.Scripts = append(c.Scripts, map[string]any{"script": script, "args": arg})
	c.mu.Unlock()
	switch script {
	case "mobile: deviceInfo":
		hubOK(w, sid, map[string]any{"locale": "en_US", "apiVersion": "33", "model": "SM-S911B", "manufacturer": "samsung", "brand": "samsung", "platformVersion": "13"})
	case "mobile: shell":
		cmd, _ := arg["command"].(string)
		var args []string
		if a, ok := arg["args"].([]any); ok {
			for _, x := range a {
				args = append(args, fmt.Sprint(x))
			}
		}
		switch {
		case cmd == "dumpsys":
			hubOK(w, sid, "  mCurrentFocus=Window{1 u0 "+appID+"/"+appID+".MainActivity}\n  mFocusedApp=ActivityRecord{1 u0 "+appID+"/.MainActivity t1}\n")
		case cmd == "input":
			hubOK(w, sid, "")
		case cmd == "pm" && len(args) == 2 && args[0] == "clear":
			c.mu.Lock()
			c.app = appState{Foreground: c.app.Foreground}
			c.mu.Unlock()
			hubOK(w, sid, "Success\n")
		default:
			hubErr(w, 403, "invalid argument", fmt.Sprintf("Command %q is not allowed", cmd))
		}
	case "mobile: replaceElementValue":
		id, _ := arg["elementId"].(string)
		text, _ := arg["text"].(string)
		for i := range screen {
			if screen[i].ID == id {
				c.mu.Lock()
				c.Values = append(c.Values, text)
				c.mu.Unlock()
				c.setField(screen[i].Name, text, true)
				hubOK(w, sid, nil)
				return
			}
		}
		hubErr(w, 404, "no such element", "qa fake: no element "+id)
	case "mobile: activateApp":
		c.mu.Lock()
		c.app.Foreground = true
		c.mu.Unlock()
		hubOK(w, sid, nil)
	case "mobile: terminateApp":
		c.mu.Lock()
		c.app.Foreground = false
		c.mu.Unlock()
		hubOK(w, sid, true)
	case "mobile: clearApp":
		c.mu.Lock()
		c.app = appState{Foreground: c.app.Foreground}
		c.mu.Unlock()
		hubOK(w, sid, nil)
	case "mobile: queryAppState":
		defer c.lock()()
		if c.app.Foreground {
			hubOK(w, sid, 4)
		} else {
			hubOK(w, sid, 1)
		}
	case "mobile: deepLink":
		u, _ := arg["url"].(string)
		if !strings.HasPrefix(u, "fahisdemo://") {
			hubErr(w, 500, "unknown error", "unable to resolve Intent { act=android.intent.action.VIEW dat="+u+" }")
			return
		}
		c.mu.Lock()
		c.app.Foreground = true
		c.app.Echo = "رابط " + strings.TrimPrefix(u, "fahisdemo://")
		c.mu.Unlock()
		hubOK(w, sid, nil)
	default:
		hubErr(w, 403, "invalid argument", fmt.Sprintf("Command %q is not allowed", script))
	}
}

// scriptNames lists the execute/sync scripts received, in order.
func (c *fakeCloud) scriptNames() []string {
	defer c.lock()()
	var out []string
	for _, s := range c.Scripts {
		name := fmt.Sprint(s["script"])
		if a, ok := s["args"].(map[string]any); ok && name == "mobile: shell" {
			name += " " + fmt.Sprint(a["command"])
			if args, ok := a["args"].([]any); ok && len(args) > 0 {
				name += " " + fmt.Sprint(args[0])
			}
		}
		out = append(out, name)
	}
	return out
}

// tbOptions returns tb:options of the n-th create.
func (c *fakeCloud) tbOptions(t *testing.T, n int) map[string]any {
	t.Helper()
	defer c.lock()()
	if n >= len(c.Creates) {
		t.Fatalf("only %d session creates recorded", len(c.Creates))
	}
	o, _ := c.Creates[n]["tb:options"].(map[string]any)
	if o == nil {
		t.Fatalf("create %d has no tb:options: %v", n, c.Creates[n])
	}
	return o
}

// authAlwaysOK fails when any request reached the fake without the right Basic credentials.
func (c *fakeCloud) authAlwaysOK(t *testing.T) {
	t.Helper()
	for _, r := range c.reqs() {
		if !r.AuthOK {
			t.Errorf("%s %s came without valid TestingBot Basic auth", r.Method, r.Path)
		}
	}
}

// requestLog is a short dump for failure messages.
func (c *fakeCloud) requestLog() string {
	var lines []string
	for _, r := range c.reqs() {
		lines = append(lines, r.Method+" "+r.Path)
	}
	return strings.Join(lines, "\n")
}
