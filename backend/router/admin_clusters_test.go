package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/d7eeem/garage-webui-ng/store"
	"github.com/d7eeem/garage-webui-ng/utils"
)

const fakeGarageToken = "Zm9yLXRlc3RzLW9ubHktbm90LWEtcmVhbC10b2tlbg=="

// fakeGarage answers the two admin calls the probe makes, accepting only
// fakeGarageToken, and an S3 port that refuses everyone with 403 the way
// Garage does for an anonymous request.
func fakeGarage(t *testing.T) (adminURL, s3URL string) {
	t.Helper()
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+fakeGarageToken {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/v2/GetClusterHealth":
			w.Write([]byte(`{"status":"healthy","knownNodes":1,"connectedNodes":1}`))
		case "/v2/GetNodeInfo":
			w.Write([]byte(`{"success":{"abc":{"garageVersion":"v2.6.0"}}}`))
		default:
			w.Write([]byte(`[]`))
		}
	}))
	s3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(admin.Close)
	t.Cleanup(s3.Close)
	return admin.URL, s3.URL
}

// clusterAdminFixture is a store, a key beside it, no extra clusters, and the
// cluster routes behind a session of the given role.
func clusterAdminFixture(t *testing.T, role string) (*store.Store, http.Handler) {
	t.Helper()
	st := newTestStore(t)
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "users.db"))
	t.Setenv("CLUSTER_SECRET_KEY_FILE", "")
	store.ForgetClusterKey()
	t.Cleanup(store.ForgetClusterKey)
	utils.InitCacheManager()
	utils.SetStoredClusters(nil)
	t.Cleanup(func() { utils.SetStoredClusters(nil); utils.SetExtraClusters(nil) })

	sessMgr := utils.InitSessionManager(nil)
	ac := &AdminClusters{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /admin/clusters", ac.List)
	mux.HandleFunc("POST /admin/clusters", ac.Create)
	mux.HandleFunc("POST /admin/clusters/test", ac.Test)
	mux.HandleFunc("PATCH /admin/clusters/{id}", ac.Update)
	mux.HandleFunc("DELETE /admin/clusters/{id}", ac.Delete)
	return st, sessMgr.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		utils.Session.Set(r, "authenticated", true)
		utils.Session.Set(r, "username", "alice")
		utils.Session.Set(r, "role", role)
		mux.ServeHTTP(w, r)
	}))
}

// noTokenIn fails when a response body carries the token or a sealed one.
func noTokenIn(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if body := w.Body.String(); strings.Contains(body, fakeGarageToken) || strings.Contains(body, "v1:") {
		t.Fatalf("response leaks a token: %s", body)
	}
}

