package middleware

import (
	"net/http"
	"sync"
	"time"
)

// RateLimitStore abstracts the backing store for fixed-window rate limiting
// so single-instance deployments can use in-memory buckets while multi-instance
// deployments can plug in a shared store (such as SQLite or Redis).
type RateLimitStore interface {
	Allow(key string, limit int, window time.Duration, now time.Time) bool
}

// RateLimiter is a fixed-window per-key limiter protecting sensitive
// endpoints (registration, reconciliation, recovery, provisioning) from
// abuse and denial-of-wallet style repetition.
type RateLimiter struct {
	window time.Duration
	limit  int
	now    func() time.Time
	store  RateLimitStore
}

type memoryBucketStore struct {
	mu      sync.Mutex
	buckets map[string]*rateBucket
}

type rateBucket struct {
	windowStart time.Time
	count       int
}

func newMemoryBucketStore() *memoryBucketStore {
	return &memoryBucketStore{buckets: make(map[string]*rateBucket)}
}

func (s *memoryBucketStore) Allow(key string, limit int, window time.Duration, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	bucket, exists := s.buckets[key]
	if !exists || now.Sub(bucket.windowStart) >= window {
		if len(s.buckets) > 4096 {
			for k, b := range s.buckets {
				if now.Sub(b.windowStart) >= window {
					delete(s.buckets, k)
				}
			}
		}
		s.buckets[key] = &rateBucket{windowStart: now, count: 1}
		return true
	}
	if bucket.count >= limit {
		return false
	}
	bucket.count++
	return true
}

// NewRateLimiter allows `limit` requests per key per `window` using an
// in-memory store. Non-positive values fall back to sane defaults.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return NewRateLimiterWithStore(limit, window, nil)
}

// NewRateLimiterWithStore allows `limit` requests per key per `window` backed
// by store (defaults to an in-memory store when nil).
func NewRateLimiterWithStore(limit int, window time.Duration, store RateLimitStore) *RateLimiter {
	if limit <= 0 {
		limit = 60
	}
	if window <= 0 {
		window = time.Minute
	}
	if store == nil {
		store = newMemoryBucketStore()
	}
	return &RateLimiter{
		window: window,
		limit:  limit,
		now:    timeNow,
		store:  store,
	}
}

// Allow reports whether one more request from key is permitted this window.
func (l *RateLimiter) Allow(key string) bool {
	return l.store.Allow(key, l.limit, l.window, l.now())
}

// RateLimited wraps a handler with a rate limit keyed by client identity.
// Rejected requests receive 429 with a Retry-After hint.
func RateLimited(limiter *RateLimiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !limiter.Allow(ClientBucket(r)) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate limit exceeded"}`))
			return
		}
		next(w, r)
	}
}
