package router

// Single sign-on through an OpenID Connect provider such as Pocket ID.
//
// It is off unless OIDC_ISSUER is set, and it never replaces password login:
// the provider can be down, and the local accounts are what roles, the
// lockout guards and the audit log are built on. A provider identity only
// ever opens an account that already exists here — nothing is created on
// sign-in. The first sign-in finds the account by a username claim
// (OIDC_USERNAME_CLAIM) and links it to "<issuer>#<sub>"; every later sign-in
// goes by that link alone, so renaming the account or the claim afterwards
// changes nothing.
//
// The flow is the authorization code flow with PKCE (S256), plus state and
// nonce. The three values travel in one short-lived HttpOnly cookie scoped to
// /api/auth/oidc rather than in the session: the session store is in memory,
// and an unauthenticated GET must not be able to grow it.

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/d7eeem/garage-webui-ng/store"
	"github.com/d7eeem/garage-webui-ng/utils"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type OIDC struct{}

// oidcConfig is the single sign-on configuration, read from the environment.
type oidcConfig struct {
	Issuer        string
	ClientID      string
	ClientSecret  string
	RedirectURL   string
	ProviderName  string
	UsernameClaim string
	GroupsClaim   string
	AllowedGroups []string
	Scopes        []string
}

const (
	oidcFlowCookie  = "oidc_flow"
	oidcFlowMaxAge  = 10 * time.Minute
	oidcHTTPTimeout = 10 * time.Second

	defaultOIDCProviderName  = "single sign-on"
	defaultOIDCUsernameClaim = "preferred_username"
	defaultOIDCGroupsClaim   = "groups"
)

// oidcAttempts bounds how often one client can start or finish a sign-in.
// Both steps make this service call the provider, so without a limit an
// unauthenticated caller could have it send requests at will.
var oidcAttempts = newLoginLimiter(20, time.Minute)

// oidcHTTPClient is used for every call to the provider: discovery, the key
// set, the token exchange and userinfo. The timeout keeps a hung provider
// from holding a request open.
var oidcHTTPClient = &http.Client{Timeout: oidcHTTPTimeout, Transport: utils.Outbound}

// loadOIDCConfig reads the configuration. It returns (nil, nil) when single
// sign-on is off (OIDC_ISSUER unset), and an error when it is half set up, so
// startup can refuse to run with a configuration that cannot work.
func loadOIDCConfig() (*oidcConfig, error) {
	issuer := strings.TrimSpace(os.Getenv("OIDC_ISSUER"))
	if issuer == "" {
		return nil, nil
	}

	cfg := &oidcConfig{
		Issuer:        issuer,
		ClientID:      strings.TrimSpace(os.Getenv("OIDC_CLIENT_ID")),
		ClientSecret:  utils.GetSecretEnv("OIDC_CLIENT_SECRET"),
		RedirectURL:   strings.TrimSpace(os.Getenv("OIDC_REDIRECT_URL")),
		ProviderName:  strings.TrimSpace(utils.GetEnv("OIDC_PROVIDER_NAME", defaultOIDCProviderName)),
		UsernameClaim: strings.TrimSpace(utils.GetEnv("OIDC_USERNAME_CLAIM", defaultOIDCUsernameClaim)),
		GroupsClaim:   strings.TrimSpace(utils.GetEnv("OIDC_GROUPS_CLAIM", defaultOIDCGroupsClaim)),
		AllowedGroups: splitList(os.Getenv("OIDC_ALLOWED_GROUPS")),
		Scopes:        splitList(os.Getenv("OIDC_SCOPES")),
	}

	var missing []string
	if cfg.ClientID == "" {
		missing = append(missing, "OIDC_CLIENT_ID")
	}
	if cfg.RedirectURL == "" {
		missing = append(missing, "OIDC_REDIRECT_URL")
	}
	if len(missing) > 0 {
		verb := "is"
		if len(missing) > 1 {
			verb = "are"
		}
		return nil, fmt.Errorf("OIDC_ISSUER is set but %s %s not", strings.Join(missing, " and "), verb)
	}

	u, err := url.Parse(cfg.RedirectURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("OIDC_REDIRECT_URL=%q is not an absolute http(s) URL", cfg.RedirectURL)
	}
	if !strings.HasSuffix(u.Path, "/api/auth/oidc/callback") {
		return nil, fmt.Errorf("OIDC_REDIRECT_URL=%q must end in /api/auth/oidc/callback", cfg.RedirectURL)
	}

	if cfg.ProviderName == "" {
		cfg.ProviderName = defaultOIDCProviderName
	}
	if cfg.UsernameClaim == "" {
		cfg.UsernameClaim = defaultOIDCUsernameClaim
	}
	if cfg.GroupsClaim == "" {
		cfg.GroupsClaim = defaultOIDCGroupsClaim
	}
	if len(cfg.Scopes) == 0 {
		cfg.Scopes = []string{oidc.ScopeOpenID, "profile", "email"}
		if len(cfg.AllowedGroups) > 0 {
			cfg.Scopes = append(cfg.Scopes, "groups")
		}
	} else if !contains(cfg.Scopes, oidc.ScopeOpenID) {
		cfg.Scopes = append([]string{oidc.ScopeOpenID}, cfg.Scopes...)
	}
	return cfg, nil
}

