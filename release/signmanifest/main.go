// Command signmanifest builds and Ed25519-signs a Fahis release manifest from a GoReleaser dist directory.
package main

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pinsay-dev/fahis/internal/trust"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "signmanifest: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("signmanifest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyPath := fs.String("key", "", "path to Ed25519 private key file (raw 64 bytes or base64)")
	distDir := fs.String("dist", "", "path to GoReleaser dist directory")
	version := fs.String("version", "", "release version")
	printSigner := fs.Bool("print-allowed-signer", false, "print the ssh-keygen allowed_signers line and key ID of --key; write nothing")
	genKeyOut := fs.String("generate-key", "", "write a new Ed25519 private key to PATH (mode 0600) and print public key info")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *genKeyOut != "" {
		return generateKey(*genKeyOut, stdout)
	}
	if *printSigner {
		if *keyPath == "" {
			return errors.New("--print-allowed-signer requires --key")
		}
		priv, err := loadPrivateKey(*keyPath)
		if err != nil {
			return err
		}
		pub := priv.Public().(ed25519.PublicKey)
		_, err = fmt.Fprintf(stdout, "%s\nkey_id: %s\n", allowedSignersLine(pub), trust.KeyID(pub))
		return err
	}
	if *keyPath == "" || *distDir == "" || *version == "" {
		return errors.New("required flags: --key, --dist, --version (or --generate-key)")
	}
	priv, err := loadPrivateKey(*keyPath)
	if err != nil {
		return err
	}
	return signDist(*distDir, *version, priv)
}

func generateKey(outPath string, stdout io.Writer) error {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("generate key: %w", err)
	}
	if err := os.WriteFile(outPath, priv, 0o600); err != nil {
		return fmt.Errorf("write private key: %w", err)
	}
	if err := os.Chmod(outPath, 0o600); err != nil {
		return fmt.Errorf("chmod private key: %w", err)
	}
	_, err = fmt.Fprintf(stdout, "key_id: %s\npublic_key: %s\n", trust.KeyID(pub), base64.StdEncoding.EncodeToString(pub))
	return err
}

func loadPrivateKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read key file: %w", err)
	}
	if len(raw) == ed25519.PrivateKeySize {
		return ed25519.PrivateKey(raw), nil
	}
	trimmed := strings.TrimSpace(string(raw))
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
		dec, err := enc.DecodeString(trimmed)
		if err == nil && len(dec) == ed25519.PrivateKeySize {
			return ed25519.PrivateKey(dec), nil
		}
	}
	return nil, errors.New("invalid Ed25519 private key format")
}

func signDist(distDir, version string, priv ed25519.PrivateKey) error {
	checksumsPath := filepath.Join(distDir, "checksums.txt")
	data, err := os.ReadFile(checksumsPath)
	if err != nil {
		return fmt.Errorf("read checksums.txt: %w", err)
	}
	var assets []trust.Asset
	sc := bufio.NewScanner(bytes.NewReader(data))
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return fmt.Errorf("checksums.txt:%d: expected '<sha256>  <name>'", lineNo)
		}
		sha := strings.ToLower(fields[0])
		name := fields[1]
		if filepath.Base(name) != name || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			return fmt.Errorf("checksums.txt:%d: invalid entry name %q", lineNo, name)
		}
		if !isArchiveName(name) {
			continue
		}
		osName, archName, err := parseArchiveName(name, version)
		if err != nil {
			return fmt.Errorf("checksums.txt:%d: %w", lineNo, err)
		}
		info, err := os.Stat(filepath.Join(distDir, name))
		if err != nil {
			return fmt.Errorf("stat %s: %w", name, err)
		}
		assets = append(assets, trust.Asset{
			Name:   name,
			OS:     osName,
			Arch:   archName,
			Size:   info.Size(),
			SHA256: sha,
		})
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("scan checksums.txt: %w", err)
	}
	if len(assets) == 0 {
		return errors.New("checksums.txt contains no assets")
	}
	sort.Slice(assets, func(i, j int) bool {
		return assets[i].Name < assets[j].Name
	})

	m := trust.Manifest{
		SchemaVersion: trust.ManifestSchemaVersion,
		Version:       version,
		Assets:        assets,
	}
	manifestBytes, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}
	manifestBytes = append(manifestBytes, '\n')
	if _, err := trust.ParseManifest(manifestBytes); err != nil {
		return fmt.Errorf("validate manifest: %w", err)
	}
	sigBytes := trust.Sign(manifestBytes, priv)

	manifestPath := filepath.Join(distDir, "manifest.json")
	if err := os.WriteFile(manifestPath, manifestBytes, 0o644); err != nil {
		return fmt.Errorf("write manifest.json: %w", err)
	}
	sigPath := filepath.Join(distDir, "manifest.json.sig")
	if err := os.WriteFile(sigPath, sigBytes, 0o644); err != nil {
		return fmt.Errorf("write manifest.json.sig: %w", err)
	}
	sshsigPath := filepath.Join(distDir, "manifest.json.sshsig")
	if err := os.WriteFile(sshsigPath, sshSign(manifestBytes, priv), 0o644); err != nil {
		return fmt.Errorf("write manifest.json.sshsig: %w", err)
	}
	return nil
}

func isArchiveName(name string) bool {
	return strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".zip")
}

func parseArchiveName(name, version string) (osName, archName string, err error) {
	var stem string
	switch {
	case strings.HasSuffix(name, ".tar.gz"):
		stem = strings.TrimSuffix(name, ".tar.gz")
	case strings.HasSuffix(name, ".zip"):
		stem = strings.TrimSuffix(name, ".zip")
	default:
		return "", "", fmt.Errorf("archive %q must end with .tar.gz or .zip", name)
	}
	ver := strings.TrimPrefix(version, "v")
	var rest string
	switch {
	case strings.HasPrefix(stem, "fahis_"+version+"_"):
		rest = strings.TrimPrefix(stem, "fahis_"+version+"_")
	case ver != version && strings.HasPrefix(stem, "fahis_"+ver+"_"):
		rest = strings.TrimPrefix(stem, "fahis_"+ver+"_")
	default:
		return "", "", fmt.Errorf("archive %q does not match fahis_%s_<os>_<arch>.(tar.gz|zip)", name, version)
	}
	parts := strings.Split(rest, "_")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("archive %q does not have <os>_<arch> suffix", name)
	}
	return parts[0], parts[1], nil
}
