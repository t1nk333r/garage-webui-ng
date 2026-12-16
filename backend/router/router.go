package router

import (
	"github.com/d7eeem/garage-webui-ng/middleware"
	"net/http"
)

func HandleApiRouter() http.Handler {
	mux := http.NewServeMux()

	auth := &Auth{}
	mux.HandleFunc("POST /auth/login", auth.Login)

	router := http.NewServeMux()
	router.HandleFunc("POST /auth/logout", auth.Logout)
	router.HandleFunc("GET /auth/status", auth.GetStatus)
	router.HandleFunc("POST /auth/change-password", auth.ChangePassword)

	// Single sign-on (oidc.go). Both are GETs a signed-out browser makes, so
	// isPublicPath lets them through; they 404 unless OIDC_ISSUER is set.
	sso := &OIDC{}
	router.HandleFunc("GET /auth/oidc/login", sso.Login)
	router.HandleFunc("GET /auth/oidc/callback", sso.Callback)

	// First-run wizard. Registered on the inner router — not on mux — so both
	// routes still pass through AuditLog and AuthMiddleware; the middleware's
	// isPublicPath allowlist is what lets them through without a session, and
	// the handlers carry their own guard against running twice.
	setup := &Setup{}
	router.HandleFunc("GET /setup/status", setup.GetStatus)
	router.HandleFunc("POST /setup", setup.Create)

	// User administration. On the inner router, so every one of these inherits
	// AuditLog, CSRF and AuthMiddleware — the middleware denies /admin/ to a
	// viewer, and each handler calls requireAdmin as a second, independent
	// check. Registering any of them on mux instead would bypass both.
	adminUsers := &AdminUsers{}
	router.HandleFunc("GET /admin/users", adminUsers.List)
	router.HandleFunc("POST /admin/users", adminUsers.Create)
	router.HandleFunc("PATCH /admin/users/{id}", adminUsers.Update)
	router.HandleFunc("DELETE /admin/users/{id}", adminUsers.Delete)
	router.HandleFunc("POST /admin/users/{id}/reset-password", adminUsers.ResetPassword)
	router.HandleFunc("DELETE /admin/users/{id}/oidc", adminUsers.UnlinkOIDC)

	// Clusters added in Settings (admin_clusters.go). Same guards as the user
	// routes above, for the same reason: these hold admin tokens.
	adminClusters := &AdminClusters{}
	router.HandleFunc("GET /admin/clusters", adminClusters.List)
	router.HandleFunc("POST /admin/clusters", adminClusters.Create)
	router.HandleFunc("POST /admin/clusters/test", adminClusters.Test)
	router.HandleFunc("PATCH /admin/clusters/{id}", adminClusters.Update)
	router.HandleFunc("DELETE /admin/clusters/{id}", adminClusters.Delete)

	config := &Config{}
	router.HandleFunc("GET /config", config.GetAll)
	router.HandleFunc("GET /clusters", config.GetClusters)

	// Registered on the inner router, not mux, so it inherits AuthMiddleware —
	// an unauthenticated caller must not be able to make this service emit
	// outbound requests to GitHub.
	update := &Update{}
	router.HandleFunc("GET /update-check", update.Get)
	// /update/apply is a write endpoint: it inherits CSRF from the inner
	// router like every other write here, and its own requireAdmin call (not
	// the /admin/ prefix) is what makes it admin-only — see selfupdate.go.
	router.HandleFunc("POST /update/apply", update.Apply)

	buckets := &Buckets{}
	router.HandleFunc("GET /buckets", buckets.GetAll)

	browse := &Browse{}
	router.HandleFunc("GET /browse/{bucket}", browse.GetObjects)
	router.HandleFunc("POST /browse/download-token", browse.CreateDownloadToken)
	router.HandleFunc("GET /browse/{bucket}/archive", browse.DownloadArchive)
	router.HandleFunc("GET /browse/{bucket}/{key...}", browse.GetOneObject)
	router.HandleFunc("PUT /browse/{bucket}/{key...}", browse.PutObject)
	router.HandleFunc("DELETE /browse/{bucket}/{key...}", browse.DeleteObject)
	router.HandleFunc("POST /browse/{bucket}", browse.BulkDeleteObjects)

	router.HandleFunc("GET /multipart/{bucket}", browse.ListMultipartUploads)
	router.HandleFunc("DELETE /multipart/{bucket}", browse.AbortMultipartUpload)

	router.HandleFunc("GET /share/{bucket}/{key...}", browse.ShareObject)

	// Own route rather than a segment under /browse/{bucket}/{key...} so it
	// cannot shadow an object literally named "search" — see the comment on
	// Browse.SearchObjects.
	router.HandleFunc("GET /search/{bucket}", browse.SearchObjects)

	// Generated directory-listing pages for website buckets (listing.go).
	// Their own prefix for the same reason as /search: a segment under
	// /browse/{bucket}/{key...} would shadow an object of that name. PUT and
	// DELETE write to the bucket, so isViewerAllowed denies them to a viewer;
	// GET only reads.
	listing := &Listing{}
	router.HandleFunc("GET /listing/{bucket}", listing.GetStatus)
	router.HandleFunc("PUT /listing/{bucket}", listing.Enable)
	router.HandleFunc("DELETE /listing/{bucket}", listing.Disable)

	// Lifecycle rules (lifecycle.go). Garage answers them only to an owner key.
	// GET only reads, so a viewer may call it; PUT replaces the rules, so
	// isViewerAllowed refuses it to a viewer.
	lifecycle := &Lifecycle{}
	router.HandleFunc("GET /lifecycle/{bucket}", lifecycle.Get)
	router.HandleFunc("PUT /lifecycle/{bucket}", lifecycle.Put)

	// CORS rules (cors.go), for web pages on other sites that use the bucket
	// directly. Owner-only on Garage, and viewed like lifecycle: GET reads, PUT
	// is refused to a viewer by isViewerAllowed. The console's own responses
	// carry no CORS headers.
	cors := &Cors{}
	router.HandleFunc("GET /cors/{bucket}", cors.Get)
	router.HandleFunc("PUT /cors/{bucket}", cors.Put)

	metrics := &Metrics{}
	router.HandleFunc("GET /metrics", metrics.Get)

	// Proxy request to garage api endpoint
	router.HandleFunc("/", ProxyHandler)

	// Order matters. AuditLog is outermost so it records the final status of
	// every write, including the ones rejected below it; the forgery check
	// comes next so a request without a valid token never reaches the session
	// logic; AuthMiddleware is innermost, closest to the handlers.
	//
	// POST /auth/login is registered on the outer mux above and so bypasses all
	// three — it is exempt from the token check in any case, being the one
	// write a caller makes before it has a session.
	mux.Handle("/", middleware.AuditLog(middleware.CSRF(middleware.AuthMiddleware(router))))

	// ClusterSelect is outside everything, so /c/<id>/... reaches every route
	// above, the login and the middleware chain with the prefix already gone
	// (middleware/cluster.go).
	return middleware.ClusterSelect(mux)
}
