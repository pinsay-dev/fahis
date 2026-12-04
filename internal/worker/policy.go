package worker

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Policy is a worker's authorization policy (SPEC §14, PLAN-P4 P4-3). One policy applies to every listed client.
type Policy struct {
	SchemaVersion    int            `json:"schemaVersion"`
	Clients          []PolicyClient `json:"clients"`
	Devices          []PolicyDevice `json:"devices"`
	AllowedApps      []string       `json:"allowedApps"`
	AllowedSecretEnv []string       `json:"allowedSecretEnv"`
	Operations       []string       `json:"operations"`
	MaxSessions      int            `json:"maxSessions"`
	MaxArtifactBytes int64          `json:"maxArtifactBytes"`
	MaxDeadlineMs    int64          `json:"maxDeadlineMs"`
	Screenshots      string         `json:"screenshots"`
	Video            bool           `json:"video"`
	SensitiveIDs     []string       `json:"sensitiveIds"`
	SensitiveLabels  []string       `json:"sensitiveLabels"`
}

// PolicyClient is one allowed controller: the CommonName of its certificate and, optionally, the SHA-256 of the
// certificate's DER encoding (lowercase hex) to pin it.
type PolicyClient struct {
	CommonName string `json:"commonName"`
	SHA256     string `json:"sha256,omitempty"`
}

// PolicyDevice is one device the worker may lease.
type PolicyDevice struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
}

// CommandTools are the MCP-equivalent operations a session command may name (SPEC §14, P4-7).
var CommandTools = []string{
	"get_screen", "get_screen_diff", "execute_batch", "press_dpad", "wait_for", "assert_state",
	"get_focused_element", "capture_screenshot",
}

// Policy limits and defaults.
const (
	maxPolicyBytes          = 64 << 10
	DefaultMaxArtifactBytes = 256 << 20
	maxArtifactBytesLimit   = 2 << 30
	DefaultMaxDeadlineMs    = 120000
	minDeadlineMs           = 1000
	maxDeadlineMsLimit      = 3600000
	policyMaxSessions       = 4
	maxCommonName           = 64
)

var (
	validSecretEnv = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	lowerHex64     = regexp.MustCompile(`^[0-9a-f]{64}$`)
	workerPlatform = []string{"android", "android-tv", "ios", "tvos"}
)

// LoadPolicy reads, strictly decodes and validates a policy file (at most 64 KiB).
func LoadPolicy(path string) (Policy, error) {
	f, err := os.Open(path)
	if err != nil {
		return Policy{}, errcode.Wrap(errcode.InvalidInput, "worker policy could not be read: "+path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPolicyBytes+1))
	if err != nil {
		return Policy{}, errcode.Wrap(errcode.InvalidInput, "worker policy could not be read: "+path, err)
	}
	if len(data) > maxPolicyBytes {
		return Policy{}, errcode.New(errcode.InvalidInput, "worker policy is larger than 64 KiB: "+path)
	}
	return ParsePolicy(data)
}

// ParsePolicy strictly decodes and validates a policy (unknown, duplicate and case-confusable members fail).
func ParsePolicy(data []byte) (Policy, error) {
	// Omitted members take the defaults; an explicit 0 is then rejected by Validate (it matches the JSON Schema).
	p := Policy{MaxSessions: 1, MaxArtifactBytes: DefaultMaxArtifactBytes, MaxDeadlineMs: DefaultMaxDeadlineMs, Screenshots: "off"}
	if err := strictjson.Decode(data, &p, strictjson.Options{MaxBytes: maxPolicyBytes}); err != nil {
		return Policy{}, err
	}
	// The defaults were filled before decoding, so a zero here was written in the file.
	switch {
	case p.MaxSessions == 0:
		return Policy{}, policyErr("maxSessions must be 1 to %d", policyMaxSessions)
	case p.MaxArtifactBytes == 0:
		return Policy{}, policyErr("maxArtifactBytes must be 1 to %d", int64(maxArtifactBytesLimit))
	case p.MaxDeadlineMs == 0:
		return Policy{}, policyErr("maxDeadlineMs must be %d to %d", minDeadlineMs, maxDeadlineMsLimit)
	}
	if err := p.Validate(); err != nil {
		return Policy{}, err
	}
	return p, nil
}

func policyErr(format string, a ...any) error {
	return errcode.New(errcode.InvalidInput, "worker policy: "+fmt.Sprintf(format, a...))
}

