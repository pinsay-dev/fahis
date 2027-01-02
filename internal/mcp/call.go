package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"

	gomcp "github.com/mark3labs/mcp-go/mcp"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// CallTool runs one tool as client (an authenticated identity chosen by the transport) and returns its envelope
// (compact JSON, SPEC §10.2) and whether it is a failure. Unknown tools are an INVALID_INPUT failure envelope.
func (s *Server) CallTool(ctx context.Context, client, tool string, args json.RawMessage) (json.RawMessage, bool) {
	return envelopeOf(s.callTool(ctx, client, tool, args))
}

// CallToolCrash is CallTool for a transport that passes on whether the app under test crashed: crashed is true for a
// failure that carries driver.ErrAppCrashed, whatever its message says. A repeated request gives the same answer.
func (s *Server) CallToolCrash(ctx context.Context, client, tool string, args json.RawMessage) (env json.RawMessage, crashed bool) {
	res := s.callTool(ctx, client, tool, args)
	_, crashed = res.StructuredContent.(crashedResult)
	env, _ = envelopeOf(res)
	return env, crashed
}

func (s *Server) callTool(ctx context.Context, client, tool string, args json.RawMessage) *gomcp.CallToolResult {
	h, ok := s.tools[tool]
	if !ok {
		return s.failResult(toolFailure{err: failure(errcode.InvalidInput, "unknown tool "+tool)})
	}
	m := map[string]any{}
	if len(bytes.TrimSpace(args)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(args))
		dec.UseNumber()
		if err := dec.Decode(&m); err != nil || m == nil {
			return s.failResult(toolFailure{err: failure(errcode.InvalidInput, "arguments must be a JSON object")})
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			return s.failResult(toolFailure{err: failure(errcode.InvalidInput, "arguments must be a single JSON object")})
		}
		if key, dup := duplicateMember(args); dup {
			msg := "arguments contain a duplicate member"
			if schemaFields()[key] {
				msg += " " + strconv.Quote(key)
			}
			return s.failResult(toolFailure{err: failure(errcode.InvalidInput, msg)})
		}
	}
	req := gomcp.CallToolRequest{}
	req.Params.Name = tool
	req.Params.Arguments = m
	res, err := h(withClient(ctx, client), req)
	if err != nil || res == nil {
		return s.failResult(toolFailure{err: failure(errcode.DriverError, "tool call failed"), started: true})
	}
	return res
}

func envelopeOf(res *gomcp.CallToolResult) (json.RawMessage, bool) {
	switch raw := res.StructuredContent.(type) {
	case json.RawMessage:
		return raw, res.IsError
	case crashedResult:
		return raw.RawMessage, res.IsError
	}
	b, err := compactJSON(res.StructuredContent)
	if err != nil {
		return json.RawMessage(`{"ok":false,"error":{"code":"DRIVER_ERROR","message":"result could not be encoded","retryable":false,"outcome":"unknown"}}`), true
	}
	return b, res.IsError
}

// Artifact returns a stored artifact of a session owned by client, verified against its record (size, sha256).
// Every refusal is SESSION_NOT_FOUND so a read never reveals another client's session.
func (s *Server) Artifact(client, sessionID, artifactID string) (data []byte, mimeType string, err error) {
	notFound := errcode.New(errcode.SessionNotFound, "artifact not found")
	e, gerr := s.reg.get(sessionID, client)
	if gerr != nil {
		return nil, "", notFound
	}
	s.reg.mu.Lock()
	rec, ok := e.artifacts[artifactID]
	s.reg.mu.Unlock()
	if !ok {
		return nil, "", notFound
	}
	data, rerr := os.ReadFile(rec.path)
	if rerr != nil {
		return nil, "", notFound
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != rec.size || hex.EncodeToString(sum[:]) != rec.sha256 {
		return nil, "", notFound
	}
	return data, rec.mimeType, nil
}

// duplicateMember reports the first object member name that appears twice in the same object at any depth.
func duplicateMember(data []byte) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(data))
	type frame struct {
		object bool
		keys   map[string]bool
		isKey  bool // the next string token of an object is a member name
	}
	var stack []*frame
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", false // malformed input was refused by the decode above
		}
		if d, ok := tok.(json.Delim); ok {
			switch d {
			case '{', '[':
				if n := len(stack); n > 0 && stack[n-1].object {
					stack[n-1].isKey = true // the value is consumed; the next token is a name again
				}
				stack = append(stack, &frame{object: d == '{', keys: map[string]bool{}, isKey: d == '{'})
			default:
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if n := len(stack); n > 0 && stack[n-1].object {
			f := stack[n-1]
			if f.isKey {
				k, _ := tok.(string)
				if f.keys[k] {
					return k, true
				}
				f.keys[k] = true
				f.isKey = false
			} else {
				f.isKey = true
			}
		}
	}
}
