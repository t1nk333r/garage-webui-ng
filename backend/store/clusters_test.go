package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useKeyDir points the key at a fresh directory: DB_PATH there and no
// CLUSTER_SECRET_KEY_FILE, so the key is created beside the database.
func useKeyDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("DB_PATH", filepath.Join(dir, "users.db"))
	t.Setenv(clusterKeyEnv, "")
	ForgetClusterKey()
	t.Cleanup(ForgetClusterKey)
	return dir
}

func TestClusterTokenRoundTrip(t *testing.T) {
	dir := useKeyDir(t)
	const token = "c2VjcmV0LWFkbWluLXRva2VuLWZvci1xYXNzaW0K"

	if _, err := OpenClusterToken("qassim", "v1:00000000:AAAA"); !errors.Is(err, ErrClusterKeyMissing) {
		t.Fatalf("opening before any key exists: %v, want ErrClusterKeyMissing", err)
	}

	sealed, err := SealClusterToken("qassim", token)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, token) || !strings.HasPrefix(sealed, "v1:") {
		t.Fatalf("sealed form %q", sealed)
	}
	info, err := os.Stat(filepath.Join(dir, clusterKeyFileName))
	if err != nil {
		t.Fatalf("key file not created beside the database: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("key file mode %v, want 0600", info.Mode().Perm())
	}

	got, err := OpenClusterToken("qassim", sealed)
	if err != nil || got != token {
		t.Fatalf("OpenClusterToken = %q, %v", got, err)
	}

	// Sealing twice gives two different ciphertexts (fresh nonce).
	again, _ := SealClusterToken("qassim", token)
	if again == sealed {
		t.Error("two seals of the same token are identical; the nonce is not fresh")
	}

	// Bound to its cluster: the same ciphertext on another row does not open.
	if _, err := OpenClusterToken("other", sealed); err == nil {
		t.Error("a token sealed for qassim opened as cluster other")
	}

	// A different key is named as such, and no error quotes the token.
	ForgetClusterKey()
	if err := os.WriteFile(filepath.Join(dir, clusterKeyFileName), []byte(strings.Repeat("ab", 32)), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = OpenClusterToken("qassim", sealed)
	if err == nil || !strings.Contains(err.Error(), "different key") {
		t.Errorf("opening with another key: %v", err)
	}
	for _, bad := range []string{"garbage", "v2:x:y", "v1:" + keyIDFor(t) + ":!!!", sealed[:len(sealed)-8]} {
		if _, err := OpenClusterToken("qassim", bad); err == nil || strings.Contains(err.Error(), token) {
			t.Errorf("OpenClusterToken(%q) = %v", bad, err)
		}
	}
}

func keyIDFor(t *testing.T) string {
	t.Helper()
	key, err := loadClusterKey(false)
	if err != nil {
		t.Fatal(err)
	}
	return keyID(key)
}

func TestClusterKeyFromEnvIsNeverCreated(t *testing.T) {
	useKeyDir(t)
	path := filepath.Join(t.TempDir(), "named.key")
	t.Setenv(clusterKeyEnv, path)
	ForgetClusterKey()

	if _, err := SealClusterToken("x", "t"); !errors.Is(err, ErrClusterKeyMissing) {
		t.Fatalf("sealing with a missing CLUSTER_SECRET_KEY_FILE: %v, want ErrClusterKeyMissing", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the operator's key file was created")
	}

	if err := os.WriteFile(path, []byte("not hex\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := SealClusterToken("x", "t"); err == nil || !strings.Contains(err.Error(), "64 hex digits") {
		t.Fatalf("a malformed key: %v", err)
	}

	ForgetClusterKey()
	if err := os.WriteFile(path, []byte(strings.Repeat("0f", 32)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sealed, err := SealClusterToken("x", "t")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := OpenClusterToken("x", sealed); err != nil || got != "t" {
		t.Fatalf("round trip with the named key: %q, %v", got, err)
	}
}

func TestClusterCRUD(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	c := StoredCluster{ID: "qassim", Name: "Qassim", AdminURL: "http://a:3903", S3URL: "http://a:3900", AdminTokenEnc: "v1:x:y", UpdatedBy: "admin"}
	if err := s.CreateCluster(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateCluster(ctx, c); !errors.Is(err, ErrClusterExists) {
		t.Fatalf("duplicate create: %v, want ErrClusterExists", err)
	}

	got, err := s.GetCluster(ctx, "qassim")
	if err != nil || got == nil || got.Name != "Qassim" || got.AdminTokenEnc != "v1:x:y" || got.CreatedAt.IsZero() {
		t.Fatalf("GetCluster = %+v, %v", got, err)
	}
	if missing, err := s.GetCluster(ctx, "nope"); missing != nil || err != nil {
		t.Fatalf("GetCluster(nope) = %+v, %v", missing, err)
	}

	c.Name, c.S3Region = "Qassim (TrueNAS)", "garage"
	if err := s.UpdateCluster(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateCluster(ctx, StoredCluster{ID: "lab", Name: "Lab", AdminURL: "u", S3URL: "u", AdminTokenEnc: "e"}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListClusters(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "Qassim (TrueNAS)" || list[1].ID != "lab" {
		t.Fatalf("ListClusters = %+v, %v", list, err)
	}

	if err := s.DeleteCluster(ctx, "lab"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCluster(ctx, "lab"); !errors.Is(err, ErrClusterNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if err := s.UpdateCluster(ctx, StoredCluster{ID: "lab"}); !errors.Is(err, ErrClusterNotFound) {
		t.Fatalf("update of a deleted cluster: %v", err)
	}
}
