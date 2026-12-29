package worker

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/mcp"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/strictjson"
	"github.com/pinsay-dev/fahis/internal/target"
)

// Config is everything a worker Server needs.
type Config struct {
	Policy      Policy
	MaxSessions int // --max-sessions; effective = min(this, Policy.MaxSessions, mcp.MaxSessions) (P4-16)
	Opener      target.Opener
	Inventory   func(ctx context.Context) ([]driver.Device, error) // nil: every policy device is "unknown"
	Home        string                                             // FAHIS_HOME (required)
	SDKRoot     string
	Lock        buildinfo.Lock
	Clock       Clock     // nil: SystemClock
	Logger      io.Writer // nil: io.Discard
}

// Server is a worker: one mcp.Server behind HTTPS routes, with leases (SPEC §14).
type Server struct {
	cfg          Config
	clock        Clock
	mcp          *mcp.Server
	leases       *leases
	maxSessions  int
	artifactsDir string
	uploadsDir   string
	log          *log.Logger
	secrets      []string       // values of the policy's allowed secret variables in this worker's environment
	logCloser    io.WriteCloser // the redacting log writer when the policy has secret values; flushed when Serve ends
}

// New builds a worker server from a validated policy.
func New(cfg Config) (*Server, error) {
	if err := cfg.Policy.Validate(); err != nil {
		return nil, err
	}
	if cfg.Opener == nil {
		return nil, errcode.New(errcode.InvalidInput, "worker: an Opener is required")
	}
	if cfg.Home == "" {
		return nil, errcode.New(errcode.InvalidInput, "worker: FAHIS_HOME is required")
	}
	if cfg.Clock == nil {
		cfg.Clock = SystemClock
	}
	if cfg.Logger == nil {
		cfg.Logger = io.Discard
	}
	s := &Server{
		cfg:          cfg,
		clock:        cfg.Clock,
		leases:       newLeases(cfg.Clock),
		artifactsDir: filepath.Join(cfg.Home, "worker", "artifacts"),
		uploadsDir:   filepath.Join(cfg.Home, "worker", "uploads"),
		log:          log.New(cfg.Logger, "fahis-worker: ", log.LstdFlags),
	}
	s.maxSessions = min(cfg.Policy.MaxSessions, mcp.MaxSessions)
	if cfg.MaxSessions > 0 {
		s.maxSessions = min(s.maxSessions, cfg.MaxSessions)
	}
	for _, d := range []string{s.artifactsDir, s.uploadsDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, errcode.Wrap(errcode.PrerequisiteMissing, "worker directory could not be created: "+d, err)
		}
	}
	mc := config.Defaults()
	mc.Targets = map[string]config.Target{}
	for i, d := range cfg.Policy.Devices {
		for j, app := range cfg.Policy.AllowedApps {
			mc.Targets[targetName(i, j)] = config.Target{Platform: d.Platform, Device: d.ID, App: app}
		}
	}
	mc.AllowedApps = slices.Clone(cfg.Policy.AllowedApps)
	mc.AllowedSecretEnv = slices.Clone(cfg.Policy.AllowedSecretEnv)
	mc.Privacy = config.Privacy{
		SensitiveIDs:    slices.Clone(cfg.Policy.SensitiveIDs),
		SensitiveLabels: slices.Clone(cfg.Policy.SensitiveLabels),
		Screenshots:     cfg.Policy.Screenshots,
		Video:           false,
		RetentionDays:   7,
	}
	mc.ArtifactsDir = s.artifactsDir
	// Secret values resolved on this worker are redacted from every session's observations and results and from
	// the worker's log before anything leaves the process (SPEC §17.2, P4-6, P4-14).
	secrets := secretValues(cfg.Policy.AllowedSecretEnv)
	s.secrets = secrets
	if len(secrets) > 0 {
		s.logCloser = redact.NewWriter(cfg.Logger, redact.Policy{SecretValues: secrets})
		cfg.Logger = s.logCloser
		s.cfg.Logger = cfg.Logger
		s.log = log.New(cfg.Logger, s.log.Prefix(), s.log.Flags())
	}
	m, err := mcp.New(mcp.Config{
		Config: mc, Opener: secretOpener{inner: cfg.Opener, values: secrets}, Home: cfg.Home, SDKRoot: cfg.SDKRoot,
		Lock: cfg.Lock, Now: cfg.Clock.Now, Logger: cfg.Logger, MaxSessions: s.maxSessions,
	})
	if err != nil {
		return nil, err
	}
	s.mcp = m
	return s, nil
}

