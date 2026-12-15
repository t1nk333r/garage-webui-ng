package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrClusterNotFound is returned when an ID names no stored cluster.
var ErrClusterNotFound = errors.New("cluster not found")

// ErrClusterExists is returned when a new cluster's ID is already taken.
var ErrClusterExists = errors.New("a cluster with that id already exists")

// StoredCluster is a Garage cluster added in Settings. AdminTokenEnc is the
// sealed admin token (SealClusterToken); it carries `json:"-"` so no response
// can ever include it, sealed or not.
type StoredCluster struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	AdminURL      string    `json:"adminUrl"`
	S3URL         string    `json:"s3Url"`
	S3Region      string    `json:"s3Region"`
	S3PublicURL   string    `json:"s3PublicUrl"`
	WebPublicURL  string    `json:"webPublicUrl"`
	AdminTokenEnc string    `json:"-"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	UpdatedBy     string    `json:"updatedBy"`
}

const clusterColumns = `id, name, admin_url, s3_url, s3_region, s3_public_url, web_public_url, admin_token_enc, created_at, updated_at, updated_by`

func scanCluster(row rowScanner) (*StoredCluster, error) {
	var (
		c                    StoredCluster
		createdAt, updatedAt sql.NullTime
	)
	if err := row.Scan(&c.ID, &c.Name, &c.AdminURL, &c.S3URL, &c.S3Region, &c.S3PublicURL,
		&c.WebPublicURL, &c.AdminTokenEnc, &createdAt, &updatedAt, &c.UpdatedBy); err != nil {
		return nil, err
	}
	c.CreatedAt = createdAt.Time
	c.UpdatedAt = updatedAt.Time
	return &c, nil
}

// ListClusters returns every stored cluster in the order added, so the switcher
// keeps a stable order.
func (s *Store) ListClusters(ctx context.Context) ([]StoredCluster, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+clusterColumns+` FROM clusters ORDER BY rowid`)
	if err != nil {
		return nil, fmt.Errorf("cannot list clusters: %w", err)
	}
	defer rows.Close()

	var out []StoredCluster
	for rows.Next() {
		c, err := scanCluster(rows)
		if err != nil {
			return nil, fmt.Errorf("cannot list clusters: %w", err)
		}
		out = append(out, *c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cannot list clusters: %w", err)
	}
	return out, nil
}

// GetCluster returns the stored cluster called id, or nil when there is none.
func (s *Store) GetCluster(ctx context.Context, id string) (*StoredCluster, error) {
	c, err := scanCluster(s.db.QueryRowContext(ctx, `SELECT `+clusterColumns+` FROM clusters WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot load cluster %q: %w", id, err)
	}
	return c, nil
}

// CreateCluster stores a new cluster. The caller seals the token first.
func (s *Store) CreateCluster(ctx context.Context, c StoredCluster) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO clusters (id, name, admin_url, s3_url, s3_region, s3_public_url, web_public_url, admin_token_enc, updated_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Name, c.AdminURL, c.S3URL, c.S3Region, c.S3PublicURL, c.WebPublicURL, c.AdminTokenEnc, c.UpdatedBy)
	if isUniqueViolation(err) {
		return ErrClusterExists
	}
	if err != nil {
		return fmt.Errorf("cannot create cluster: %w", err)
	}
	return nil
}

// UpdateCluster replaces everything but the ID and creation time.
func (s *Store) UpdateCluster(ctx context.Context, c StoredCluster) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE clusters SET name = ?, admin_url = ?, s3_url = ?, s3_region = ?, s3_public_url = ?,
		 web_public_url = ?, admin_token_enc = ?, updated_by = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		c.Name, c.AdminURL, c.S3URL, c.S3Region, c.S3PublicURL, c.WebPublicURL, c.AdminTokenEnc, c.UpdatedBy, c.ID)
	return clusterRowChanged(res, err, "update cluster")
}

// DeleteCluster removes a stored cluster.
func (s *Store) DeleteCluster(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM clusters WHERE id = ?`, id)
	return clusterRowChanged(res, err, "delete cluster")
}

func clusterRowChanged(res sql.Result, err error, what string) error {
	if err != nil {
		return fmt.Errorf("cannot %s: %w", what, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("cannot %s: %w", what, err)
	}
	if n == 0 {
		return ErrClusterNotFound
	}
	return nil
}
