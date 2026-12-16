package router

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/d7eeem/garage-webui-ng/store"
	"github.com/d7eeem/garage-webui-ng/utils"

	"github.com/go-jose/go-jose/v4"
)

// fakeProvider is a minimal OpenID Connect provider: discovery, a key set, a
// token endpoint that enforces PKCE, and userinfo. Every key and token here is
// generated at test time.
type fakeProvider struct {
	t      *testing.T
	srv    *httptest.Server
	key    *rsa.PrivateKey
	client string

	mu    sync.Mutex
	codes map[string]pendingCode
	// userinfo is what /userinfo returns for any valid access token.
	userinfo map[string]any
}

type pendingCode struct {
	challenge string
	claims    map[string]any
}

const (
	testClientID     = "garage-webui-test"
	testClientSecret = "test-client-secret"
	testAccessToken  = "test-access-token"
)

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	return newFakeProviderWith(t, httptest.NewServer)
}

// newFakeProviderTLS is newFakeProvider behind a certificate that only
// utils.LoadExtraCAs can make trusted.
func newFakeProviderTLS(t *testing.T) *fakeProvider {
	t.Helper()
	return newFakeProviderWith(t, httptest.NewTLSServer)
}

func newFakeProviderWith(t *testing.T, start func(http.Handler) *httptest.Server) *fakeProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	fp := &fakeProvider{t: t, key: key, client: testClientID, codes: map[string]pendingCode{}}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		base := fp.srv.URL
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                base,
			"authorization_endpoint":                base + "/authorize",
			"token_endpoint":                        base + "/token",
			"jwks_uri":                              base + "/jwks",
			"userinfo_endpoint":                     base + "/userinfo",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{
			Key: &fp.key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig",
		}}})
	})
	mux.HandleFunc("POST /token", fp.token)
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testAccessToken {
			http.Error(w, "bad token", http.StatusUnauthorized)
			return
		}
		fp.mu.Lock()
		info := fp.userinfo
		fp.mu.Unlock()
		if info == nil {
			http.Error(w, "no userinfo", http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(info)
	})
	fp.srv = start(mux)
	t.Cleanup(fp.srv.Close)
	return fp
}

