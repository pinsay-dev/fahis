// Package workertest makes throwaway certificate authorities and certificates for worker tests.
package workertest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// PKI is a test CA (it signs the server certificate and the good clients) plus an unrelated rogue CA.
type PKI struct {
	Dir         string
	CAFile      string
	ServerCert  string
	ServerKey   string
	RogueCAFile string

	ca, rogue issuer
}

type issuer struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

var serial atomic.Int64

// NewPKI writes a CA, a server certificate for 127.0.0.1 and localhost, and a rogue CA into t.TempDir().
func NewPKI(t testing.TB) *PKI {
	t.Helper()
	p := &PKI{Dir: t.TempDir()}
	p.ca = newCA(t, "fahis test CA")
	p.rogue = newCA(t, "fahis rogue CA")
	p.CAFile = writeCert(t, p.Dir, "ca.pem", p.ca.cert)
	p.RogueCAFile = writeCert(t, p.Dir, "rogue-ca.pem", p.rogue.cert)
	p.ServerCert, p.ServerKey = issue(t, p.Dir, "server", p.ca, &x509.Certificate{
		Subject:     pkix.Name{CommonName: "fahis-worker"},
		DNSNames:    []string{"localhost"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	})
	return p
}

// Client issues a client certificate with CommonName cn from the test CA.
func (p *PKI) Client(t testing.TB, cn string) (certFile, keyFile string) {
	t.Helper()
	return issue(t, p.Dir, "client-"+cn, p.ca, clientTemplate(cn, x509.ExtKeyUsageClientAuth))
}

// RogueClient issues a client certificate with CommonName cn from the rogue CA.
func (p *PKI) RogueClient(t testing.TB, cn string) (certFile, keyFile string) {
	t.Helper()
	return issue(t, p.Dir, "rogue-"+cn, p.rogue, clientTemplate(cn, x509.ExtKeyUsageClientAuth))
}

// ServerOnlyCert issues a certificate from the test CA that is valid for server authentication only.
func (p *PKI) ServerOnlyCert(t testing.TB, cn string) (certFile, keyFile string) {
	t.Helper()
	return issue(t, p.Dir, "serveronly-"+cn, p.ca, clientTemplate(cn, x509.ExtKeyUsageServerAuth))
}

// Fingerprint returns the lowercase hex SHA-256 of the certificate's DER encoding.
func Fingerprint(t testing.TB, certFile string) string {
	t.Helper()
	data, err := os.ReadFile(certFile)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := pem.Decode(data)
	if b == nil {
		t.Fatalf("no PEM block in %s", certFile)
	}
	sum := sha256.Sum256(b.Bytes)
	return hex.EncodeToString(sum[:])
}

func clientTemplate(cn string, eku x509.ExtKeyUsage) *x509.Certificate {
	return &x509.Certificate{Subject: pkix.Name{CommonName: cn}, ExtKeyUsage: []x509.ExtKeyUsage{eku}}
}

func newKey(t testing.TB) *ecdsa.PrivateKey {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func nextSerial() *big.Int {
	return big.NewInt(time.Now().UnixNano() + serial.Add(1))
}

func newCA(t testing.TB, cn string) issuer {
	t.Helper()
	key := newKey(t)
	tmpl := &x509.Certificate{
		SerialNumber:          nextSerial(),
		Subject:               pkix.Name{CommonName: cn},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return issuer{cert: cert, key: key}
}

func issue(t testing.TB, dir, name string, by issuer, tmpl *x509.Certificate) (certFile, keyFile string) {
	t.Helper()
	key := newKey(t)
	tmpl.SerialNumber = nextSerial()
	tmpl.NotBefore = time.Now().Add(-time.Hour)
	tmpl.NotAfter = time.Now().Add(24 * time.Hour)
	tmpl.KeyUsage = x509.KeyUsageDigitalSignature
	der, err := x509.CreateCertificate(rand.Reader, tmpl, by.cert, &key.PublicKey, by.key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	certFile = writeCert(t, dir, name+".pem", cert)
	kder, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyFile = filepath.Join(dir, name+"-key.pem")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kder}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

func writeCert(t testing.TB, dir, name string, cert *x509.Certificate) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