// scrubKeys are the envelope members that carry human or device-derived text (error messages, check reasons,
// warnings, element text and names, expected/observed values). Only strings under them are scrubbed, so protocol
// values (codes, outcomes, session/snapshot IDs, refs, keys, enums) are never rewritten.
var scrubKeys = map[string]bool{
	"message": true, "reason": true, "warnings": true, "text": true, "texts": true, "name": true,
	"expected": true, "observed": true, "value": true,
}

// scrub replaces the worker's secret values in the human and device-derived strings of a tool envelope (a backend
// error message can echo what was typed) before it leaves the worker. Envelopes are unchanged when there are no
// secret values or nothing matched.
func (s *Server) scrub(env []byte) []byte {
	if len(s.secrets) == 0 {
		return env
	}
	dec := json.NewDecoder(bytes.NewReader(env))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return failEnv(errcode.WorkerError, "worker result could not be prepared", errcode.Unknown)
	}
	policy := redact.Policy{SecretValues: s.secrets}
	changed := false
	var walk func(x any, content bool) any
	walk = func(x any, content bool) any {
		switch t := x.(type) {
		case string:
			if content {
				if r := redact.Text(t, policy); r != t {
					changed = true
					return r
				}
			}
		case []any:
			for i := range t {
				t[i] = walk(t[i], content)
			}
		case map[string]any:
			for k, e := range t {
				t[k] = walk(e, content || scrubKeys[k])
			}
		}
		return x
	}
	v = walk(v, false)
	if !changed {
		return env
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return failEnv(errcode.WorkerError, "worker result could not be prepared", errcode.Unknown)
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// secretValues returns the non-empty values of the allowed secret variables in the worker's environment.
func secretValues(names []string) []string {
	var out []string
	for _, n := range names {
		if v, ok := os.LookupEnv(n); ok && v != "" {
			out = append(out, v)
		}
	}
	return out
}

// secretOpener adds the worker's secret values to every opened session's redaction policy, so a value typed from
// secretEnv is replaced by [REDACTED] wherever the app shows it, before a snapshot, result or journal is built.
type secretOpener struct {
	inner  target.Opener
	values []string
}

func (o secretOpener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	op, err := o.inner.Open(ctx, opt)
	if err != nil || op == nil || op.Session == nil || len(o.values) == 0 {
		return op, err
	}
	op.Session.Redact.SecretValues = append(slices.Clone(op.Session.Redact.SecretValues), o.values...)
	return op, nil
}

func targetName(i, j int) string { return "w" + strconv.Itoa(i) + "_" + strconv.Itoa(j) }

// ---- envelopes ----

// crashHeader marks the answer of a session that was not opened because the app under test crashed: the controller
// reports a failed test. A header, because a controller of an earlier version refuses an unknown envelope field.
const crashHeader = "Fahis-App-Crashed"

func failEnv(code errcode.Code, msg string, outcome errcode.Outcome) []byte {
	b, _ := json.Marshal(Envelope{Error: &EnvelopeError{
		Code: string(code), Message: msg, Retryable: errcode.Retryable(code), Outcome: string(outcome),
	}})
	return b
}

func okEnv(v any) []byte {
	data, _ := json.Marshal(v)
	b, _ := json.Marshal(Envelope{OK: true, Data: data})
	return b
}

func (s *Server) write(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (s *Server) fail(w http.ResponseWriter, status int, code errcode.Code, msg string) {
	s.write(w, status, failEnv(code, msg, errcode.NotStarted))
}

// failErr writes err (an errcode error, anything else is INVALID_INPUT) with the status of its code.
func (s *Server) failErr(w http.ResponseWriter, err error) {
	code, msg := errcode.InvalidInput, "invalid request"
	if e, ok := errcode.As(err); ok {
		code, msg = e.Code, e.Message
	}
	s.fail(w, StatusFor(string(code)), code, msg)
}

// toolStatus is the HTTP status of a tool envelope: a failure is 200 unless the table says otherwise; an
// ACTION_TIMEOUT that may have dispatched is not a "before dispatch" timeout.
func toolStatus(raw []byte) int {
	var env Envelope
	if json.Unmarshal(raw, &env) != nil || env.OK || env.Error == nil {
		return 200
	}
	if env.Error.Code == string(errcode.ActionTimeout) && env.Error.Outcome != string(errcode.NotStarted) {
		return 200
	}
	return StatusFor(env.Error.Code)
}

// ---- routes ----

var unknownRoute = failEnv(errcode.InvalidInput, "unknown route", errcode.NotStarted)

// Handler returns the worker's HTTP handler. Every request is authenticated by its client certificate first.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	route := func(method, pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != method {
				s.write(w, http.StatusNotFound, unknownRoute)
				return
			}
			h(w, r)
		})
	}
	route(http.MethodGet, "/v1/info", s.handleInfo)
	route(http.MethodGet, "/v1/devices", s.handleDevices)
	route(http.MethodPost, "/v1/sessions", s.handleCreate)
	route(http.MethodPost, "/v1/sessions/{id}/commands", s.handleCommand)
	route(http.MethodPost, "/v1/sessions/{id}/heartbeat", s.handleHeartbeat)
	route(http.MethodDelete, "/v1/sessions/{id}", s.handleDelete)
	route(http.MethodGet, "/v1/sessions/{id}/artifacts/{artifactId}", s.handleArtifact)
	route(http.MethodPut, "/v1/artifacts/{sha256}", s.handleUpload)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { s.write(w, http.StatusNotFound, unknownRoute) })

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.boundBody(w, r) {
			return
		}
		id, err := s.cfg.Policy.Identify(r.TLS)
		if err != nil {
			s.fail(w, http.StatusForbidden, errcode.PolicyDenied, "client certificate is not allowed by the worker policy")
			return
		}
		mux.ServeHTTP(w, r.WithContext(withIdentity(r.Context(), id)))
	})
}