// Validate checks every rule of P4-3 and fills the defaults (maxSessions 1, maxArtifactBytes 256 MiB,
// maxDeadlineMs 120000, screenshots off).
func (p *Policy) Validate() error {
	if p.SchemaVersion != 1 {
		return policyErr("schemaVersion must be 1")
	}
	if len(p.Clients) == 0 {
		return policyErr("clients must list at least one client certificate")
	}
	seen := map[string]bool{}
	for i, c := range p.Clients {
		if c.CommonName == "" || len(c.CommonName) > maxCommonName {
			return policyErr("clients[%d].commonName must be 1 to %d bytes", i, maxCommonName)
		}
		if seen[c.CommonName] {
			return policyErr("clients[%d].commonName %q is listed twice", i, c.CommonName)
		}
		seen[c.CommonName] = true
		if c.SHA256 != "" && !lowerHex64.MatchString(c.SHA256) {
			return policyErr("clients[%d].sha256 must be 64 lowercase hex characters", i)
		}
	}
	if len(p.Devices) == 0 {
		return policyErr("devices must list at least one device")
	}
	devs := map[string]bool{}
	for i, d := range p.Devices {
		if d.ID == "" {
			return policyErr("devices[%d].id is empty", i)
		}
		if !slices.Contains(workerPlatform, d.Platform) {
			return policyErr("devices[%d].platform must be one of android, android-tv, ios, tvos", i)
		}
		if devs[d.ID] {
			return policyErr("devices[%d].id %q is listed twice", i, d.ID)
		}
		devs[d.ID] = true
	}
	if len(p.AllowedApps) == 0 {
		return policyErr("allowedApps must list at least one application ID")
	}
	for i, a := range p.AllowedApps {
		if a == "" {
			return policyErr("allowedApps[%d] is empty", i)
		}
	}
	for i, n := range p.AllowedSecretEnv {
		if !validSecretEnv.MatchString(n) {
			return policyErr("allowedSecretEnv[%d] is not an environment variable name", i)
		}
	}
	if len(p.Operations) == 0 {
		return policyErr("operations must list at least one command tool")
	}
	for i, op := range p.Operations {
		if !slices.Contains(CommandTools, op) {
			return policyErr("operations[%d] %q is not a worker command tool", i, op)
		}
	}
	switch {
	case p.MaxSessions == 0:
		p.MaxSessions = 1
	case p.MaxSessions < 0 || p.MaxSessions > policyMaxSessions:
		return policyErr("maxSessions must be 1 to %d", policyMaxSessions)
	}
	switch {
	case p.MaxArtifactBytes == 0:
		p.MaxArtifactBytes = DefaultMaxArtifactBytes
	case p.MaxArtifactBytes < 0 || p.MaxArtifactBytes > maxArtifactBytesLimit:
		return policyErr("maxArtifactBytes must be 1 to %d", int64(maxArtifactBytesLimit))
	}
	switch {
	case p.MaxDeadlineMs == 0:
		p.MaxDeadlineMs = DefaultMaxDeadlineMs
	case p.MaxDeadlineMs < minDeadlineMs || p.MaxDeadlineMs > maxDeadlineMsLimit:
		return policyErr("maxDeadlineMs must be %d to %d", minDeadlineMs, maxDeadlineMsLimit)
	}
	switch p.Screenshots {
	case "":
		p.Screenshots = "off"
	case "off", "masked", "explicit":
	default:
		return policyErr("screenshots must be off, masked or explicit")
	}
	if p.Video {
		return policyErr("video is not available through workers in this version")
	}
	for i, s := range p.SensitiveIDs {
		if s == "" {
			return policyErr("sensitiveIds[%d] is empty", i)
		}
	}
	for i, s := range p.SensitiveLabels {
		if s == "" {
			return policyErr("sensitiveLabels[%d] is empty", i)
		}
	}
	return nil
}

// IdentityPrefix marks client identities that come from a verified client certificate.
const IdentityPrefix = "mtls:"

// Identify returns the client identity ("mtls:<CommonName>") of a connection whose certificate chain the TLS layer
// verified, when the policy lists that CommonName (and its pin, when set). Anything else is POLICY_DENIED.
func (p Policy) Identify(cs *tls.ConnectionState) (string, error) {
	denied := errcode.New(errcode.PolicyDenied, "client certificate is not allowed by the worker policy")
	if cs == nil || !cs.HandshakeComplete || len(cs.VerifiedChains) == 0 || len(cs.PeerCertificates) == 0 {
		return "", denied
	}
	leaf := cs.PeerCertificates[0]
	if len(cs.VerifiedChains[0]) == 0 || !cs.VerifiedChains[0][0].Equal(leaf) {
		return "", denied
	}
	cn := leaf.Subject.CommonName
	if cn == "" {
		return "", denied
	}
	for _, c := range p.Clients {
		if c.CommonName != cn {
			continue
		}
		if c.SHA256 != "" {
			sum := sha256.Sum256(leaf.Raw)
			if hex.EncodeToString(sum[:]) != c.SHA256 {
				return "", denied
			}
		}
		return IdentityPrefix + cn, nil
	}
	return "", denied
}

// AllowsDevice reports whether the policy lists device id on platform.
func (p Policy) AllowsDevice(id, platform string) bool {
	return slices.Contains(p.Devices, PolicyDevice{ID: id, Platform: platform})
}

// AllowsApp reports whether the policy allows application id.
func (p Policy) AllowsApp(id string) bool { return id != "" && slices.Contains(p.AllowedApps, id) }

// AllowsOperation reports whether tool is a command tool the policy allows.
func (p Policy) AllowsOperation(tool string) bool {
	return slices.Contains(CommandTools, tool) && slices.Contains(p.Operations, tool)
}

// AllowsSecretEnv reports whether the worker may resolve environment variable name for a fill.
func (p Policy) AllowsSecretEnv(name string) bool {
	return name != "" && slices.Contains(p.AllowedSecretEnv, name)
}
