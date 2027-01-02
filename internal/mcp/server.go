// Package mcp serves the Fahis tools and artifact resources over MCP (SPEC §5.7, §10).
//
// One protocol version is spoken: 2025-11-25. Every initialize result carries it, whatever the client asks for,
// and requests of the stateless 2026-07-28 era are refused. Tool failures are envelopes with isError set;
// malformed JSON-RPC and unknown methods stay protocol errors.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"sync"
	"time"

	gomcp "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/mcp/schema"
	"github.com/pinsay-dev/fahis/internal/target"
)

// ProtocolVersion is the only MCP protocol version this server negotiates.
const ProtocolVersion = gomcp.ProtocolVersion20251125

// HTTPConfig configures the Streamable HTTP transport (SPEC §5.7).
type HTTPConfig struct {
	Listen         string   // host:port; default 127.0.0.1:7331
	TokenFile      string   // bearer token; mode 0600 or stricter on unix, at least 32 bytes
	TLSCert        string   // PEM paths; required when Listen is not loopback
	TLSKey         string   //
	AllowedOrigins []string // Origin values accepted besides loopback origins, matched exactly
}

// Config is everything a Server needs.
type Config struct {
	Config   config.Config // loaded fahis config (targets, allowedApps, allowedSecretEnv, privacy, artifactsDir)
	Opener   target.Opener
	Home     string // FAHIS_HOME
	SDKRoot  string
	Lock     buildinfo.Lock
	Docs     fs.FS // embedded docs and skills served by get_docs
	ReadOnly bool  // --read-only: no mutations, no exports, launch:false only
	Now      func() time.Time
	Logger   io.Writer // stderr; never stdout

	ProjectRoot string // directory save_test output must stay inside; the working directory when empty

	MaxSessions int // concurrent sessions; 0 is MaxSessions, other values are clamped to 1..MaxSessions

	// Reload, when set, re-reads the fahis config; start_session calls it first and uses the result.
	Reload func() (config.Config, error)

	Target string     // --target: when set, start_session's target must equal it
	HTTP   HTTPConfig // used by HTTPHandler only
}

// Server is one MCP server: a session registry and the tools and resources over it.
type Server struct {
	cfg   Config
	cfgMu sync.RWMutex // guards cfg.Config, replaced by Reload at each start_session
	mcp   *server.MCPServer
	reg   *registry
	dedup *dedupStore
	log   *log.Logger
	tools map[string]toolHandler
}

// config returns the current fahis config.
func (s *Server) config() config.Config {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg.Config
}

// reloadConfig re-reads the config through Reload (when set) and makes it the server's config.
func (s *Server) reloadConfig() error {
	if s.cfg.Reload == nil {
		return nil
	}
	c, err := s.cfg.Reload()
	if err != nil {
		return errcode.New(errcode.InvalidInput, "fahis.config.json could not be re-read: "+err.Error())
	}
	s.cfgMu.Lock()
	s.cfg.Config = c
	s.cfgMu.Unlock()
	return nil
}

