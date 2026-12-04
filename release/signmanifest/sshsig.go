package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
)

// sshsigNamespace is the SSHSIG namespace of Fahis release manifests (ssh-keygen -Y verify -n).
const sshsigNamespace = "fahis-release"

func sshString(b []byte) []byte {
	out := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(out, uint32(len(b)))
	copy(out[4:], b)
	return out
}

// sshEd25519PublicKey is the OpenSSH wire encoding of an Ed25519 public key.
func sshEd25519PublicKey(pub ed25519.PublicKey) []byte {
	return append(sshString([]byte("ssh-ed25519")), sshString(pub)...)
}

// sshSign returns an armored OpenSSH SSHSIG (PROTOCOL.sshsig) signature of msg with namespace fahis-release and sha512.
func sshSign(msg []byte, priv ed25519.PrivateKey) []byte {
	h := sha512.Sum512(msg)
	signed := []byte("SSHSIG")
	signed = append(signed, sshString([]byte(sshsigNamespace))...)
	signed = append(signed, sshString(nil)...)
	signed = append(signed, sshString([]byte("sha512"))...)
	signed = append(signed, sshString(h[:])...)
	sig := ed25519.Sign(priv, signed)
	sigBlob := append(sshString([]byte("ssh-ed25519")), sshString(sig)...)
	pub := priv.Public().(ed25519.PublicKey)

	blob := []byte("SSHSIG")
	blob = binary.BigEndian.AppendUint32(blob, 1)
	blob = append(blob, sshString(sshEd25519PublicKey(pub))...)
	blob = append(blob, sshString([]byte(sshsigNamespace))...)
	blob = append(blob, sshString(nil)...)
	blob = append(blob, sshString([]byte("sha512"))...)
	blob = append(blob, sshString(sigBlob)...)

	b64 := base64.StdEncoding.EncodeToString(blob)
	var out bytes.Buffer
	out.WriteString("-----BEGIN SSH SIGNATURE-----\n")
	for len(b64) > 70 {
		out.WriteString(b64[:70])
		out.WriteByte('\n')
		b64 = b64[70:]
	}
	out.WriteString(b64)
	out.WriteString("\n-----END SSH SIGNATURE-----\n")
	return out.Bytes()
}

// allowedSignersLine is the ssh-keygen allowed_signers line installers embed for pub.
func allowedSignersLine(pub ed25519.PublicKey) string {
	return `fahis-release namespaces="fahis-release" ssh-ed25519 ` + base64.StdEncoding.EncodeToString(sshEd25519PublicKey(pub))
}
