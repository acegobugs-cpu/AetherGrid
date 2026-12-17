package sqlite

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSQLiteRateLimitStore(t *testing.T) {
	repo, err := NewNodeRepository(filepath.Join(t.TempDir(), "rl.db"))
	if err != nil {
		t.Fatalf("NewNodeRepository: %v", err)
	}
	defer repo.Close()

	store := NewRateLimitStore(repo.DB())
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	if !store.Allow("ip:127.0.0.1", 2, time.Minute, now) {
		t.Fatal("expected 1st request to be allowed")
	}
	if !store.Allow("ip:127.0.0.1", 2, time.Minute, now.Add(10*time.Second)) {
		t.Fatal("expected 2nd request to be allowed")
	}
	if store.Allow("ip:127.0.0.1", 2, time.Minute, now.Add(20*time.Second)) {
		t.Fatal("expected 3rd request in same window to be rejected")
	}

	// Advancing past the window resets the counter.
	if !store.Allow("ip:127.0.0.1", 2, time.Minute, now.Add(61*time.Second)) {
		t.Fatal("expected request after window reset to be allowed")
	}
}
