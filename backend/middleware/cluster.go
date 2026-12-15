package middleware

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/d7eeem/garage-webui-ng/utils"
)

// clusterPathPrefix starts a path addressed to one cluster: /c/<id>/....
const clusterPathPrefix = "/c/"

// ClusterSelect routes a request to the cluster its path names. A path of the
// form /c/<id>/rest is served as /rest with the cluster in the request's
// context (utils.ClusterFrom); any other path goes to the primary cluster
// unchanged, so a single-cluster install behaves exactly as before.
//
// It strips the prefix before anything else sees the path, so the session,
// CSRF and role checks downstream judge the same path they always have, and a
// viewer is refused on every cluster exactly as on the primary.
func ClusterSelect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, clusterPathPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		id, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, clusterPathPrefix), "/")
		cluster := utils.ClusterByID(id)
		if !utils.ValidClusterID(id) || cluster == nil {
			utils.ResponseErrorStatus(w, fmt.Errorf("unknown cluster %q", id), http.StatusNotFound)
			return
		}

		// A valid ID needs no escaping, so the escaped path starts with the
		// same prefix whenever the request carried one.
		prefix := clusterPathPrefix + id
		u := new(url.URL)
		*u = *r.URL
		u.Path = "/" + rest
		if r.URL.RawPath != "" {
			raw, ok := strings.CutPrefix(r.URL.RawPath, prefix)
			if !ok {
				http.NotFound(w, r)
				return
			}
			if raw == "" {
				raw = "/"
			}
			u.RawPath = raw
		}

		r2 := r.Clone(utils.WithCluster(r.Context(), cluster))
		r2.URL = u
		r2.RequestURI = u.RequestURI()
		next.ServeHTTP(w, r2)
	})
}
