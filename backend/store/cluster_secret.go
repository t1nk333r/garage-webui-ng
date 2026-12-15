package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Admin tokens of clusters added in Settings are sealed with AES-256-GCM
// before they reach the database. The key lives outside it: in
// CLUSTER_SECRET_KEY_FILE when set, otherwise in cluster-secret.key beside the
// database, created the first time a token is sealed.
//
// What this protects: a copy of users.db on its own — a backup, a dump, a
// file sent for debugging. What it does not: anyone who can read the key
// file too, such as root on the host or a copy of the whole data directory.
// docs/authentication.md says so to operators.
//
// A sealed token reads "v1:<key id>:<base64 nonce+ciphertext>". The key id is
// the first 8 hex digits of SHA-256(key), so a token sealed with a different
// key fails with a message that says so instead of a bare decryption error.
// The cluster ID is the additional data, so a sealed token copied onto
// another cluster's row does not open.

const (
	sealVersion        = "v1"
	clusterKeyFileName = "cluster-secret.key"
	clusterKeyEnv      = "CLUSTER_SECRET_KEY_FILE"
)

// ErrClusterKeyMissing means no key exists yet, so nothing sealed can be
// opened. Sealing creates the key; opening never does.
var ErrClusterKeyMissing = errors.New("the cluster secret key does not exist")

var clusterKey struct {
	sync.Mutex
	key []byte
}

// ClusterKeyPath is where the key is read from and, unless
// CLUSTER_SECRET_KEY_FILE names it, created.
func ClusterKeyPath() string {
	if p := strings.TrimSpace(os.Getenv(clusterKeyEnv)); p != "" {
		return p
	}
	return filepath.Join(filepath.Dir(DBPath()), clusterKeyFileName)
}

// loadClusterKey returns the key, creating it when create is set and the
// default path has none. An operator-named CLUSTER_SECRET_KEY_FILE is never
// created: a missing file there is a mistake to report, not to paper over
// with a key nobody kept.
func loadClusterKey(create bool) ([]byte, error) {
	clusterKey.Lock()
	defer clusterKey.Unlock()
	if clusterKey.key != nil {
		return clusterKey.key, nil
	}

	path := ClusterKeyPath()
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist) && create && os.Getenv(clusterKeyEnv) == "":
		raw, err = createClusterKey(path)
		if err != nil {
			return nil, err
		}
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("%w (%s)", ErrClusterKeyMissing, path)
	default:
		return nil, fmt.Errorf("cannot read the cluster secret key: %w", err)
	}

	key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("the cluster secret key in %s must be 64 hex digits", path)
	}
	clusterKey.key = key
	return key, nil
}

// createClusterKey writes a new random key with O_EXCL, so two processes
// starting together cannot each write their own and lose one.
func createClusterKey(path string) ([]byte, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("cannot generate the cluster secret key: %w", err)
	}
	encoded := []byte(hex.EncodeToString(key) + "\n")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return os.ReadFile(path)
	}
	if err != nil {
		return nil, fmt.Errorf("cannot create the cluster secret key: %w", err)
	}
	if _, err := f.Write(encoded); err != nil {
		f.Close()
		os.Remove(path)
		return nil, fmt.Errorf("cannot write the cluster secret key: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("cannot write the cluster secret key: %w", err)
	}
	return encoded, nil
}

// ForgetClusterKey drops the cached key, so the next use reads the key file
// again. Tests use it between key files.
func ForgetClusterKey() {
	clusterKey.Lock()
	defer clusterKey.Unlock()
	clusterKey.key = nil
}

func keyID(key []byte) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:4])
}

func clusterAAD(clusterID string) []byte {
	return []byte("garage-webui-ng cluster admin token " + sealVersion + ":" + clusterID)
}

// SealClusterToken encrypts a cluster's admin token for the database,
// creating the key on first use.
func SealClusterToken(clusterID, token string) (string, error) {
	key, err := loadClusterKey(true)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("cannot seal the token: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(token), clusterAAD(clusterID))
	return sealVersion + ":" + keyID(key) + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

// OpenClusterToken decrypts what SealClusterToken stored. Its errors explain
// what to do and never include any part of the token.
func OpenClusterToken(clusterID, sealed string) (string, error) {
	version, rest, ok := strings.Cut(sealed, ":")
	id, payload, ok2 := strings.Cut(rest, ":")
	if !ok || !ok2 || version != sealVersion {
		return "", errors.New("the stored token is not in a known format; enter it again")
	}
	key, err := loadClusterKey(false)
	if err != nil {
		return "", fmt.Errorf("%w; enter the token again, or restore the key file", err)
	}
	if id != keyID(key) {
		return "", fmt.Errorf("the token was sealed with a different key than %s; enter it again, or restore the old key file", ClusterKeyPath())
	}
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", errors.New("the stored token is damaged; enter it again")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("the stored token is damaged; enter it again")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], clusterAAD(clusterID))
	if err != nil {
		return "", errors.New("the stored token does not open with this key; enter it again")
	}
	return string(plain), nil
}
