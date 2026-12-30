// Package tbtest is a fake TestingBot hub and REST API for offline tests.
package tbtest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/testingbot"
)

// Recorded is one request the server received.
type Recorded struct {
	Method, Path string
	Body         []byte // hub JSON bodies
	Auth         bool   // the request carried the accepted Basic credentials
}

// Server is a fake TestingBot hub + REST API. Key/Secret are the credentials it accepts (HTTP Basic).
type Server struct {
	*httptest.Server
	Key, Secret string
	mu          sync.Mutex
	User        testingbot.User     // GET /v1/user
	Devices     []testingbot.Device // GET /v1/devices, /v1/devices/{id}, /v1/devices/available (Available only)
	Uploads     [][]byte            // bodies of POST /v1/storage files, in order
	Updates     []url.Values        // forms of PUT /v1/tests/{id}
	Requests    []Recorded          // every request: Method, Path, Body (hub JSON bodies), Auth ok bool

	// Hub: scripted handlers keyed by "METHOD /path-suffix" after /wd/hub/session/{sid}; nil key -> default success {"value":null}
	Hub map[string]func(body []byte) (status int, resp string)

	CreateStatus int           // 0 -> 200
	CreateDelay  time.Duration // delays POST /wd/hub/session (allocation queue)
	SessionID    string        // "" -> "tbtest-session-1"
	CreateCaps   string        // value.capabilities of the create response (JSON object); "" -> an Android device's
	CreateBody   string        // the whole create response body, when set (e.g. an error); overrides CreateCaps
	CreateCode   int           // status for CreateBody; 0 -> 400

	// Create, when set, answers POST /wd/hub/session by its body; status 0 -> the default answer.
	Create func(body []byte) (status int, resp string)
}

