package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/trust"
)

func TestSignManifestEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	keyPath := filepath.Join(tmp, "dev.key")

	var genOut, genErr bytes.Buffer
	if err := run([]string{"--generate-key", keyPath}, &genOut, &genErr); err != nil {
		t.Fatalf("--generate-key failed: %v (stderr: %s)", err, genErr.String())
	}

	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat key: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("expected key mode 0600, got %04o", perm)
		}
	}
	privBytes, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read key: %v", err)
	}
	if len(privBytes) != ed25519.PrivateKeySize {
		t.Fatalf("expected 64-byte private key, got %d", len(privBytes))
	}
	if strings.Contains(genOut.String(), base64.StdEncoding.EncodeToString(privBytes)) {
		t.Fatal("--generate-key output leaked private key")
	}

	var keyID, pubB64 string
	for _, line := range strings.Split(strings.TrimSpace(genOut.String()), "\n") {
		if v, ok := strings.CutPrefix(line, "key_id: "); ok {
			keyID = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "public_key: "); ok {
			pubB64 = strings.TrimSpace(v)
		}
	}
	pubRaw, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pubRaw) != ed25519.PublicKeySize {
		t.Fatalf("invalid public key output: %q", genOut.String())
	}
	pubKey := trust.PublicKey{ID: keyID, Key: ed25519.PublicKey(pubRaw)}

	distDir := filepath.Join(tmp, "dist")
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		t.Fatalf("mkdir dist: %v", err)
	}

	archive1Name := "fahis_0.1.0_linux_amd64.tar.gz"
	archive1Data := []byte("fake linux tar.gz archive payload")
	archive2Name := "fahis_0.1.0_windows_amd64.zip"
	archive2Data := []byte("fake windows zip archive payload with extra bytes")

	if err := os.WriteFile(filepath.Join(distDir, archive1Name), archive1Data, 0o644); err != nil {
		t.Fatalf("write archive1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(distDir, archive2Name), archive2Data, 0o644); err != nil {
		t.Fatalf("write archive2: %v", err)
	}
	sum1 := sha256.Sum256(archive1Data)
	sum2 := sha256.Sum256(archive2Data)
	checksums := fmt.Sprintf("%s  %s\n%s  %s\n",
		hex.EncodeToString(sum1[:]), archive1Name,
		hex.EncodeToString(sum2[:]), archive2Name,
	)
	if err := os.WriteFile(filepath.Join(distDir, "checksums.txt"), []byte(checksums), 0o644); err != nil {
		t.Fatalf("write checksums: %v", err)
	}

	// Sign with raw 64-byte key file.
	var signOut, signErr bytes.Buffer
	if err := run([]string{"--key", keyPath, "--dist", distDir, "--version", "0.1.0"}, &signOut, &signErr); err != nil {
		t.Fatalf("sign failed: %v (stderr: %s)", err, signErr.String())
	}

	manifestBytes, err := os.ReadFile(filepath.Join(distDir, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	sigBytes, err := os.ReadFile(filepath.Join(distDir, "manifest.json.sig"))
	if err != nil {
		t.Fatalf("read manifest.json.sig: %v", err)
	}

	m, err := trust.Verify(manifestBytes, sigBytes, []trust.PublicKey{pubKey})
	if err != nil {
		t.Fatalf("trust.Verify failed: %v", err)
	}
	if m.SchemaVersion != 1 || m.Version != "0.1.0" || len(m.Assets) != 2 {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	a1, ok := m.Find(archive1Name)
	if !ok || a1.OS != "linux" || a1.Arch != "amd64" || a1.Size != int64(len(archive1Data)) || a1.SHA256 != hex.EncodeToString(sum1[:]) {
		t.Fatalf("unexpected archive1 asset: %+v, ok=%v", a1, ok)
	}
	a2, ok := m.Find(archive2Name)
	if !ok || a2.OS != "windows" || a2.Arch != "amd64" || a2.Size != int64(len(archive2Data)) || a2.SHA256 != hex.EncodeToString(sum2[:]) {
		t.Fatalf("unexpected archive2 asset: %+v, ok=%v", a2, ok)
	}

	// Also verify base64-encoded private key input works.
	b64KeyPath := filepath.Join(tmp, "dev.key.b64")
	if err := os.WriteFile(b64KeyPath, []byte(base64.StdEncoding.EncodeToString(privBytes)+"\n"), 0o600); err != nil {
		t.Fatalf("write b64 key: %v", err)
	}
	if err := run([]string{"--key", b64KeyPath, "--dist", distDir, "--version", "0.1.0"}, &signOut, &signErr); err != nil {
		t.Fatalf("sign with base64 key failed: %v", err)
	}
	manifestBytes2, err := os.ReadFile(filepath.Join(distDir, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	sigBytes2, err := os.ReadFile(filepath.Join(distDir, "manifest.json.sig"))
	if err != nil {
		t.Fatalf("read manifest.json.sig: %v", err)
	}
	if _, err := trust.Verify(manifestBytes2, sigBytes2, []trust.PublicKey{pubKey}); err != nil {
		t.Fatalf("trust.Verify after base64 key sign failed: %v", err)
	}
}

func TestSignManifestIgnoresSBOMAndNonArchiveEntries(t *testing.T) {
	tmp := t.TempDir()
	keyPath := filepath.Join(tmp, "dev.key")

	var genOut, genErr bytes.Buffer
	if err := run([]string{"--generate-key", keyPath}, &genOut, &genErr); err != nil {
		t.Fatalf("--generate-key failed: %v", err)
	}
	var keyID, pubB64 string
	for _, line := range strings.Split(strings.TrimSpace(genOut.String()), "\n") {
		if v, ok := strings.CutPrefix(line, "key_id: "); ok {
			keyID = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "public_key: "); ok {
			pubB64 = strings.TrimSpace(v)
		}
	}
	pubRaw, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		t.Fatalf("decode pubkey: %v", err)
	}
	pubKey := trust.PublicKey{ID: keyID, Key: ed25519.PublicKey(pubRaw)}

	distDir := filepath.Join(tmp, "dist")
	if err := os.MkdirAll(distDir, 0o755); err != nil {
		t.Fatalf("mkdir dist: %v", err)
	}

	archive1Name := "fahis_0.1.0_darwin_amd64.tar.gz"
	archive1Data := []byte("fake darwin archive")
	sbom1Name := "fahis_0.1.0_darwin_amd64.tar.gz.sbom.json"
	sbom1Data := []byte(`{"spdxVersion":"SPDX-2.3"}`)
	archive2Name := "fahis_0.1.0_windows_amd64.zip"
	archive2Data := []byte("fake windows zip")
	sbom2Name := "fahis_0.1.0_windows_amd64.zip.sbom.json"
	sbom2Data := []byte(`{"spdxVersion":"SPDX-2.3"}`)
	extraName := "install.sh"
	extraData := []byte("#!/bin/sh\n")

	for name, data := range map[string][]byte{
		archive1Name: archive1Data,
		sbom1Name:    sbom1Data,
		archive2Name: archive2Data,
		sbom2Name:    sbom2Data,
		extraName:    extraData,
	} {
		if err := os.WriteFile(filepath.Join(distDir, name), data, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	sum := func(b []byte) string {
		s := sha256.Sum256(b)
		return hex.EncodeToString(s[:])
	}
	checksums := fmt.Sprintf("%s  %s\n%s  %s\n%s  %s\n%s  %s\n%s  %s\n",
		sum(archive1Data), archive1Name,
		sum(sbom1Data), sbom1Name,
		sum(archive2Data), archive2Name,
		sum(sbom2Data), sbom2Name,
		sum(extraData), extraName,
	)
	if err := os.WriteFile(filepath.Join(distDir, "checksums.txt"), []byte(checksums), 0o644); err != nil {
		t.Fatalf("write checksums: %v", err)
	}

	var out, errOut bytes.Buffer
	if err := run([]string{"--key", keyPath, "--dist", distDir, "--version", "0.1.0"}, &out, &errOut); err != nil {
		t.Fatalf("sign with SBOM entries failed: %v (stderr: %s)", err, errOut.String())
	}

	manifestBytes, err := os.ReadFile(filepath.Join(distDir, "manifest.json"))
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	sigBytes, err := os.ReadFile(filepath.Join(distDir, "manifest.json.sig"))
	if err != nil {
		t.Fatalf("read manifest.json.sig: %v", err)
	}
	m, err := trust.Verify(manifestBytes, sigBytes, []trust.PublicKey{pubKey})
	if err != nil {
		t.Fatalf("trust.Verify failed: %v", err)
	}
	if len(m.Assets) != 2 {
		t.Fatalf("expected 2 archive assets, got %d: %+v", len(m.Assets), m.Assets)
	}
	if _, ok := m.Find(archive1Name); !ok {
		t.Fatalf("missing expected asset %s", archive1Name)
	}
	if _, ok := m.Find(archive2Name); !ok {
		t.Fatalf("missing expected asset %s", archive2Name)
	}
	if _, ok := m.Find(sbom1Name); ok {
		t.Fatalf("SBOM entry %s must not be included in manifest assets", sbom1Name)
	}
}

func TestSignManifestRejectsEmptyOrMalformedArchives(t *testing.T) {
	tmp := t.TempDir()
	keyPath := filepath.Join(tmp, "dev.key")
	var genOut, genErr bytes.Buffer
	if err := run([]string{"--generate-key", keyPath}, &genOut, &genErr); err != nil {
		t.Fatalf("--generate-key failed: %v", err)
	}

	cases := []struct {
		name      string
		checksums string
	}{
		{
			name:      "only_sbom_no_archives",
			checksums: fmt.Sprintf("%s  fahis_0.1.0_linux_amd64.tar.gz.sbom.json\n", strings.Repeat("a", 64)),
		},
		{
			name:      "malformed_archive_name",
			checksums: fmt.Sprintf("%s  fahis_0.1.0_linux.tar.gz\n", strings.Repeat("a", 64)),
		},
		{
			name:      "path_traversal_sbom",
			checksums: fmt.Sprintf("%s  ../fahis_0.1.0_linux_amd64.tar.gz.sbom.json\n", strings.Repeat("a", 64)),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			distDir := filepath.Join(tmp, tc.name)
			if err := os.MkdirAll(distDir, 0o755); err != nil {
				t.Fatalf("mkdir dist: %v", err)
			}
			if err := os.WriteFile(filepath.Join(distDir, "checksums.txt"), []byte(tc.checksums), 0o644); err != nil {
				t.Fatalf("write checksums: %v", err)
			}
			var out, errOut bytes.Buffer
			if err := run([]string{"--key", keyPath, "--dist", distDir, "--version", "0.1.0"}, &out, &errOut); err == nil {
				t.Fatalf("expected error for case %s, got nil", tc.name)
			}
		})
	}
}
