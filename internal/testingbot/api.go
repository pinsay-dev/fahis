package testingbot

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

const maxResponse = 8 << 20

var jsonOpts = strictjson.Options{AllowUnknownFields: true, MaxBytes: maxResponse}

// API is TestingBot's REST client.
type API struct {
	BaseURL string // "" -> DefaultAPIURL
	Creds   Credentials
	HTTP    *http.Client // nil -> defaultHTTP()
}

// User is the account summary from GET /user.
type User struct {
	Plan                string `json:"plan"`
	MaxConcurrentMobile int    `json:"max_concurrent_mobile"`
	Seconds             int64  `json:"seconds"`
	Unlimited           bool   `json:"unlimited"`
	OutOfMinutes        bool   `json:"out_of_minutes"`
}

// Device is one entry of TestingBot's device catalog.
type Device struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	ModelNumber  string `json:"model_number"`
	PlatformName string `json:"platform_name"` // "Android" | "iOS"
	Version      string `json:"version"`
	Resolution   string `json:"resolution"`
	Available    bool   `json:"available"`
}

// TestUpdate is a verdict and metadata for a finished (or running) test.
type TestUpdate struct {
	Name, StatusMessage, Build string
	Success                    *bool
	Groups                     []string
}

// sharedHTTP is the one default client, so requests share one Transport.
var sharedHTTP = defaultHTTP()

func defaultHTTP() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (a *API) base() string {
	if a.BaseURL == "" {
		return DefaultAPIURL
	}
	return a.BaseURL
}

// do sends one request and returns the body of a 2xx response. Every error is scrubbed of the credentials.
func (a *API) do(ctx context.Context, method, path string, body io.Reader, contentType, what string) (int, []byte, error) {
	status, data, err := a.send(ctx, method, path, body, contentType, what)
	return status, data, scrubError(err, a.Creds)
}

func (a *API) send(ctx context.Context, method, path string, body io.Reader, contentType, what string) (int, []byte, error) {
	if err := CheckEndpoint(a.base(), "testingbot.apiUrl"); err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.base(), "/")+path, body)
	if err != nil {
		return 0, nil, errcode.New(errcode.InvalidInput, "testingbot "+what+": invalid request")
	}
	req.Header.Set("Authorization", a.Creds.Authorization())
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	client := a.HTTP
	if client == nil {
		client = sharedHTTP
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, transportError(err, what)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return 0, nil, transportError(err, what)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, data, classifyHTTP(resp.StatusCode, data, what)
	}
	return resp.StatusCode, data, nil
}

func (a *API) getJSON(ctx context.Context, path, what string, out any) error {
	_, data, err := a.do(ctx, http.MethodGet, path, nil, "", what)
	if err != nil {
		return err
	}
	return a.decode(data, out, what)
}

func (a *API) decode(data []byte, out any, what string) error {
	if err := strictjson.Decode(data, out, jsonOpts); err != nil {
		return scrubError(errcode.New(errcode.DriverError, "testingbot "+what+": unreadable response"), a.Creds)
	}
	return nil
}

// User returns the account summary (GET /user).
func (a *API) User(ctx context.Context) (User, error) {
	var u User
	err := a.getJSON(ctx, "/user", "user", &u)
	return u, err
}

// Devices lists the catalog (GET /devices or /devices/available). platform is "android", "ios" or "" (all),
// filtered client-side on PlatformName, case-insensitively.
func (a *API) Devices(ctx context.Context, platform string, availableOnly bool) ([]Device, error) {
	path := "/devices"
	if availableOnly {
		path = "/devices/available"
	}
	var all []Device
	if err := a.getJSON(ctx, path, "devices", &all); err != nil {
		return nil, err
	}
	if platform == "" {
		return all, nil
	}
	out := make([]Device, 0, len(all))
	for _, d := range all {
		if strings.EqualFold(d.PlatformName, platform) {
			out = append(out, d)
		}
	}
	return out, nil
}

// Device returns one catalog entry (GET /devices/{id}).
func (a *API) Device(ctx context.Context, id int) (Device, error) {
	var d Device
	err := a.getJSON(ctx, "/devices/"+strconv.Itoa(id), "device", &d)
	return d, err
}

// Upload stores a local app file (POST /storage) and returns its tb:// URL. The file is streamed, never read whole.
func (a *API) Upload(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", errcode.New(errcode.InvalidInput, "testingbot upload: cannot read "+filepath.Base(path))
	}
	defer f.Close()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		part, err := mw.CreateFormFile("file", filepath.Base(path))
		if err == nil {
			_, err = io.Copy(part, f)
		}
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	_, data, err := a.do(ctx, http.MethodPost, "/storage", pr, mw.FormDataContentType(), "upload")
	pr.CloseWithError(io.ErrClosedPipe)
	if err != nil {
		return "", err
	}
	var r struct {
		AppURL string `json:"app_url"`
	}
	if err := a.decode(data, &r, "upload"); err != nil {
		return "", err
	}
	if r.AppURL == "" {
		return "", scrubError(errcode.New(errcode.DriverError, "testingbot upload: response has no app_url"), a.Creds)
	}
	return r.AppURL, nil
}

// UpdateTest sets a test's name, verdict and metadata (PUT /tests/{sessionID}).
func (a *API) UpdateTest(ctx context.Context, sessionID string, u TestUpdate) error {
	form := url.Values{}
	if u.Name != "" {
		form.Set("test[name]", u.Name)
	}
	if u.Success != nil {
		v := "0"
		if *u.Success {
			v = "1"
		}
		form.Set("test[success]", v)
	}
	if u.StatusMessage != "" {
		form.Set("test[status_message]", u.StatusMessage)
	}
	if u.Build != "" {
		form.Set("test[build]", u.Build)
	}
	if len(u.Groups) > 0 {
		form.Set("groups", strings.Join(u.Groups, ","))
	}
	_, data, err := a.do(ctx, http.MethodPut, "/tests/"+url.PathEscape(sessionID),
		bytes.NewReader([]byte(form.Encode())), "application/x-www-form-urlencoded", "update test")
	if err != nil {
		return err
	}
	var r struct {
		Success bool `json:"success"`
	}
	if err := a.decode(data, &r, "update test"); err != nil {
		return err
	}
	if !r.Success {
		return scrubError(errcode.New(errcode.DriverError, "testingbot update test: not accepted"), a.Creds)
	}
	return nil
}

// TestID returns the numeric test id of a session (GET /tests/{sessionID}), for the dashboard URL.
func (a *API) TestID(ctx context.Context, sessionID string) (int, error) {
	var r struct {
		ID int `json:"id"`
	}
	if err := a.getJSON(ctx, "/tests/"+url.PathEscape(sessionID)+"?skip_fields=logs,thumbs,groups", "test", &r); err != nil {
		return 0, err
	}
	if r.ID == 0 {
		return 0, scrubError(errcode.New(errcode.DriverError, "testingbot test: response has no id"), a.Creds)
	}
	return r.ID, nil
}
