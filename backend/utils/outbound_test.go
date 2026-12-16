package utils

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The transport behind Outbound is process-wide, so these tests neither run in
// parallel nor leave a loaded pool behind.

// tlsServer starts a TLS server for 127.0.0.1 behind its own self-signed
// certificate, generated here so no key or certificate is ever committed. It
// returns the certificate as PEM.
func tlsServer(t *testing.T, h http.Handler) (*httptest.Server, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		t.Fatalf("serial: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "outbound test " + serial.String()},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}

	srv := httptest.NewUnstartedServer(h)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func ok(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }

func writeFile(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func getVia(rt http.RoundTripper, url string) error {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Transport: rt, Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func wantUnknownAuthority(t *testing.T, err error) {
	t.Helper()
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		t.Fatalf("error = %v, want an unknown authority error", err)
	}
}

func resetOutbound(t *testing.T) {
	t.Helper()
	ResetExtraCAs()
	t.Cleanup(ResetExtraCAs)
}

func TestOutboundRejectsAnUnknownAuthorityUntilItIsLoaded(t *testing.T) {
	resetOutbound(t)
	srv, certPEM := tlsServer(t, http.HandlerFunc(ok))

	wantUnknownAuthority(t, getVia(Outbound, srv.URL))

	n, err := LoadExtraCAs(writeFile(t, certPEM))
	if n != 1 || err != nil {
		t.Fatalf("LoadExtraCAs = (%d, %v), want (1, nil)", n, err)
	}
	if err := getVia(Outbound, srv.URL); err != nil {
		t.Fatalf("request after loading: %v", err)
	}
}

func TestOutboundKeepsTheSystemPool(t *testing.T) {
	resetOutbound(t)
	system, err := x509.SystemCertPool()
	if err != nil || system == nil || system.Equal(x509.NewCertPool()) {
		t.Skip("no system certificate pool on this host, so there is nothing to keep")
	}

	_, certPEM := tlsServer(t, http.HandlerFunc(ok))
	if _, err := LoadExtraCAs(writeFile(t, certPEM)); err != nil {
		t.Fatalf("LoadExtraCAs: %v", err)
	}

	block, _ := pem.Decode(certPEM)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("ParseCertificate: %v", err)
	}
	want := system.Clone()
	want.AddCert(cert)

	if got := OutboundTLSConfig().RootCAs; !got.Equal(want) {
		t.Error("the loaded pool is not the system pool plus the extra certificate")
	}
}

func TestOutboundTrustsEveryCertificateInTheFile(t *testing.T) {
	resetOutbound(t)
	one, onePEM := tlsServer(t, http.HandlerFunc(ok))
	two, twoPEM := tlsServer(t, http.HandlerFunc(ok))

	both := append(append([]byte("# the homelab CAs\n"), onePEM...), twoPEM...)
	n, err := LoadExtraCAs(writeFile(t, both))
	if n != 2 || err != nil {
		t.Fatalf("LoadExtraCAs = (%d, %v), want (2, nil)", n, err)
	}
	for _, srv := range []*httptest.Server{one, two} {
		if err := getVia(Outbound, srv.URL); err != nil {
			t.Errorf("request to %s: %v", srv.URL, err)
		}
	}
}

func TestOutboundTLSConfigFollowsTheLoadedCAs(t *testing.T) {
	resetOutbound(t)
	if cfg := OutboundTLSConfig(); cfg != nil {
		t.Fatalf("OutboundTLSConfig() = %v before loading, want nil (the system default)", cfg)
	}

	srv, certPEM := tlsServer(t, http.HandlerFunc(ok))
	if _, err := LoadExtraCAs(writeFile(t, certPEM)); err != nil {
		t.Fatalf("LoadExtraCAs: %v", err)
	}
	cfg := OutboundTLSConfig()
	if cfg == nil || cfg.MinVersion != tls.VersionTLS12 || cfg.InsecureSkipVerify {
		t.Fatalf("OutboundTLSConfig() = %+v, want a verifying TLS 1.2+ config", cfg)
	}

	// A transport built the way the S3 client builds it trusts the server.
	tr := &http.Transport{TLSClientConfig: cfg}
	defer tr.CloseIdleConnections()
	if err := getVia(tr, srv.URL); err != nil {
		t.Fatalf("request through OutboundTLSConfig(): %v", err)
	}
}

func TestLoadExtraCAsRefusesBadInputAndChangesNothing(t *testing.T) {
	resetOutbound(t)
	srv, certPEM := tlsServer(t, http.HandlerFunc(ok))
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("not a real key")})
	broken := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("not a certificate")})

	cases := map[string]string{
		"missing file":           filepath.Join(t.TempDir(), "absent.pem"),
		"junk":                   writeFile(t, []byte("this is not PEM")),
		"private key only":       writeFile(t, key),
		"unparsable certificate": writeFile(t, broken),
		"empty file":             writeFile(t, nil),
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			n, err := LoadExtraCAs(path)
			if err == nil || n != 0 {
				t.Fatalf("LoadExtraCAs = (%d, %v), want (0, error)", n, err)
			}
			wantUnknownAuthority(t, getVia(Outbound, srv.URL))
			if OutboundTLSConfig() != nil {
				t.Error("a refused file changed the TLS config")
			}
		})
	}

	// A private key next to a certificate is skipped, not counted.
	n, err := LoadExtraCAs(writeFile(t, append(key, certPEM...)))
	if n != 1 || err != nil {
		t.Fatalf("certificate after a key: LoadExtraCAs = (%d, %v), want (1, nil)", n, err)
	}
}

func TestLoadExtraCAsWithoutAPathChangesNothing(t *testing.T) {
	resetOutbound(t)
	srv, _ := tlsServer(t, http.HandlerFunc(ok))

	n, err := LoadExtraCAs("")
	if n != 0 || err != nil {
		t.Fatalf("LoadExtraCAs(\"\") = (%d, %v), want (0, nil)", n, err)
	}
	wantUnknownAuthority(t, getVia(Outbound, srv.URL))
	if OutboundTLSConfig() != nil {
		t.Error("an empty path changed the TLS config")
	}
}

// The clients that take Outbound as a package variable, built before
// LoadExtraCAs ran, must still pick the certificates up.
func TestClusterFetchTrustsTheExtraCAs(t *testing.T) {
	resetOutbound(t)
	srv, certPEM := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Setenv("API_BASE_URL", srv.URL)

	_, err := Garage.Fetch("/anything", &FetchOptions{})
	wantUnknownAuthority(t, err)

	if _, err := LoadExtraCAs(writeFile(t, certPEM)); err != nil {
		t.Fatalf("LoadExtraCAs: %v", err)
	}
	if _, err := Garage.Fetch("/anything", &FetchOptions{}); err != nil {
		t.Fatalf("Fetch after loading: %v", err)
	}
}

func TestProbeClusterTrustsTheExtraCAs(t *testing.T) {
	resetOutbound(t)
	srv, certPEM := tlsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"healthy"}`))
	}))

	before := ProbeCluster(context.Background(), srv.URL, "token", "http://127.0.0.1:1")
	if before.Admin != ProbeUnreachable {
		t.Fatalf("admin before loading = %q, want %q", before.Admin, ProbeUnreachable)
	}

	if _, err := LoadExtraCAs(writeFile(t, certPEM)); err != nil {
		t.Fatalf("LoadExtraCAs: %v", err)
	}
	after := ProbeCluster(context.Background(), srv.URL, "token", "http://127.0.0.1:1")
	if after.Admin != ProbeOK {
		t.Fatalf("admin after loading = %q, want %q", after.Admin, ProbeOK)
	}
}