func TestAdminClustersLifecycle(t *testing.T) {
	st, h := clusterAdminFixture(t, store.RoleAdmin)
	adminURL, s3URL := fakeGarage(t)
	body := map[string]any{"id": "qassim", "name": "Qassim", "adminUrl": adminURL + "/", "adminToken": "wrong-token", "s3Url": s3URL}

	// A token the cluster refuses is not saved.
	w := callAdmin(t, h, http.MethodPost, "/admin/clusters", body)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "refused the token") {
		t.Fatalf("wrong token: %d %s", w.Code, w.Body.String())
	}
	if rows, _ := st.ListClusters(t.Context()); len(rows) != 0 {
		t.Fatalf("a refused cluster was stored: %+v", rows)
	}

	body["adminToken"] = "  " + fakeGarageToken + "\n"
	w = callAdmin(t, h, http.MethodPost, "/admin/clusters", body)
	if w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	noTokenIn(t, w)

	c := utils.ClusterByID("qassim")
	if c == nil || c.Source != utils.SourceSettings || c.GetAdminKey() != fakeGarageToken || c.GetAdminEndpoint() != adminURL {
		t.Fatalf("not live in the registry after create: %+v", c)
	}
	row, _ := st.GetCluster(t.Context(), "qassim")
	if row == nil || strings.Contains(row.AdminTokenEnc, fakeGarageToken) || !strings.HasPrefix(row.AdminTokenEnc, "v1:") {
		t.Fatalf("stored row %+v", row)
	}

	// The same ID again, and the primary's ID, are refused.
	if w := callAdmin(t, h, http.MethodPost, "/admin/clusters", body); w.Code != http.StatusConflict {
		t.Errorf("duplicate id: %d", w.Code)
	}
	body["id"] = "default"
	if w := callAdmin(t, h, http.MethodPost, "/admin/clusters", body); w.Code != http.StatusBadRequest {
		t.Errorf("the primary's id: %d", w.Code)
	}

	// The list shows the primary read-only and the new one editable.
	w = callAdmin(t, h, http.MethodGet, "/admin/clusters", nil)
	noTokenIn(t, w)
	var list []clusterView
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Source != utils.SourcePrimary || list[0].Editable || list[1].ID != "qassim" || !list[1].Editable {
		t.Fatalf("list = %+v", list)
	}

	// Rename without retyping the token: the stored one is kept.
	w = callAdmin(t, h, http.MethodPatch, "/admin/clusters/qassim", map[string]any{"name": "Qassim (TrueNAS)", "adminUrl": adminURL, "s3Url": s3URL})
	if w.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	noTokenIn(t, w)
	if c := utils.ClusterByID("qassim"); c == nil || c.DisplayName() != "Qassim (TrueNAS)" || c.GetAdminKey() != fakeGarageToken {
		t.Fatalf("after rename: %+v", c)
	}

	// The primary is edited where it is defined.
	if w := callAdmin(t, h, http.MethodPatch, "/admin/clusters/default", map[string]any{"name": "x"}); w.Code != http.StatusForbidden {
		t.Errorf("PATCH the primary: %d", w.Code)
	}
	if w := callAdmin(t, h, http.MethodDelete, "/admin/clusters/default", nil); w.Code != http.StatusForbidden {
		t.Errorf("DELETE the primary: %d", w.Code)
	}

	// Cached bucket keys go with the cluster.
	utils.Cache.Set("key:qassim:frigate", "cached", 0)
	if w := callAdmin(t, h, http.MethodDelete, "/admin/clusters/qassim", nil); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	if utils.ClusterByID("qassim") != nil {
		t.Error("still in the registry after delete")
	}
	if utils.Cache.Get("key:qassim:frigate") != nil {
		t.Error("its cached bucket key survived the delete")
	}
	if w := callAdmin(t, h, http.MethodDelete, "/admin/clusters/qassim", nil); w.Code != http.StatusNotFound {
		t.Errorf("second delete: %d", w.Code)
	}
}

func TestAdminClustersTest(t *testing.T) {
	_, h := clusterAdminFixture(t, store.RoleAdmin)
	adminURL, s3URL := fakeGarage(t)

	probe := func(body map[string]any) utils.ProbeResult {
		t.Helper()
		w := callAdmin(t, h, http.MethodPost, "/admin/clusters/test", body)
		if w.Code != http.StatusOK {
			t.Fatalf("test %v: %d %s", body, w.Code, w.Body.String())
		}
		noTokenIn(t, w)
		var p utils.ProbeResult
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}

	if p := probe(map[string]any{"adminUrl": adminURL, "adminToken": fakeGarageToken, "s3Url": s3URL}); !p.OK() || p.GarageVersion != "v2.6.0" || p.Health != "healthy" {
		t.Errorf("good cluster: %+v", p)
	}
	if p := probe(map[string]any{"adminUrl": adminURL, "adminToken": fakeGarageToken + "#", "s3Url": s3URL}); p.Admin != utils.ProbeTokenRefused || p.AdminStatus != 403 {
		t.Errorf("token with a stray character: %+v", p)
	}
	if p := probe(map[string]any{"adminUrl": "http://127.0.0.1:1", "adminToken": "x", "s3Url": "http://127.0.0.1:1"}); p.Admin != utils.ProbeUnreachable || p.S3 != utils.ProbeUnreachable {
		t.Errorf("closed ports: %+v", p)
	}
	if w := callAdmin(t, h, http.MethodPost, "/admin/clusters/test", map[string]any{"adminUrl": "file:///etc/passwd", "adminToken": "x", "s3Url": s3URL}); w.Code != http.StatusBadRequest {
		t.Errorf("a file: URL: %d", w.Code)
	}

	// A saved cluster is tested by ID alone, with its stored token.
	if w := callAdmin(t, h, http.MethodPost, "/admin/clusters", map[string]any{"id": "q", "adminUrl": adminURL, "adminToken": fakeGarageToken, "s3Url": s3URL}); w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	if p := probe(map[string]any{"id": "q"}); !p.OK() {
		t.Errorf("test by id: %+v", p)
	}
}