type identityKey struct{}

func withIdentity(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

func identityOf(r *http.Request) string {
	id, _ := r.Context().Value(identityKey{}).(string)
	return id
}

// validRef reports whether s is a safe identifier (the MCP Id: 1 to 256 bytes) of letters, digits, '_' and '-'.
func validRef(s string) bool {
	if s == "" || len(s) > 256 {
		return false
	}
	for _, c := range []byte(s) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// validRequestID follows the MCP Id definition: 1 to 256 bytes.
func validRequestID(s string) bool { return s != "" && len(s) <= 256 }

// readJSON reads the body (at most MaxJSONBody) and strictly decodes it into v. It writes the failure itself.
func (s *Server) readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	data, ok := s.readBody(w, r)
	if !ok {
		return false
	}
	if err := strictjson.Decode(data, v, strictjson.Options{MaxBytes: MaxJSONBody}); err != nil {
		s.failErr(w, err)
		return false
	}
	return true
}

func (s *Server) readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	budget := bodyReadBudget
	endRead := setBodyDeadline(w, budget)
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxJSONBody))
	endRead(err)
	if err != nil {
		var mbe *http.MaxBytesError
		if isReadTimeout(err) {
			s.failBodyTimeout(w, budget)
		} else if errors.As(err, &mbe) {
			s.fail(w, http.StatusRequestEntityTooLarge, errcode.InvalidInput, "request body exceeds 1 MiB")
		} else {
			s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "request body could not be read")
		}
		return nil, false
	}
	return data, true
}

