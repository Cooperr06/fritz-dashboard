package auth

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

const (
	defaultGlobalMaxFailures = 30
	defaultMaxKeys           = 4096
)

// RateLimiter implements a sliding-window failed-login limiter with both per-IP
// and global caps, plus a bounded key map to prevent memory exhaustion.
type RateLimiter struct {
	mu            sync.Mutex
	maxHits       int
	globalMaxHits int
	maxKeys       int
	window        time.Duration
	attempts      map[string][]time.Time
	global        []time.Time
	nowFn         func() time.Time
}

// NewRateLimiter constructs a sliding-window limiter allowing maxHits failures
// within window per IP (and default global cap of 30 failures per window).
func NewRateLimiter(maxHits int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		maxHits:       maxHits,
		globalMaxHits: defaultGlobalMaxFailures,
		maxKeys:       defaultMaxKeys,
		window:        window,
		attempts:      make(map[string][]time.Time),
		nowFn:         time.Now,
	}
}

// Check reports whether key may attempt login right now without charging an attempt.
// If blocked by either the per-IP or global failure cap, returns (false, retryAfterSeconds).
func (l *RateLimiter) Check(key string) (bool, int) {
	now := l.nowFn()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	l.global = pruneTimes(l.global, cutoff)
	if l.globalMaxHits > 0 && len(l.global) >= l.globalMaxHits {
		return false, retryAfterSeconds(l.global[0], l.window, now)
	}

	recent := pruneTimes(l.attempts[key], cutoff)
	if len(recent) == 0 {
		delete(l.attempts, key)
		return true, 0
	}
	l.attempts[key] = recent
	if l.maxHits > 0 && len(recent) >= l.maxHits {
		return false, retryAfterSeconds(recent[0], l.window, now)
	}
	return true, 0
}

// RecordFailure records a failed login attempt against both key and the global window.
func (l *RateLimiter) RecordFailure(key string) {
	now := l.nowFn()
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	l.global = append(pruneTimes(l.global, cutoff), now)

	// Keep the per-IP map strictly bounded.
	if _, exists := l.attempts[key]; !exists && len(l.attempts) >= l.maxKeys {
		l.evictExpiredLocked(cutoff)
		if len(l.attempts) >= l.maxKeys {
			l.evictOldestLocked()
		}
	}

	recent := pruneTimes(l.attempts[key], cutoff)
	l.attempts[key] = append(recent, now)
}

func (l *RateLimiter) evictExpiredLocked(cutoff time.Time) {
	for k, ts := range l.attempts {
		pruned := pruneTimes(ts, cutoff)
		if len(pruned) == 0 {
			delete(l.attempts, k)
		} else {
			l.attempts[k] = pruned
		}
	}
}

func (l *RateLimiter) evictOldestLocked() {
	var oldestKey string
	var oldestTime time.Time
	first := true
	for k, ts := range l.attempts {
		if len(ts) == 0 {
			delete(l.attempts, k)
			return
		}
		last := ts[len(ts)-1]
		if first || last.Before(oldestTime) {
			oldestKey = k
			oldestTime = last
			first = false
		}
	}
	if !first {
		delete(l.attempts, oldestKey)
	}
}

func retryAfterSeconds(oldest time.Time, window time.Duration, now time.Time) int {
	wait := oldest.Add(window).Sub(now)
	secs := int(math.Ceil(wait.Seconds()))
	if secs < 1 {
		secs = 1
	}
	return secs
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

// IsTrustedProxy reports whether remoteAddr's IP falls within any prefix in trusted.
func IsTrustedProxy(remoteAddr string, trusted []netip.Prefix) bool {
	if len(trusted) == 0 {
		return false
	}
	addr, ok := parseAddrFromRemote(remoteAddr)
	if !ok {
		return false
	}
	return addrInPrefixes(addr, trusted)
}

// ClientIP returns the client IP address. X-Forwarded-For is ONLY trusted when
// r.RemoteAddr is inside trusted; when trusted, it walks X-Forwarded-For
// right-to-left and picks the rightmost valid IP not in trusted.
func ClientIP(r *http.Request, trusted []netip.Prefix) string {
	remoteHost := remoteAddrHost(r.RemoteAddr)
	if !IsTrustedProxy(r.RemoteAddr, trusted) {
		return remoteHost
	}

	xffValues := r.Header.Values("X-Forwarded-For")
	if len(xffValues) == 0 {
		return remoteHost
	}

	// Flatten all X-Forwarded-For header values in order.
	var hops []string
	for _, hdr := range xffValues {
		for _, part := range strings.Split(hdr, ",") {
			if p := strings.TrimSpace(part); p != "" {
				hops = append(hops, p)
			}
		}
	}

	for i := len(hops) - 1; i >= 0; i-- {
		addr, err := netip.ParseAddr(hops[i])
		if err != nil {
			continue
		}
		addr = addr.Unmap()
		if !addrInPrefixes(addr, trusted) {
			return addr.String()
		}
	}
	return remoteHost
}

func remoteAddrHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil && host != "" {
		return strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	}
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(remoteAddr), "["), "]")
}

func parseAddrFromRemote(remoteAddr string) (netip.Addr, bool) {
	host := remoteAddrHost(remoteAddr)
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func addrInPrefixes(addr netip.Addr, prefixes []netip.Prefix) bool {
	addr = addr.Unmap()
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
