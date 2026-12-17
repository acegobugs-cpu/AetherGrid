package sqlite

import (
	"context"
	"database/sql"
	"sync"
	"time"
)

// RateLimitStore implements middleware.RateLimitStore backed by SQLite so
// multiple control-plane processes sharing a database share rate-limit state.
type RateLimitStore struct {
	db   *sql.DB
	once sync.Once
}

// NewRateLimitStore constructs a SQLite-backed RateLimitStore.
func NewRateLimitStore(db *sql.DB) *RateLimitStore {
	return &RateLimitStore{db: db}
}

func (s *RateLimitStore) ensureTable(ctx context.Context) {
	s.once.Do(func() {
		_, _ = s.db.ExecContext(ctx, `
			CREATE TABLE IF NOT EXISTS rate_limit_buckets (
				key TEXT PRIMARY KEY,
				window_start INTEGER NOT NULL,
				count INTEGER NOT NULL
			)
		`)
	})
}

// Allow atomically checks and increments the fixed-window counter for key.
func (s *RateLimitStore) Allow(key string, limit int, window time.Duration, now time.Time) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	s.ensureTable(ctx)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return true
	}
	defer func() { _ = tx.Rollback() }()

	var windowStart int64
	var count int
	err = tx.QueryRowContext(ctx, `SELECT window_start, count FROM rate_limit_buckets WHERE key = ?`, key).Scan(&windowStart, &count)

	nowUnix := now.UnixNano()
	windowNanos := window.Nanoseconds()

	if err == sql.ErrNoRows || nowUnix-windowStart >= windowNanos {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO rate_limit_buckets(key, window_start, count) VALUES(?, ?, 1)
			ON CONFLICT(key) DO UPDATE SET window_start = excluded.window_start, count = 1
		`, key, nowUnix)
		if err != nil {
			return true
		}
		return tx.Commit() == nil
	}
	if err != nil {
		return true
	}
	if count >= limit {
		return false
	}
	if _, err := tx.ExecContext(ctx, `UPDATE rate_limit_buckets SET count = count + 1 WHERE key = ?`, key); err != nil {
		return true
	}
	return tx.Commit() == nil
}
