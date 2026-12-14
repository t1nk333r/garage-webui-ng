package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

const (
	testSubject      = "https://id.example.test#user-1"
	otherTestSubject = "https://id.example.test#user-2"
)

func TestLinkOIDCSubject(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()

	alice, err := s.CreateUser(ctx, "alice", testPassword, RoleAdmin)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if alice.OIDCLinked || alice.OIDCSubject != "" {
		t.Fatalf("new user is linked: %+v", alice)
	}

	if got, err := s.GetUserByOIDCSubject(ctx, testSubject); err != nil || got != nil {
		t.Fatalf("GetUserByOIDCSubject before link = %v, %v; want nil, nil", got, err)
	}

	if err := s.LinkOIDCSubject(ctx, alice.ID, testSubject); err != nil {
		t.Fatalf("LinkOIDCSubject: %v", err)
	}

	got, err := s.GetUserByOIDCSubject(ctx, testSubject)
	if err != nil || got == nil {
		t.Fatalf("GetUserByOIDCSubject after link = %v, %v", got, err)
	}
	if got.ID != alice.ID || !got.OIDCLinked || got.OIDCSubject != testSubject {
		t.Errorf("linked user = %+v, want alice linked to %q", got, testSubject)
	}

	// Linking the same identity again is a no-op, so a retried sign-in works.
	if err := s.LinkOIDCSubject(ctx, alice.ID, testSubject); err != nil {
		t.Errorf("relinking the same identity: %v", err)
	}
}

func TestLinkOIDCSubjectNeverMovesALink(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()

	alice, _ := s.CreateUser(ctx, "alice", testPassword, RoleAdmin)
	bob, _ := s.CreateUser(ctx, "bob", testPassword, RoleViewer)

	if err := s.LinkOIDCSubject(ctx, alice.ID, testSubject); err != nil {
		t.Fatalf("LinkOIDCSubject: %v", err)
	}

	// The account already has a different identity.
	if err := s.LinkOIDCSubject(ctx, alice.ID, otherTestSubject); !errors.Is(err, ErrOIDCAlreadyLinked) {
		t.Errorf("linking alice to a second identity = %v, want ErrOIDCAlreadyLinked", err)
	}
	// The identity already belongs to a different account.
	if err := s.LinkOIDCSubject(ctx, bob.ID, testSubject); !errors.Is(err, ErrOIDCSubjectTaken) {
		t.Errorf("linking bob to alice's identity = %v, want ErrOIDCSubjectTaken", err)
	}
	if err := s.LinkOIDCSubject(ctx, 9999, otherTestSubject); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("linking a missing account = %v, want ErrUserNotFound", err)
	}

	got, _ := s.GetUserByOIDCSubject(ctx, testSubject)
	if got == nil || got.ID != alice.ID {
		t.Errorf("identity now belongs to %+v, want alice", got)
	}
}

func TestUnlinkOIDC(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()

	alice, _ := s.CreateUser(ctx, "alice", testPassword, RoleAdmin)
	if err := s.LinkOIDCSubject(ctx, alice.ID, testSubject); err != nil {
		t.Fatalf("LinkOIDCSubject: %v", err)
	}
	if err := s.UnlinkOIDC(ctx, alice.ID); err != nil {
		t.Fatalf("UnlinkOIDC: %v", err)
	}
	if got, _ := s.GetUserByOIDCSubject(ctx, testSubject); got != nil {
		t.Errorf("identity still linked to %+v after unlink", got)
	}
	// Unlinked, the account can take a new identity.
	if err := s.LinkOIDCSubject(ctx, alice.ID, otherTestSubject); err != nil {
		t.Errorf("linking after unlink: %v", err)
	}
	if err := s.UnlinkOIDC(ctx, 9999); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("unlinking a missing account = %v, want ErrUserNotFound", err)
	}
}

// The provider identity is not secret, but the UI has no use for it: only
// whether a link exists is serialized.
func TestUserJSONHidesOIDCSubject(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()

	alice, _ := s.CreateUser(ctx, "alice", testPassword, RoleAdmin)
	_ = s.LinkOIDCSubject(ctx, alice.ID, testSubject)
	alice, _ = s.GetUserByID(ctx, alice.ID)

	raw, err := json.Marshal(alice)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if strings.Contains(string(raw), "user-1") {
		t.Errorf("JSON carries the provider identity: %s", raw)
	}
	if !strings.Contains(string(raw), `"oidcLinked":true`) {
		t.Errorf("JSON lacks oidcLinked=true: %s", raw)
	}
}

// A database created before single sign-on (schema version 1) must gain the
// column on the next start without losing its accounts.
func TestMigrateFromVersionOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for _, stmt := range []string{
		`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY)`,
		migrations[0],
		`INSERT INTO schema_migrations (version) VALUES (1)`,
		`INSERT INTO users (username, password_hash, role) VALUES ('legacy', 'x', 'admin')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed %q: %v", stmt, err)
		}
	}
	db.Close()

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	if v, _ := s.SchemaVersion(); v != len(migrations) {
		t.Errorf("schema version = %d, want %d", v, len(migrations))
	}
	u, err := s.GetUserByUsername(t.Context(), "legacy")
	if err != nil || u == nil {
		t.Fatalf("legacy user after migration = %v, %v", u, err)
	}
	if u.OIDCLinked {
		t.Error("legacy user came out linked")
	}
	if err := s.LinkOIDCSubject(t.Context(), u.ID, testSubject); err != nil {
		t.Errorf("linking a migrated user: %v", err)
	}
}