// New starts the server and registers Close in t.Cleanup.
func New(t testing.TB) *Server {
	s := &Server{
		Key:    "tbtest-key",
		Secret: "tbtest-secret",
		User:   testingbot.User{Plan: "Free Trial", MaxConcurrentMobile: 1, Seconds: 3600},
		Devices: []testingbot.Device{
			{ID: 23, Name: "Galaxy S23", ModelNumber: "SM-S911B", PlatformName: "Android", Version: "13.0", Available: true},
			{ID: 46, Name: "Pixel 8", ModelNumber: "GKWS6", PlatformName: "Android", Version: "17.0", Available: false},
		},
		Hub: map[string]func([]byte) (int, string){},
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// HubURL is the Appium hub URL.
func (s *Server) HubURL() string { return s.URL + "/wd/hub" }

// APIURL is the REST API base URL.
func (s *Server) APIURL() string { return s.URL + "/v1" }

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	user, pass, ok := r.BasicAuth()
	authOK := ok && user == s.Key && pass == s.Secret
	hub := strings.HasPrefix(r.URL.Path, "/wd/hub")
	rec := Recorded{Method: r.Method, Path: r.URL.Path, Auth: authOK}
	if hub {
		rec.Body = body
	}
	s.mu.Lock()
	s.Requests = append(s.Requests, rec)
	s.mu.Unlock()
	if !authOK {
		if hub {
			writeJSON(w, 401, `{"message":"Please include your client_key and client_secret parameters…","value":{"error":"session not created","message":"Please include your client_key and client_secret parameters…"}}`)
		} else {
			writeJSON(w, 401, `{"error":"unauthorized"}`)
		}
		return
	}
	if hub {
		s.serveHub(w, r, body)
		return
	}
	s.serveAPI(w, r, body)
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func (s *Server) serveHub(w http.ResponseWriter, r *http.Request, body []byte) {
	rest := strings.TrimPrefix(r.URL.Path, "/wd/hub")
	if rest == "/session" && r.Method == http.MethodPost {
		s.mu.Lock()
		delay, status, sid := s.CreateDelay, s.CreateStatus, s.SessionID
		s.mu.Unlock()
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		if sid == "" {
			sid = "tbtest-session-1"
		}
		if s.Create != nil {
			if code, resp := s.Create(body); code != 0 {
				writeJSON(w, code, resp)
				return
			}
		}
		if cb, code := s.CreateBody, s.CreateCode; cb != "" {
			if code == 0 {
				code = 400
			}
			writeJSON(w, code, cb)
			return
		}
		if status != 0 && status != 200 {
			writeJSON(w, status, `{"value":{"error":"session not created","message":"tbtest: create failed"}}`)
			return
		}
		caps := `{"platformName":"Android","deviceName":"RFCTC0W0B6L","platformVersion":"13"}`
		if s.CreateCaps != "" {
			caps = s.CreateCaps
		}
		writeJSON(w, 200, fmt.Sprintf(`{"value":{"sessionId":%q,"capabilities":%s},"state":"success","hCode":1}`, sid, caps))
		return
	}
	suffix, ok := strings.CutPrefix(rest, "/session/")
	if !ok {
		writeJSON(w, 404, `{"value":{"error":"unknown command","message":"tbtest: unknown path"}}`)
		return
	}
	_, cmd, _ := strings.Cut(suffix, "/")
	if cmd == "" && r.Method == http.MethodDelete {
		writeJSON(w, 200, `{"status":0,"value":null,"state":"success"}`)
		return
	}
	s.mu.Lock()
	h := s.Hub[r.Method+" /"+cmd]
	s.mu.Unlock()
	if h == nil {
		status, resp := defaultHub(r.Method, cmd, body)
		writeJSON(w, status, resp)
		return
	}
	status, resp := h(body)
	writeJSON(w, status, resp)
}

func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request, body []byte) {
	path := strings.TrimPrefix(r.URL.Path, "/v1")
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case path == "/user" && r.Method == http.MethodGet:
		b, _ := json.Marshal(s.User)
		writeJSON(w, 200, string(b))
	case path == "/devices" && r.Method == http.MethodGet:
		b, _ := json.Marshal(s.Devices)
		writeJSON(w, 200, string(b))
	case path == "/devices/available" && r.Method == http.MethodGet:
		avail := []testingbot.Device{}
		for _, d := range s.Devices {
			if d.Available {
				avail = append(avail, d)
			}
		}
		b, _ := json.Marshal(avail)
		writeJSON(w, 200, string(b))
	case strings.HasPrefix(path, "/devices/") && r.Method == http.MethodGet:
		id, err := strconv.Atoi(strings.TrimPrefix(path, "/devices/"))
		for _, d := range s.Devices {
			if err == nil && d.ID == id {
				b, _ := json.Marshal(d)
				writeJSON(w, 200, string(b))
				return
			}
		}
		writeJSON(w, 404, `{"error":"not found"}`)
	case path == "/storage" && r.Method == http.MethodPost:
		file, ok := multipartFile(r, body)
		if !ok {
			writeJSON(w, 400, `{"error":"no file"}`)
			return
		}
		s.Uploads = append(s.Uploads, file)
		writeJSON(w, 201, fmt.Sprintf(`{"app_url":"tb://tbtest%d"}`, len(s.Uploads)))
	case strings.HasPrefix(path, "/tests/") && r.Method == http.MethodPut:
		form, _ := url.ParseQuery(string(body))
		s.Updates = append(s.Updates, form)
		writeJSON(w, 200, `{"success":true}`)
	case strings.HasPrefix(path, "/tests/") && r.Method == http.MethodGet:
		writeJSON(w, 200, fmt.Sprintf(`{"id":56214036,"session_id":%q,"success":true}`, strings.TrimPrefix(path, "/tests/")))
	default:
		writeJSON(w, 404, `{"error":"not found"}`)
	}
}

// defaultHub answers the hub commands the device shell adapter uses when no Hub override matches.
func defaultHub(method, cmd string, body []byte) (int, string) {
	switch {
	case method == http.MethodGet && cmd == "appium/device/current_package":
		return 200, `{"value":"dev.pinsay.fahis.demo.nativeapp"}`
	case method == http.MethodGet && cmd == "appium/device/current_activity":
		return 200, `{"value":".MainActivity"}`
	case method == http.MethodPost && cmd == "execute/sync":
		var req struct {
			Script string            `json:"script"`
			Args   []json.RawMessage `json:"args"`
		}
		_ = json.Unmarshal(body, &req)
		switch req.Script {
		case "mobile: deviceInfo":
			return 200, `{"value":{"locale":"ar_SA","apiVersion":"33","model":"SM-S911B","manufacturer":"samsung","platformVersion":"13"}}`
		case "mobile: shell":
			var a struct {
				Command string   `json:"command"`
				Args    []string `json:"args"`
			}
			if len(req.Args) > 0 {
				_ = json.Unmarshal(req.Args[0], &a)
			}
			switch {
			case a.Command == "dumpsys" || a.Command == "input":
				return 200, `{"value":""}`
			case a.Command == "pm" && len(a.Args) > 0 && a.Args[0] == "clear":
				return 200, `{"value":"Success\n"}`
			}
			msg, _ := json.Marshal(fmt.Sprintf("Command %q is not allowed", a.Command))
			return 403, `{"status":13,"value":{"error":"invalid argument","message":` + string(msg) + `}}`
		}
	}
	return 200, `{"value":null}`
}
