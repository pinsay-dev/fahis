// Package trust verifies Ed25519-signed Fahis release manifests (SPEC §19.4, D40).
package trust

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

const (
	// ManifestSchemaVersion is the only supported manifest schemaVersion.
	ManifestSchemaVersion = 1

	signaturePrefix = "fahis-signature-v1"
)

// Asset describes a single release archive listed in a manifest.
type Asset struct {
	Name   string `json:"name"`
	OS     string `json:"os"`
	Arch   string `json:"arch"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest describes the assets belonging to a Fahis release.
type Manifest struct {
	SchemaVersion int     `json:"schemaVersion"` // 1
	Version       string  `json:"version"`
	Assets        []Asset `json:"assets"`
}

// PublicKey pairs a KeyID with an Ed25519 public key.
// KeyID is the first 8 bytes of SHA-256(public key) in lowercase hex.
type PublicKey struct {
	ID  string
	Key ed25519.PublicKey
}

// KeyID returns the first 8 bytes of SHA-256(pub) encoded in lowercase hex.
func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// ParseManifest decodes and validates a release manifest using strictjson.
func ParseManifest(b []byte) (Manifest, error) {
	var m Manifest
	if err := strictjson.Decode(b, &m, strictjson.Options{}); err != nil {
		return Manifest{}, err
	}
	if m.SchemaVersion != ManifestSchemaVersion {
		return Manifest{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported manifest schemaVersion %d", m.SchemaVersion))
	}
	if strings.TrimSpace(m.Version) == "" {
		return Manifest{}, errcode.New(errcode.InvalidInput, "manifest version is required")
	}
	seen := make(map[string]bool, len(m.Assets))
	for i, a := range m.Assets {
		if strings.TrimSpace(a.Name) == "" {
			return Manifest{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("asset[%d]: name is required", i))
		}
		if seen[a.Name] {
			return Manifest{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("duplicate asset name %q", a.Name))
		}
		seen[a.Name] = true
		if strings.TrimSpace(a.OS) == "" {
			return Manifest{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("asset %q: os is required", a.Name))
		}
		if strings.TrimSpace(a.Arch) == "" {
			return Manifest{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("asset %q: arch is required", a.Name))
		}
		if a.Size <= 0 {
			return Manifest{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("asset %q: size must be positive", a.Name))
		}
		if !isLowerHex64(a.SHA256) {
			return Manifest{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("asset %q: sha256 must be 64 lowercase hex characters", a.Name))
		}
	}
	return m, nil
}

// Verify checks sig against manifest using keys, then parses and validates manifest.
// Sig file format: "fahis-signature-v1 <keyid> <base64 sig>\n".
// Malformed signatures, unknown key IDs, or invalid signatures return errcode.PolicyDenied.
func Verify(manifest, sig []byte, keys []PublicKey) (Manifest, error) {
	line := strings.TrimSuffix(string(sig), "\n")
	line = strings.TrimSuffix(line, "\r")
	if strings.ContainsAny(line, "\r\n") {
		return Manifest{}, errcode.New(errcode.PolicyDenied, "malformed manifest signature")
	}
	parts := strings.Split(line, " ")
	if len(parts) != 3 || parts[0] != signaturePrefix || parts[1] == "" || parts[2] == "" {
		return Manifest{}, errcode.New(errcode.PolicyDenied, "malformed manifest signature")
	}
	keyID := parts[1]
	rawSig, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil || len(rawSig) != ed25519.SignatureSize {
		return Manifest{}, errcode.New(errcode.PolicyDenied, "malformed manifest signature")
	}
	var pub ed25519.PublicKey
	for _, k := range keys {
		if k.ID == keyID && len(k.Key) == ed25519.PublicKeySize {
			pub = k.Key
			break
		}
	}
	if pub == nil {
		return Manifest{}, errcode.New(errcode.PolicyDenied, fmt.Sprintf("unknown manifest signing key %q", keyID))
	}
	if !ed25519.Verify(pub, manifest, rawSig) {
		return Manifest{}, errcode.New(errcode.PolicyDenied, "manifest signature verification failed")
	}
	return ParseManifest(manifest)
}

// Sign signs manifest with priv and returns the formatted signature file content.
func Sign(manifest []byte, priv ed25519.PrivateKey) []byte {
	pub := priv.Public().(ed25519.PublicKey)
	sig := ed25519.Sign(priv, manifest)
	return []byte(fmt.Sprintf("%s %s %s\n", signaturePrefix, KeyID(pub), base64.StdEncoding.EncodeToString(sig)))
}

// Find returns the asset with the given name, if present.
func (m Manifest) Find(name string) (Asset, bool) {
	for _, a := range m.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
