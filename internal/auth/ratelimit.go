package auth

import (
	"math"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// RateLimiter implements a per-IP sliding-window login attempt limiter.
type RateLimiter struct {
	mu       sync.Mutex
	maxHits  int
	window   time.Duration
	attempts map[string][]time.Time
	nowFn    func() time.Time
}

// NewRateLimiter constructs a sliding-window limiter allowing maxHits within window per IP.
func NewRateLimiter(maxHits int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		maxHits:  maxHits,
		window:   window,
		attempts: make(map[string][]time.Time),
		nowFn:    time.Now,
	}
}

// Allow checks whether key may attempt login right now. If blocked, returns
// (false, retryAfterSeconds). Otherwise records the attempt and returns (true, 0).
func (l *RateLimiter) Allow(key string) (bool, int) {
	now := l.nowFn()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	// Periodically drop stale keys to keep memory bounded.
	if len(l.attempts) > 1024 {
		for k, ts := range l.attempts {
			pruned := pruneTimes(ts, cutoff)
			if len(pruned) == 0 {
				delete(l.attempts, k)
			} else {
				l.attempts[k] = pruned
			}
		}
	}

	recent := pruneTimes(l.attempts[key], cutoff)
	if len(recent) >= l.maxHits {
		l.attempts[key] = recent
		wait := recent[0].Add(l.window).Sub(now)
		secs := int(math.Ceil(wait.Seconds()))
		if secs < 1 {
			secs = 1
		}
		return false, secs
	}
	l.attempts[key] = append(recent, now)
	return true, 0
}

func pruneTimes(ts []time.Time, cutoff time.Time) []time.Time {
	idx := 0
	for idx < len(ts) && ts[idx].Before(cutoff) {
		idx++
	}
	if idx == 0 {
		return ts
	}
	if idx >= len(ts) {
		return nil
	}
	cp := make([]time.Time, len(ts)-idx)
	copy(cp, ts[idx:])
	return cp
}

// ClientIP extracts the client IP from X-Forwarded-For (first entry) or RemoteAddr.
func ClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if first != "" {
			return first
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}
