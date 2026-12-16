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

// ownerFixture is a bucket whose only key is an owner, which is what the
// lifecycle endpoints need.
func ownerFixture(t *testing.T, bucket string) *s3Fixture {
	t.Helper()
	f := newS3Fixture(t, bucket)
	f.SetKeys(fixtureKey{id: "AKIAOWNER", owner: true})
	return f
}

func lifecycleCall(t *testing.T, bucket, method string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/lifecycle/"+bucket, body)
	req.SetPathValue("bucket", bucket)
	rec := httptest.NewRecorder()
	switch method {
	case http.MethodGet:
		(&Lifecycle{}).Get(rec, req)
	default:
		(&Lifecycle{}).Put(rec, req)
	}
	return rec
}

func lifecyclePut(t *testing.T, bucket string, rules any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"rules": rules})
	if err != nil {
		t.Fatal(err)
	}
	return lifecycleCall(t, bucket, http.MethodPut, bytes.NewReader(raw))
}

func decodeLifecycleStatus(t *testing.T, rec *httptest.ResponseRecorder) lifecycleStatus {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var st lifecycleStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return st
}

func i32(n int32) *int32   { return &n }
func i64(n int64) *int64   { return &n }
func str(s string) *string { return &s }

func TestLifecycleGetWithNoConfiguration(t *testing.T) {
	f := ownerFixture(t, "lifecycle-empty-bucket")

	rec := lifecycleCall(t, f.bucket, http.MethodGet, nil)
	st := decodeLifecycleStatus(t, rec)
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

func TestLifecycleRoundTrip(t *testing.T) {
	f := ownerFixture(t, "lifecycle-roundtrip-bucket")
	want := []lifecycleRule{
		{ID: "logs-90d", Enabled: true, Prefix: "logs/", ExpirationDays: i32(90)},
		{
			ID: "big-tmp", Enabled: false, Prefix: "tmp/",
			SizeGreaterThan: i64(1024), SizeLessThan: i64(1 << 30),
			AbortUploadsAfterDays: i32(7),
		},
		{ID: "until-new-year", Enabled: true, ExpirationDate: str("2026-12-31")},
	}

	rec := lifecyclePut(t, f.bucket, want)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	var put lifecycleResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &put); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(put.Rules, want) {
		t.Errorf("PUT answered %+v, want %+v", put.Rules, want)
	}

	st := decodeLifecycleStatus(t, lifecycleCall(t, f.bucket, http.MethodGet, nil))
	if !reflect.DeepEqual(st.Rules, want) {
		t.Errorf("GET returned %+v, want %+v", st.Rules, want)
	}
}

func TestLifecycleFilterShapes(t *testing.T) {
	cases := []struct {
		name string
		rule lifecycleRule
		want string // what must appear in the XML Garage receives
		not  string // and what must not
	}{
		{
			"no condition is an empty prefix",
			lifecycleRule{ID: "a", Enabled: true, ExpirationDays: i32(1)},
			"<Filter><Prefix></Prefix></Filter>", "<And>",
		},
		{
			"a prefix alone",
			lifecycleRule{ID: "a", Enabled: true, Prefix: "x/", ExpirationDays: i32(1)},
			"<Filter><Prefix>x/</Prefix></Filter>", "<And>",
		},
		{
			"a minimum size alone",
			lifecycleRule{ID: "a", Enabled: true, SizeGreaterThan: i64(5), ExpirationDays: i32(1)},
			"<Filter><ObjectSizeGreaterThan>5</ObjectSizeGreaterThan></Filter>", "<And>",
		},
		{
			"a maximum size alone",
			lifecycleRule{ID: "a", Enabled: true, SizeLessThan: i64(5), ExpirationDays: i32(1)},
			"<Filter><ObjectSizeLessThan>5</ObjectSizeLessThan></Filter>", "<And>",
		},
		{
			"a prefix and a size",
			lifecycleRule{ID: "a", Enabled: true, Prefix: "x/", SizeGreaterThan: i64(5), ExpirationDays: i32(1)},
			"<Filter><And>", "",
		},
		{
			"two sizes",
			lifecycleRule{ID: "a", Enabled: true, SizeGreaterThan: i64(5), SizeLessThan: i64(9), ExpirationDays: i32(1)},
			"<Filter><And>", "<Prefix>",
		},
		{
			"all three",
			lifecycleRule{ID: "a", Enabled: true, Prefix: "x/", SizeGreaterThan: i64(5), SizeLessThan: i64(9), ExpirationDays: i32(1)},
			"<Filter><And>", "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := ownerFixture(t, "lifecycle-filter-"+strings.ReplaceAll(c.name, " ", "-")+"-bucket")
			if rec := lifecyclePut(t, f.bucket, []lifecycleRule{c.rule}); rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
			}
			got := f.LifecycleXML()
			if !strings.Contains(got, c.want) {
				t.Errorf("XML = %s\nwant it to contain %s", got, c.want)
			}
			if c.not != "" && strings.Contains(got, c.not) {
				t.Errorf("XML = %s\nwant it not to contain %s", got, c.not)
			}
			// What Garage stored reads back as the rule that was written.
			st := decodeLifecycleStatus(t, lifecycleCall(t, f.bucket, http.MethodGet, nil))
			if len(st.Rules) != 1 || !reflect.DeepEqual(st.Rules[0], c.rule) {
				t.Errorf("read back %+v, want %+v", st.Rules, c.rule)
			}
		})
	}
}

