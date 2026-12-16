package router

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/d7eeem/garage-webui-ng/utils"
)

// Each test stands a TLS server in for a service the backend calls, behind a
// certificate no system pool knows, and checks that the client in question
// fails until utils.LoadExtraCAs has been given that certificate. The
// transport is process-wide, so none of these may run in parallel.

// trustServer writes srv's certificate to a PEM file and loads it as an extra
// CA. It undoes that when the test ends.
func trustServer(t *testing.T, srv *httptest.Server) {
	t.Helper()
	utils.ResetExtraCAs()
	t.Cleanup(utils.ResetExtraCAs)

	path := filepath.Join(t.TempDir(), "ca.pem")
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := utils.LoadExtraCAs(path); n != 1 || err != nil {
		t.Fatalf("LoadExtraCAs = (%d, %v), want (1, nil)", n, err)
	}
}

func wantUnknownAuthority(t *testing.T, err error) {
	t.Helper()
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		t.Fatalf("error = %v, want an unknown authority error", err)
	}
}

func TestProxyTrustsTheExtraCAs(t *testing.T) {
	utils.ResetExtraCAs()
	t.Cleanup(utils.ResetExtraCAs)

	var reached int
	admin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(admin.Close)
	t.Setenv("API_BASE_URL", admin.URL)

	rec := httptest.NewRecorder()
	ProxyHandler(rec, httptest.NewRequest(http.MethodGet, "/v2/GetClusterStatus", nil))
	if rec.Code != http.StatusBadGateway || reached != 0 {
		t.Fatalf("before loading: status %d, reached %d, want 502 and 0", rec.Code, reached)
	}

	trustServer(t, admin)
	rec = httptest.NewRecorder()
	ProxyHandler(rec, httptest.NewRequest(http.MethodGet, "/v2/GetClusterStatus", nil))
	if rec.Code != http.StatusOK || reached != 1 {
		t.Fatalf("after loading: status %d, reached %d, want 200 and 1", rec.Code, reached)
	}
}

func TestBrowseListsOverTLSWithTheExtraCAs(t *testing.T) {
	utils.ResetExtraCAs()
	t.Cleanup(utils.ResetExtraCAs)

	const bucket = "extra-ca-bucket"
	f := newS3FixtureTLS(t, bucket)
	f.PutTestObject("photos/img1.jpg", "one", "image/jpeg")

	list := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		(&Browse{}).GetObjects(rec, newGetObjectsRequest(bucket, url.Values{"prefix": {"photos/"}}))
		return rec
	}

	// The admin API is behind the same untrusted certificate, so the listing
	// fails on the first call it makes. Trust only after that, then list again.
	if rec := list(); rec.Code == http.StatusOK {
		t.Fatalf("before loading: status = 200, want a failure, body=%s", rec.Body.String())
	}

	trustServer(t, f.adminServer)
	// Both fakes use the same httptest certificate, so one load covers the S3 one.
	rec := list()
	if rec.Code != http.StatusOK {
		t.Fatalf("after loading: status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
}

func TestOIDCDiscoveryTrustsTheExtraCAs(t *testing.T) {
	utils.ResetExtraCAs()
	t.Cleanup(utils.ResetExtraCAs)

	fp := newFakeProviderTLS(t)
	oidcEnv(t, fp, nil)
	cfg, err := loadOIDCConfig()
	if err != nil || cfg == nil {
		t.Fatalf("loadOIDCConfig = (%v, %v)", cfg, err)
	}

	_, err = oidcProvider(cfg)
	wantUnknownAuthority(t, err)

	trustServer(t, fp.srv)
	if _, err := oidcProvider(cfg); err != nil {
		t.Fatalf("discovery after loading: %v", err)
	}
}
