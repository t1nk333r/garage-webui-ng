package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"
)

// sessionCleanupInterval is how often rows past their expiry are deleted.
// Find already treats an expired row as absent, so this only bounds the size
// of the table.
const sessionCleanupInterval = 5 * time.Minute

// SessionStore keeps scs sessions in the user database, so they survive a
// restart. It implements scs.Store.
//
// The token it receives is whatever scs hands the store. The session manager
// must run with HashTokenInStore = true (utils.InitSessionManager sets it), so
// that is a SHA-256 of the cookie value and a copy of the database holds
// nothing that can be replayed.
type SessionStore struct {
	db *sql.DB
}

// Sessions returns the scs store backed by this database and, on the first
// call, starts the goroutine that deletes expired rows. The goroutine stops
// when the Store is closed.
func (s *Store) Sessions() *SessionStore {
	s.cleanupOnce.Do(func() {
		s.sessions = &SessionStore{db: s.db}
		// Sweep what expired while the process was down, before anything
		// else uses the store. The goroutine then waits a full interval, so
		// it never deletes a row behind the back of a caller that has just
		// written one.
		if err := s.sessions.deleteExpired(time.Now()); err != nil {
			log.Printf("session cleanup: %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		s.stopCleanup = cancel
		s.cleanupDone = make(chan struct{})
		go func() {
			defer close(s.cleanupDone)
			ticker := time.NewTicker(sessionCleanupInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
				if err := s.sessions.deleteExpired(time.Now()); err != nil {
					log.Printf("session cleanup: %v", err)
				}
			}
		}()
	})
	return s.sessions
}

// Find returns the data for a token. An expired row is not found.
func (ss *SessionStore) Find(token string) ([]byte, bool, error) {
	var data []byte
	err := ss.db.QueryRow(
		`SELECT data FROM sessions WHERE token = ? AND expiry > ?`,
		token, time.Now().Unix(),
	).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("cannot read session: %w", err)
	}
	return data, true, nil
}

// Commit stores the data for a token, replacing what it held before.
func (ss *SessionStore) Commit(token string, b []byte, expiry time.Time) error {
	_, err := ss.db.Exec(
		`INSERT INTO sessions (token, data, expiry) VALUES (?, ?, ?)
		 ON CONFLICT(token) DO UPDATE SET data = excluded.data, expiry = excluded.expiry`,
		token, b, expiry.Unix(),
	)
	if err != nil {
		return fmt.Errorf("cannot save session: %w", err)
	}
	return nil
}

// Delete removes a token. A token that is not there is not an error.
func (ss *SessionStore) Delete(token string) error {
	if _, err := ss.db.Exec(`DELETE FROM sessions WHERE token = ?`, token); err != nil {
		return fmt.Errorf("cannot delete session: %w", err)
	}
	return nil
}

// deleteExpired removes every row whose expiry is at or before now.
func (ss *SessionStore) deleteExpired(now time.Time) error {
	if _, err := ss.db.Exec(`DELETE FROM sessions WHERE expiry <= ?`, now.Unix()); err != nil {
		return fmt.Errorf("cannot delete expired sessions: %w", err)
	}
	return nil
}