// deadlineContext converts a wall-clock deadline to a monotonic budget (P4-9). It writes the failure itself.
func (s *Server) deadlineContext(w http.ResponseWriter, parent context.Context, deadline string) (context.Context, context.CancelFunc, bool) {
	t, err := time.Parse(time.RFC3339Nano, deadline)
	if err != nil {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "deadline must be an RFC 3339 timestamp")
		return nil, nil, false
	}
	remaining := t.Sub(s.clock.Now())
	if remaining < -ClockSkew {
		s.write(w, http.StatusRequestTimeout, failEnv(errcode.ActionTimeout, "the deadline had already passed when the request arrived", errcode.NotStarted))
		return nil, nil, false
	}
	budget := time.Duration(s.cfg.Policy.MaxDeadlineMs) * time.Millisecond
	remaining = min(max(remaining, time.Second), budget)
	ctx, cancel := context.WithTimeout(parent, remaining)
	return ctx, cancel, true
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	p := s.cfg.Policy
	var platforms []string
	for _, d := range p.Devices {
		if !slices.Contains(platforms, d.Platform) {
			platforms = append(platforms, d.Platform)
		}
	}
	slices.Sort(platforms)
	ops := slices.Clone(p.Operations)
	slices.Sort(ops)
	bi := buildinfo.Get()
	s.write(w, http.StatusOK, okEnv(Info{
		Protocol: ProtocolVersion, Version: bi.Version, Commit: bi.Commit, OS: runtime.GOOS, Arch: runtime.GOARCH,
		Platforms: platforms, Operations: ops, MaxSessions: s.maxSessions,
		HeartbeatMs: HeartbeatInterval.Milliseconds(), LeaseMs: LeaseTTL.Milliseconds(),
		MaxDeadlineMs: p.MaxDeadlineMs, MaxArtifactBytes: p.MaxArtifactBytes, Screenshots: p.Screenshots,
		Time: s.clock.Now().UTC().Format(time.RFC3339Nano),
	}))
}

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	var seen map[string]string
	if s.cfg.Inventory != nil {
		if devs, err := s.cfg.Inventory(r.Context()); err == nil {
			seen = map[string]string{}
			for _, d := range devs {
				seen[string(d.ID)] = d.State
			}
		}
	}
	out := Devices{Devices: []DeviceState{}}
	for _, d := range s.cfg.Policy.Devices {
		state := "unknown"
		if seen != nil {
			state = "unavailable"
			if st, ok := seen[d.ID]; ok && (st == "device" || st == "Booted") {
				state = "available"
			}
		}
		out.Devices = append(out.Devices, DeviceState{ID: d.ID, Platform: d.Platform, State: state})
	}
	s.write(w, http.StatusOK, okEnv(out))
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	owner := identityOf(r)
	var req CreateRequest
	if !s.readJSON(w, r, &req) {
		return
	}
	if !validRequestID(req.RequestID) {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "requestId must be 1 to 256 bytes")
		return
	}
	ctx, cancel, ok := s.deadlineContext(w, r.Context(), req.Deadline)
	if !ok {
		return
	}
	defer cancel()

	p := s.cfg.Policy
	di := slices.Index(p.Devices, PolicyDevice{ID: req.Target.Device, Platform: req.Target.Platform})
	ai := slices.Index(p.AllowedApps, req.Target.App)
	if di < 0 || ai < 0 || req.Target.App == "" {
		s.fail(w, http.StatusForbidden, errcode.PolicyDenied, "the device or application is not allowed by the worker policy")
		return
	}
	args := map[string]any{"requestId": req.RequestID, "target": targetName(di, ai), "headed": req.Headed}
	if req.Launch != nil {
		args["launch"] = *req.Launch
	}
	raw, _ := json.Marshal(args)

	// Capacity is enforced by the MCP registry after its request-id dedup, so a retry of a successful create
	// answers from the cache even when the worker is full.
	env, _ := s.mcp.CallTool(ctx, owner, "start_session", raw)
	var parsed struct {
		OK   bool `json:"ok"`
		Data struct {
			SessionID string `json:"sessionId"`
		} `json:"data"`
	}
	if json.Unmarshal(env, &parsed) == nil && parsed.OK && parsed.Data.SessionID != "" &&
		s.mcp.SessionLive(owner, parsed.Data.SessionID) {
		s.leases.add(parsed.Data.SessionID, owner)
	}
	markCrash(w, env)
	s.write(w, toolStatus(env), s.scrub(env))
}

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	owner, id := identityOf(r), r.PathValue("id")
	if !validRef(id) {
		s.fail(w, http.StatusNotFound, errcode.SessionNotFound, "session not found")
		return
	}
	var req CommandRequest
	if !s.readJSON(w, r, &req) {
		return
	}
	if !validRequestID(req.RequestID) {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "requestId must be 1 to 256 bytes")
		return
	}
	tool := req.Command.Tool
	if !slices.Contains(CommandTools, tool) {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "command.tool is not a worker command")
		return
	}
	if !s.cfg.Policy.AllowsOperation(tool) {
		s.fail(w, http.StatusForbidden, errcode.PolicyDenied, "the worker policy does not allow "+tool)
		return
	}
	args := map[string]json.RawMessage{}
	if a := bytes.TrimSpace(req.Command.Args); len(a) > 0 && !bytes.Equal(a, []byte("null")) {
		if err := json.Unmarshal(a, &args); err != nil || args == nil {
			s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "command.args must be an object")
			return
		}
	}
	if _, ok := args["sessionId"]; ok {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "command.args must not contain sessionId")
		return
	}
	if _, ok := args["requestId"]; ok {
		s.fail(w, http.StatusBadRequest, errcode.InvalidInput, "command.args must not contain requestId")
		return
	}
	if tool == "execute_batch" {
		var batch struct {
			Actions []struct {
				SecretEnv string                     `json:"secretEnv"`
				Arguments map[string]json.RawMessage `json:"arguments"`
			} `json:"actions"`
		}
		if json.Unmarshal(req.Command.Args, &batch) == nil {
			for _, a := range batch.Actions {
				if a.SecretEnv != "" && !s.cfg.Policy.AllowsSecretEnv(a.SecretEnv) {
					s.fail(w, http.StatusForbidden, errcode.PolicyDenied, "a secretEnv name is not allowed by the worker policy")
					return
				}
				for _, raw := range a.Arguments {
					var o struct {
						SecretEnv string `json:"secretEnv"`
					}
					if json.Unmarshal(raw, &o) == nil && o.SecretEnv != "" && !s.cfg.Policy.AllowsSecretEnv(o.SecretEnv) {
						s.fail(w, http.StatusForbidden, errcode.PolicyDenied, "a secretEnv name is not allowed by the worker policy")
						return
					}
				}
			}
		}
	}
	ctx, cancel, ok := s.deadlineContext(w, r.Context(), req.Deadline)
	if !ok {
		return
	}
	defer cancel()
	token, err := s.leases.begin(id, owner, cancel)
	if err != nil {
		s.failErr(w, err)
		return
	}
	defer s.leases.end(id, token)

	sid, _ := json.Marshal(id)
	args["sessionId"] = sid
	if tool == "execute_batch" || tool == "press_dpad" {
		rid, _ := json.Marshal(req.RequestID)
		args["requestId"] = rid
	}
	raw, _ := json.Marshal(args)
	env, _ := s.mcp.CallTool(ctx, owner, tool, raw)
	markCrash(w, env)
	s.write(w, toolStatus(env), s.scrub(env))
}

