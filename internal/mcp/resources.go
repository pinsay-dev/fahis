package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"os"
	"strings"

	gomcp "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/pinsay-dev/fahis/internal/artifact"
)

// ResourceTemplate is the only resource of this server (SPEC §10.6).
const ResourceTemplate = "fahis://sessions/{sessionId}/artifacts/{artifactId}"

// artifactRecord is what a session registered about one stored artifact. Reads verify the file against it.
type artifactRecord struct {
	path     string
	mimeType string
	sha256   string
	size     int64
}

// artifactData is the SPEC §10.1 Artifact.
type artifactData struct {
	ArtifactID string `json:"artifactId"`
	MimeType   string `json:"mimeType"`
	SHA256     string `json:"sha256"`
	Size       int64  `json:"size"`
}

// storeArtifact writes data under <artifactsDir>/sessions/<sessionId>/<artifactId>.png (0600, dirs 0700) and
// registers it for the owning session.
func (s *Server) storeArtifact(e *entry, data []byte) (artifactData, error) {
	st, err := artifact.Put(s.cfg.Config.ArtifactsDir, "sessions/"+e.id, "png", "image/png", data)
	if err != nil {
		return artifactData{}, err
	}
	rec := artifactRecord{path: st.Path, mimeType: st.MimeType, sha256: st.SHA256, size: st.Size}
	s.reg.mu.Lock()
	e.artifacts[st.ID] = rec
	s.reg.mu.Unlock()
	return artifactData{ArtifactID: st.ID, MimeType: rec.mimeType, SHA256: rec.sha256, Size: rec.size}, nil
}

type resourceNotFound struct{}

func (resourceNotFound) Error() string { return "resource not found" }

func (resourceNotFound) JSONRPCError() gomcp.JSONRPCError {
	return gomcp.JSONRPCError{
		JSONRPC: gomcp.JSONRPC_VERSION,
		Error: gomcp.JSONRPCErrorDetails{
			Code:    gomcp.RESOURCE_NOT_FOUND,
			Message: "resource not found",
		},
	}
}

// errResourceNotFound is the protocol-level resource-not-found error. Every refusal looks the same so that a
// read never reveals whether a session or artifact exists for another client.
func errResourceNotFound() error { return server.NewHandlerError(resourceNotFound{}) }

// parseResourceURI splits fahis://sessions/{sessionId}/artifacts/{artifactId}.
func parseResourceURI(uri string) (sessionID, artifactID string, ok bool) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "fahis" || u.Host != "sessions" || u.RawQuery != "" || u.Fragment != "" {
		return "", "", false
	}
	parts := strings.Split(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
	if len(parts) != 3 || parts[1] != "artifacts" || parts[0] == "" || parts[2] == "" {
		return "", "", false
	}
	return parts[0], parts[2], true
}

func (s *Server) readResource(ctx context.Context, req gomcp.ReadResourceRequest) ([]gomcp.ResourceContents, error) {
	owner, ok := clientFrom(ctx)
	if !ok {
		return nil, errResourceNotFound()
	}
	sessionID, artifactID, ok := parseResourceURI(req.Params.URI)
	if !ok {
		return nil, errResourceNotFound()
	}
	e, err := s.reg.get(sessionID, owner)
	if err != nil {
		return nil, errResourceNotFound()
	}
	s.reg.mu.Lock()
	rec, ok := e.artifacts[artifactID]
	s.reg.mu.Unlock()
	if !ok {
		return nil, errResourceNotFound()
	}
	data, err := os.ReadFile(rec.path)
	if err != nil {
		return nil, errResourceNotFound()
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != rec.size || hex.EncodeToString(sum[:]) != rec.sha256 {
		return nil, errResourceNotFound()
	}
	return []gomcp.ResourceContents{gomcp.BlobResourceContents{
		URI:      req.Params.URI,
		MIMEType: rec.mimeType,
		Blob:     base64.StdEncoding.EncodeToString(data),
	}}, nil
}
