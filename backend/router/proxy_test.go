package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/d7eeem/garage-webui-ng/utils"
)

// The proxy must forward exactly the path the auth middleware judged. main.go
// has already stripped the /api prefix by the time either sees the request, so
// a second strip in the proxy would let /api/v1/key (allowed for a viewer, as
// it is not under /v1/) reach Garage as /v1/key (which a viewer is refused).
func TestProxyForwardsThePathTheMiddlewareSaw(t *testing.T) {
	var got string
	adminServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Path
	}))
	defer adminServer.Close()
	t.Setenv("API_BASE_URL", adminServer.URL)

	for _, path := range []string{"/v2/GetClusterStatus", "/api/v1/key", "/api/v2/GetKeyInfo"} {
		got = ""
		ProxyHandler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		if got != path {
			t.Errorf("request for %q reached Garage as %q", path, got)
		}
	}
}

// proxyCredentialSetup starts an admin fake that answers every request with
// status, registers it as cluster c1, and seeds cached credentials for c1 and
// c2. It returns a function that sends one proxied request to c1 and reports
// which seeded entries are still cached.
func proxyCredentialSetup(t *testing.T, status int) func(method, path string) (c1a, c1b, c2a bool) {
	t.Helper()
	utils.InitCacheManager()

	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	t.Cleanup(admin.Close)
	cluster := addTestCluster(t, "c1", admin.URL, "http://127.0.0.1:1", "c1-token")

	return func(method, path string) (bool, bool, bool) {
		utils.Cache.Set("key:c1:a", "creds", time.Hour)
		utils.Cache.Set("key:c1:b", "creds", time.Hour)
		utils.Cache.Set("key:c2:a", "creds", time.Hour)

		req := onCluster(httptest.NewRequest(method, path, nil), cluster)
		ProxyHandler(httptest.NewRecorder(), req)

		return utils.Cache.Get("key:c1:a") != nil, utils.Cache.Get("key:c1:b") != nil, utils.Cache.Get("key:c2:a") != nil
	}
}

// A successful change to which key can reach a bucket drops the addressed
// cluster's cached credentials, and only that cluster's.
func TestProxyEvictsCredentialsAfterAKeyChange(t *testing.T) {
	send := proxyCredentialSetup(t, http.StatusOK)

	c1a, c1b, c2a := send(http.MethodPost, "/v2/DenyBucketKey")
	if c1a || c1b {
		t.Errorf("cluster c1's cached credentials survived DenyBucketKey (a=%v b=%v)", c1a, c1b)
	}
	if !c2a {
		t.Error("cluster c2's cached credentials were dropped by a change on c1")
	}
}

func TestProxyEvictsForEveryKeyReachabilityEndpoint(t *testing.T) {
	send := proxyCredentialSetup(t, http.StatusOK)

	for _, name := range []string{
		"AllowBucketKey", "DenyBucketKey", "DeleteKey", "UpdateKey",
		"DeleteBucket", "AddBucketAlias", "RemoveBucketAlias",
	} {
		t.Run(name, func(t *testing.T) {
			if c1a, c1b, _ := send(http.MethodPost, "/v2/"+name); c1a || c1b {
				t.Errorf("%s did not drop cluster c1's cached credentials", name)
			}
		})
	}
}

func TestProxyKeepsCredentialsWhenNothingChanged(t *testing.T) {
	t.Run("Garage refused the change", func(t *testing.T) {
		send := proxyCredentialSetup(t, http.StatusBadRequest)
		if c1a, c1b, c2a := send(http.MethodPost, "/v2/DenyBucketKey"); !c1a || !c1b || !c2a {
			t.Errorf("a failed change dropped cached credentials (c1a=%v c1b=%v c2a=%v)", c1a, c1b, c2a)
		}
	})

	t.Run("a read", func(t *testing.T) {
		send := proxyCredentialSetup(t, http.StatusOK)
		if c1a, c1b, c2a := send(http.MethodGet, "/v2/GetBucketInfo"); !c1a || !c1b || !c2a {
			t.Errorf("a GET dropped cached credentials (c1a=%v c1b=%v c2a=%v)", c1a, c1b, c2a)
		}
	})

	t.Run("an endpoint outside the set", func(t *testing.T) {
		send := proxyCredentialSetup(t, http.StatusOK)
		if c1a, c1b, c2a := send(http.MethodPost, "/v2/CreateBucket"); !c1a || !c1b || !c2a {
			t.Errorf("CreateBucket dropped cached credentials (c1a=%v c1b=%v c2a=%v)", c1a, c1b, c2a)
		}
	})
}
