package router

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/d7eeem/garage-webui-ng/middleware"
	"github.com/d7eeem/garage-webui-ng/store"
	"github.com/d7eeem/garage-webui-ng/utils"
)

func corsCall(t *testing.T, bucket, method string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/cors/"+bucket, body)
	req.SetPathValue("bucket", bucket)
	rec := httptest.NewRecorder()
	switch method {
	case http.MethodGet:
		(&Cors{}).Get(rec, req)
	default:
		(&Cors{}).Put(rec, req)
	}
	return rec
}

func corsPut(t *testing.T, bucket string, rules any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"rules": rules})
	if err != nil {
		t.Fatal(err)
	}
	return corsCall(t, bucket, http.MethodPut, bytes.NewReader(raw))
}

func decodeCorsStatus(t *testing.T, rec *httptest.ResponseRecorder) corsStatus {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var st corsStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return st
}

// goodCors is a rule that passes validation; a test changes one field of it.
func goodCors() corsRule {
	return corsRule{
		ID:             "ok",
		AllowedOrigins: []string{"https://app.example.com"},
		AllowedMethods: []string{"GET"},
		AllowedHeaders: []string{"*"},
		ExposeHeaders:  []string{},
	}
}

func TestCorsGetWithNoConfiguration(t *testing.T) {
	f := ownerFixture(t, "cors-empty-bucket")

	rec := corsCall(t, f.bucket, http.MethodGet, nil)
	st := decodeCorsStatus(t, rec)
	if !st.Available || st.Reason != "" {
		t.Errorf("available=%v reason=%q, want available with no reason", st.Available, st.Reason)
	}
	if st.Rules == nil || len(st.Rules) != 0 {
		t.Errorf("rules = %#v, want an empty list", st.Rules)
	}
	if !strings.Contains(rec.Body.String(), `"rules":[]`) {
		t.Errorf("body = %s, want rules as [] and not null", rec.Body.String())
	}
	for _, r := range f.Requests() {
		if got := signingKeyOf(r); got != "AKIAOWNER" {
			t.Errorf("request signed by %q, want the owner key", got)
		}
	}
}

func TestCorsRoundTrip(t *testing.T) {
	f := ownerFixture(t, "cors-roundtrip-bucket")
	want := []corsRule{
		{
			ID:             "uploads",
			AllowedOrigins: []string{"https://app.example.com", "http://localhost:5173"},
			AllowedMethods: []string{"GET", "PUT", "HEAD"},
			AllowedHeaders: []string{"*"},
			ExposeHeaders:  []string{"ETag"},
			MaxAgeSeconds:  i32(3600),
		},
		{
			ID:             "any-subdomain",
			AllowedOrigins: []string{"https://*.example.com"},
			AllowedMethods: []string{"GET"},
			AllowedHeaders: []string{},
			ExposeHeaders:  []string{},
			MaxAgeSeconds:  nil,
		},
	}

	rec := corsPut(t, f.bucket, want)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var put corsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &put); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(put.Rules, want) {
		t.Errorf("PUT answered %+v, want %+v", put.Rules, want)
	}

	st := decodeCorsStatus(t, corsCall(t, f.bucket, http.MethodGet, nil))
	if !reflect.DeepEqual(st.Rules, want) {
		t.Errorf("GET returned %+v, want %+v", st.Rules, want)
	}
	if !strings.Contains(rec.Body.String(), `"maxAgeSeconds":null`) {
		t.Errorf("body = %s, want the missing max age as null", rec.Body.String())
	}
}

