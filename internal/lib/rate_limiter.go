package lib

import (
	"sync"
	"time"
)

// RateLimiter enforces a thread-safe sliding-window limit per key (such as client IP).
type RateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	now     func() time.Time
	entries map[string][]time.Time
}

// NewRateLimiter constructs a RateLimiter using the system clock.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return NewRateLimiterWithClock(limit, window, time.Now)
}

// NewRateLimiterWithClock constructs a RateLimiter with an injectable clock for deterministic testing.
func NewRateLimiterWithClock(limit int, window time.Duration, now func() time.Time) *RateLimiter {
	if now == nil {
		now = time.Now
	}
	return &RateLimiter{
		limit:   limit,
		window:  window,
		now:     now,
		entries: make(map[string][]time.Time),
	}
}

// Allow reports whether a request for the given key fits within the configured sliding window.
func (r *RateLimiter) Allow(key string) bool {
	if r.limit <= 0 || r.window <= 0 {
		return true
	}

	now := r.now()
	cutoff := now.Add(-r.window)

	r.mu.Lock()
	defer r.mu.Unlock()

	r.pruneExpiredLocked(cutoff)

	timestamps := r.entries[key]
	if len(timestamps) >= r.limit {
		return false
	}

	r.entries[key] = append(timestamps, now)
	return true
}

func (r *RateLimiter) pruneExpiredLocked(cutoff time.Time) {
	for k, timestamps := range r.entries {
		kept := timestamps[:0]
		for _, ts := range timestamps {
			if ts.After(cutoff) {
				kept = append(kept, ts)
			}
		}
		if len(kept) == 0 {
			delete(r.entries, k)
		} else {
			r.entries[k] = kept
		}
	}
}