// CheckOIDCConfig validates the single sign-on configuration at startup. It
// returns the provider name when single sign-on is on, "" when it is off.
func CheckOIDCConfig() (string, error) {
	cfg, err := loadOIDCConfig()
	if err != nil || cfg == nil {
		return "", err
	}
	return cfg.ProviderName, nil
}

// splitList splits a comma- or space-separated list, dropping empty entries.
func splitList(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' })
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// oidcProviders caches the discovered provider. Discovery happens on the
// first sign-in rather than at startup, so a provider that is down when this
// service starts does not stop it from starting, and a failed discovery is
// simply tried again next time.
var oidcProviders struct {
	sync.Mutex
	issuer   string
	provider *oidc.Provider
}

func oidcProvider(cfg *oidcConfig) (*oidc.Provider, error) {
	oidcProviders.Lock()
	defer oidcProviders.Unlock()

	if oidcProviders.provider != nil && oidcProviders.issuer == cfg.Issuer {
		return oidcProviders.provider, nil
	}

	// go-oidc keeps this context for later key-set fetches (without its
	// cancellation), so it carries the client but no request's lifetime.
	ctx, cancel := context.WithTimeout(oidc.ClientContext(context.Background(), oidcHTTPClient), oidcHTTPTimeout)
	defer cancel()
	p, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, err
	}
	oidcProviders.issuer = cfg.Issuer
	oidcProviders.provider = p
	return p, nil
}

func (cfg *oidcConfig) oauth2Config(p *oidc.Provider) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		RedirectURL:  cfg.RedirectURL,
		Endpoint:     p.Endpoint(),
		Scopes:       cfg.Scopes,
	}
}

