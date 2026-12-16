package utils

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync/atomic"
)

// Outbound is the RoundTripper for every connection to Garage and to the
// sign-in provider. LoadExtraCAs swaps what it delegates to, so clients built
// as package variables pick up the extra CAs without being rebuilt.
//
// A new outbound client to Garage or the provider must use it (or
// OutboundTLSConfig for an SDK that builds its own transport); otherwise it
// silently ignores EXTRA_CA_CERTS. There is deliberately no way to turn
// certificate verification off: the admin token and S3 secrets travel over
// these connections.
var Outbound http.RoundTripper = outboundRT{}

// outbound is what Outbound delegates to. It starts as a clone of the default
// transport, so the proxy, timeouts and HTTP/2 settings stay what they were.
var outbound atomic.Pointer[http.Transport]

// outboundTLS is the TLS config of the current extra-CA transport, or nil while
// only the system CAs are trusted.
var outboundTLS atomic.Pointer[tls.Config]

func init() {
	outbound.Store(defaultTransport())
}

func defaultTransport() *http.Transport {
	if t, ok := http.DefaultTransport.(*http.Transport); ok {
		return t.Clone()
	}
	return &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true}
}

type outboundRT struct{}

func (outboundRT) RoundTrip(req *http.Request) (*http.Response, error) {
	return outbound.Load().RoundTrip(req)
}

// LoadExtraCAs makes the certificates in the PEM file at path trusted for
// outbound connections, in addition to the system ones, and returns how many it
// found. An empty path changes nothing and returns (0, nil). On any error the
// transport is left as it was.
func LoadExtraCAs(path string) (int, error) {
	if path == "" {
		return 0, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("cannot read %s: %w", path, err)
	}

	var certs []*x509.Certificate
	for rest := data; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return 0, fmt.Errorf("cannot parse a certificate in %s: %w", path, err)
		}
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return 0, errors.New("no PEM certificates in " + path)
	}

	// The system pool is a copy, so adding to it never touches the shared one.
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	for _, cert := range certs {
		pool.AddCert(cert)
	}

	cfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	transport := defaultTransport()
	transport.TLSClientConfig = cfg

	outboundTLS.Store(cfg)
	outbound.Store(transport)
	return len(certs), nil
}

// OutboundTLSConfig returns a copy of the TLS config that trusts the extra CAs,
// for an SDK that builds its own transport. It is nil when none are loaded,
// which means the system default.
func OutboundTLSConfig() *tls.Config {
	cfg := outboundTLS.Load()
	if cfg == nil {
		return nil
	}
	return cfg.Clone()
}

// ResetExtraCAs goes back to trusting the system CAs only. Tests use it to undo
// LoadExtraCAs, because the transport is process-wide.
func ResetExtraCAs() {
	outboundTLS.Store(nil)
	outbound.Store(defaultTransport())
}
