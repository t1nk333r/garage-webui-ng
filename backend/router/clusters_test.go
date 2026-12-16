package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/d7eeem/garage-webui-ng/schema"
	"github.com/d7eeem/garage-webui-ng/utils"
)

// addTestCluster registers a cluster from CLUSTERS_FILE beside the primary,
// through the same loader main uses, and removes it when the test ends.
func addTestCluster(t *testing.T, id, adminURL, s3URL, token string) *utils.Cluster {
	t.Helper()
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenPath, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "clusters.toml")
	body := fmt.Sprintf("[[cluster]]\nid = %q\nname = \"Cluster %s\"\nadmin_url = %q\nadmin_token_file = %q\ns3_url = %q\n",
		id, strings.ToUpper(id), adminURL, tokenPath, s3URL)
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	extra, err := utils.LoadClusters(file)
	if err != nil {
		t.Fatalf("LoadClusters: %v", err)
	}
	utils.SetExtraClusters(extra)
	t.Cleanup(func() { utils.SetExtraClusters(nil) })
	return extra[0]
}

func onCluster(r *http.Request, c *utils.Cluster) *http.Request {
	return r.WithContext(utils.WithCluster(r.Context(), c))
}

// Two clusters can each have a bucket of the same name. Browsing it must read
// the addressed cluster's objects with that cluster's key, even after the
// other cluster's credentials for the same name are cached.
func TestBrowseReadsTheAddressedCluster(t *testing.T) {
	const bucket = "shared-name"

	other := newS3Fixture(t, bucket)
	other.PutTestObject("only-on-other.txt", "b", "text/plain")
	cluster := addTestCluster(t, "other", other.adminServer.URL, other.s3Server.URL, "other-token")

	primary := newS3Fixture(t, bucket) // points the environment at itself
	primary.PutTestObject("only-on-primary.txt", "a", "text/plain")

	list := func(r *http.Request) string {
		r.SetPathValue("bucket", bucket)
		rec := httptest.NewRecorder()
		(&Browse{}).GetObjects(rec, r)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	got := list(httptest.NewRequest(http.MethodGet, "/browse/"+bucket, nil))
	if !strings.Contains(got, "only-on-primary.txt") || strings.Contains(got, "only-on-other.txt") {
		t.Fatalf("primary listing = %s", got)
	}

	got = list(onCluster(httptest.NewRequest(http.MethodGet, "/browse/"+bucket, nil), cluster))
	if !strings.Contains(got, "only-on-other.txt") || strings.Contains(got, "only-on-primary.txt") {
		t.Fatalf("other cluster's listing = %s", got)
	}
	if len(other.AdminPaths()) == 0 {
		t.Error("the other cluster's admin API was never asked for the bucket's key; the primary's cached key was reused")
	}
}

// The catch-all proxy must send an addressed request to that cluster's admin
// API with that cluster's token, never the primary's.
func TestProxyUsesTheAddressedCluster(t *testing.T) {
	type hit struct{ path, auth string }
	var mu sync.Mutex
	var hits = map[string][]hit{}
	server := func(name string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			hits[name] = append(hits[name], hit{r.URL.Path, r.Header.Get("Authorization")})
			mu.Unlock()
		}))
		t.Cleanup(s.Close)
		return s
	}
	primary, other := server("primary"), server("other")
	t.Setenv("API_BASE_URL", primary.URL)
	t.Setenv("API_ADMIN_KEY", "primary-token")
	cluster := addTestCluster(t, "other", other.URL, "http://127.0.0.1:1", "other-token")

	ProxyHandler(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/v2/GetClusterStatus", nil))
	ProxyHandler(httptest.NewRecorder(), onCluster(httptest.NewRequest(http.MethodGet, "/v2/ListKeys", nil), cluster))

	mu.Lock()
	defer mu.Unlock()
	if want := []hit{{"/v2/GetClusterStatus", "Bearer primary-token"}}; fmt.Sprint(hits["primary"]) != fmt.Sprint(want) {
		t.Errorf("primary got %v, want %v", hits["primary"], want)
	}
	if want := []hit{{"/v2/ListKeys", "Bearer other-token"}}; fmt.Sprint(hits["other"]) != fmt.Sprint(want) {
		t.Errorf("other cluster got %v, want %v", hits["other"], want)
	}
}

func TestGetClusters(t *testing.T) {
	t.Setenv("CLUSTER_NAME", "Mars")
	addTestCluster(t, "qassim", "http://10.0.0.9:3903", "http://10.0.0.9:3900", "secret-token")

	rec := httptest.NewRecorder()
	(&Config{}).GetClusters(rec, httptest.NewRequest(http.MethodGet, "/clusters", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret-token") || strings.Contains(rec.Body.String(), "10.0.0.9") {
		t.Fatalf("GET /clusters leaks a token or an endpoint: %s", rec.Body.String())
	}
	var got []schema.ClusterInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := []schema.ClusterInfo{
		{ID: "default", Name: "Mars", Primary: true},
		{ID: "qassim", Name: "Cluster QASSIM"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("GET /clusters = %+v, want %+v", got, want)
	}
}

// GET /config answers for the addressed cluster: its region and its sharing
// setting, not the primary's environment.
func TestConfigIsPerCluster(t *testing.T) {
	t.Setenv("S3_PUBLIC_ENDPOINT_URL", "https://s3.primary.example")
	t.Setenv("S3_REGION", "primary-region")
	cluster := addTestCluster(t, "other", "http://10.0.0.9:3903", "http://10.0.0.9:3900", "tok")

	rec := httptest.NewRecorder()
	(&Config{}).GetAll(rec, onCluster(httptest.NewRequest(http.MethodGet, "/config", nil), cluster))
	var got schema.ConfigResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Sharing {
		t.Error("the other cluster reports sharing on, from the primary's S3_PUBLIC_ENDPOINT_URL")
	}
	if got.S3API.S3Region != "garage" {
		t.Errorf("s3_region = %q, want the other cluster's default %q", got.S3API.S3Region, "garage")
	}
}

// An archive token minted on one cluster must not stream the same bucket name
// from another.
func TestDownloadTokenIsBoundToItsCluster(t *testing.T) {
	utils.InitCacheManager()
	cluster := addTestCluster(t, "other", "http://127.0.0.1:1", "http://127.0.0.1:1", "tok")
	withDownloadSession(t, "alice", func(r *http.Request) {
		token := mintDownloadToken(t, r, "bucket-a", []string{"x.txt"})
		rec := requestArchive(onCluster(r, cluster), "bucket-a", token)
		if rec.Code != http.StatusForbidden {
			t.Errorf("status = %d, want 403", rec.Code)
		}
	})
}

// End to end through the real router: an unknown cluster is a 404 before any
// handler runs, and a known one reaches the middleware chain with the prefix
// gone (here, the session check, since the request has no session).
func TestRouterClusterPrefix(t *testing.T) {
	sessMgr := utils.InitSessionManager(nil)
	addTestCluster(t, "other", "http://127.0.0.1:1", "http://127.0.0.1:1", "tok")
	api := sessMgr.LoadAndSave(HandleApiRouter())

	for _, tc := range []struct {
		path string
		want int
	}{
		{"/c/nope/config", http.StatusNotFound},
		{"/c/Other/config", http.StatusNotFound},
		{"/c/other/config", http.StatusUnauthorized},
		{"/c/default/config", http.StatusUnauthorized},
		{"/c/other/setup/status", http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.want {
			t.Errorf("GET %s = %d, want %d (body %s)", tc.path, rec.Code, tc.want, rec.Body.String())
		}
	}
}
