package trust

import (
	"crypto/ed25519"
	"encoding/base64"
)

// ReleaseKeys holds the embedded Ed25519 public keys trusted to verify release manifests.
// Release key (generated 2026-12-04 by devops; the private key is kept off the repository).
var ReleaseKeys = []PublicKey{
	mustPublicKey("0349674986ee2885", "NVQQL4o21eHA/VGbTL+WAK/xlqSMz0oeCa32E+qs5H0="),
}

func mustPublicKey(id, b64 string) PublicKey {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		panic("trust: invalid embedded public key")
	}
	pub := ed25519.PublicKey(raw)
	if got := KeyID(pub); got != id {
		panic("trust: embedded key ID mismatch: " + got)
	}
	return PublicKey{ID: id, Key: pub}
}
