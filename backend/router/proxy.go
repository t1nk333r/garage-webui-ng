package router

import (
	"fmt"
	"github.com/d7eeem/garage-webui-ng/utils"
	"net/http"
	"net/http/httputil"
	"net/url"
)

// keyReachabilityPOSTs are the admin endpoints that change which access key can
// reach which bucket, or what a bucket name refers to. A cached bucket
// credential may be stale after any of them succeeds, so ProxyHandler drops the
// cluster's cached credentials.
var keyReachabilityPOSTs = map[string]bool{
	"/v2/AllowBucketKey":    true, // grants a key access (a bucket's first key, or a better one)
	"/v2/DenyBucketKey":     true, // the cached key may be the one denied
	"/v2/DeleteKey":         true, // the cached key may be the one deleted
	"/v2/UpdateKey":         true, // an expiration can retire the cached key
	"/v2/DeleteBucket":      true, // the name stops referring to this bucket
	"/v2/AddBucketAlias":    true, // the name may now refer to another bucket
	"/v2/RemoveBucketAlias": true, // the name may stop referring to this bucket
}

// changesKeyReachability reports whether a response to this request, if it
// succeeded, left cached bucket credentials stale.
func changesKeyReachability(method, path string, status int) bool {
	if method == http.MethodGet || method == http.MethodHead {
		return false
	}
	return status >= 200 && status < 300 && keyReachabilityPOSTs[path]
}

func ProxyHandler(w http.ResponseWriter, r *http.Request) {
	cluster := utils.ClusterFrom(r.Context())
	target, err := url.Parse(cluster.GetAdminEndpoint())
	if err != nil {
		utils.ResponseError(w, err)
		return
	}

	// Read from the incoming request: Rewrite changes the outgoing URL.
	method, path, clusterID := r.Method, r.URL.Path, cluster.ID

	proxy := &httputil.ReverseProxy{
		Transport: utils.Outbound,
		Rewrite: func(r *httputil.ProxyRequest) {
			// main.go has already stripped /api, so the path forwarded is the
			// one AuthMiddleware judged. Stripping again here would let a
			// viewer reach /v1/... by asking for /api/v1/...
			r.SetURL(target)
			r.Out.Header.Set("Authorization", fmt.Sprintf("Bearer %s", cluster.GetAdminKey()))
		},
		// Whole cluster, not one bucket: these endpoints name buckets by ID and
		// keys by access key, while the cache is keyed by alias. Mapping them
		// back would cost admin calls, and refetching costs one per bucket on
		// its next use.
		ModifyResponse: func(resp *http.Response) error {
			if utils.Cache != nil && changesKeyReachability(method, path, resp.StatusCode) {
				utils.Cache.DeletePrefix("key:" + clusterID + ":")
			}
			return nil
		},
	}

	proxy.ServeHTTP(w, r)
}