// New builds a Server. The tools are those of SPEC §10.3 with their generated schemas.
func New(cfg Config) (*Server, error) {
	if cfg.Opener == nil {
		return nil, errcode.New(errcode.InvalidInput, "mcp: an Opener is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = io.Discard
	}
	maxSessions := cfg.MaxSessions
	if maxSessions == 0 {
		maxSessions = MaxSessions
	}
	maxSessions = min(max(maxSessions, 1), MaxSessions)
	s := &Server{cfg: cfg, reg: newRegistry(cfg.Now, maxSessions), log: log.New(cfg.Logger, "fahis-mcp: ", log.LstdFlags)}
	s.dedup = newDedupStore(cfg.Now, s.failResult)

	hooks := &server.Hooks{}
	hooks.AddOnRequestInitialization(refuseOtherProtocols)
	hooks.AddBeforeInitialize(func(_ context.Context, _ any, req *gomcp.InitializeRequest) {
		req.Params.ProtocolVersion = ProtocolVersion
	})
	s.mcp = server.NewMCPServer("fahis", "2", // version string is informational
		server.WithHooks(hooks),
		server.WithToolCapabilities(false),
		server.WithResourceCapabilities(false, false),
		server.WithRecovery(),
		server.WithResourceRecovery(),
	)
	if err := s.registerTools(); err != nil {
		return nil, err
	}
	s.tools = s.handlers()
	s.mcp.AddResourceTemplate(gomcp.NewResourceTemplate(ResourceTemplate, "artifact",
		gomcp.WithTemplateDescription("A screenshot artifact of an active session, readable only by the client that created it"),
		gomcp.WithTemplateMIMEType("image/png"),
	), s.readResource)
	return s, nil
}

// refuseOtherProtocols rejects requests of the stateless 2026-07-28 era (a protocol version in _meta, or its
// discovery and subscription methods): only the initialize handshake of 2025-11-25 is tested and served.
func refuseOtherProtocols(_ context.Context, _ any, message any) error {
	var raw []byte
	switch m := message.(type) {
	case json.RawMessage:
		raw = m
	case []byte:
		raw = m
	default:
		return nil
	}
	var head struct {
		Method string `json:"method"`
		Params struct {
			Meta map[string]json.RawMessage `json:"_meta"`
		} `json:"params"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &head); err != nil {
		return nil // malformed JSON is the server's own parse error
	}
	switch head.Method {
	case "server/discover", "subscriptions/listen":
		return errcode.New(errcode.UnsupportedCapability, "only MCP protocol version "+ProtocolVersion+" is supported")
	}
	if v, ok := head.Params.Meta[gomcp.MetaKeyProtocolVersion]; ok {
		var version string
		_ = json.Unmarshal(v, &version)
		if version != "" && version != ProtocolVersion && gomcp.IsModernProtocol(version) {
			return errcode.New(errcode.UnsupportedCapability, "only MCP protocol version "+ProtocolVersion+" is supported")
		}
	}
	return nil
}

// ServeStdio serves one client (identity "stdio") over in and out until in ends or ctx is done, then closes
// every session. out carries JSON-RPC only; logs go to Config.Logger.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	srv := server.NewStdioServer(s.mcp)
	srv.SetErrorLogger(s.log)
	srv.SetContextFunc(func(ctx context.Context) context.Context { return withClient(ctx, stdioClient) })
	w := &syncWriter{w: out}
	err := srv.Listen(ctx, newLineLimiter(in, w), w)
	s.Close()
	return err
}

// SessionLive reports whether sessionID is an active session owned by client.
func (s *Server) SessionLive(client, sessionID string) bool {
	_, err := s.reg.get(sessionID, client)
	return err == nil
}

// Touch renews the idle timer of a session owned by client; SESSION_NOT_FOUND when it is not live for client.
func (s *Server) Touch(client, sessionID string) error {
	e, err := s.reg.get(sessionID, client)
	if err != nil {
		return err
	}
	e.sess.Touch()
	return nil
}

// Close ends every open session.
func (s *Server) Close() {
	for _, e := range s.reg.all() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = e.sess.Close(ctx)
		cancel()
		if e.rec != nil {
			e.rec.end() // closes journal.jsonl so the file can be removed on Windows
		}
	}
}

func (s *Server) registerTools() error {
	tools, err := schema.Tools()
	if err != nil {
		return err
	}
	handlers := s.handlers()
	for _, t := range tools {
		h, ok := handlers[t.Name]
		if !ok {
			return errcode.New(errcode.DriverError, "mcp: no handler for tool "+t.Name)
		}
		s.mcp.AddTool(gomcp.Tool{
			Name:            t.Name,
			Description:     toolDescriptions[t.Name],
			RawInputSchema:  json.RawMessage(t.Input),
			RawOutputSchema: json.RawMessage(t.Output),
		}, h)
	}
	return nil
}

var toolDescriptions = map[string]string{
	"start_session":       "Open an automation session on a configured target and return its capabilities and the first page of the screen.",
	"get_screen":          "Observe the screen (or read a page of the retained observation with a cursor).",
	"get_screen_diff":     "Observe again and return the exact diff from a base snapshot.",
	"execute_batch":       "Run a batch of actions in order and stop at the first failure; there is no rollback.",
	"press_dpad":          "Press a D-pad key on a TV or keyboard-driven target and return the new screen.",
	"wait_for":            "Wait until a predicate holds on the screen.",
	"assert_state":        "Check a predicate against one fresh observation; an unsatisfied check is a failure. Right after a key that scrolls the screen, use wait_for.",
	"get_focused_element": "Return the one focused element of a fresh observation as element and, beside it, its visible texts as texts.",
	"capture_screenshot":  "Capture a screenshot as an artifact under the configured privacy policy.",
	"save_test":           "Export the session journal as a YAML test (draft unless it passes static validation). The text of a fill is written in the file as typed; a fill with secretEnv writes only the variable's name.",
	"end_session":         "Close a session.",
	"get_docs":            "Read Fahis docs and agent skills: the YAML test format (yaml-tests), MCP use (mcp), Arabic profiles (arabic-profiles), and the planner, generator and healer skills. Call with no topic to list them.",
}
