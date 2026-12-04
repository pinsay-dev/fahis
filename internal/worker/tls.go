// Package worker serves and reaches remote device workers: HTTPS JSON under /v1 with mutual TLS (SPEC §14).
package worker

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"os"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// maxPEMBytes bounds every certificate, key and CA file read.
const maxPEMBytes = 1 << 20

// ServerTLS returns the worker's TLS configuration: TLS 1.3 only, and every client must present a certificate that
// chains to clientCAFile and is valid for client authentication. There is no other mode (SPEC §14).
func ServerTLS(certFile, keyFile, clientCAFile string) (*tls.Config, error) {
	if certFile == "" || keyFile == "" || clientCAFile == "" {
		return nil, errcode.New(errcode.InvalidInput, "worker TLS needs a server certificate, its key and a client CA")
	}
	cert, err := loadKeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	pool, err := loadPool(clientCAFile)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
	}, nil
}

// ClientTLS returns a controller's TLS configuration for one worker: TLS 1.3 only, the worker verified against
// caFile alone when it is set (the system roots otherwise), and the client certificate always presented.
func ClientTLS(caFile, certFile, keyFile string) (*tls.Config, error) {
	if certFile == "" || keyFile == "" {
		return nil, errcode.New(errcode.InvalidInput, "a worker needs certFile and keyFile: workers accept only clients with a certificate")
	}
	cert, err := loadKeyPair(certFile, keyFile)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}}
	if caFile != "" {
		pool, err := loadPool(caFile)
		if err != nil {
			return nil, err
		}
		cfg.RootCAs = pool
	}
	return cfg, nil
}

func readPEM(path, what string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, what+" could not be read: "+path, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPEMBytes+1))
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, what+" could not be read: "+path, err)
	}
	if len(data) > maxPEMBytes {
		return nil, errcode.New(errcode.InvalidInput, what+" is larger than 1 MiB: "+path)
	}
	return data, nil
}

func loadKeyPair(certFile, keyFile string) (tls.Certificate, error) {
	certPEM, err := readPEM(certFile, "certificate")
	if err != nil {
		return tls.Certificate{}, err
	}
	keyPEM, err := readPEM(keyFile, "private key")
	if err != nil {
		return tls.Certificate{}, err
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		// The parse error never includes key material.
		return tls.Certificate{}, errcode.Wrap(errcode.InvalidInput, "certificate and key do not form a valid pair: "+certFile, err)
	}
	return cert, nil
}

func loadPool(caFile string) (*x509.CertPool, error) {
	data, err := readPEM(caFile, "CA certificate")
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		return nil, errcode.New(errcode.InvalidInput, "no PEM certificate found in CA file: "+caFile)
	}
	return pool, nil
}