// markCrash sets crashHeader when a tool's answer is an error that carried driver.ErrAppCrashed. It reads the message, so
// it runs before scrub, which may change it.
func markCrash(w http.ResponseWriter, env []byte) {
	var failed Envelope
	if json.Unmarshal(env, &failed) == nil && failed.Error != nil && failed.Error.Code == string(errcode.PreconditionFailed) &&
		driver.SaysAppCrashed(failed.Error.Message) {
		w.Header().Set(crashHeader, "1")
	}
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	owner, id := identityOf(r), r.PathValue("id")
	body, ok := s.readBody(w, r)
	if !ok {
		return
	}
	if len(bytes.TrimSpace(body)) > 0 {
		var empty struct{}
		if err := strictjson.Decode(body, &empty, strictjson.Options{MaxBytes: MaxJSONBody}); err != nil {
			s.failErr(w, err)
			return
		}
	}
	ttl, err := s.leases.renew(id, owner)
	if err != nil {
		s.failErr(w, err)
		return
	}
	if err := s.mcp.Touch(owner, id); err != nil {
		// The MCP session ended on its own (idle expiry, driver failure): the lease is stale.
		s.cleanup(id)
		s.fail(w, http.StatusNotFound, errcode.SessionNotFound, "session not found")
		return
	}
	s.write(w, http.StatusOK, okEnv(Heartbeat{ExpiresInMs: ttl.Milliseconds()}))
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	owner, id := identityOf(r), r.PathValue("id")
	if !validRef(id) {
		s.fail(w, http.StatusNotFound, errcode.SessionNotFound, "session not found")
		return
	}
	s.leases.cancel(id, owner) // in-flight commands stop before the session ends
	sid, _ := json.Marshal(map[string]string{"sessionId": id})
	env, _ := s.mcp.CallTool(r.Context(), owner, "end_session", sid)
	status := toolStatus(env)
	if status == 200 {
		s.cleanup(id)
	}
	s.write(w, status, s.scrub(env))
}

