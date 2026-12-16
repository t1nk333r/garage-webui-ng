package router

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/d7eeem/garage-webui-ng/middleware"
	"github.com/d7eeem/garage-webui-ng/store"
	"github.com/d7eeem/garage-webui-ng/utils"
)

const sessionCookieName = "session"

// sessionProcess is one "process" of the app for these tests: a store opened
// on the database file and a session manager that keeps sessions in it, with
// the same wiring main.go uses. Starting a second one on the same file is the
// closest a test gets to restarting the binary.
type sessionProcess struct {
	st      *store.Store
	handler http.Handler
}

// startSessionProcess opens the database at path, installs it and a session
// manager on top of it as the package-wide singletons (utils.Session is a
// global, so only the most recently started process is live), and returns a
// handler with login, logout and one protected route.
func startSessionProcess(t *testing.T, path string) *sessionProcess {
	t.Helper()

	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	store.SetDefault(st)
	sessMgr := utils.InitSessionManager(st.Sessions())

	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/login", (&Auth{}).Login)
	mux.HandleFunc("POST /auth/logout", (&Auth{}).Logout)
	mux.Handle("GET /protected", middleware.AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	return &sessionProcess{st: st, handler: sessMgr.LoadAndSave(mux)}
}

// stop ends the process the way a restart does: the database closes, and
// nothing carries over in memory.
func (p *sessionProcess) stop(t *testing.T) {
	t.Helper()
	store.SetDefault(nil)
	if err := p.st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func (p *sessionProcess) login(t *testing.T, username, password string) *http.Cookie {
	t.Helper()
	body, err := json.Marshal(map[string]string{"username": username, "password": password})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/auth/login", bytes.NewReader(body))
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200: %s", w.Code, w.Body.String())
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookieName && c.Value != "" {
			return c
		}
	}
	t.Fatal("login set no session cookie")
	return nil
}

func (p *sessionProcess) logout(t *testing.T, cookie *http.Cookie) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("logout status = %d, want 200", w.Code)
	}
}

func (p *sessionProcess) protectedStatus(cookie *http.Cookie) int {
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, req)
	return w.Code
}

// Every test below uses its own username: the auth middleware caches what it
// resolved about a user for a few seconds, per username.

// TestSessionSurvivesRestart: the point of keeping sessions in the database.
func TestSessionSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")

	a := startSessionProcess(t, path)
	if _, err := a.st.CreateUser(t.Context(), "persist-user", "persist-s3cret-password", store.RoleAdmin); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	cookie := a.login(t, "persist-user", "persist-s3cret-password")
	if got := a.protectedStatus(cookie); got != http.StatusOK {
		t.Fatalf("before the restart: status = %d, want 200", got)
	}
	a.stop(t)

	b := startSessionProcess(t, path)
	t.Cleanup(func() { b.stop(t) })
	if got := b.protectedStatus(cookie); got != http.StatusOK {
		t.Errorf("after the restart: status = %d, want 200 (the session should have survived)", got)
	}
}

// TestSessionLogoutEndsItAcrossRestart: a logged-out cookie must not come
// back to life because the row outlived the process.
func TestSessionLogoutEndsItAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")

	a := startSessionProcess(t, path)
	if _, err := a.st.CreateUser(t.Context(), "logout-user", "logout-s3cret-password", store.RoleAdmin); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	cookie := a.login(t, "logout-user", "logout-s3cret-password")
	a.logout(t, cookie)
	a.stop(t)

	b := startSessionProcess(t, path)
	t.Cleanup(func() { b.stop(t) })
	if got := b.protectedStatus(cookie); got != http.StatusUnauthorized {
		t.Errorf("old cookie after logout and restart: status = %d, want 401", got)
	}
}

// TestSessionTokenIsHashedAtRest: a copy of the database must not hold a
// value that works as a cookie.
func TestSessionTokenIsHashedAtRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")

	p := startSessionProcess(t, path)
	t.Cleanup(func() { p.stop(t) })
	if _, err := p.st.CreateUser(t.Context(), "hash-user", "hash-s3cret-password", store.RoleAdmin); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	cookie := p.login(t, "hash-user", "hash-s3cret-password")

	if _, found, err := p.st.Sessions().Find(cookie.Value); err != nil {
		t.Fatalf("Find: %v", err)
	} else if found {
		t.Error("the database holds a row keyed by the cookie value itself")
	}

	sum := sha256.Sum256([]byte(cookie.Value))
	hashed := base64.RawURLEncoding.EncodeToString(sum[:])
	if _, found, err := p.st.Sessions().Find(hashed); err != nil {
		t.Fatalf("Find: %v", err)
	} else if !found {
		t.Error("the database has no row keyed by the SHA-256 of the cookie value")
	}
}

// TestSessionOfDeletedUserIsRefusedAfterRestart: the revalidation against the
// user table (plan 052) still applies to a session that came back from disk.
func TestSessionOfDeletedUserIsRefusedAfterRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")

	a := startSessionProcess(t, path)
	user, err := a.st.CreateUser(t.Context(), "deleted-user", "deleted-s3cret-password", store.RoleAdmin)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	cookie := a.login(t, "deleted-user", "deleted-s3cret-password")
	if err := a.st.DeleteUser(t.Context(), user.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	a.stop(t)

	b := startSessionProcess(t, path)
	t.Cleanup(func() { b.stop(t) })
	if got := b.protectedStatus(cookie); got != http.StatusUnauthorized {
		t.Errorf("session of a deleted user after restart: status = %d, want 401", got)
	}
}
