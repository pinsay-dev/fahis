package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/trust"
)

func sshsigTestDist(t *testing.T, priv ed25519.PrivateKey) string {
	t.Helper()
	dist := t.TempDir()
	name := "fahis_0.1.0_windows_amd64.zip"
	data := []byte("fake windows zip payload")
	if err := os.WriteFile(filepath.Join(dist, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if err := os.WriteFile(filepath.Join(dist, "checksums.txt"), []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), name)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := signDist(dist, "0.1.0", priv); err != nil {
		t.Fatalf("signDist: %v", err)
	}
	return dist
}

// errSSHKeygenTimeout reports that ssh-keygen did not finish in time (seen with Windows OpenSSH over a
// non-interactive ssh session, where -Y verify never returns).
var errSSHKeygenTimeout = errors.New("ssh-keygen did not finish within 20s")

func sshKeygenVerify(t *testing.T, bin, signers, sigFile, namespace string, manifest []byte) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-Y", "verify", "-f", signers, "-I", "fahis-release", "-n", namespace, "-s", sigFile)
	cmd.Stdin = strings.NewReader(string(manifest))
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		if runtime.GOOS == "windows" {
			t.Skipf("ssh-keygen -Y verify did not return on this Windows host (OpenSSH over a non-interactive session); the signature format is checked on macOS and Linux")
		}
		t.Fatalf("%v", errSSHKeygenTimeout)
	}
	return string(out), err
}

func TestSSHSigVerifiesWithSSHKeygen(t *testing.T) {
	bin, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen not on PATH")
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dist := sshsigTestDist(t, priv)
	sigFile := filepath.Join(dist, "manifest.json.sshsig")
	manifest, err := os.ReadFile(filepath.Join(dist, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	signers := filepath.Join(t.TempDir(), "allowed_signers")
	if err := os.WriteFile(signers, []byte(allowedSignersLine(pub)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := sshKeygenVerify(t, bin, signers, sigFile, "fahis-release", manifest)
	if err != nil || !strings.Contains(out, `Good "fahis-release" signature`) {
		t.Fatalf("good signature rejected: %v: %s", err, out)
	}

	changed := append([]byte(nil), manifest...)
	changed[len(changed)-2] ^= 1
	if out, err := sshKeygenVerify(t, bin, signers, sigFile, "fahis-release", changed); err == nil {
		t.Fatalf("changed manifest accepted: %s", out)
	}
	if out, err := sshKeygenVerify(t, bin, signers, sigFile, "other", manifest); err == nil {
		t.Fatalf("namespace other accepted: %s", out)
	}

	_, priv2, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dist2 := sshsigTestDist(t, priv2)
	sig2 := filepath.Join(dist2, "manifest.json.sshsig")
	if out, err := sshKeygenVerify(t, bin, signers, sig2, "fahis-release", manifest); err == nil {
		t.Fatalf("signature from a second key accepted: %s", out)
	}
}

func TestInstallPS1KeyMatchesTrust(t *testing.T) {
	raw, err := os.ReadFile("../../scripts/install.ps1")
	if err != nil {
		t.Fatal(err)
	}
	script := string(raw)
	k := trust.ReleaseKeys[0]
	if n := strings.Count(script, allowedSignersLine(k.Key)); n != 1 {
		t.Fatalf("install.ps1 must contain the allowed_signers line of trust.ReleaseKeys[0] exactly once, found %d", n)
	}
	if !strings.Contains(script, k.ID) {
		t.Fatalf("install.ps1 does not contain key ID %s", k.ID)
	}
}