func TestCorsWireFormat(t *testing.T) {
	f := ownerFixture(t, "cors-wire-bucket")
	rules := []corsRule{
		{
			ID:             "a",
			AllowedOrigins: []string{"https://one.example.com", "https://two.example.com"},
			AllowedMethods: []string{"GET", "PUT"},
			AllowedHeaders: []string{"*"},
			ExposeHeaders:  []string{"ETag", "x-amz-request-id"},
			MaxAgeSeconds:  i32(60),
		},
		{
			ID:             "b",
			AllowedOrigins: []string{"*"},
			AllowedMethods: []string{"HEAD"},
		},
	}
	if rec := corsPut(t, f.bucket, rules); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}

	got := f.CorsXML()
	counts := map[string]int{
		"<CORSRule>":                        2,
		"<AllowedOrigin>":                   3,
		"<AllowedMethod>":                   3,
		"<AllowedHeader>":                   1,
		"<ExposeHeader>":                    2,
		"<MaxAgeSeconds>60</MaxAgeSeconds>": 1,
	}
	for tag, want := range counts {
		if n := strings.Count(got, tag); n != want {
			t.Errorf("%s appears %d times, want %d\nXML = %s", tag, n, want, got)
		}
	}
	if !strings.Contains(got, "<AllowedOrigin>https://one.example.com</AllowedOrigin><AllowedOrigin>https://two.example.com</AllowedOrigin>") {
		t.Errorf("the origins of one rule are not repeated elements\nXML = %s", got)
	}
}

func TestCorsMethodsAreUppercased(t *testing.T) {
	f := ownerFixture(t, "cors-upper-bucket")
	rule := goodCors()
	rule.AllowedMethods = []string{"get", "Put", " head "}

	rec := corsPut(t, f.bucket, []corsRule{rule})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if got := f.CorsXML(); !strings.Contains(got, "<AllowedMethod>GET</AllowedMethod><AllowedMethod>PUT</AllowedMethod><AllowedMethod>HEAD</AllowedMethod>") {
		t.Errorf("XML = %s\nwant the methods as GET, PUT, HEAD", got)
	}
	var put corsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &put); err != nil {
		t.Fatal(err)
	}
	if want := []string{"GET", "PUT", "HEAD"}; len(put.Rules) != 1 || !reflect.DeepEqual(put.Rules[0].AllowedMethods, want) {
		t.Errorf("methods = %+v, want %v", put.Rules, want)
	}
}