// oidcPublicStatus is what GET /auth/status tells a signed-out browser, so
// the login page knows whether to offer the button and what to call it.
func oidcPublicStatus() map[string]any {
	cfg, err := loadOIDCConfig()
	if err != nil || cfg == nil {
		return map[string]any{"enabled": false}
	}
	return map[string]any{"enabled": true, "name": cfg.ProviderName}
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func oidcCookiePath() string {
	return os.Getenv("BASE_PATH") + "/api/auth/oidc"
}

func (cfg *oidcConfig) cookieSecure() bool {
	return strings.HasPrefix(cfg.RedirectURL, "https://") ||
		utils.GetEnv("SESSION_COOKIE_SECURE", "false") == "true"
}

func clearOIDCFlowCookie(w http.ResponseWriter, cfg *oidcConfig) {
	http.SetCookie(w, &http.Cookie{
		Name:     oidcFlowCookie,
		Value:    "",
		Path:     oidcCookiePath(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   cfg.cookieSecure(),
		SameSite: http.SameSiteLaxMode,
	})
}

// oidcFail sends the browser back to the login page with a short error code
// the page turns into a message. Codes, never provider text: what the
// provider says is not shown to the user.
func oidcFail(w http.ResponseWriter, r *http.Request, code string) {
	target := os.Getenv("BASE_PATH") + "/auth/login?error=" + url.QueryEscape(code)
	http.Redirect(w, r, target, http.StatusFound)
}

// Login starts a sign-in: it remembers state, nonce and the PKCE verifier in
// a cookie and sends the browser to the provider.
func (o *OIDC) Login(w http.ResponseWriter, r *http.Request) {
	cfg, err := loadOIDCConfig()
	if err != nil || cfg == nil {
		utils.ResponseErrorStatus(w, errors.New("single sign-on is not configured"), http.StatusNotFound)
		return
	}

	if !oidcAttempts.allow(clientAddr(r), time.Now()) {
		oidcFail(w, r, "too_many_attempts")
		return
	}

	provider, err := oidcProvider(cfg)
	if err != nil {
		log.Printf("single sign-on: cannot reach the provider at %s: %v", cfg.Issuer, err)
		oidcFail(w, r, "provider_unreachable")
		return
	}

	state, err := randomToken()
	if err != nil {
		oidcFail(w, r, "internal")
		return
	}
	nonce, err := randomToken()
	if err != nil {
		oidcFail(w, r, "internal")
		return
	}
	verifier := oauth2.GenerateVerifier()

	http.SetCookie(w, &http.Cookie{
		Name:     oidcFlowCookie,
		Value:    state + "." + nonce + "." + verifier,
		Path:     oidcCookiePath(),
		MaxAge:   int(oidcFlowMaxAge.Seconds()),
		HttpOnly: true,
		Secure:   cfg.cookieSecure(),
		// Lax, not Strict: the provider sends the browser back with a
		// top-level GET from its own site, and Strict would drop the cookie.
		SameSite: http.SameSiteLaxMode,
	})

	target := cfg.oauth2Config(provider).AuthCodeURL(state,
		oidc.Nonce(nonce),
		oauth2.S256ChallengeOption(verifier),
	)
	http.Redirect(w, r, target, http.StatusFound)
}

// Callback finishes a sign-in: it checks state, exchanges the code with the
// PKCE verifier, verifies the ID token and its nonce, finds the local account
// and starts a session exactly as a password login does.
func (o *OIDC) Callback(w http.ResponseWriter, r *http.Request) {
	cfg, err := loadOIDCConfig()
	if err != nil || cfg == nil {
		utils.ResponseErrorStatus(w, errors.New("single sign-on is not configured"), http.StatusNotFound)
		return
	}

	// The flow cookie is single-use whatever happens next.
	flow, _ := r.Cookie(oidcFlowCookie)
	clearOIDCFlowCookie(w, cfg)

	if !oidcAttempts.allow(clientAddr(r), time.Now()) {
		oidcFail(w, r, "too_many_attempts")
		return
	}

	q := r.URL.Query()
	if e := q.Get("error"); e != "" {
		// The provider refused (the user canceled, or is not allowed to use
		// this client). Its error code is logged, its description is not.
		log.Printf("single sign-on: the provider returned %q", truncate(e, 64))
		oidcFail(w, r, "denied")
		return
	}

	if flow == nil {
		oidcFail(w, r, "expired")
		return
	}
	parts := strings.Split(flow.Value, ".")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		oidcFail(w, r, "expired")
		return
	}
	wantState, wantNonce, verifier := parts[0], parts[1], parts[2]

	if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(wantState)) != 1 {
		oidcFail(w, r, "expired")
		return
	}
	code := q.Get("code")
	if code == "" {
		oidcFail(w, r, "failed")
		return
	}

	provider, err := oidcProvider(cfg)
	if err != nil {
		log.Printf("single sign-on: cannot reach the provider at %s: %v", cfg.Issuer, err)
		oidcFail(w, r, "provider_unreachable")
		return
	}

	ctx := oidc.ClientContext(r.Context(), oidcHTTPClient)
	oauthCfg := cfg.oauth2Config(provider)
	token, err := oauthCfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		log.Printf("single sign-on: code exchange failed: %v", err)
		oidcFail(w, r, "failed")
		return
	}

	rawIDToken, _ := token.Extra("id_token").(string)
	if rawIDToken == "" {
		log.Printf("single sign-on: the token response carried no ID token")
		oidcFail(w, r, "failed")
		return
	}
	idToken, err := provider.Verifier(&oidc.Config{ClientID: cfg.ClientID}).Verify(ctx, rawIDToken)
	if err != nil {
		log.Printf("single sign-on: ID token rejected: %v", err)
		oidcFail(w, r, "failed")
		return
	}
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(wantNonce)) != 1 {
		log.Printf("single sign-on: ID token nonce does not match")
		oidcFail(w, r, "failed")
		return
	}

	claims := map[string]any{}
	if err := idToken.Claims(&claims); err != nil {
		log.Printf("single sign-on: cannot read ID token claims: %v", err)
		oidcFail(w, r, "failed")
		return
	}

	// Some providers put profile and group claims only in userinfo. Ask for
	// them there when the ID token lacks one we need; what userinfo returns
	// only fills gaps and never replaces a claim the signed token carries.
	needGroups := len(cfg.AllowedGroups) > 0 && claims[cfg.GroupsClaim] == nil
	if claims[cfg.UsernameClaim] == nil || needGroups {
		mergeUserInfoClaims(ctx, provider, token, idToken.Subject, claims)
	}

	if len(cfg.AllowedGroups) > 0 && !inAnyGroup(claims[cfg.GroupsClaim], cfg.AllowedGroups) {
		log.Printf("single sign-on: subject %q is in none of OIDC_ALLOWED_GROUPS", idToken.Subject)
		oidcFail(w, r, "not_allowed")
		return
	}

	st := store.Default()
	if st == nil {
		oidcFail(w, r, "internal")
		return
	}

	subject := idToken.Issuer + "#" + idToken.Subject
	user, err := st.GetUserByOIDCSubject(r.Context(), subject)
	if err != nil {
		log.Printf("single sign-on: %v", err)
		oidcFail(w, r, "internal")
		return
	}

	if user == nil {
		user, err = linkOIDCAccount(r.Context(), st, cfg, claims, subject)
		if err != nil {
			var fe oidcFailure
			if errors.As(err, &fe) {
				oidcFail(w, r, string(fe))
				return
			}
			log.Printf("single sign-on: %v", err)
			oidcFail(w, r, "internal")
			return
		}
	}

	if user.Disabled {
		oidcFail(w, r, "no_account")
		return
	}

	if err := utils.Session.Renew(r); err != nil {
		oidcFail(w, r, "internal")
		return
	}
	if err := st.TouchLastLogin(r.Context(), user.ID); err != nil {
		log.Printf("cannot record last login for user %d: %v", user.ID, err)
	}
	utils.Session.Set(r, "authenticated", true)
	utils.Session.Set(r, "username", user.Username)
	utils.Session.Set(r, "role", user.Role)

	log.Printf("user %q signed in through %s", user.Username, cfg.ProviderName)
	http.Redirect(w, r, os.Getenv("BASE_PATH")+"/", http.StatusFound)
}