func (fp *fakeProvider) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id, secret, _ := r.BasicAuth()
	if id == "" {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != fp.client || secret != testClientSecret {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}

	fp.mu.Lock()
	pending, ok := fp.codes[r.PostForm.Get("code")]
	delete(fp.codes, r.PostForm.Get("code"))
	fp.mu.Unlock()
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}

	// PKCE: the verifier must hash to the challenge the login sent.
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if base64.RawURLEncoding.EncodeToString(sum[:]) != pending.challenge {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"PKCE"}`))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": testAccessToken,
		"token_type":   "Bearer",
		"expires_in":   3600,
		"id_token":     fp.sign(pending.claims),
	})
}

func (fp *fakeProvider) sign(claims map[string]any) string {
	fp.t.Helper()
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: fp.key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"),
	)
	if err != nil {
		fp.t.Fatalf("NewSigner: %v", err)
	}
	payload, _ := json.Marshal(claims)
	obj, err := signer.Sign(payload)
	if err != nil {
		fp.t.Fatalf("Sign: %v", err)
	}
	raw, err := obj.CompactSerialize()
	if err != nil {
		fp.t.Fatalf("CompactSerialize: %v", err)
	}
	return raw
}

// claimsFor builds a valid ID token payload for sub with the given nonce.
func (fp *fakeProvider) claimsFor(sub, nonce string, extra map[string]any) map[string]any {
	now := time.Now()
	c := map[string]any{
		"iss":   fp.srv.URL,
		"aud":   fp.client,
		"sub":   sub,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
		"nonce": nonce,
	}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

// oidcEnv points the configuration at fp.
func oidcEnv(t *testing.T, fp *fakeProvider, extra map[string]string) {
	t.Helper()
	t.Setenv("BASE_PATH", "")
	t.Setenv("OIDC_ISSUER", fp.srv.URL)
	t.Setenv("OIDC_CLIENT_ID", testClientID)
	t.Setenv("OIDC_CLIENT_SECRET", testClientSecret)
	t.Setenv("OIDC_REDIRECT_URL", "https://garage.example.test/api/auth/oidc/callback")
	t.Setenv("OIDC_PROVIDER_NAME", "Pocket ID")
	t.Setenv("OIDC_USERNAME_CLAIM", "")
	t.Setenv("OIDC_GROUPS_CLAIM", "")
	t.Setenv("OIDC_ALLOWED_GROUPS", "")
	t.Setenv("OIDC_SCOPES", "")
	for k, v := range extra {
		t.Setenv(k, v)
	}
	// Each test gets a fresh limiter, so the 20-per-minute budget of one test
	// never leaks into the next.
	prev := oidcAttempts
	oidcAttempts = newLoginLimiter(20, time.Minute)
	t.Cleanup(func() { oidcAttempts = prev })
}

// oidcApp serves the two sign-in routes and GET /auth/status behind the scs
// session middleware, as main.go does.
func oidcApp() http.Handler {
	sessMgr := utils.InitSessionManager(nil)
	o := &OIDC{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/oidc/login", o.Login)
	mux.HandleFunc("GET /auth/oidc/callback", o.Callback)
	mux.HandleFunc("GET /auth/status", (&Auth{}).GetStatus)
	return sessMgr.LoadAndSave(mux)
}

type startedFlow struct {
	state, nonce, challenge string
	cookie                  *http.Cookie
	location                *url.URL
}

// startFlow calls the login route and returns what it sent to the provider.
func startFlow(t *testing.T, app http.Handler) startedFlow {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/auth/oidc/login", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		t.Fatalf("login status = %d, want 302 (body: %s)", w.Code, w.Body.String())
	}
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse Location: %v", err)
	}
	var flow *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == oidcFlowCookie {
			flow = c
		}
	}
	if flow == nil {
		t.Fatal("login set no flow cookie")
	}
	q := loc.Query()
	return startedFlow{
		state:     q.Get("state"),
		nonce:     q.Get("nonce"),
		challenge: q.Get("code_challenge"),
		cookie:    flow,
		location:  loc,
	}
}

// finish registers a code for claims and calls the callback with it.
func (fp *fakeProvider) finish(t *testing.T, app http.Handler, f startedFlow, claims map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	code := "code-" + f.state[:8]
	fp.mu.Lock()
	fp.codes[code] = pendingCode{challenge: f.challenge, claims: claims}
	fp.mu.Unlock()
	return callback(t, app, "/auth/oidc/callback?code="+code+"&state="+url.QueryEscape(f.state), f.cookie)
}

func callback(t *testing.T, app http.Handler, target string, flow *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if flow != nil {
		req.AddCookie(flow)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	return w
}

// statusWith reads GET /auth/status with the session cookie a response set.
func statusWith(t *testing.T, app http.Handler, from *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	for _, c := range from.Result().Cookies() {
		if c.Name == "session" && c.MaxAge >= 0 {
			req.AddCookie(c)
		}
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	var body map[string]any
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	return body
}

func assertFailedWith(t *testing.T, w *httptest.ResponseRecorder, code string) {
	t.Helper()
	if w.Code != http.StatusFound {
		t.Fatalf("callback status = %d, want 302 (body: %s)", w.Code, w.Body.String())
	}
	want := "/auth/login?error=" + code
	if got := w.Header().Get("Location"); got != want {
		t.Fatalf("callback redirected to %q, want %q", got, want)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == "session" && c.MaxAge >= 0 && c.Value != "" {
			t.Errorf("a refused sign-in set a session cookie")
		}
	}
}

func TestOIDCLoginRedirectsWithPKCEStateAndNonce(t *testing.T) {
	fp := newFakeProvider(t)
	oidcEnv(t, fp, nil)
	newTestStore(t)

	f := startFlow(t, oidcApp())

	if got := f.location.Scheme + "://" + f.location.Host + f.location.Path; got != fp.srv.URL+"/authorize" {
		t.Errorf("redirected to %q, want the provider's authorize endpoint", got)
	}
	q := f.location.Query()
	if q.Get("client_id") != testClientID || q.Get("response_type") != "code" {
		t.Errorf("authorize query = %v", q)
	}
	if q.Get("code_challenge_method") != "S256" || f.challenge == "" {
		t.Errorf("no S256 PKCE challenge in %v", q)
	}
	if f.state == "" || f.nonce == "" || f.state == f.nonce {
		t.Errorf("state %q / nonce %q must be present and distinct", f.state, f.nonce)
	}
	if !strings.Contains(q.Get("scope"), "openid") {
		t.Errorf("scope %q lacks openid", q.Get("scope"))
	}
	if !f.cookie.HttpOnly || !f.cookie.Secure || f.cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("flow cookie flags = HttpOnly %v Secure %v SameSite %v", f.cookie.HttpOnly, f.cookie.Secure, f.cookie.SameSite)
	}
	if f.cookie.Path != "/api/auth/oidc" {
		t.Errorf("flow cookie path = %q, want /api/auth/oidc", f.cookie.Path)
	}
	// The verifier stays in the cookie and never travels to the provider.
	verifier := strings.Split(f.cookie.Value, ".")[2]
	if strings.Contains(f.location.String(), verifier) {
		t.Error("the PKCE verifier was sent in the authorize URL")
	}
}

func TestOIDCFirstSignInLinksByUsernameClaim(t *testing.T) {
	fp := newFakeProvider(t)
	oidcEnv(t, fp, nil)
	st := newTestStore(t)
	alice := seedUser(t, st, "alice", "alice-s3cret-password", store.RoleViewer)
	app := oidcApp()

	f := startFlow(t, app)
	w := fp.finish(t, app, f, fp.claimsFor("pocket-user-1", f.nonce, map[string]any{"preferred_username": "Alice"}))

	if w.Code != http.StatusFound || w.Header().Get("Location") != "/" {
		t.Fatalf("callback = %d to %q, want 302 to /", w.Code, w.Header().Get("Location"))
	}
	status := statusWith(t, app, w)
	if status["authenticated"] != true || status["username"] != "alice" || status["role"] != store.RoleViewer {
		t.Errorf("status after sign-in = %v, want alice signed in as viewer", status)
	}

	linked, _ := st.GetUserByID(t.Context(), alice.ID)
	if linked.OIDCSubject != fp.srv.URL+"#pocket-user-1" {
		t.Errorf("oidc subject = %q, want issuer#sub", linked.OIDCSubject)
	}
	if linked.LastLogin == nil {
		t.Error("last_login was not stamped")
	}
}

// Once linked, the account is found by the provider identity alone: a
// changed username claim no longer matters.
func TestOIDCLaterSignInGoesByLink(t *testing.T) {
	fp := newFakeProvider(t)
	oidcEnv(t, fp, nil)
	st := newTestStore(t)
	alice := seedUser(t, st, "alice", "alice-s3cret-password", store.RoleAdmin)
	seedUser(t, st, "bob", "bob-s3cret-password", store.RoleAdmin)
	if err := st.LinkOIDCSubject(t.Context(), alice.ID, fp.srv.URL+"#pocket-user-1"); err != nil {
		t.Fatalf("LinkOIDCSubject: %v", err)
	}
	app := oidcApp()

	f := startFlow(t, app)
	w := fp.finish(t, app, f, fp.claimsFor("pocket-user-1", f.nonce, map[string]any{"preferred_username": "bob"}))
	if status := statusWith(t, app, w); status["username"] != "alice" {
		t.Errorf("signed in as %v, want alice (the linked account)", status["username"])
	}
}

func TestOIDCRefusals(t *testing.T) {
	cases := []struct {
		name  string
		env   map[string]string
		setup func(t *testing.T, st *store.Store, fp *fakeProvider)
		// claims returns the ID token claims; nil means the test drives the
		// callback itself through run.
		claims func(fp *fakeProvider, f startedFlow) map[string]any
		run    func(t *testing.T, app http.Handler, fp *fakeProvider, f startedFlow) *httptest.ResponseRecorder
		want   string
	}{
		{
			name: "no account with that username",
			claims: func(fp *fakeProvider, f startedFlow) map[string]any {
				return fp.claimsFor("u1", f.nonce, map[string]any{"preferred_username": "mallory"})
			},
			want: "no_account",
		},
		{
			name: "username claim missing",
			claims: func(fp *fakeProvider, f startedFlow) map[string]any {
				return fp.claimsFor("u1", f.nonce, nil)
			},
			want: "no_account",
		},
		{
			name: "account disabled",
			setup: func(t *testing.T, st *store.Store, fp *fakeProvider) {
				u, _ := st.GetUserByUsername(t.Context(), "alice")
				_ = st.SetDisabled(t.Context(), u.ID, true)
			},
			claims: func(fp *fakeProvider, f startedFlow) map[string]any {
				return fp.claimsFor("u1", f.nonce, map[string]any{"preferred_username": "alice"})
			},
			want: "no_account",
		},
		{
			name: "linked account disabled",
			setup: func(t *testing.T, st *store.Store, fp *fakeProvider) {
				u, _ := st.GetUserByUsername(t.Context(), "alice")
				_ = st.LinkOIDCSubject(t.Context(), u.ID, fp.srv.URL+"#u1")
				_ = st.SetDisabled(t.Context(), u.ID, true)
			},
			claims: func(fp *fakeProvider, f startedFlow) map[string]any {
				return fp.claimsFor("u1", f.nonce, nil)
			},
			want: "no_account",
		},
		{
			name: "account already linked to another identity",
			setup: func(t *testing.T, st *store.Store, fp *fakeProvider) {
				u, _ := st.GetUserByUsername(t.Context(), "alice")
				_ = st.LinkOIDCSubject(t.Context(), u.ID, fp.srv.URL+"#someone-else")
			},
			claims: func(fp *fakeProvider, f startedFlow) map[string]any {
				return fp.claimsFor("u1", f.nonce, map[string]any{"preferred_username": "alice"})
			},
			want: "linked_elsewhere",
		},
		{
			name: "nonce does not match",
			claims: func(fp *fakeProvider, f startedFlow) map[string]any {
				return fp.claimsFor("u1", "another-nonce", map[string]any{"preferred_username": "alice"})
			},
			want: "failed",
		},
		{
			name: "token for another client",
			claims: func(fp *fakeProvider, f startedFlow) map[string]any {
				c := fp.claimsFor("u1", f.nonce, map[string]any{"preferred_username": "alice"})
				c["aud"] = "some-other-app"
				return c
			},
			want: "failed",
		},
		{
			name: "expired token",
			claims: func(fp *fakeProvider, f startedFlow) map[string]any {
				c := fp.claimsFor("u1", f.nonce, map[string]any{"preferred_username": "alice"})
				c["exp"] = time.Now().Add(-time.Hour).Unix()
				return c
			},
			want: "failed",
		},
		{
			name: "not in an allowed group",
			env:  map[string]string{"OIDC_ALLOWED_GROUPS": "admins"},
			claims: func(fp *fakeProvider, f startedFlow) map[string]any {
				return fp.claimsFor("u1", f.nonce, map[string]any{"preferred_username": "alice", "groups": []string{"family"}})
			},
			want: "not_allowed",
		},
		{
			name: "state does not match",
			run: func(t *testing.T, app http.Handler, fp *fakeProvider, f startedFlow) *httptest.ResponseRecorder {
				fp.codes["c"] = pendingCode{challenge: f.challenge, claims: fp.claimsFor("u1", f.nonce, map[string]any{"preferred_username": "alice"})}
				return callback(t, app, "/auth/oidc/callback?code=c&state=forged", f.cookie)
			},
			want: "expired",
		},
		{
			name: "no flow cookie",
			run: func(t *testing.T, app http.Handler, fp *fakeProvider, f startedFlow) *httptest.ResponseRecorder {
				fp.codes["c"] = pendingCode{challenge: f.challenge, claims: fp.claimsFor("u1", f.nonce, map[string]any{"preferred_username": "alice"})}
				return callback(t, app, "/auth/oidc/callback?code=c&state="+url.QueryEscape(f.state), nil)
			},
			want: "expired",
		},
		{
			name: "PKCE verifier does not match",
			run: func(t *testing.T, app http.Handler, fp *fakeProvider, f startedFlow) *httptest.ResponseRecorder {
				fp.codes["c"] = pendingCode{challenge: "not-the-challenge", claims: fp.claimsFor("u1", f.nonce, map[string]any{"preferred_username": "alice"})}
				return callback(t, app, "/auth/oidc/callback?code=c&state="+url.QueryEscape(f.state), f.cookie)
			},
			want: "failed",
		},
		{
			name: "provider returned an error",
			run: func(t *testing.T, app http.Handler, fp *fakeProvider, f startedFlow) *httptest.ResponseRecorder {
				return callback(t, app, "/auth/oidc/callback?error=access_denied&state="+url.QueryEscape(f.state), f.cookie)
			},
			want: "denied",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fp := newFakeProvider(t)
			oidcEnv(t, fp, tc.env)
			st := newTestStore(t)
			alice := seedUser(t, st, "alice", "alice-s3cret-password", store.RoleAdmin)
			if tc.setup != nil {
				tc.setup(t, st, fp)
			}
			before, _ := st.GetUserByID(t.Context(), alice.ID)
			app := oidcApp()

			f := startFlow(t, app)
			var w *httptest.ResponseRecorder
			if tc.run != nil {
				w = tc.run(t, app, fp, f)
			} else {
				w = fp.finish(t, app, f, tc.claims(fp, f))
			}
			assertFailedWith(t, w, tc.want)

			after, _ := st.GetUserByID(t.Context(), alice.ID)
			if after.OIDCSubject != before.OIDCSubject {
				t.Errorf("a refused sign-in changed the link from %q to %q", before.OIDCSubject, after.OIDCSubject)
			}
		})
	}
}

// The flow cookie is single-use: replaying a finished callback fails.
func TestOIDCCallbackCannotBeReplayed(t *testing.T) {
	fp := newFakeProvider(t)
	oidcEnv(t, fp, nil)
	st := newTestStore(t)
	seedUser(t, st, "alice", "alice-s3cret-password", store.RoleAdmin)
	app := oidcApp()

	f := startFlow(t, app)
	w := fp.finish(t, app, f, fp.claimsFor("u1", f.nonce, map[string]any{"preferred_username": "alice"}))
	cleared := false
	for _, c := range w.Result().Cookies() {
		if c.Name == oidcFlowCookie && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Error("the callback did not clear the flow cookie")
	}
}

func TestOIDCGroupsAndUsernameFromUserinfo(t *testing.T) {
	fp := newFakeProvider(t)
	oidcEnv(t, fp, map[string]string{"OIDC_ALLOWED_GROUPS": "admins", "OIDC_USERNAME_CLAIM": "garage_username"})
	st := newTestStore(t)
	seedUser(t, st, "alice", "alice-s3cret-password", store.RoleAdmin)
	app := oidcApp()

	f := startFlow(t, app)
	if !strings.Contains(f.location.Query().Get("scope"), "groups") {
		t.Errorf("scope %q lacks groups while OIDC_ALLOWED_GROUPS is set", f.location.Query().Get("scope"))
	}

	fp.userinfo = map[string]any{"sub": "u1", "garage_username": "alice", "groups": []string{"family", "admins"}}
	w := fp.finish(t, app, f, fp.claimsFor("u1", f.nonce, nil))
	if status := statusWith(t, app, w); status["username"] != "alice" {
		t.Fatalf("status = %v, want alice signed in from userinfo claims", status)
	}
}

// Userinfo for a different subject must not supply claims.
func TestOIDCIgnoresUserinfoForAnotherSubject(t *testing.T) {
	fp := newFakeProvider(t)
	oidcEnv(t, fp, nil)
	st := newTestStore(t)
	seedUser(t, st, "alice", "alice-s3cret-password", store.RoleAdmin)
	app := oidcApp()

	f := startFlow(t, app)
	fp.userinfo = map[string]any{"sub": "someone-else", "preferred_username": "alice"}
	w := fp.finish(t, app, f, fp.claimsFor("u1", f.nonce, nil))
	assertFailedWith(t, w, "no_account")
}

func TestOIDCOffByDefault(t *testing.T) {
	t.Setenv("OIDC_ISSUER", "")
	newTestStore(t)
	app := oidcApp()

	for _, target := range []string{"/auth/oidc/login", "/auth/oidc/callback?code=x&state=y"} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404 while single sign-on is off", target, w.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	var status struct {
		OIDC map[string]any `json:"oidc"`
	}
	_ = json.NewDecoder(w.Body).Decode(&status)
	if status.OIDC["enabled"] != false {
		t.Errorf("status oidc = %v, want enabled=false", status.OIDC)
	}
}

func TestOIDCStatusNamesTheProvider(t *testing.T) {
	fp := newFakeProvider(t)
	oidcEnv(t, fp, nil)
	newTestStore(t)

	status := statusWith(t, oidcApp(), httptest.NewRecorder())
	oidc, _ := status["oidc"].(map[string]any)
	if oidc["enabled"] != true || oidc["name"] != "Pocket ID" {
		t.Errorf("status oidc = %v, want enabled with name Pocket ID", oidc)
	}
}

func TestOIDCProviderUnreachable(t *testing.T) {
	fp := newFakeProvider(t)
	oidcEnv(t, fp, nil)
	t.Setenv("OIDC_ISSUER", "http://127.0.0.1:1")
	newTestStore(t)

	req := httptest.NewRequest(http.MethodGet, "/auth/oidc/login", nil)
	w := httptest.NewRecorder()
	oidcApp().ServeHTTP(w, req)
	assertFailedWith(t, w, "provider_unreachable")
}

func TestOIDCLoginIsRateLimited(t *testing.T) {
	fp := newFakeProvider(t)
	oidcEnv(t, fp, nil)
	newTestStore(t)
	app := oidcApp()

	var last *httptest.ResponseRecorder
	for range 21 {
		req := httptest.NewRequest(http.MethodGet, "/auth/oidc/login", nil)
		last = httptest.NewRecorder()
		app.ServeHTTP(last, req)
	}
	assertFailedWith(t, last, "too_many_attempts")
}

func TestLoadOIDCConfig(t *testing.T) {
	base := map[string]string{
		"OIDC_ISSUER":         "https://id.example.test",
		"OIDC_CLIENT_ID":      "c",
		"OIDC_CLIENT_SECRET":  "",
		"OIDC_REDIRECT_URL":   "https://garage.example.test/api/auth/oidc/callback",
		"OIDC_SCOPES":         "",
		"OIDC_ALLOWED_GROUPS": "",
	}
	set := func(t *testing.T, over map[string]string) {
		for k, v := range base {
			t.Setenv(k, v)
		}
		for k, v := range over {
			t.Setenv(k, v)
		}
	}

	t.Run("complete", func(t *testing.T) {
		set(t, nil)
		cfg, err := loadOIDCConfig()
		if err != nil || cfg == nil {
			t.Fatalf("loadOIDCConfig = %v, %v", cfg, err)
		}
		if cfg.UsernameClaim != "preferred_username" || cfg.GroupsClaim != "groups" {
			t.Errorf("claims = %q / %q", cfg.UsernameClaim, cfg.GroupsClaim)
		}
		if strings.Join(cfg.Scopes, " ") != "openid profile email" {
			t.Errorf("scopes = %v", cfg.Scopes)
		}
	})
	t.Run("custom scopes always include openid", func(t *testing.T) {
		set(t, map[string]string{"OIDC_SCOPES": "profile groups"})
		cfg, _ := loadOIDCConfig()
		if strings.Join(cfg.Scopes, " ") != "openid profile groups" {
			t.Errorf("scopes = %v", cfg.Scopes)
		}
	})
	for name, over := range map[string]map[string]string{
		"no client id":             {"OIDC_CLIENT_ID": ""},
		"no redirect url":          {"OIDC_REDIRECT_URL": ""},
		"relative redirect url":    {"OIDC_REDIRECT_URL": "/api/auth/oidc/callback"},
		"redirect url wrong path":  {"OIDC_REDIRECT_URL": "https://garage.example.test/callback"},
		"redirect url not http(s)": {"OIDC_REDIRECT_URL": "ftp://garage.example.test/api/auth/oidc/callback"},
	} {
		t.Run(name, func(t *testing.T) {
			set(t, over)
			if _, err := loadOIDCConfig(); err == nil {
				t.Error("loadOIDCConfig accepted a configuration that cannot work")
			}
		})
	}
	t.Run("off", func(t *testing.T) {
		set(t, map[string]string{"OIDC_ISSUER": ""})
		if cfg, err := loadOIDCConfig(); cfg != nil || err != nil {
			t.Errorf("loadOIDCConfig = %v, %v; want nil, nil", cfg, err)
		}
	})
}

func TestAdminUnlinkOIDC(t *testing.T) {
	st := newTestStore(t)
	alice := seedUser(t, st, "alice", "alice-s3cret-password", store.RoleAdmin)
	bob := seedUser(t, st, "bob", "bob-s3cret-password", store.RoleViewer)
	if err := st.LinkOIDCSubject(t.Context(), bob.ID, "https://id.example.test#bob"); err != nil {
		t.Fatalf("LinkOIDCSubject: %v", err)
	}

	h := adminUsersHandler(&adminSession{username: alice.Username, role: store.RoleAdmin})
	w := callAdmin(t, h, http.MethodDelete, "/admin/users/"+itoa(bob.ID)+"/oidc", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("unlink status = %d (body: %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"oidcLinked":false`) {
		t.Errorf("unlink response = %s, want oidcLinked=false", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "id.example.test") {
		t.Errorf("unlink response carries the provider identity: %s", w.Body.String())
	}
	if u, _ := st.GetUserByID(t.Context(), bob.ID); u.OIDCLinked {
		t.Error("bob is still linked")
	}

	if w := callAdmin(t, h, http.MethodDelete, "/admin/users/9999/oidc", nil); w.Code != http.StatusNotFound {
		t.Errorf("unlinking a missing user = %d, want 404", w.Code)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