func TestCorsRejectsBadRulesBeforeGarage(t *testing.T) {
	with := func(edit func(r *corsRule)) []corsRule {
		r := goodCors()
		edit(&r)
		return []corsRule{r}
	}
	// Every ID is unique, so only the count is wrong.
	many := make([]corsRule, 101)
	for i := range many {
		many[i] = goodCors()
		many[i].ID = fmt.Sprintf("rule-number-%d", i)
	}
	dup := []corsRule{goodCors(), goodCors()}

	cases := []struct {
		name  string
		rules any
		want  string
	}{
		{"no origin", with(func(r *corsRule) { r.AllowedOrigins = nil }), "at least one origin"},
		{"no method", with(func(r *corsRule) { r.AllowedMethods = nil }), "at least one method"},
		{"method PATCH", with(func(r *corsRule) { r.AllowedMethods = []string{"PATCH"} }), "PATCH"},
		{"method *", with(func(r *corsRule) { r.AllowedMethods = []string{"*"} }), "not a method"},
		{"origin without a scheme", with(func(r *corsRule) { r.AllowedOrigins = []string{"example.com"} }), "not a valid origin"},
		{"origin with a path", with(func(r *corsRule) { r.AllowedOrigins = []string{"https://a.com/path"} }), "not a valid origin"},
		{"origin with two stars", with(func(r *corsRule) { r.AllowedOrigins = []string{"https://*.*.example.com"} }), "not a valid origin"},
		{"origin with a space", with(func(r *corsRule) { r.AllowedOrigins = []string{"https://a b.com"} }), "not a valid origin"},
		{"empty origin", with(func(r *corsRule) { r.AllowedOrigins = []string{""} }), "not a valid origin"},
		{"header with a space", with(func(r *corsRule) { r.AllowedHeaders = []string{"bad header"} }), "not a valid header"},
		{"expose header with a colon", with(func(r *corsRule) { r.ExposeHeaders = []string{"X:Y"} }), "not a valid header"},
		{"max age of 86401", with(func(r *corsRule) { r.MaxAgeSeconds = i32(86401) }), "between 0 and 86400"},
		{"negative max age", with(func(r *corsRule) { r.MaxAgeSeconds = i32(-1) }), "between 0 and 86400"},
		{"an ID of 256 characters", with(func(r *corsRule) { r.ID = strings.Repeat("a", 256) }), "255"},
		{"duplicate IDs", dup, "unique"},
		{"101 rules", many, "at most 100"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := ownerFixture(t, "cors-invalid-"+strings.ReplaceAll(c.name, " ", "-")+"-bucket")
			rec := corsPut(t, f.bucket, c.rules)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400, body=%s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), c.want) {
				t.Errorf("body = %q, want it to mention %q", rec.Body.String(), c.want)
			}
			if n := len(f.Requests()); n != 0 {
				t.Errorf("%d requests reached S3, want none", n)
			}
		})
	}

	t.Run("a body over 1 MiB", func(t *testing.T) {
		f := ownerFixture(t, "cors-invalid-big-body-bucket")
		body := `{"rules":[{"id":"` + strings.Repeat("a", 1<<20+10) + `"}]}`
		rec := corsCall(t, f.bucket, http.MethodPut, strings.NewReader(body))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400, body=%s", rec.Code, rec.Body.String())
		}
		if n := len(f.Requests()); n != 0 {
			t.Errorf("%d requests reached S3, want none", n)
		}
	})

	t.Run("a body that is not JSON", func(t *testing.T) {
		f := ownerFixture(t, "cors-invalid-json-bucket")
		rec := corsCall(t, f.bucket, http.MethodPut, strings.NewReader(`{"rules":`))
		if rec.Code != http.StatusBadRequest || rec.Body.String() != "invalid request body" {
			t.Errorf("status = %d body = %q, want 400 invalid request body", rec.Code, rec.Body.String())
		}
	})
}

func TestCorsAcceptsOriginsGarageAccepts(t *testing.T) {
	for _, origin := range []string{
		"*", "https://app.example.com", "http://localhost:5173", "https://*.example.com",
		"https://app.example.com:8443", "capacitor://localhost",
	} {
		if err := validateCorsOrigin(origin); err != nil {
			t.Errorf("origin %q refused: %v", origin, err)
		}
	}
}

func TestCorsFillsEmptyRuleNames(t *testing.T) {
	f := ownerFixture(t, "cors-names-bucket")
	named := goodCors()
	named.ID = "rule-1"
	rules := []corsRule{goodCors(), named, goodCors()}
	rules[0].ID, rules[2].ID = "", ""

	rec := corsPut(t, f.bucket, rules)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var got corsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range got.Rules {
		ids = append(ids, r.ID)
	}
	if want := []string{"rule-2", "rule-1", "rule-3"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("IDs = %v, want %v", ids, want)
	}
}

func TestCorsEmptyListDeletesTheConfiguration(t *testing.T) {
	f := ownerFixture(t, "cors-delete-bucket")
	if rec := corsPut(t, f.bucket, []corsRule{goodCors()}); rec.Code != http.StatusOK {
		t.Fatalf("setup status = %d", rec.Code)
	}

	rec := corsPut(t, f.bucket, []corsRule{})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if n := f.CorsRequests(http.MethodDelete); n != 1 {
		t.Errorf("DELETE ?cors requests = %d, want 1", n)
	}
	if !strings.Contains(rec.Body.String(), `"rules":[]`) {
		t.Errorf("body = %s, want rules as []", rec.Body.String())
	}
	if st := decodeCorsStatus(t, corsCall(t, f.bucket, http.MethodGet, nil)); len(st.Rules) != 0 {
		t.Errorf("rules after the delete = %+v, want none", st.Rules)
	}
}