func TestLifecycleDateIsMidnightUTC(t *testing.T) {
	f := ownerFixture(t, "lifecycle-date-bucket")
	rule := lifecycleRule{ID: "d", Enabled: true, ExpirationDate: str("2026-12-31")}
	if rec := lifecyclePut(t, f.bucket, []lifecycleRule{rule}); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if got := f.LifecycleXML(); !strings.Contains(got, "<Date>2026-12-31T00:00:00Z</Date>") {
		t.Errorf("XML = %s\nwant <Date>2026-12-31T00:00:00Z</Date>", got)
	}
}

func TestLifecycleRejectsBadRulesBeforeGarage(t *testing.T) {
	ok := func() lifecycleRule { return lifecycleRule{ID: "ok", Enabled: true, ExpirationDays: i32(1)} }
	// Every ID is unique, so only the count is wrong.
	many := make([]lifecycleRule, 1001)
	for i := range many {
		many[i] = lifecycleRule{ID: fmt.Sprintf("rule-number-%d", i), Enabled: true, ExpirationDays: i32(1)}
	}

	cases := []struct {
		name  string
		rules any
		want  string
	}{
		{"no action", []lifecycleRule{{ID: "n", Enabled: true, Prefix: "x/"}}, "choose what the rule does"},
		{"days of 0", []lifecycleRule{{ID: "n", ExpirationDays: i32(0)}}, "between 1 and 36500"},
		{"days of 36501", []lifecycleRule{{ID: "n", ExpirationDays: i32(36501)}}, "between 1 and 36500"},
		{"abort days of 0", []lifecycleRule{{ID: "n", AbortUploadsAfterDays: i32(0)}}, "between 1 and 36500"},
		{"days and date", []lifecycleRule{{ID: "n", ExpirationDays: i32(3), ExpirationDate: str("2026-12-31")}}, "not both"},
		{"a bad date", []lifecycleRule{{ID: "n", ExpirationDate: str("31/12/2026")}}, "2026-12-31"},
		{"a date with a time", []lifecycleRule{{ID: "n", ExpirationDate: str("2026-12-31T10:00:00Z")}}, "2026-12-31"},
		{"a negative size", []lifecycleRule{{ID: "n", SizeGreaterThan: i64(-1), ExpirationDays: i32(1)}}, "negative"},
		{"min size above max size", []lifecycleRule{{ID: "n", SizeGreaterThan: i64(10), SizeLessThan: i64(5), ExpirationDays: i32(1)}}, "smaller than"},
		{"equal sizes", []lifecycleRule{{ID: "n", SizeGreaterThan: i64(10), SizeLessThan: i64(10), ExpirationDays: i32(1)}}, "smaller than"},
		{"duplicate IDs", []lifecycleRule{ok(), ok()}, "unique"},
		{"an ID of 256 characters", []lifecycleRule{{ID: strings.Repeat("a", 256), ExpirationDays: i32(1)}}, "255"},
		{"1001 rules", many, "at most 1000"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := ownerFixture(t, "lifecycle-invalid-"+strings.ReplaceAll(c.name, " ", "-")+"-bucket")
			rec := lifecyclePut(t, f.bucket, c.rules)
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
		f := ownerFixture(t, "lifecycle-invalid-big-body-bucket")
		body := `{"rules":[{"id":"` + strings.Repeat("a", 1<<20+10) + `","expirationDays":1}]}`
		rec := lifecycleCall(t, f.bucket, http.MethodPut, strings.NewReader(body))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400, body=%s", rec.Code, rec.Body.String())
		}
		if n := len(f.Requests()); n != 0 {
			t.Errorf("%d requests reached S3, want none", n)
		}
	})

	t.Run("a body that is not JSON", func(t *testing.T) {
		f := ownerFixture(t, "lifecycle-invalid-json-bucket")
		rec := lifecycleCall(t, f.bucket, http.MethodPut, strings.NewReader(`{"rules":`))
		if rec.Code != http.StatusBadRequest || rec.Body.String() != "invalid request body" {
			t.Errorf("status = %d body = %q, want 400 invalid request body", rec.Code, rec.Body.String())
		}
	})
}

