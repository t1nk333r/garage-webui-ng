package store

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func sessionRows(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&n); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	return n
}

func TestSessionCommitThenFind(t *testing.T) {
	ss := newTestStore(t).Sessions()

	want := []byte("session data \x00\xff")
	if err := ss.Commit("tok", want, time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	got, found, err := ss.Find("tok")
	if err != nil || !found {
		t.Fatalf("Find = found %v, err %v, want found", found, err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("Find data = %q, want %q", got, want)
	}

	if _, found, err := ss.Find("other"); err != nil || found {
		t.Errorf("Find of an unknown token = found %v, err %v, want not found", found, err)
	}
}

func TestSessionCommitTwiceKeepsOneRow(t *testing.T) {
	s := newTestStore(t)
	ss := s.Sessions()

	expiry := time.Now().Add(time.Hour)
	if err := ss.Commit("tok", []byte("first"), expiry); err != nil {
		t.Fatalf("first Commit: %v", err)
	}
	if err := ss.Commit("tok", []byte("second"), expiry); err != nil {
		t.Fatalf("second Commit: %v", err)
	}

	if n := sessionRows(t, s); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
	got, found, err := ss.Find("tok")
	if err != nil || !found || string(got) != "second" {
		t.Errorf("Find = %q, found %v, err %v, want \"second\"", got, found, err)
	}
}

func TestSessionDelete(t *testing.T) {
	ss := newTestStore(t).Sessions()

	if err := ss.Commit("tok", []byte("x"), time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if err := ss.Delete("tok"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, found, err := ss.Find("tok"); err != nil || found {
		t.Errorf("Find after Delete = found %v, err %v, want not found", found, err)
	}
	if err := ss.Delete("never-existed"); err != nil {
		t.Errorf("Delete of an unknown token = %v, want nil", err)
	}
}

func TestSessionExpiredRowIsNotFoundAndIsCleaned(t *testing.T) {
	s := newTestStore(t)
	ss := s.Sessions()

	if err := ss.Commit("old", []byte("x"), time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("Commit expired: %v", err)
	}
	if err := ss.Commit("live", []byte("y"), time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("Commit live: %v", err)
	}

	if _, found, err := ss.Find("old"); err != nil || found {
		t.Errorf("Find of an expired row = found %v, err %v, want not found", found, err)
	}

	if err := ss.deleteExpired(time.Now()); err != nil {
		t.Fatalf("deleteExpired: %v", err)
	}
	if n := sessionRows(t, s); n != 1 {
		t.Errorf("rows after cleanup = %d, want 1 (the live one)", n)
	}
	if _, found, _ := ss.Find("live"); !found {
		t.Error("the live row did not survive the cleanup")
	}
}

func TestSessionSurvivesReopening(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")

	first, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := first.Sessions().Commit("tok", []byte("kept"), time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	second, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer second.Close()

	got, found, err := second.Sessions().Find("tok")
	if err != nil || !found || string(got) != "kept" {
		t.Errorf("Find after reopening = %q, found %v, err %v, want \"kept\"", got, found, err)
	}
}

func TestSessionMigrationRunsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "users.db")

	for i := 0; i < 2; i++ {
		s, err := Open(path)
		if err != nil {
			t.Fatalf("Open #%d: %v", i+1, err)
		}
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 5`).Scan(&n); err != nil {
			t.Fatalf("read schema_migrations: %v", err)
		}
		if n != 1 {
			t.Errorf("Open #%d: version 5 recorded %d times, want 1", i+1, n)
		}
		s.Close()
	}
}

func TestSessionConcurrentCommitAndFind(t *testing.T) {
	ss := newTestStore(t).Sessions()

	const workers = 50
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			token := fmt.Sprintf("tok-%d", i)
			want := []byte(fmt.Sprintf("data-%d", i))
			if err := ss.Commit(token, want, time.Now().Add(time.Hour)); err != nil {
				errs <- err
				return
			}
			got, found, err := ss.Find(token)
			if err != nil {
				errs <- err
				return
			}
			if !found || !bytes.Equal(got, want) {
				errs <- fmt.Errorf("%s: Find = %q, found %v, want %q", token, got, found, want)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestSessionCleanupStopsOnClose(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	s.Sessions()
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	select {
	case <-s.cleanupDone:
	default:
		t.Error("the cleanup goroutine was still running after Close")
	}
}