func TestCorsWithoutAnOwnerKey(t *testing.T) {
	f := newS3Fixture(t, "cors-no-owner-bucket")
	f.SetKeys(fixtureKey{id: "AKIARW", read: true, write: true})

	st := decodeCorsStatus(t, corsCall(t, f.bucket, http.MethodGet, nil))
	if st.Available {
		t.Error("available = true, want false")
	}
	if !strings.Contains(st.Reason, "Owner permission") {
		t.Errorf("reason = %q, want it to mention the Owner permission", st.Reason)
	}
	if st.Rules == nil || len(st.Rules) != 0 {
		t.Errorf("rules = %#v, want an empty list", st.Rules)
	}

	rec := corsPut(t, f.bucket, []corsRule{goodCors()})
	if rec.Code < 400 {
		t.Fatalf("PUT status = %d, want an error", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Owner permission") {
		t.Errorf("PUT body = %q, want it to mention the Owner permission", rec.Body.String())
	}
	if n := len(f.Requests()); n != 0 {
		t.Errorf("%d requests reached S3 without an owner key, want none (the read-write key must never stand in)", n)
	}
}

// The viewer boundary lives in middleware.isViewerAllowed; this drives the real
// router so the route is judged by the chain it actually runs behind.
func TestCorsViewerBoundary(t *testing.T) {
	st := newTestStore(t)
	seedUser(t, st, "alice", "alice-s3cret-password", store.RoleAdmin)
	seedUser(t, st, "bob", "bob-s3cret-password", store.RoleViewer)
	f := ownerFixture(t, "cors-viewer-bucket")

	serve := func(sess *adminSession, method string, body any, csrf *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		sessMgr := utils.InitSessionManager(nil)
		api := HandleApiRouter()
		handler := sessMgr.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if sess != nil {
				utils.Session.Set(r, "authenticated", true)
				utils.Session.Set(r, "username", sess.username)
				utils.Session.Set(r, "role", sess.role)
			}
			api.ServeHTTP(w, r)
		}))
		var reader io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			reader = bytes.NewReader(raw)
		}
		req := httptest.NewRequest(method, "/cors/"+f.bucket, reader)
		req.Header.Set("Content-Type", "application/json")
		if csrf != nil {
			req.AddCookie(csrf)
			req.Header.Set(middleware.CSRFHeaderName, csrf.Value)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	var csrf *http.Cookie
	primer := httptest.NewRecorder()
	utils.InitSessionManager(nil).LoadAndSave(HandleApiRouter()).ServeHTTP(primer, httptest.NewRequest(http.MethodGet, "/auth/status", nil))
	for _, c := range primer.Result().Cookies() {
		if c.Name == middleware.CSRFCookieName {
			csrf = c
		}
	}
	if csrf == nil {
		t.Fatal("no CSRF token was issued")
	}

	viewer := &adminSession{"bob", store.RoleViewer}
	admin := &adminSession{"alice", store.RoleAdmin}
	rules := map[string]any{"rules": []corsRule{goodCors()}}

	if rec := serve(nil, http.MethodGet, nil, csrf); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous GET status = %d, want 401", rec.Code)
	}
	if rec := serve(viewer, http.MethodGet, nil, csrf); rec.Code != http.StatusOK {
		t.Errorf("viewer GET status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(viewer, http.MethodPut, rules, csrf); rec.Code != http.StatusForbidden {
		t.Errorf("viewer PUT status = %d, want 403, body=%s", rec.Code, rec.Body.String())
	}
	if n := f.CorsRequests(http.MethodPut); n != 0 {
		t.Fatalf("a viewer's PUT reached S3 (%d requests)", n)
	}
	rec := serve(admin, http.MethodPut, rules, csrf)
	if rec.Code != http.StatusOK {
		t.Errorf("admin PUT status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	// The console answers its own caller; it never sets CORS headers itself.
	if h := rec.Header().Get("Access-Control-Allow-Origin"); h != "" {
		t.Errorf("Access-Control-Allow-Origin = %q on a console response, want none", h)
	}
}