func TestLifecycleFillsEmptyRuleNames(t *testing.T) {
	f := ownerFixture(t, "lifecycle-names-bucket")
	rules := []lifecycleRule{
		{Enabled: true, ExpirationDays: i32(1)},
		{ID: "rule-1", Enabled: true, ExpirationDays: i32(2)},
		{Enabled: true, ExpirationDays: i32(3)},
	}
	rec := lifecyclePut(t, f.bucket, rules)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var got lifecycleResponse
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

func TestLifecycleEmptyListDeletesTheConfiguration(t *testing.T) {
	f := ownerFixture(t, "lifecycle-delete-bucket")
	if rec := lifecyclePut(t, f.bucket, []lifecycleRule{{ID: "a", Enabled: true, ExpirationDays: i32(1)}}); rec.Code != http.StatusOK {
		t.Fatalf("setup status = %d", rec.Code)
	}

	rec := lifecyclePut(t, f.bucket, []lifecycleRule{})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if n := f.LifecycleRequests(http.MethodDelete); n != 1 {
		t.Errorf("DELETE ?lifecycle requests = %d, want 1", n)
	}
	if !strings.Contains(rec.Body.String(), `"rules":[]`) {
		t.Errorf("body = %s, want rules as []", rec.Body.String())
	}
	if st := decodeLifecycleStatus(t, lifecycleCall(t, f.bucket, http.MethodGet, nil)); len(st.Rules) != 0 {
		t.Errorf("rules after the delete = %+v, want none", st.Rules)
	}
}

func TestLifecycleWithoutAnOwnerKey(t *testing.T) {
	f := newS3Fixture(t, "lifecycle-no-owner-bucket")
	f.SetKeys(fixtureKey{id: "AKIARW", read: true, write: true})

	st := decodeLifecycleStatus(t, lifecycleCall(t, f.bucket, http.MethodGet, nil))
	if st.Available {
		t.Error("available = true, want false")
	}
	if !strings.Contains(st.Reason, "Owner permission") {
		t.Errorf("reason = %q, want it to mention the Owner permission", st.Reason)
	}
	if st.Rules == nil || len(st.Rules) != 0 {
		t.Errorf("rules = %#v, want an empty list", st.Rules)
	}

	rec := lifecyclePut(t, f.bucket, []lifecycleRule{{ID: "a", Enabled: true, ExpirationDays: i32(1)}})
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

func TestLifecycleGarageRefusalIsA400(t *testing.T) {
	f := ownerFixture(t, "lifecycle-refused-bucket")
	f.onLifecyclePut = func(w http.ResponseWriter, r *http.Request) bool {
		f.writeS3Error(w, http.StatusBadRequest, "InvalidArgument", "Garage says no to this rule", "")
		return true
	}
	rec := lifecyclePut(t, f.bucket, []lifecycleRule{{ID: "a", Enabled: true, ExpirationDays: i32(1)}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Garage says no to this rule") {
		t.Errorf("status = %d body = %q, want 400 with Garage's message", rec.Code, rec.Body.String())
	}
}

// The viewer boundary lives in middleware.isViewerAllowed; this drives the real
// router so a route added here is judged by the chain it actually runs behind.
func TestLifecycleViewerBoundary(t *testing.T) {
	st := newTestStore(t)
	seedUser(t, st, "alice", "alice-s3cret-password", store.RoleAdmin)
	seedUser(t, st, "bob", "bob-s3cret-password", store.RoleViewer)
	f := ownerFixture(t, "lifecycle-viewer-bucket")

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
		req := httptest.NewRequest(method, "/lifecycle/"+f.bucket, reader)
		req.Header.Set("Content-Type", "application/json")
		if csrf != nil {
			req.AddCookie(csrf)
			req.Header.Set(middleware.CSRFHeaderName, csrf.Value)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// A write needs the double-submit CSRF pair, or it is refused before the
	// question under test. A safe request is how a client gets its first token.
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
	rules := map[string]any{"rules": []lifecycleRule{{ID: "a", Enabled: true, ExpirationDays: i32(1)}}}

	if rec := serve(nil, http.MethodGet, nil, csrf); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous GET status = %d, want 401", rec.Code)
	}
	if rec := serve(viewer, http.MethodGet, nil, csrf); rec.Code != http.StatusOK {
		t.Errorf("viewer GET status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(viewer, http.MethodPut, rules, csrf); rec.Code != http.StatusForbidden {
		t.Errorf("viewer PUT status = %d, want 403, body=%s", rec.Code, rec.Body.String())
	}
	if n := f.LifecycleRequests(http.MethodPut); n != 0 {
		t.Fatalf("a viewer's PUT reached S3 (%d requests)", n)
	}
	if rec := serve(admin, http.MethodPut, rules, csrf); rec.Code != http.StatusOK {
		t.Errorf("admin PUT status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
}