// A lost key leaves the cluster out of the switcher and says why in its row;
// entering the token again brings it back.
func TestAdminClustersLostKey(t *testing.T) {
	_, h := clusterAdminFixture(t, store.RoleAdmin)
	adminURL, s3URL := fakeGarage(t)
	if w := callAdmin(t, h, http.MethodPost, "/admin/clusters", map[string]any{"id": "q", "adminUrl": adminURL, "adminToken": fakeGarageToken, "s3Url": s3URL}); w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}

	if err := os.Remove(store.ClusterKeyPath()); err != nil {
		t.Fatal(err)
	}
	store.ForgetClusterKey()
	if err := ReloadStoredClusters(t.Context()); err != nil {
		t.Fatal(err)
	}
	if utils.ClusterByID("q") != nil {
		t.Fatal("a cluster whose token no longer opens is still routable")
	}
	w := callAdmin(t, h, http.MethodGet, "/admin/clusters", nil)
	if !strings.Contains(w.Body.String(), `"problem":`) {
		t.Fatalf("the row does not say what is wrong: %s", w.Body.String())
	}

	// Without a token the edit cannot keep one; with it, the cluster is back.
	if w := callAdmin(t, h, http.MethodPatch, "/admin/clusters/q", map[string]any{"adminUrl": adminURL, "s3Url": s3URL}); w.Code != http.StatusBadRequest {
		t.Errorf("edit without a token: %d %s", w.Code, w.Body.String())
	}
	if w := callAdmin(t, h, http.MethodPatch, "/admin/clusters/q", map[string]any{"adminUrl": adminURL, "adminToken": fakeGarageToken, "s3Url": s3URL}); w.Code != http.StatusOK {
		t.Fatalf("edit with the token: %d %s", w.Code, w.Body.String())
	}
	if utils.ClusterByID("q") == nil {
		t.Error("re-entering the token did not bring the cluster back")
	}
}

// CLUSTERS_FILE wins an ID both define; the stored one is reported, not used.
func TestAdminClustersFileWinsAnID(t *testing.T) {
	_, h := clusterAdminFixture(t, store.RoleAdmin)
	adminURL, s3URL := fakeGarage(t)
	if w := callAdmin(t, h, http.MethodPost, "/admin/clusters", map[string]any{"id": "q", "adminUrl": adminURL, "adminToken": fakeGarageToken, "s3Url": s3URL}); w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	file := addTestCluster(t, "q", adminURL, s3URL, "file-token")
	if err := ReloadStoredClusters(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := utils.ClusterByID("q"); got != file {
		t.Fatalf("ClusterByID(q) = %+v, want the CLUSTERS_FILE one", got)
	}
	if !strings.Contains(StoredClusterProblems()["q"], "CLUSTERS_FILE") {
		t.Errorf("problems = %v", StoredClusterProblems())
	}
	// And a new cluster cannot take a file cluster's ID.
	if w := callAdmin(t, h, http.MethodPost, "/admin/clusters", map[string]any{"id": "q", "adminUrl": adminURL, "adminToken": fakeGarageToken, "s3Url": s3URL}); w.Code != http.StatusConflict {
		t.Errorf("create over a file cluster's id: %d", w.Code)
	}
}

func TestAdminClustersRequireAdmin(t *testing.T) {
	_, h := clusterAdminFixture(t, store.RoleViewer)
	for _, tc := range []struct{ method, target string }{
		{http.MethodGet, "/admin/clusters"},
		{http.MethodPost, "/admin/clusters"},
		{http.MethodPost, "/admin/clusters/test"},
		{http.MethodPatch, "/admin/clusters/q"},
		{http.MethodDelete, "/admin/clusters/q"},
	} {
		if w := callAdmin(t, h, tc.method, tc.target, map[string]any{}); w.Code != http.StatusForbidden {
			t.Errorf("viewer %s %s = %d, want 403", tc.method, tc.target, w.Code)
		}
	}
}

// A body that does not decode must not be echoed: it is where the token is.
func TestAdminClustersBadBodyIsNotEchoed(t *testing.T) {
	_, h := clusterAdminFixture(t, store.RoleAdmin)
	req := httptest.NewRequest(http.MethodPost, "/admin/clusters", strings.NewReader(`{"adminToken": "`+fakeGarageToken+`", "id": 7}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || w.Body.String() != "invalid request body" {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
}
