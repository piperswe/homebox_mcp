package auth

import (
	"sync"
	"time"
)

// FailureLimiter is a fixed-window counter that only counts recorded failures.
// It is intentionally shared across all callers behind a reverse proxy so a
// stranger cannot spoof X-Forwarded-For to bypass limits.
type FailureLimiter struct {
	mu          sync.Mutex
	limit       int
	window      time.Duration
	count       int
	windowStart time.Time
	now         func() time.Time
}

// NewFailureLimiter creates a limiter allowing up to limit failures per window.
func NewFailureLimiter(limit int, window time.Duration) *FailureLimiter {
	return &FailureLimiter{
		limit:  limit,
		window: window,
		now:    time.Now,
	}
}

func (l *FailureLimiter) resetIfExpiredLocked(now time.Time) {
	if l.windowStart.IsZero() || now.Sub(l.windowStart) >= l.window {
		l.windowStart = now
		l.count = 0
	}
}

// Blocked reports whether the failure limit has been reached in the current window.
func (l *FailureLimiter) Blocked() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.resetIfExpiredLocked(l.now())
	return l.count >= l.limit
}

// RecordFailure increments the failure count for the current window.
func (l *FailureLimiter) RecordFailure() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.resetIfExpiredLocked(l.now())
	l.count++
}

// Allow checks and consumes a slot for general rate-limited endpoints (like /register).
func (l *FailureLimiter) Allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.resetIfExpiredLocked(l.now())
	if l.count >= l.limit {
		return false
	}
	l.count++
	return true
}