// cleanup forgets a session's lease and removes its artifact folder.
func (s *Server) cleanup(id string) {
	s.leases.remove(id)
	if validRef(id) {
		_ = os.RemoveAll(filepath.Join(s.artifactsDir, "sessions", id))
	}
}

func (s *Server) handleArtifact(w http.ResponseWriter, r *http.Request) {
	data, mime, err := s.mcp.Artifact(identityOf(r), r.PathValue("id"), r.PathValue("artifactId"))
	if err != nil {
		s.failErr(w, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

// ---- lifecycle ----

// Sweep expires leases that were not renewed for LeaseTTL: in-flight commands are cancelled, the session ends
// (driver Close) with a 30 s budget and its artifact folder is removed (P4-8).
func (s *Server) Sweep() {
	for _, l := range s.leases.expire() {
		s.endLease(context.Background(), l)
		s.log.Printf("lease %s expired and its session was closed", l.id)
	}
}

func (s *Server) endLease(ctx context.Context, l *lease) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	sid, _ := json.Marshal(map[string]string{"sessionId": l.id})
	_, _ = s.mcp.CallTool(ctx, l.owner, "end_session", sid)
	s.cleanup(l.id)
}

// Close ends every live session. After ctx is done the remaining sessions still end with the expired context:
// their journals close and their artifacts are removed, and their drivers get no further time.
func (s *Server) Close(ctx context.Context) {
	for _, l := range s.leases.drain() {
		s.endLease(ctx, l)
	}
}

// Serve serves HTTPS on ln until ctx ends, sweeping leases every second, then shuts down and closes sessions.
func (s *Server) Serve(ctx context.Context, ln net.Listener, tlsCfg *tls.Config) error {
	hs := &http.Server{
		Handler:           s.Handler(),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          log.New(s.cfg.Logger, "fahis-worker-http: ", log.LstdFlags),
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(tls.NewListener(ln, tlsCfg)) }()

	sweepCtx, stopSweep := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-sweepCtx.Done():
				return
			case <-t.C:
				s.Sweep()
			}
		}
	}()

	var serveErr error
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = err
		}
	case <-ctx.Done():
		sd, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := hs.Shutdown(sd); err != nil {
			_ = hs.Close()
		}
		cancel()
	}
	stopSweep()
	wg.Wait()
	cl, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s.Close(cl)
	if s.logCloser != nil {
		_ = s.logCloser.Close()
	}
	return serveErr
}
