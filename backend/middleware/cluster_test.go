package middleware

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/d7eeem/garage-webui-ng/utils"
)

func TestClusterSelect(t *testing.T) {
	file := filepath.Join(t.TempDir(), "clusters.toml")
	if err := os.WriteFile(file, []byte("[[cluster]]\nid = \"qassim\"\nadmin_url = \"http://a:3903\"\nadmin_token = \"t\"\ns3_url = \"http://a:3900\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	extra, err := utils.LoadClusters(file)
	if err != nil {
		t.Fatal(err)
	}
	utils.SetExtraClusters(extra)
	t.Cleanup(func() { utils.SetExtraClusters(nil) })

	type seen struct {
		cluster, path, rawPath, requestURI string
	}
	var got *seen
	handler := ClusterSelect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = &seen{utils.ClusterFrom(r.Context()).ID, r.URL.Path, r.URL.RawPath, r.RequestURI}
	}))

	for _, tc := range []struct {
		target string
		want   *seen // nil: refused before the handler
		status int
	}{
		{"/v2/GetClusterStatus", &seen{"default", "/v2/GetClusterStatus", "", "/v2/GetClusterStatus"}, 200},
		{"/c/qassim/v2/ListBuckets?x=1", &seen{"qassim", "/v2/ListBuckets", "", "/v2/ListBuckets?x=1"}, 200},
		{"/c/default/config", &seen{"default", "/config", "", "/config"}, 200},
		{"/c/qassim", &seen{"qassim", "/", "", "/"}, 200},
		// An escaped key keeps its escaping, so {key...} still decodes to the
		// object's real name.
		{"/c/qassim/browse/b/a%2Fb%3F.txt", &seen{"qassim", "/browse/b/a/b?.txt", "/browse/b/a%2Fb%3F.txt", "/browse/b/a%2Fb%3F.txt"}, 200},
		// A path that merely starts with "c" is not a cluster prefix.
		{"/config", &seen{"default", "/config", "", "/config"}, 200},
		{"/c/mars/config", nil, 404},
		{"/c/QASSIM/config", nil, 404},
		{"/c//config", nil, 404},
	} {
		got = nil
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))
		if rec.Code != tc.status {
			t.Errorf("%s: status %d, want %d", tc.target, rec.Code, tc.status)
		}
		switch {
		case tc.want == nil && got != nil:
			t.Errorf("%s: reached the handler as %+v", tc.target, *got)
		case tc.want != nil && got == nil:
			t.Errorf("%s: never reached the handler", tc.target)
		case tc.want != nil && *got != *tc.want:
			t.Errorf("%s: handler saw %+v, want %+v", tc.target, *got, *tc.want)
		}
	}
}
