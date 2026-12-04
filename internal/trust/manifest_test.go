package trust

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	validSHA1 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	validSHA2 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func sampleManifestBytes(t *testing.T) []byte {
	t.Helper()
	m := Manifest{
		SchemaVersion: 1,
		Version:       "0.1.0",
		Assets: []Asset{
			{Name: "fahis_0.1.0_linux_amd64.tar.gz", OS: "linux", Arch: "amd64", Size: 12345, SHA256: validSHA1},
			{Name: "fahis_0.1.0_windows_amd64.zip", OS: "windows", Arch: "amd64", Size: 23456, SHA256: validSHA2},
		},
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func newTestKeyPair(t *testing.T) (PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return PublicKey{ID: KeyID(pub), Key: pub}, priv
}

func TestSignVerifyRoundTrip(t *testing.T) {
	pk, priv := newTestKeyPair(t)
	raw := sampleManifestBytes(t)

	sig := Sign(raw, priv)
	if !strings.HasPrefix(string(sig), "fahis-signature-v1 "+pk.ID+" ") || !strings.HasSuffix(string(sig), "\n") {
		t.Fatalf("unexpected sig format: %q", string(sig))
	}

	got, err := Verify(raw, sig, []PublicKey{pk})
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if got.Version != "0.1.0" || len(got.Assets) != 2 {
		t.Fatalf("unexpected manifest: %+v", got)
	}
	asset, ok := got.Find("fahis_0.1.0_windows_amd64.zip")
	if !ok || asset.OS != "windows" || asset.Arch != "amd64" || asset.Size != 23456 {
		t.Fatalf("Find returned %+v, %v", asset, ok)
	}
	if _, ok := got.Find("missing.tar.gz"); ok {
		t.Fatal("Find returned ok for missing asset")
	}
}

func TestVerifyTamperedManifest(t *testing.T) {
	pk, priv := newTestKeyPair(t)
	raw := sampleManifestBytes(t)
	sig := Sign(raw, priv)

	tampered := strings.Replace(string(raw), "12345", "12346", 1)
	_, err := Verify([]byte(tampered), sig, []PublicKey{pk})
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("expected POLICY_DENIED, got %v", err)
	}
}

func TestVerifyTamperedSignature(t *testing.T) {
	pk, priv := newTestKeyPair(t)
	raw := sampleManifestBytes(t)
	sig := Sign(raw, priv)

	parts := strings.Split(strings.TrimSuffix(string(sig), "\n"), " ")
	rawSig, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode sig: %v", err)
	}
	rawSig[0] ^= 0xff
	badSig := []byte(parts[0] + " " + parts[1] + " " + base64.StdEncoding.EncodeToString(rawSig) + "\n")

	cases := []struct {
		name string
		sig  []byte
	}{
		{"flipped bit", badSig},
		{"wrong header", []byte("fahis-signature-v2 " + parts[1] + " " + parts[2] + "\n")},
		{"bad base64", []byte("fahis-signature-v1 " + parts[1] + " !!!notbase64!!!\n")},
		{"extra line", append(append([]byte{}, sig...), []byte("extra\n")...)},
		{"empty", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Verify(raw, tc.sig, []PublicKey{pk})
			if errcode.CodeOf(err) != errcode.PolicyDenied {
				t.Fatalf("expected POLICY_DENIED, got %v", err)
			}
		})
	}
}

func TestVerifyUnknownKeyID(t *testing.T) {
	_, priv := newTestKeyPair(t)
	otherPK, _ := newTestKeyPair(t)
	raw := sampleManifestBytes(t)
	sig := Sign(raw, priv)

	_, err := Verify(raw, sig, []PublicKey{otherPK})
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("expected POLICY_DENIED, got %v", err)
	}
}

func TestParseManifestRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		json string
	}{
		{
			name: "duplicate asset names",
			json: `{"schemaVersion":1,"version":"0.1.0","assets":[` +
				`{"name":"a.tar.gz","os":"linux","arch":"amd64","size":10,"sha256":"` + validSHA1 + `"},` +
				`{"name":"a.tar.gz","os":"linux","arch":"amd64","size":10,"sha256":"` + validSHA2 + `"}]}`,
		},
		{
			name: "short sha256",
			json: `{"schemaVersion":1,"version":"0.1.0","assets":[{"name":"a.tar.gz","os":"linux","arch":"amd64","size":10,"sha256":"abcd"}]}`,
		},
		{
			name: "non-hex sha256",
			json: `{"schemaVersion":1,"version":"0.1.0","assets":[{"name":"a.tar.gz","os":"linux","arch":"amd64","size":10,"sha256":"` + strings.Repeat("g", 64) + `"}]}`,
		},
		{
			name: "uppercase sha256",
			json: `{"schemaVersion":1,"version":"0.1.0","assets":[{"name":"a.tar.gz","os":"linux","arch":"amd64","size":10,"sha256":"` + strings.Repeat("A", 64) + `"}]}`,
		},
		{
			name: "zero size",
			json: `{"schemaVersion":1,"version":"0.1.0","assets":[{"name":"a.tar.gz","os":"linux","arch":"amd64","size":0,"sha256":"` + validSHA1 + `"}]}`,
		},
		{
			name: "negative size",
			json: `{"schemaVersion":1,"version":"0.1.0","assets":[{"name":"a.tar.gz","os":"linux","arch":"amd64","size":-1,"sha256":"` + validSHA1 + `"}]}`,
		},
		{
			name: "wrong schemaVersion",
			json: `{"schemaVersion":2,"version":"0.1.0","assets":[]}`,
		},
		{
			name: "empty version",
			json: `{"schemaVersion":1,"version":"","assets":[]}`,
		},
		{
			name: "unknown json field",
			json: `{"schemaVersion":1,"version":"0.1.0","assets":[],"extra":1}`,
		},
		{
			name: "duplicate json key",
			json: `{"schemaVersion":1,"schemaVersion":1,"version":"0.1.0","assets":[]}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseManifest([]byte(tc.json)); errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("expected INVALID_INPUT, got %v", err)
			}
		})
	}
}

func TestReleaseKeysValid(t *testing.T) {
	if len(ReleaseKeys) == 0 {
		t.Fatal("ReleaseKeys is empty")
	}
	for _, k := range ReleaseKeys {
		if len(k.Key) != ed25519.PublicKeySize {
			t.Fatalf("key %q has length %d", k.ID, len(k.Key))
		}
		if got := KeyID(k.Key); got != k.ID {
			t.Fatalf("key ID mismatch: want %s, got %s", got, k.ID)
		}
	}
}
