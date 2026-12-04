package worker

import (
	"crypto/tls"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/worker/workertest"
)

// identityServer serves the policy identity of each request ("denied" when refused) over ServerTLS.
func identityServer(t *testing.T, pki *workertest.PKI, p Policy) string {
	t.Helper()
	cfg, err := ServerTLS(pki.ServerCert, pki.ServerKey, pki.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := p.Identify(r.TLS)
		if err != nil {
			if errcode.CodeOf(err) != errcode.PolicyDenied {
				t.Errorf("Identify error code = %s", errcode.CodeOf(err))
			}
			_, _ = io.WriteString(w, "denied")
			return
		}
		_, _ = io.WriteString(w, id)
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "https://" + ln.Addr().String() + "/"
}

func get(t *testing.T, url string, cfg *tls.Config) (string, error) {
	t.Helper()
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}}
	defer c.CloseIdleConnections()
	resp, err := c.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

func clientCfg(t *testing.T, ca, cert, key string) *tls.Config {
	t.Helper()
	cfg, err := ClientTLS(ca, cert, key)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestTLSIdentity(t *testing.T) {
	pki := workertest.NewPKI(t)
	goodCert, goodKey := pki.Client(t, "ci-linux")
	otherCert, otherKey := pki.Client(t, "ci-other")
	pinnedCert, pinnedKey := pki.Client(t, "ci-pinned")
	wrongPinCert, wrongPinKey := pki.Client(t, "ci-wrongpin")
	p := validPolicy()
	p.Clients = []PolicyClient{
		{CommonName: "ci-linux"},
		{CommonName: "ci-pinned", SHA256: workertest.Fingerprint(t, pinnedCert)},
		{CommonName: "ci-wrongpin", SHA256: workertest.Fingerprint(t, goodCert)},
	}
	url := identityServer(t, pki, p)

	cases := []struct {
		name, cert, key, want string
	}{
		{"listed", goodCert, goodKey, "mtls:ci-linux"},
		{"pinned", pinnedCert, pinnedKey, "mtls:ci-pinned"},
		{"unlisted", otherCert, otherKey, "denied"},
		{"pin mismatch", wrongPinCert, wrongPinKey, "denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := get(t, url, clientCfg(t, pki.CAFile, c.cert, c.key))
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Fatalf("identity = %q, want %q", got, c.want)
			}
		})
	}
}

func TestTLSHandshakeRejects(t *testing.T) {
	pki := workertest.NewPKI(t)
	p := validPolicy()
	p.Clients = []PolicyClient{{CommonName: "ci"}}
	url := identityServer(t, pki, p)
	rogueCert, rogueKey := pki.RogueClient(t, "ci")
	srvOnlyCert, srvOnlyKey := pki.ServerOnlyCert(t, "ci")

	t.Run("no client certificate", func(t *testing.T) {
		cfg := clientCfg(t, pki.CAFile, rogueCert, rogueKey)
		cfg.Certificates = nil
		if got, err := get(t, url, cfg); err == nil {
			t.Fatalf("request without a client certificate succeeded: %q", got)
		}
	})
	t.Run("rogue CA", func(t *testing.T) {
		if got, err := get(t, url, clientCfg(t, pki.CAFile, rogueCert, rogueKey)); err == nil {
			t.Fatalf("rogue client succeeded: %q", got)
		}
	})
	t.Run("server-only key usage", func(t *testing.T) {
		if got, err := get(t, url, clientCfg(t, pki.CAFile, srvOnlyCert, srvOnlyKey)); err == nil {
			t.Fatalf("server-only certificate accepted as a client: %q", got)
		}
	})
	t.Run("client does not trust a foreign worker", func(t *testing.T) {
		goodCert, goodKey := pki.Client(t, "ci")
		if _, err := get(t, url, clientCfg(t, pki.RogueCAFile, goodCert, goodKey)); err == nil {
			t.Fatal("client accepted a worker certificate outside its caFile")
		}
	})
}

func TestTLSConfigInputs(t *testing.T) {
	pki := workertest.NewPKI(t)
	cert, key := pki.Client(t, "ci")
	for name, f := range map[string]func() error{
		"server without client CA": func() error { _, err := ServerTLS(pki.ServerCert, pki.ServerKey, ""); return err },
		"server without cert":      func() error { _, err := ServerTLS("", pki.ServerKey, pki.CAFile); return err },
		"client without cert":      func() error { _, err := ClientTLS(pki.CAFile, "", key); return err },
		"client without key":       func() error { _, err := ClientTLS(pki.CAFile, cert, ""); return err },
		"mismatched pair":          func() error { _, err := ClientTLS(pki.CAFile, cert, pki.ServerKey); return err },
		"CA file without PEM":      func() error { _, err := ClientTLS(key, cert, key); return err },
		"missing file":             func() error { _, err := ClientTLS(pki.CAFile, cert+".missing", key); return err },
	} {
		t.Run(name, func(t *testing.T) {
			err := f()
			if errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("code = %s (%v), want INVALID_INPUT", errcode.CodeOf(err), err)
			}
			if err != nil && strings.Contains(err.Error(), "PRIVATE KEY") {
				t.Fatal("error text includes key material")
			}
		})
	}
	cfg, err := ServerTLS(pki.ServerCert, pki.ServerKey, pki.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MinVersion != tls.VersionTLS13 || cfg.ClientAuth != tls.RequireAndVerifyClientCert {
		t.Fatalf("server TLS = min %x auth %v", cfg.MinVersion, cfg.ClientAuth)
	}
}

func TestIdentifyUnverified(t *testing.T) {
	p := validPolicy()
	if _, err := p.Identify(nil); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatal("nil state accepted")
	}
	if _, err := p.Identify(&tls.ConnectionState{HandshakeComplete: true}); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatal("state without verified chains accepted")
	}
}