// oidcFailure is a sign-in refusal that maps straight to a login-page code.
type oidcFailure string

func (f oidcFailure) Error() string { return "single sign-on refused: " + string(f) }

// linkOIDCAccount handles a first sign-in: an identity with no link yet is
// matched to an existing account by the username claim and linked to it.
// Nothing is ever created, and an account that is already linked to another
// identity is never taken over.
func linkOIDCAccount(ctx context.Context, st *store.Store, cfg *oidcConfig, claims map[string]any, subject string) (*store.User, error) {
	name, _ := claims[cfg.UsernameClaim].(string)
	name = strings.TrimSpace(name)
	if name == "" {
		log.Printf("single sign-on: the %q claim is missing or empty", cfg.UsernameClaim)
		return nil, oidcFailure("no_account")
	}

	user, err := st.GetUserByUsername(ctx, name)
	if err != nil {
		return nil, err
	}
	if user == nil || user.Disabled {
		log.Printf("single sign-on: no enabled account named %q", truncate(name, store.MaxUsernameLength))
		return nil, oidcFailure("no_account")
	}

	switch err := st.LinkOIDCSubject(ctx, user.ID, subject); {
	case errors.Is(err, store.ErrOIDCAlreadyLinked), errors.Is(err, store.ErrOIDCSubjectTaken):
		log.Printf("single sign-on: refused to link %q: %v", user.Username, err)
		return nil, oidcFailure("linked_elsewhere")
	case err != nil:
		return nil, err
	}

	log.Printf("single sign-on: linked account %q to %s", user.Username, subject)
	return st.GetUserByID(ctx, user.ID)
}

func mergeUserInfoClaims(ctx context.Context, p *oidc.Provider, token *oauth2.Token, subject string, claims map[string]any) {
	info, err := p.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		log.Printf("single sign-on: userinfo request failed: %v", err)
		return
	}
	// A userinfo response for another subject must be ignored (OIDC Core 5.3.2).
	if info.Subject != subject {
		log.Printf("single sign-on: userinfo subject does not match the ID token")
		return
	}
	extra := map[string]any{}
	if err := info.Claims(&extra); err != nil {
		return
	}
	for k, v := range extra {
		if _, ok := claims[k]; !ok {
			claims[k] = v
		}
	}
}

// inAnyGroup accepts the groups claim as a JSON array of strings or as a
// single string.
func inAnyGroup(claim any, allowed []string) bool {
	var groups []string
	switch v := claim.(type) {
	case string:
		groups = []string{v}
	case []any:
		for _, g := range v {
			if s, ok := g.(string); ok {
				groups = append(groups, s)
			}
		}
	}
	for _, g := range groups {
		if contains(allowed, g) {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
